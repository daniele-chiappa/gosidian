package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/gosidian/gosidian/internal/metrics"
)

// Go's server takes any token as a method, so the method label must come
// from a fixed set like the route label: an anonymous client sending
// invented methods must not be able to mint new Prometheus series
// (IMP-249, point 3).
func TestMethodLabel_Bounded(t *testing.T) {
	for _, m := range []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace,
	} {
		if got := methodLabel(m); got != m {
			t.Errorf("methodLabel(%q)=%q, want it kept", m, got)
		}
	}
	for _, m := range []string{"ZZPROBE", "get", "PROPFIND", "", strings.Repeat("X", 4096)} {
		if got := methodLabel(m); got != "OTHER" {
			t.Errorf("methodLabel(%.20q)=%.20q, want OTHER", m, got)
		}
	}
}

// Through the server: a request with an invented method is counted under
// OTHER, and no series carries the method it sent.
func TestServeHTTP_InventedMethodNoSeries(t *testing.T) {
	metrics.Register()
	s := newTestServer(t)
	const invented = "ZZPROBEIMP249"

	req := httptest.NewRequest(invented, "/healthz", nil)
	rec := httptest.NewRecorder()
	before := testutil.ToFloat64(metrics.HTTPRequestsTotal.WithLabelValues("OTHER", "/healthz", "200"))
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if got := testutil.ToFloat64(metrics.HTTPRequestsTotal.WithLabelValues("OTHER", "/healthz", "200")) - before; got != 1 {
		t.Errorf("OTHER /healthz 200 counted %v times, want 1", got)
	}

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "method" && l.GetValue() == invented {
					t.Errorf("%s has a series with method=%q", f.GetName(), invented)
				}
			}
		}
	}
}

package oauth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// A client name past 100 bytes is cut on a whole character, for a
// registered client and for a client metadata document (IMP-250).
func TestClientNameCutOnAWholeCharacter(t *testing.T) {
	long := strings.Repeat("a", 99) + "é and more"
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{strings.Repeat("a", 100), strings.Repeat("a", 100)},
		{long, strings.Repeat("a", 99)},
		{strings.Repeat("a", 98) + "€", strings.Repeat("a", 98)},
	} {
		if got := clipClientName(c.in); got != c.want {
			t.Errorf("clipClientName(%d bytes) = %q, want %q", len(c.in), got, c.want)
		}
	}

	s, _ := newTestServer(t)
	h := s.Handler()
	const cb = "https://claude.ai/api/mcp/auth_callback"
	rec := do(h, http.MethodPost, PathRegister, "application/json",
		`{"client_name":"`+long+`","redirect_uris":["`+cb+`"],"token_endpoint_auth_method":"none"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body.String())
	}
	if !utf8.Valid(rec.Body.Bytes()) || !strings.Contains(rec.Body.String(), `"client_name":"`+strings.Repeat("a", 99)+`"`) {
		t.Errorf("registration answer: %s", rec.Body.String())
	}

	docURL := "https://app.example.com/oauth/client.json"
	s.cimd.fetch = func(_ context.Context, _ string) ([]byte, http.Header, error) {
		return []byte(`{"client_id":"` + docURL + `","client_name":"` + long + `","redirect_uris":["` + cb + `"],"token_endpoint_auth_method":"none"}`), nil, nil
	}
	_, challenge := pkce(t)
	reqID := authorize(t, h, url.Values{"response_type": {"code"}, "client_id": {docURL}, "redirect_uri": {cb}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}})
	view, err := s.Pending(reqID)
	if err != nil || view.ClientName != strings.Repeat("a", 99) {
		t.Errorf("metadata document client name = %q, %v", view.ClientName, err)
	}
}

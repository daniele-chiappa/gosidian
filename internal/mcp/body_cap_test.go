package mcp

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/projects"
)

// A tool's arguments may carry, base64, a package up to
// mcp.package_max_bytes (20 MiB by default): mcp-go bounds a request's body
// at 4 MiB since 1.5, and such a call was refused 413 before the tool saw
// it. The bound follows gosidian's own limits; past it, 413 still.
func TestHTTP_ABodyPastFourMiBReachesTheTool(t *testing.T) {
	f := newAccessFixture(t)
	f.grant(t, "alpha", "m1", projects.LevelWrite)
	plain, _ := f.token(t, "m1", nil, rw)
	h := f.s.Handler("/mcp")
	rec := postMCP(t, h, plain, "", initializeBody)
	session := rec.Header().Get("Mcp-Session-Id")
	if rec.Code != http.StatusOK || session == "" {
		t.Fatalf("initialize: %d %q", rec.Code, rec.Body.String())
	}
	// Five images of 1 MiB that do not compress: a zip of about 5 MiB.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := range 5 {
		w, err := zw.Create(fmt.Sprintf("img/%d.png", i))
		if err != nil {
			t.Fatal(err)
		}
		noise := make([]byte, 1<<20)
		_, _ = rand.Read(noise)
		_, _ = w.Write(append([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, noise...))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	rec = postMCP(t, h, plain, session, rpcToolCall(2, "memory_ingest", map[string]any{
		"project": "alpha", "as": "package", "data": data, "dest": "alpha/imported",
	}))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"isError":true`) {
		t.Errorf("a package of %d bytes in base64: %d %.300s", len(data), rec.Code, rec.Body.String())
	}

	// An attachment larger than a package raises it.
	t.Cleanup(func() { attach.SetMaxBytes(0) })
	attach.SetMaxBytes(60 << 20)
	if got, want := f.s.requestBodyCap(), int64(80<<20); got < want {
		t.Errorf("the bound is %d, under the %d of an attachment in base64", got, want)
	}
	attach.SetMaxBytes(0)

	over := strings.Repeat("A", int(f.s.requestBodyCap()))
	rec = postMCP(t, h, plain, session, rpcToolCall(3, "memory_ingest", map[string]any{
		"project": "alpha", "as": "package", "data": over, "dest": "alpha/huge",
	}))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body past the bound: %d %.200s", rec.Code, rec.Body.String())
	}
}

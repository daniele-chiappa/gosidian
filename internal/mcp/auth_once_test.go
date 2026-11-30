package mcp

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/projects"
)

// One HTTP request, one check of its bearer, on both transports: the token
// requireToken validated and narrowed to its account's live access reaches
// the message's context, and the tool sees that access (IMP-248).
func TestHTTP_BearerCheckedOncePerRequest(t *testing.T) {
	f := newAccessFixture(t)
	f.grant(t, "alpha", "m1", projects.LevelWrite)
	f.grant(t, "beta", "m1", projects.LevelRead)
	plain, _ := f.token(t, "m1", nil, rw) // no projects: narrowed to the account's
	var checks atomic.Int32
	f.s.SetPrincipalResolver(func(id string) (authz.Principal, bool) {
		checks.Add(1)
		role, ok := f.roles[id]
		return authz.Principal{UserID: id, Role: role}, ok
	})
	h := f.s.Handler("/mcp")

	// Streamable HTTP.
	rec := postMCP(t, h, plain, "", initializeBody)
	session := rec.Header().Get("Mcp-Session-Id")
	if rec.Code != http.StatusOK || session == "" {
		t.Fatalf("initialize: %d %q", rec.Code, rec.Body.String())
	}
	checks.Store(0)
	rec = postMCP(t, h, plain, session, rpcToolCall(2, "memory_bootstrap", map[string]any{"project": "beta"}))
	if n := checks.Load(); n != 1 {
		t.Errorf("streamable: the bearer checked %d times for one request, want 1", n)
	}
	if !strings.Contains(rec.Body.String(), `\"access\":\"read\"`) {
		t.Errorf("streamable: bootstrap of beta without access read: %.300s", rec.Body.String())
	}
	rec = postMCP(t, h, plain, session, rpcToolCall(3, "memory_bootstrap", map[string]any{"project": "gamma"}))
	if !strings.Contains(rec.Body.String(), `"isError":true`) {
		t.Errorf("streamable: gamma, out of the account's access, not refused: %.300s", rec.Body.String())
	}

	// HTTP+SSE: the stream, then a message posted to its endpoint, whose
	// answer comes on the stream.
	ts := httptest.NewServer(h)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/mcp/sse", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+plain)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stream := bufio.NewReader(resp.Body)
	endpoint := ""
	for endpoint == "" {
		line, err := stream.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended before the endpoint: %v", err)
		}
		if strings.HasPrefix(line, "data: ") && strings.Contains(line, "sessionId=") {
			endpoint = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	checks.Store(0)
	post, _ := http.NewRequest(http.MethodPost, ts.URL+endpoint, strings.NewReader(rpcToolCall(4, "memory_bootstrap", map[string]any{"project": "beta"})))
	post.Header.Set("Content-Type", "application/json")
	post.Header.Set("Authorization", "Bearer "+plain)
	pres, err := http.DefaultClient.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	pres.Body.Close()
	answer := make(chan string, 1)
	go func() {
		for {
			line, err := stream.ReadString('\n')
			if err != nil {
				answer <- ""
				return
			}
			if strings.HasPrefix(line, "data: ") && strings.Contains(line, `"id":4`) {
				answer <- line
				return
			}
		}
	}()
	select {
	case line := <-answer:
		if !strings.Contains(line, `\"access\":\"read\"`) {
			t.Errorf("sse: bootstrap of beta without access read: %.300s", line)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("sse: no answer on the stream")
	}
	if n := checks.Load(); n != 1 {
		t.Errorf("sse: the bearer checked %d times for one message, want 1", n)
	}
}

// A check older than tokenRecheckAfter, a request whose body was slow, is
// done again: a token revoked meanwhile reaches no tool. A fresh one is
// used as it is.
func TestHTTPContext_RechecksAnOldCheck(t *testing.T) {
	f := newAccessFixture(t)
	f.grant(t, "alpha", "m1", projects.LevelWrite)
	plain, stored := f.token(t, "m1", []string{"alpha"}, rw)
	var checks atomic.Int32
	f.s.SetPrincipalResolver(func(id string) (authz.Principal, bool) {
		checks.Add(1)
		role, ok := f.roles[id]
		return authz.Principal{UserID: id, Role: role}, ok
	})
	eff := f.s.effectiveToken(stored)
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+plain)
	ctxFn := f.s.httpContext("/mcp")
	tokenIn := func(at time.Time) *auth.Token {
		ctx := context.WithValue(context.Background(), checkedCtxKey, checkedToken{tok: eff, at: at})
		tok, _ := ctxFn(ctx, r).Value(tokenCtxKey).(*auth.Token)
		return tok
	}

	checks.Store(0)
	if tok := tokenIn(time.Now()); tok != eff || checks.Load() != 0 {
		t.Errorf("a fresh check: token %p (want %p), %d checks again", tok, eff, checks.Load())
	}
	if tok := tokenIn(time.Now().Add(-2 * tokenRecheckAfter)); tok == nil || checks.Load() != 1 {
		t.Errorf("an old check: token %v, %d checks again, want a token and 1", tok, checks.Load())
	}
	if err := f.tokens.Revoke(stored.ID); err != nil {
		t.Fatal(err)
	}
	if tok := tokenIn(time.Now().Add(-2 * tokenRecheckAfter)); tok != nil {
		t.Errorf("an old check of a token revoked since: %+v reaches the tools", tok)
	}
}

// In open mode, an empty store with SetOpenWhenEmpty, the guard's admin
// token reaches the tools as before.
func TestHTTP_OpenModeThroughTheGuard(t *testing.T) {
	f := newAccessFixture(t)
	f.s.SetOpenWhenEmpty(true)
	h := f.s.Handler("/mcp")
	rec := postMCP(t, h, "", "", initializeBody)
	session := rec.Header().Get("Mcp-Session-Id")
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body.String())
	}
	rec = postMCP(t, h, "", session, rpcToolCall(2, "memory_list_projects", map[string]any{}))
	if !strings.Contains(rec.Body.String(), `alpha`) || strings.Contains(rec.Body.String(), `"isError":true`) {
		t.Errorf("open mode: %.300s", rec.Body.String())
	}
}

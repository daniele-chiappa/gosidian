package v1

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/projects"
)

// Who may not write a note may not write its design nor its pieces, and is
// told so before anything of the request is; then the body, then the note.
func TestLayouts_WhoWrites(t *testing.T) {
	f := newNotesFixture(t)
	guest := f.seedTwoProjects(t)
	_, reader := f.memberUser(t, "reader")
	const note = "/api/v1/layouts/pubproj/welcome.md"
	routes := []struct {
		method, action string
		bad            string // what a body of "x" is told
	}{
		{http.MethodPut, "", ""},
		{http.MethodPost, "/export", "name: the exported file's name, a .pdf"},
		{http.MethodPost, "/pieces", "the body is {after?, text} or {after?, image, alt?}"},
		{http.MethodPost, "/pieces/number", "the body is {} or {\"n\": <a piece>}"},
		{http.MethodPost, "/pieces/edit", "the body is {n, hash, text}"},
		{http.MethodPost, "/pieces/reorder", "the body is {\"order\": [{n, hash}, …]}"},
	}
	say := func(rec *recorder) string {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal([]byte(rec.body), &e)
		return strings.TrimSpace(http.StatusText(rec.code) + ": " + e.Error.Message)
	}
	for _, r := range routes {
		if got := say(f.req(t, r.method, note+r.action, "x", guest)); got != "Forbidden: read-only role cannot write" {
			t.Errorf("%s %s by a guest: %s", r.method, r.action, got)
		}
		if got := say(f.req(t, r.method, note+r.action, "x", reader)); got != "Forbidden: you do not have write access to this project" {
			t.Errorf("%s %s by a reader: %s", r.method, r.action, got)
		}
		rec := f.req(t, r.method, note+r.action, "x", f.bearer)
		if rec.code != http.StatusBadRequest || !strings.HasSuffix(say(rec), r.bad) {
			t.Errorf("%s %s with a bad body: %d %s, want %s", r.method, r.action, rec.code, say(rec), r.bad)
		}
		if got := say(f.req(t, http.MethodDelete, note+r.action, "", guest)); got != "Method Not Allowed: method not allowed" {
			t.Errorf("DELETE %s: %s", r.action, got)
		}
	}
	// The note comes after the body, and a member with a grant writes.
	for _, c := range []struct{ action, body string }{
		{"/pieces", `{"text":"x"}`}, {"/pieces/number", ""}, {"/pieces/edit", `{"n":1,"hash":"x"}`}, {"/pieces/reorder", `{"order":[{"n":1,"hash":"x"}]}`},
	} {
		if rec := f.req(t, http.MethodPost, "/api/v1/layouts/pubproj/none.md"+c.action, c.body, f.bearer); rec.code != http.StatusNotFound {
			t.Errorf("%s of no note: %d %s", c.action, rec.code, rec.body)
		}
		if rec := f.req(t, http.MethodPost, "/api/v1/layouts/pubproj/a.canvas"+c.action, c.body, f.bearer); say(rec) != "Bad Request: a layout is a markdown note" {
			t.Errorf("%s of no markdown: %s", c.action, say(rec))
		}
	}
	u, writer := f.memberUser(t, "writer")
	if err := f.projects.SetMember("pubproj", u.ID, projects.LevelWrite); err != nil {
		t.Fatal(err)
	}
	if rec := f.req(t, http.MethodPost, note+"/pieces/number", "", writer); rec.code != http.StatusOK || rec.headers.Get("ETag") == "" {
		t.Errorf("number by a writer: %d %s", rec.code, rec.body)
	}
	// An image of a piece is an attachment the writer may read.
	for _, img := range []string{"privproj/attachments/a.png", "pubproj/attachments/none.png", "pubproj/welcome.md", "../a.png"} {
		if rec := f.req(t, http.MethodPost, note+"/pieces", `{"image":"`+img+`"}`, writer); say(rec) != "Bad Request: image: no attachment the reader may read" {
			t.Errorf("image %s: %s", img, say(rec))
		}
	}
	// A piece changed since, and a text that leaves none.
	var pieces struct {
		Pieces []struct {
			N    int    `json:"n"`
			Hash string `json:"hash"`
			Text string `json:"text"`
		} `json:"pieces"`
	}
	if err := json.Unmarshal([]byte(f.req(t, http.MethodGet, note+"/pieces", "", writer).body), &pieces); err != nil || len(pieces.Pieces) == 0 {
		t.Fatalf("pieces: %v %+v", err, pieces)
	}
	p := pieces.Pieces[len(pieces.Pieces)-1]
	edit := func(n int, hash, text string) *recorder {
		b, _ := json.Marshal(map[string]any{"n": n, "hash": hash, "text": text})
		return f.req(t, http.MethodPost, note+"/pieces/edit", string(b), writer)
	}
	if rec := edit(p.N, "stale", "y"); rec.code != http.StatusConflict {
		t.Errorf("a stale piece: %d %s", rec.code, rec.body)
	}
	if rec := edit(p.N, p.Hash, " "); rec.code != http.StatusUnprocessableEntity {
		t.Errorf("an empty piece: %d %s", rec.code, rec.body)
	}
	before := f.request(http.MethodGet, "/api/v1/notes/pubproj/welcome.md", "", map[string]string{"Authorization": "Bearer " + writer}).Body.String()
	if rec := edit(p.N, p.Hash, p.Text); rec.code != http.StatusOK {
		t.Errorf("the same text: %d %s", rec.code, rec.body)
	}
	if after := f.request(http.MethodGet, "/api/v1/notes/pubproj/welcome.md", "", map[string]string{"Authorization": "Bearer " + writer}).Body.String(); after != before {
		t.Errorf("the same text wrote the note:\n%s\n%s", before, after)
	}
}

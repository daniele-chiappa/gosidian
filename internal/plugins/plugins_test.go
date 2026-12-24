package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/pipeline"
)

// --- a plugin ---

func pngOf(c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for x := 0; x < 2; x++ {
		for y := 0; y < 2; y++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// fakePlugin is a converter: convert takes a file and gives back its
// markdown, one image as an embedded resource and one as image content.
// It wants the bearer t0k; version is its manifest's.
func fakePlugin(t *testing.T, version *atomic.Value) *httptest.Server {
	t.Helper()
	s := server.NewMCPServer("docling", "1.0.0", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool(ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "docling", "version": version.Load(), "gosidian": 1,
			"nodes": []any{map[string]any{
				"name": "convert", "tool": "convert", "description": "A document to markdown", "files": []string{"file"},
				"input_schema": map[string]any{"type": "object"},
			}},
			"permissions": map[string]any{"files": true, "network": []string{}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	s.AddTool(mcp.NewTool("convert", mcp.WithObject("file"), mcp.WithBoolean("ocr")), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		file, _ := args["file"].(map[string]any)
		data, err := base64.StdEncoding.DecodeString(fmt.Sprint(file["data"]))
		if err != nil || file["mime"] != "application/pdf" {
			return mcp.NewToolResultError(fmt.Sprintf("bad file %v", file["name"])), nil
		}
		res := mcp.NewToolResultStructured(map[string]any{
			"markdown": "# " + string(data) + "\n\n![](fig-1.png)\n", "name": file["name"], "ocr": args["ocr"],
		}, "converted")
		res.Content = append(res.Content,
			mcp.NewEmbeddedResource(mcp.BlobResourceContents{URI: "file:///fig-1.png", MIMEType: "image/png", Blob: base64.StdEncoding.EncodeToString(pngOf(color.White))}),
			mcp.NewImageContent(base64.StdEncoding.EncodeToString(pngOf(color.Black)), "image/png"),
			mcp.NewEmbeddedResource(mcp.BlobResourceContents{URI: "file:///run.sh", MIMEType: "text/x-sh", Blob: base64.StdEncoding.EncodeToString([]byte("#!/bin/sh"))}),
			mcp.NewEmbeddedResource(mcp.BlobResourceContents{URI: "file:///core.bin", MIMEType: "application/octet-stream", Blob: base64.StdEncoding.EncodeToString([]byte{0x7f, 'E', 'L', 'F', 0})}),
		)
		return res, nil
	})
	h := server.NewStreamableHTTPServer(s)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer t0k" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

type secretsMap map[string]string

func (m secretsMap) Get(name string) (string, error) {
	if v, ok := m[name]; ok {
		return v, nil
	}
	return "", fmt.Errorf("no secret %q", name)
}

// --- a vault ---

type memHost struct {
	mu     sync.Mutex
	notes  map[string]string
	att    map[string][]byte
	actors []string
	types  pipeline.Types
}

func (h *memHost) Pipelines(project string) ([]pipeline.Pipeline, error) { return nil, nil }

func (h *memHost) Pipeline(p string) (pipeline.Pipeline, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c, ok := h.notes[p]
	if !ok {
		return pipeline.Pipeline{}, pipeline.ErrNoNote
	}
	return pipeline.FromNote(p, "p", p, []byte(c), h.types), nil
}

func (h *memHost) Enabled(string) bool { return true }

func (h *memHost) ReadNote(project, p string) (pipeline.NoteData, error) {
	return pipeline.NoteData{}, pipeline.ErrNoNote
}

func (h *memHost) WriteNote(project, p string, content []byte, _ pipeline.WriteMode, actor string) (pipeline.WriteResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.notes[p] = string(content)
	return pipeline.WriteResult{Path: p}, nil
}

func (h *memHost) ReadAttachment(project, p string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if b, ok := h.att[p]; ok {
		return b, nil
	}
	return nil, errors.New("no such attachment")
}

func (h *memHost) StatFile(project, p string) (pipeline.FileStat, error) {
	data, err := h.ReadAttachment(project, p)
	if err != nil {
		return pipeline.FileStat{}, err
	}
	sum := sha256.Sum256(data)
	return pipeline.FileStat{Path: p, Name: path.Base(p), Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}, nil
}

func (h *memHost) OpenFile(project, p string) (io.ReadSeekCloser, pipeline.FileStat, error) {
	st, err := h.StatFile(project, p)
	if err != nil {
		return nil, pipeline.FileStat{}, err
	}
	data, _ := h.ReadAttachment(project, p)
	return nopSeekCloser{bytes.NewReader(data)}, st, nil
}

type nopSeekCloser struct{ *bytes.Reader }

func (nopSeekCloser) Close() error { return nil }

func (h *memHost) StoreAttachment(project, name string, data []byte, actor string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ext := strings.ToLower(path.Ext(name))
	if ext != ".png" && ext != ".pdf" {
		return "", fmt.Errorf("extension %q not allowed", ext)
	}
	sum := sha256.Sum256(data)
	rel := project + "/attachments/" + hex.EncodeToString(sum[:8]) + ext
	h.att[rel] = data
	h.actors = append(h.actors, actor)
	return rel, nil
}

func (h *memHost) Changed(jobs.Run) {}

// note and stored read the host under its lock: the run's goroutines
// still write to it (a run's summary note) after the run has ended.
func (h *memHost) note(p string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.notes[p]
}

func (h *memHost) stored() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.actors...)
}

func newEngine(t *testing.T, reg *Registry) (*pipeline.Engine, *memHost) {
	t.Helper()
	return newEngineConfig(t, reg, pipeline.Config{})
}

func newEngineConfig(t *testing.T, reg *Registry, cfg pipeline.Config) (*pipeline.Engine, *memHost) {
	t.Helper()
	st, err := jobs.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	runner := jobs.NewRunner(st, jobs.Options{Workers: 2, Poll: 10 * time.Millisecond, Lease: time.Minute})
	host := &memHost{notes: map[string]string{}, att: map[string][]byte{}}
	e := pipeline.New(host, runner, cfg, nil, nil)
	e.Types().Extend(reg)
	host.types = e.Types()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { runner.Start(ctx); close(stopped) }()
	t.Cleanup(func() { cancel(); <-stopped; st.Close() })
	return e, host
}

func waitEnd(t *testing.T, e *pipeline.Engine, id string) jobs.Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		run, err := e.Runner().Store().Run(id)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status.Terminal() {
			return run
		}
		if time.Now().After(deadline) {
			t.Fatalf("run is still %s", run.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const convertPipeline = "---\ntype: pipeline\n---\n\n```pipeline\ntrigger: {on: manual}\nnodes:\n" +
	"  - id: convert\n    use: docling.convert\n    with: {file: \"{{ trigger.file }}\", ocr: true}\n" +
	"  - id: save\n    use: note.write\n    with: {path: out/doc.md, body: \"{{ convert.markdown }}\"}\n```\n"

// --- tests ---

func TestManifest_Check(t *testing.T) {
	good := `{"name":"docling","version":"1.0","gosidian":1,"nodes":[{"name":"convert","tool":"convert","files":["file"],"input_schema":{"type": "object"}}],"permissions":{"files":true}}`
	m, err := ParseManifest([]byte(good), "docling")
	if err != nil {
		t.Fatal(err)
	}
	spaced := strings.Replace(good, `{"type": "object"}`, "{ \"type\" :\n \"object\" }", 1)
	if m2, _ := ParseManifest([]byte(spaced), "docling"); m2 == nil || m2.SHA() != m.SHA() {
		t.Error("the spacing of a schema changes the sha")
	}
	if m3, _ := ParseManifest([]byte(strings.Replace(good, `"1.0"`, `"1.1"`, 1)), "docling"); m3.SHA() == m.SHA() {
		t.Error("a new version keeps the sha")
	}
	for name, bad := range map[string]string{
		"another name":                 good,
		"format 2":                     strings.Replace(good, `"gosidian":1`, `"gosidian":2`, 1),
		"files without the grant":      strings.Replace(good, `"files":true`, `"files":false`, 1),
		"the manifest tool":            strings.Replace(good, `"tool":"convert"`, `"tool":"gosidian_manifest"`, 1),
		"a bad node name":              strings.Replace(good, `"name":"convert"`, `"name":"Convert"`, 1),
		"a contract without a version": strings.Replace(good, `"tool":"convert"`, `"tool":"convert","contract":"agent-run"`, 1),
		"mcp without the grant":        strings.Replace(good, `"tool":"convert"`, `"tool":"convert","mcp":true`, 1),
		"an mcp grant of admin":        strings.Replace(good, `"files":true`, `"files":true,"mcp":["read","admin"]`, 1),
	} {
		want := "docling"
		if name == "another name" {
			want = "converter"
		}
		if _, err := ParseManifest([]byte(bad), want); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The fields of the agents' contract (IMP-193) are new: a manifest
// without them keeps the sha it was accepted with.
func TestManifest_AgentFields(t *testing.T) {
	good := `{"name":"agent","version":"1.0","gosidian":1,"nodes":[{"name":"run","tool":"run"}],"permissions":{"files":false,"network":[]}}`
	m, err := ParseManifest([]byte(good), "agent")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "contract") || strings.Contains(string(b), "mcp") {
		t.Errorf("a manifest without the agents' fields marshals them: %s", b)
	}
	agent := strings.Replace(strings.Replace(good, `"tool":"run"`, `"tool":"run","contract":"agent-run/1","mcp":true`, 1),
		`"network":[]`, `"network":[],"mcp":["read","write"]`, 1)
	a, err := ParseManifest([]byte(agent), "agent")
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := a.Node("run"); n.Contract != ContractAgentRun || !n.MCP || fmt.Sprint(a.Permissions.MCP) != "[read write]" {
		t.Errorf("agent node = %+v, permissions %+v", n, a.Permissions)
	}
	if a.SHA() == m.SHA() {
		t.Error("the agents' fields do not change the sha")
	}
}

func TestNew_RefusesBadRegistrations(t *testing.T) {
	for _, c := range [][]Config{
		{{Name: "Docling", URL: "http://x/mcp"}},
		{{Name: "llm", URL: "http://x/mcp"}},
		{{Name: "docling", URL: "ftp://x/mcp"}},
		{{Name: "docling", URL: "http://x/mcp"}, {Name: "docling", URL: "http://y/mcp"}},
	} {
		if _, err := New(c, t.TempDir(), nil, "test", nil); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}

// A plugin's nodes exist once its manifest is accepted; they run through
// the plugin with the file's content, and the files it gives back become
// attachments; a manifest that changed stops them until accepted again.
func TestRegistry_AcceptRunAndChange(t *testing.T) {
	var version atomic.Value
	version.Store("1.0")
	ts := fakePlugin(t, &version)
	reg, err := New([]Config{{Name: "docling", URL: ts.URL + "/mcp", TokenSecret: "docling-token"}}, t.TempDir(), secretsMap{"docling-token": "t0k"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("docling")
	if st.Status != StatusUnaccepted || st.Version != "1.0" || len(st.SHA) != 64 {
		t.Fatalf("before the accept: %+v", st)
	}
	if reg.Known("docling.convert") {
		t.Error("a node of a manifest not accepted is known")
	}
	if why := reg.Why("docling.convert"); !strings.Contains(why, "not accepted") {
		t.Errorf("why = %q", why)
	}
	if _, err := reg.Accept(ctx, "docling", "deadbeef", "test"); err == nil {
		t.Error("accepted with another sha")
	}
	if _, err := reg.Accept(ctx, "docling", st.SHA[:12], "test"); err != nil {
		t.Fatal(err)
	}
	reg.Check(ctx)
	if st, _ = reg.State("docling"); st.Status != StatusOK || len(st.Nodes) != 1 || st.Nodes[0].Type != "docling.convert" {
		t.Fatalf("after the accept: %+v", st)
	}
	if why := reg.Why("docling.convertx"); !strings.Contains(why, "docling.convert") {
		t.Errorf("why for a missing node = %q", why)
	}
	// The editor's catalog: the accepted node, its schemas, the files it gives back.
	if ns := reg.NodeSchemas(); len(ns) != 1 || ns[0].Type != "docling.convert" || ns[0].Plugin != "docling" ||
		ns[0].Status != StatusOK || !strings.Contains(string(ns[0].Input), `"object"`) || !strings.Contains(string(ns[0].Output), `"files"`) {
		t.Errorf("node schemas: %+v", ns)
	}

	e, host := newEngine(t, reg)
	host.mu.Lock()
	host.notes["p/pipelines/convert.md"] = convertPipeline
	host.att["p/attachments/doc.pdf"] = []byte("%PDF-1.4 Report")
	host.mu.Unlock()
	run, _, err := e.Start(pipeline.StartRequest{Path: "p/pipelines/convert.md", Trigger: pipeline.TriggerManual, Input: map[string]any{"file": "p/attachments/doc.pdf"}})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitEnd(t, e, run.ID); run.Status != jobs.Done {
		steps, _ := e.Runner().Store().Steps(run.ID)
		t.Fatalf("run %s: %s %+v", run.Status, run.Error, steps)
	}
	if got := host.note("p/out/doc.md"); !strings.Contains(got, "# %PDF-1.4 Report") {
		t.Errorf("the note = %q", got)
	}
	steps, _ := e.Runner().Store().Steps(run.ID)
	var out map[string]any
	for _, s := range steps {
		if s.Name == "convert" {
			_ = json.Unmarshal(s.Output, &out)
		}
	}
	files, _ := out["files"].([]any)
	skipped, _ := out["skipped"].([]any)
	if out["name"] != "doc.pdf" || out["ocr"] != true || len(files) != 3 || len(skipped) != 1 {
		t.Fatalf("output = %v", out)
	}
	// A text of a type attachments do not take comes back as text, not
	// stored; a binary one is refused.
	if f2 := files[2].(map[string]any); f2["name"] != "run.sh" || f2["text"] != "#!/bin/sh" || f2["mime"] != "text/x-sh" || f2["path"] != nil {
		t.Errorf("third file = %v", f2)
	}
	if s0 := skipped[0].(map[string]any); s0["name"] != "core.bin" || s0["error"] == "" {
		t.Errorf("skipped = %v", skipped)
	}
	f0 := files[0].(map[string]any)
	if f0["name"] != "fig-1.png" || !strings.HasPrefix(fmt.Sprint(f0["path"]), "p/attachments/") || !strings.Contains(fmt.Sprint(f0["markdown"]), "/vault-files/p/attachments/") {
		t.Errorf("first file = %v", f0)
	}
	if files[1].(map[string]any)["name"] != "image-1.png" {
		t.Errorf("second file = %v", files[1])
	}
	// The markdown links the image as gosidian links an attachment
	// (IMP-175), and so does the note made of it.
	want := "![](/vault-files/" + fmt.Sprint(f0["path"]) + ")"
	if md, _ := out["markdown"].(string); !strings.Contains(md, want) || strings.Contains(md, "](fig-1.png)") {
		t.Errorf("the markdown = %q, want %s", md, want)
	}
	if got := host.note("p/out/doc.md"); !strings.Contains(got, want) {
		t.Errorf("the note = %q", got)
	}
	if actors := host.stored(); len(actors) != 2 || actors[0] != "pipeline:p/pipelines/convert.md" {
		t.Errorf("stored as %v", actors)
	}

	version.Store("1.1")
	reg.Check(ctx)
	if st, _ = reg.State("docling"); st.Status != StatusChanged || !reg.Known("docling.convert") {
		t.Fatalf("after the change: %+v", st)
	}
	run, _, err = e.Start(pipeline.StartRequest{Path: "p/pipelines/convert.md", Trigger: pipeline.TriggerManual, Input: map[string]any{"file": "p/attachments/doc.pdf"}})
	if err != nil {
		t.Fatal(err)
	}
	run = waitEnd(t, e, run.ID)
	if run.Status != jobs.Failed {
		t.Fatalf("a changed manifest ran: %s", run.Status)
	}
	if conv, _ := e.Runner().Store().Steps(run.ID); !strings.Contains(fmt.Sprint(conv), "another manifest") {
		t.Errorf("steps = %+v", conv)
	}

	if err := reg.Forget("docling"); err != nil {
		t.Fatal(err)
	}
	if reg.Known("docling.convert") {
		t.Error("a forgotten plugin's node is known")
	}
}

func TestRegistry_Down(t *testing.T) {
	var version atomic.Value
	version.Store("1.0")
	ts := fakePlugin(t, &version)
	reg, err := New([]Config{
		{Name: "notoken", URL: ts.URL + "/mcp"},
		{Name: "gone", URL: "http://127.0.0.1:1/mcp"},
		{Name: "nokey", URL: ts.URL + "/mcp", TokenSecret: "x"},
	}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg.Check(context.Background())
	for _, s := range reg.States() {
		if s.Status != StatusDown || s.Error == "" {
			t.Errorf("%s: %+v", s.Name, s)
		}
	}
	if s, _ := reg.State("nokey"); !strings.Contains(s.Error, "secrets key") {
		t.Errorf("nokey: %q", s.Error)
	}
}

// refPlugin's node read takes its file by reference (file_refs): it fetches
// the URL whole, then its first three bytes with a range.
func refPlugin(t *testing.T) *httptest.Server {
	t.Helper()
	s := server.NewMCPServer("fetch", "1.0.0", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool(ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "fetch", "version": "1.0", "gosidian": 1,
			"nodes":       []any{map[string]any{"name": "read", "tool": "read", "files": []string{"file"}, "file_refs": true}},
			"permissions": map[string]any{"files": true, "network": []string{"gosidian"}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	s.AddTool(mcp.NewTool("read", mcp.WithObject("file")), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		file, _ := req.GetArguments()["file"].(map[string]any)
		url, _ := file["url"].(string)
		whole, err := http.Get(url)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		body, _ := io.ReadAll(whole.Body)
		whole.Body.Close()
		r, _ := http.NewRequest(http.MethodGet, url, nil)
		r.Header.Set("Range", "bytes=0-2")
		part, err := http.DefaultClient.Do(r)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		head, _ := io.ReadAll(part.Body)
		part.Body.Close()
		return mcp.NewToolResultStructured(map[string]any{
			"whole": string(body), "status": whole.StatusCode, "head": string(head), "range": part.StatusCode,
			"name": file["name"], "size": file["size"], "sha256": file["sha256"], "data": file["data"], "url": url,
		}, "read"), nil
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts
}

func TestNode_FileRefs(t *testing.T) {
	ts := refPlugin(t)
	var e *pipeline.Engine
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, st, _, err := e.OpenTicketFile(strings.TrimPrefix(r.URL.Path, pipeline.FileTicketPath))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		http.ServeContent(w, r, st.Name, st.ModTime, f)
	}))
	t.Cleanup(files.Close)
	reg, err := New([]Config{{Name: "fetch", URL: ts.URL + "/mcp", FilesURL: files.URL}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("fetch")
	if _, err := reg.Accept(ctx, "fetch", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	e, host := newEngine(t, reg)
	host.mu.Lock()
	host.notes["p/pipelines/read.md"] = "---\ntype: pipeline\n---\n\n```pipeline\nnodes: [{id: r, use: fetch.read, with: {file: attachments/doc.pdf}}]\n```\n"
	host.att["p/attachments/doc.pdf"] = []byte("%PDF the whole file")
	host.mu.Unlock()
	run, _, err := e.Start(pipeline.StartRequest{Path: "p/pipelines/read.md", Trigger: pipeline.TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitEnd(t, e, run.ID); run.Status != jobs.Done {
		steps, _ := e.Runner().Store().Steps(run.ID)
		t.Fatalf("run %s: %s %+v", run.Status, run.Error, steps)
	}
	steps, _ := e.Runner().Store().Steps(run.ID)
	var out map[string]any
	_ = json.Unmarshal(steps[0].Output, &out)
	sum := sha256.Sum256([]byte("%PDF the whole file"))
	if out["whole"] != "%PDF the whole file" || out["status"] != float64(200) || out["head"] != "%PD" || out["range"] != float64(206) ||
		out["name"] != "doc.pdf" || out["size"] != float64(19) || out["sha256"] != hex.EncodeToString(sum[:]) || out["data"] != nil {
		t.Fatalf("output = %v", out)
	}
	url, _ := out["url"].(string)
	if !strings.HasPrefix(url, files.URL+pipeline.FileTicketPath) {
		t.Errorf("url %q", url)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		res, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			break // the run ended: its tickets went with it
		}
		if time.Now().After(deadline) {
			t.Fatalf("the ticket still works after the run: %d", res.StatusCode)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// listPlugin's node look takes a list of files by reference and says what
// it got: their names, the LLM tokens left in its call's _meta; it reports
// 500 tokens used.
func listPlugin(t *testing.T) *httptest.Server {
	t.Helper()
	s := server.NewMCPServer("agent", "1.0.0", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool(ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "agent", "version": "1.0", "gosidian": 1,
			"nodes": []any{map[string]any{"name": "look", "tool": "look", "files": []string{"docs"}, "file_refs": true},
				// peek's schema does not require its files.
				map[string]any{"name": "peek", "tool": "look", "files": []string{"docs"}, "file_refs": true,
					"input_schema": json.RawMessage(`{"type": "object", "required": ["q"], "properties": {"q": {"type": "string"}, "docs": {"type": "array"}}}`)}},
			"permissions": map[string]any{"files": true, "network": []string{"gosidian"}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	s.AddTool(mcp.NewTool("look", mcp.WithArray("docs")), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		docs, _ := req.GetArguments()["docs"].([]any)
		names := []any{}
		for _, d := range docs {
			m, _ := d.(map[string]any)
			names = append(names, m["name"])
		}
		var left, project, run any
		if req.Params.Meta != nil {
			left = req.Params.Meta.AdditionalFields[MetaLLMTokensLeft]
			project, run = req.Params.Meta.AdditionalFields[MetaProject], req.Params.Meta.AdditionalFields[MetaRun]
		}
		return mcp.NewToolResultStructured(map[string]any{
			"names": names, "left": left, "project": project, "run": run, "usage": map[string]any{"total_tokens": 500},
		}, "looked"), nil
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts
}

func TestNode_FileListAndTokensLeft(t *testing.T) {
	ts := listPlugin(t)
	reg, err := New([]Config{{Name: "agent", URL: ts.URL + "/mcp", FilesURL: "http://files.test"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("agent")
	if _, err := reg.Accept(ctx, "agent", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	e, host := newEngineConfig(t, reg, pipeline.Config{MaxLLMTokens: 2000})
	host.mu.Lock()
	host.notes["p/pipelines/look.md"] = "---\ntype: pipeline\n---\n\n```pipeline\nnodes:\n" +
		"  - {id: a, use: agent.look, with: {docs: [attachments/a.pdf, {path: attachments/b.pdf}]}}\n" +
		"  - {id: b, use: agent.look, with: {docs: [attachments/b.pdf]}}\n```\n"
	host.att["p/attachments/a.pdf"] = []byte("%PDF a")
	host.att["p/attachments/b.pdf"] = []byte("%PDF b")
	host.mu.Unlock()
	run, _, err := e.Start(pipeline.StartRequest{Path: "p/pipelines/look.md", Trigger: pipeline.TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitEnd(t, e, run.ID); run.Status != jobs.Done {
		steps, _ := e.Runner().Store().Steps(run.ID)
		t.Fatalf("run %s: %s %+v", run.Status, run.Error, steps)
	}
	steps, _ := e.Runner().Store().Steps(run.ID)
	outs := map[string]map[string]any{}
	for _, s := range steps {
		var out map[string]any
		_ = json.Unmarshal(s.Output, &out)
		outs[s.Name] = out
	}
	if fmt.Sprint(outs["a"]["names"]) != "[a.pdf b.pdf]" || outs["a"]["left"] != float64(2000) {
		t.Errorf("a = %v", outs["a"])
	}
	// The plugin knows the project and the run it works for (IMP-182).
	if outs["a"]["project"] != "p" || outs["a"]["run"] != run.ID {
		t.Errorf("a's _meta: project %v, run %v (want p, %s)", outs["a"]["project"], outs["a"]["run"], run.ID)
	}
	// b sees the 500 tokens a reported.
	if fmt.Sprint(outs["b"]["names"]) != "[b.pdf]" || outs["b"]["left"] != float64(1500) {
		t.Errorf("b = %v", outs["b"])
	}
}

func TestNode_OptionalFiles(t *testing.T) {
	ts := listPlugin(t)
	reg, err := New([]Config{{Name: "agent", URL: ts.URL + "/mcp", FilesURL: "http://files.test"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("agent")
	if _, err := reg.Accept(ctx, "agent", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	// A file field the node's schema does not require: left out, an empty
	// list, or empty (a template's "{{ gate.image }}" with no image).
	for name, body := range map[string]string{
		"left out":   "{id: c, use: agent.peek, with: {q: x}}",
		"empty list": "{id: c, use: agent.peek, with: {q: x, docs: []}}",
		"empty":      "{id: c, use: agent.peek, with: {q: x, docs: \"\"}}",
	} {
		t.Run(name, func(t *testing.T) {
			e, host := newEngine(t, reg)
			host.mu.Lock()
			host.notes["p/pipelines/x.md"] = "---\ntype: pipeline\n---\n\n```pipeline\nnodes:\n  - " + body + "\n```\n"
			host.mu.Unlock()
			run, _, err := e.Start(pipeline.StartRequest{Path: "p/pipelines/x.md", Trigger: pipeline.TriggerManual})
			if err != nil {
				t.Fatal(err)
			}
			if run = waitEnd(t, e, run.ID); run.Status != jobs.Done {
				steps, _ := e.Runner().Store().Steps(run.ID)
				t.Fatalf("run %s %q, steps %+v", run.Status, run.Error, steps)
			}
		})
	}
}

func TestNode_FileListRefused(t *testing.T) {
	var version atomic.Value
	version.Store("1.0.0")
	ts := fakePlugin(t, &version)
	reg, err := New([]Config{{Name: "docling", URL: ts.URL + "/mcp", TokenSecret: "docling"}}, t.TempDir(), secretsMap{"docling": "t0k"}, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("docling")
	if _, err := reg.Accept(ctx, "docling", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	ls := listPlugin(t)
	reg2, err := New([]Config{{Name: "agent", URL: ls.URL + "/mcp", FilesURL: "http://files.test"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg2.Check(ctx)
	st2, _ := reg2.State("agent")
	if _, err := reg2.Accept(ctx, "agent", st2.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		reg  *Registry
		body string
		want string
	}{
		"one file only": {reg, "{id: c, use: docling.convert, with: {file: [attachments/a.pdf]}}", "takes one file"},
		"empty list":    {reg2, "{id: c, use: agent.look, with: {docs: []}}", "from 1 to 100"},
		"no path":       {reg2, "{id: c, use: agent.look, with: {docs: [{name: x}]}}", "with.docs[0] names no file"},
		// [pipelines] max_plugin_files, set to 1 below.
		"past the cap": {reg2, "{id: c, use: agent.look, with: {docs: [attachments/a.pdf, attachments/a.pdf]}}", "from 1 to 1 ([pipelines] max_plugin_files)"},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "past the cap" {
				c.reg.SetLimits(Limits{Files: 1})
				defer c.reg.SetLimits(Limits{})
			}
			e, host := newEngine(t, c.reg)
			host.mu.Lock()
			host.notes["p/pipelines/x.md"] = "---\ntype: pipeline\n---\n\n```pipeline\nnodes:\n  - " + c.body + "\n```\n"
			host.att["p/attachments/a.pdf"] = []byte("%PDF a")
			host.mu.Unlock()
			run, _, err := e.Start(pipeline.StartRequest{Path: "p/pipelines/x.md", Trigger: pipeline.TriggerManual})
			if err != nil {
				t.Fatal(err)
			}
			run = waitEnd(t, e, run.ID)
			steps, _ := e.Runner().Store().Steps(run.ID)
			if run.Status != jobs.Failed || len(steps) == 0 || !strings.Contains(steps[0].Error, c.want) {
				t.Fatalf("run %s %q, steps %+v; want %q", run.Status, run.Error, steps, c.want)
			}
		})
	}
}

func TestLinkFiles(t *testing.T) {
	files := []any{
		map[string]any{"name": "fig-1.png", "path": "p/attachments/aa.png"},
		map[string]any{"name": "fig-10.png", "path": "p/attachments/bb.png"},
	}
	out := LinkFiles(map[string]any{
		"markdown": "![a](fig-1.png) ![b](fig-10.png) ![c](fig-1.png \"cap\") ![d](<fig-1.png>) [no](fig-1.pngx) fig-1.png",
		"list":     []any{"x ![](fig-10.png)", 3},
		"n":        2,
	}, files).(map[string]any)
	want := "![a](/vault-files/p/attachments/aa.png) ![b](/vault-files/p/attachments/bb.png) ![c](/vault-files/p/attachments/aa.png \"cap\") ![d](/vault-files/p/attachments/aa.png) [no](fig-1.pngx) fig-1.png"
	if out["markdown"] != want {
		t.Errorf("markdown\n got %q\nwant %q", out["markdown"], want)
	}
	if l := out["list"].([]any); l[0] != "x ![](/vault-files/p/attachments/bb.png)" || l[1] != 3 {
		t.Errorf("list %v", l)
	}
	if out["n"] != 2 {
		t.Errorf("n %v", out["n"])
	}
}

// fakeRunTokens mints the MCP tokens of the calls in memory.
type fakeRunTokens struct {
	mu     sync.Mutex
	n      int
	live   map[string]string // id → secret
	minted []string
}

func (f *fakeRunTokens) MintRun(name, project string, write bool, ttl time.Duration, runID string, lim RunLimits) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	id, secret := fmt.Sprintf("t%d", f.n), fmt.Sprintf("gosidian_secret%d", f.n)
	if f.live == nil {
		f.live = map[string]string{}
	}
	f.live[id] = secret
	m := fmt.Sprintf("%s %s write=%v ttl=%v run=%s paths=%v", name, project, write, ttl > runTokenSlack, runID, lim.WritePaths)
	if lim.LimitTools {
		m += fmt.Sprintf(" tools=%v", lim.Tools)
	}
	f.minted = append(f.minted, m)
	return id, secret, nil
}

func (f *fakeRunTokens) Revoke(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.live, id)
	return nil
}

func (f *fakeRunTokens) isLive(secret string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.live {
		if s == secret {
			return true
		}
	}
	return false
}

// agentPlugin is an agent of the agent-run/1 contract that may ask for
// gosidian's MCP, read only: its run says what it got in the call's _meta.
func agentPlugin(t *testing.T, tokens *fakeRunTokens) *httptest.Server {
	t.Helper()
	s := server.NewMCPServer("coder", "1.0.0", server.WithToolCapabilities(false))
	s.AddTool(mcp.NewTool(ManifestTool), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		b, _ := json.Marshal(map[string]any{
			"name": "coder", "version": "1.0", "gosidian": 1,
			"nodes": []any{map[string]any{"name": "run", "tool": "run", "contract": ContractAgentRun, "mcp": true,
				"input_schema": map[string]any{"type": "object", "properties": map[string]any{"prompt": map[string]any{"type": "string"},
					"tools": map[string]any{"type": "array", "items": map[string]any{"enum": []string{"Read", "Grep"}}},
					"repo":  map[string]any{"type": "object", "properties": map[string]any{"resume": map[string]any{"type": "boolean"}}}}}}},
			"permissions": map[string]any{"files": false, "network": []string{"gosidian"}, "mcp": []string{"read"}},
		})
		return mcp.NewToolResultText(string(b)), nil
	})
	s.AddTool(mcp.NewTool("run", mcp.WithString("prompt"), mcp.WithString("mcp")), func(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var url, token any
		if req.Params.Meta != nil {
			url, token = req.Params.Meta.AdditionalFields[MetaMCPURL], req.Params.Meta.AdditionalFields[MetaMCPToken]
		}
		secret, _ := token.(string)
		return mcp.NewToolResultStructured(map[string]any{
			"mcp": req.GetArguments()["mcp"], "url": url, "token": secret != "", "live": secret != "" && tokens.isLive(secret),
		}, "ran"), nil
	})
	ts := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(ts.Close)
	return ts
}

func TestNode_MCPToken(t *testing.T) {
	tokens := &fakeRunTokens{}
	ts := agentPlugin(t, tokens)
	reg, err := New([]Config{{Name: "coder", URL: ts.URL + "/mcp", MCPURL: "http://gosidian.test/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg.SetRunTokens(tokens)
	ctx := context.Background()
	reg.Check(ctx)
	st, _ := reg.State("coder")
	if _, err := reg.Accept(ctx, "coder", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	// The settings of the accepted manifest, for a caller that passes a
	// newer one only to a plugin that takes it.
	typ, _ := reg.Type("coder.run")
	takes := typ.(interface{ Takes(path ...string) bool }).Takes
	if !takes("repo", "resume") || !takes("prompt") || takes("repo", "from") || takes("access") {
		t.Errorf("takes: repo.resume %v, prompt %v, repo.from %v, access %v", takes("repo", "resume"), takes("prompt"), takes("repo", "from"), takes("access"))
	}
	values := typ.(interface{ Values(path ...string) []string }).Values
	if got := values("tools"); strings.Join(got, " ") != "Read Grep" || values("prompt") != nil || values("access") != nil {
		t.Errorf("values: tools %v, prompt %v, access %v", got, values("prompt"), values("access"))
	}
	e, host := newEngine(t, reg)
	host.mu.Lock()
	host.notes["p/pipelines/ok.md"] = "---\ntype: pipeline\n---\n\n```pipeline\nnodes:\n" +
		"  - {id: a, use: coder.run, with: {prompt: hi, mcp: read}}\n" +
		"  - {id: b, use: coder.run, with: {prompt: hi, mcp: none}}\n" +
		"  - {id: c, use: coder.run, with: {prompt: hi}}\n```\n"
	host.notes["p/pipelines/write.md"] = "---\ntype: pipeline\n---\n\n```pipeline\nnodes:\n" +
		"  - {id: a, use: coder.run, with: {prompt: hi, mcp: write}}\n```\n"
	host.mu.Unlock()
	run, _, err := e.Start(pipeline.StartRequest{Path: "p/pipelines/ok.md", Trigger: pipeline.TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitEnd(t, e, run.ID); run.Status != jobs.Done {
		t.Fatalf("run %s: %s", run.Status, run.Error)
	}
	steps, _ := e.Runner().Store().Steps(run.ID)
	outs := map[string]map[string]any{}
	for _, s := range steps {
		var out map[string]any
		_ = json.Unmarshal(s.Output, &out)
		outs[s.Name] = out
	}
	// a gets a token that is live during its call, and the URL.
	if a := outs["a"]; a["url"] != "http://gosidian.test/mcp" || a["token"] != true || a["live"] != true || a["mcp"] != "read" {
		t.Errorf("a = %v", a)
	}
	for _, id := range []string{"b", "c"} {
		if outs[id]["token"] != false || outs[id]["url"] != nil {
			t.Errorf("%s got gosidian's MCP: %v", id, outs[id])
		}
	}
	tokens.mu.Lock()
	minted, live := fmt.Sprint(tokens.minted), len(tokens.live)
	tokens.mu.Unlock()
	if minted != fmt.Sprintf("[run-%s-a p write=false ttl=true run=%s paths=[]]", run.ID, run.ID) || live != 0 {
		t.Errorf("minted %s, %d still live", minted, live)
	}
	// write is more than the manifest was accepted with.
	run, _, err = e.Start(pipeline.StartRequest{Path: "p/pipelines/write.md", Trigger: pipeline.TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitEnd(t, e, run.ID); run.Status != jobs.Failed || !strings.Contains(run.Error, "permissions.mcp") {
		t.Errorf("write: %s, %q", run.Status, run.Error)
	}
	// Without a token minter, gosidian's MCP is closed to the plugins.
	closed, err := New([]Config{{Name: "coder", URL: ts.URL + "/mcp", MCPURL: "http://gosidian.test/mcp"}}, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	closed.Check(ctx)
	if _, err := closed.Accept(ctx, "coder", st.SHA, "test"); err != nil {
		t.Fatal(err)
	}
	e2, host2 := newEngine(t, closed)
	host2.mu.Lock()
	host2.notes["p/pipelines/ok.md"] = host.note("p/pipelines/ok.md")
	host2.mu.Unlock()
	run, _, err = e2.Start(pipeline.StartRequest{Path: "p/pipelines/ok.md", Trigger: pipeline.TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	if run = waitEnd(t, e2, run.ID); run.Status != jobs.Failed || !strings.Contains(run.Error, "mcp_url") {
		t.Errorf("no minter: %s, %q", run.Status, run.Error)
	}
}

// fakeRunScopes holds the role's folders of the runs of a team's tasks:
// a run absent is not a task's; "broken" fails. The role of the run
// "tools" names vec-pg and layout_render, that of "notools" none.
type fakeRunScopes map[string][]string

func (f fakeRunScopes) RunWritePaths(runID string) ([]string, bool, error) {
	if runID == "broken" {
		return nil, false, errors.New("task not found")
	}
	paths, ok := f[runID]
	return paths, ok, nil
}

func (f fakeRunScopes) RunTools(runID string) ([]string, bool, error) {
	switch runID {
	case "broken":
		return nil, false, errors.New("task not found")
	case "tools":
		return []string{"vec-pg", "layout_render"}, true, nil
	case "notools":
		return []string{}, true, nil
	}
	return nil, false, nil
}

// A write token of a run of a team's task writes only in its role's
// folders, and none is minted when the role writes nowhere; another run's
// writes the whole project, and a read token is never narrowed (IMP-195).
func TestNode_RunTokenScopes(t *testing.T) {
	tokens := &fakeRunTokens{}
	reg, err := New(nil, t.TempDir(), nil, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	reg.SetRunTokens(tokens)
	reg.SetRunScopes(fakeRunScopes{"task": {"p/kb/", "p/out/"}, "mute": nil, "tools": {"p/kb/"}, "notools": nil})
	e, _ := newEngine(t, reg)
	c := Config{Name: "coder", MCPURL: "http://gosidian.test/mcp"}
	acc := Accepted{Manifest: Manifest{Permissions: Permissions{MCP: []string{AccessRead, AccessWrite}}}}
	n := node{r: reg, use: "coder.run"}
	mint := func(runID, level string) (string, error) {
		t.Helper()
		env := &pipeline.Env{Run: jobs.Run{ID: runID}, Project: "p", Engine: e}
		before := len(tokens.minted)
		secret, revoke, err := n.runToken(context.Background(), env, c, acc, map[string]any{"mcp": level})
		if revoke != nil {
			revoke()
		}
		if err != nil || secret == "" {
			if len(tokens.minted) != before {
				t.Errorf("%s %s: refused, yet minted %v", runID, level, tokens.minted[before:])
			}
			return "", err
		}
		return tokens.minted[len(tokens.minted)-1], nil
	}
	for _, tc := range []struct{ run, level, want string }{
		{"task", "write", "run-task p write=true ttl=true run=task paths=[p/kb/ p/out/]"},
		{"plain", "write", "run-plain p write=true ttl=true run=plain paths=[]"},
		{"task", "read", "run-task p write=false ttl=true run=task paths=[]"},
		{"mute", "read", "run-mute p write=false ttl=true run=mute paths=[]"},
		// The tools of the role narrow its read and write tokens (IMP-233).
		{"tools", "write", "run-tools p write=true ttl=true run=tools paths=[p/kb/] tools=[vec-pg layout_render]"},
		{"tools", "read", "run-tools p write=false ttl=true run=tools paths=[] tools=[vec-pg layout_render]"},
		{"notools", "read", "run-notools p write=false ttl=true run=notools paths=[] tools=[]"},
	} {
		if got, err := mint(tc.run, tc.level); err != nil || got != tc.want {
			t.Errorf("%s %s: %q, %v; want %q", tc.run, tc.level, got, err, tc.want)
		}
	}
	if _, err := mint("mute", "write"); err == nil || err.Error() != "with.mcp write: the run's role writes nowhere in the vault (writes in the team)" {
		t.Errorf("a role that writes nowhere: %v", err)
	}
	if _, err := mint("broken", "write"); err == nil || !strings.Contains(err.Error(), "with.mcp write: task not found") {
		t.Errorf("a failing lookup: %v", err)
	}
	if _, err := mint("broken", "read"); err == nil || !strings.Contains(err.Error(), "with.mcp read: task not found") {
		t.Errorf("a failing lookup of the tools: %v", err)
	}
	if len(tokens.live) != 0 {
		t.Errorf("%d tokens still live", len(tokens.live))
	}
}

// A plugin configured from the environment (IMP-199): its token from a
// variable, and the manifest the preset expects accepted by the check, by
// "preset". Another manifest waits for an owner; pinning the new one in the
// preset lets it through.
func TestRegistry_TokenEnvAndAcceptExpected(t *testing.T) {
	var version atomic.Value
	version.Store("1.0")
	ts := fakePlugin(t, &version)
	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_TOKEN", "t0k")
	dir := t.TempDir()
	ctx := context.Background()
	newReg := func(accept string) *Registry {
		t.Helper()
		reg, err := New([]Config{{Name: "docling", URL: ts.URL + "/mcp", TokenEnv: "GOSIDIAN_PLUGIN_DOCLING_TOKEN", AcceptSHA: accept}}, dir, nil, "test", nil)
		if err != nil {
			t.Fatal(err)
		}
		reg.Check(ctx)
		return reg
	}
	st, _ := newReg("").State("docling")
	if st.Status != StatusUnaccepted || len(st.SHA) != 64 {
		t.Fatalf("with the token from the environment: %+v", st)
	}
	v1 := st.SHA
	if st, _ = newReg("deadbeef00").State("docling"); st.Status != StatusUnaccepted {
		t.Fatalf("another expected manifest: %+v", st)
	}
	st, _ = newReg(v1[:12]).State("docling")
	if st.Status != StatusOK || st.Accepted == nil || st.Accepted.By != "preset" || st.Accepted.SHA != v1 {
		t.Fatalf("the expected manifest: %+v", st)
	}
	version.Store("2.0")
	st, _ = newReg(v1[:12]).State("docling")
	if st.Status != StatusChanged || st.Accepted.SHA != v1 {
		t.Fatalf("a new manifest, the old one pinned: %+v", st)
	}
	v2 := st.SHA
	if st, _ = newReg(v2[:12]).State("docling"); st.Status != StatusOK || st.Accepted.SHA != v2 {
		t.Fatalf("the new manifest pinned: %+v", st)
	}
	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_TOKEN", "")
	if st, _ = newReg(v2[:12]).State("docling"); st.Status != StatusDown || !strings.Contains(st.Error, "GOSIDIAN_PLUGIN_DOCLING_TOKEN") {
		t.Fatalf("an empty token variable: %+v", st)
	}
}

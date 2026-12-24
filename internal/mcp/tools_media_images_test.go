package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/projects"
)

// grayPNG is a w×h image of one gray, so that each is a file of its own.
func grayPNG(t *testing.T, w, h int, gray uint8) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = gray
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// putFile writes a file of the vault as a sync would.
func putFile(t *testing.T, s *Server, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(s.vault.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// indexNote makes a note put by putFile one the links find.
func indexNote(t *testing.T, s *Server, rel string) {
	t.Helper()
	if err := s.index.Upsert(index.NoteDoc{Path: rel, Title: rel, Body: "x", Size: 1}); err != nil {
		t.Fatal(err)
	}
}

type imagesResult struct {
	Content string     `json:"content"`
	Images  noteImages `json:"images"`
	Hint    string     `json:"hint"`
	blocks  []image.Image
	grays   []uint8
}

// getImages reads a note with media: "images" and checks that its blocks are
// the JPEGs the result lists.
func getImages(t *testing.T, s *Server, ctx context.Context, args map[string]any) imagesResult {
	t.Helper()
	args["media"] = "images"
	res := mustRes(s.handleGet(ctx, call(args)))
	var got imagesResult
	if err := json.Unmarshal([]byte(resultText(t, res)), &got); err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Content[1:] {
		img, ok := c.(mcplib.ImageContent)
		if !ok || img.MIMEType != "image/jpeg" {
			t.Fatalf("a block is %T %+v", c, c)
		}
		if res.StructuredContent != nil {
			t.Error("structured content hides the images from the clients that show it alone")
		}
		data, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			t.Fatal(err)
		}
		pic, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		got.blocks = append(got.blocks, pic)
		got.grays = append(got.grays, color.GrayModel.Convert(pic.At(0, 0)).(color.Gray).Y)
	}
	if len(got.blocks) != len(got.Images.Given) {
		t.Fatalf("%d blocks, %d listed", len(got.blocks), len(got.Images.Given))
	}
	for i, g := range got.Images.Given {
		if b := got.blocks[i].Bounds(); b.Dx() != g.Width || b.Dy() != g.Height {
			t.Errorf("%s is %v, listed as %d×%d", g.Src, b, g.Width, g.Height)
		}
	}
	return got
}

func reasons(n noteImages) map[string]string {
	out := map[string]string{}
	for _, l := range n.LeftOut {
		out[l.Src] = l.Reason
	}
	return out
}

func TestMCP_GetMediaImages(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	s.vault.SetMediaNotes(true)
	putFile(t, s, "p/attachments/a.png", grayPNG(t, 3000, 1500, 10))
	putFile(t, s, "p/attachments/b c.png", grayPNG(t, 64, 64, 60))
	putFile(t, s, "p/docs/attachments/near.png", grayPNG(t, 64, 64, 110))
	putFile(t, s, "p/attachments/shot.png", grayPNG(t, 64, 64, 160))
	putFile(t, s, "p/attachments/phone.jpg", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"))
	putFile(t, s, "p/attachments/logo.svg", []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>"))
	putFile(t, s, "p/attachments/doc.pdf", []byte("%PDF-1.4"))
	putFile(t, s, "p/media/shot.md", []byte("---\ntype: image\nmedia: p/attachments/shot.png\n---\nA window.\n"))
	body := "# N\n\n![[a.png|300]]\n\nText ![](/vault-files/p/attachments/b%20c.png) and ![x](attachments/near.png).\n\n" +
		"![[p/attachments/a.png]] ![[p/media/shot]] ![[doc.pdf]] ![[p/docs/other]]\n\n" +
		"![](https://example.com/x.png) ![[phone.jpg]] ![[logo.svg]] ![[gone.png]] ![](../../../etc/x.png)\n"
	putFile(t, s, "p/docs/n.md", []byte(body))
	putFile(t, s, "p/docs/other.md", []byte("# Other\n"))
	indexNote(t, s, "p/media/shot.md")

	got := getImages(t, s, ctx, map[string]any{"path": "p/docs/n.md"})
	if got.Content != body {
		t.Errorf("the text changed: %q", got.Content)
	}
	var given []string
	for _, g := range got.Images.Given {
		given = append(given, fmt.Sprintf("%s=%s %d×%d %s", g.Src, g.Path, g.Width, g.Height, g.ScaledFrom))
	}
	want := []string{
		"a.png=p/attachments/a.png 1280×640 3000×1500",
		"/vault-files/p/attachments/b%20c.png=p/attachments/b c.png 64×64 ",
		"attachments/near.png=p/docs/attachments/near.png 64×64 ",
		"p/media/shot=p/attachments/shot.png 64×64 ",
	}
	if strings.Join(given, "\n") != strings.Join(want, "\n") {
		t.Errorf("given\n%s\nwant\n%s", strings.Join(given, "\n"), strings.Join(want, "\n"))
	}
	for i, g := range []uint8{10, 60, 110, 160} {
		if i < len(got.grays) && (got.grays[i] < g-3 || got.grays[i] > g+3) {
			t.Errorf("block %d is another image: gray %d, want %d", i, got.grays[i], g)
		}
	}
	left := reasons(got.Images)
	for src, part := range map[string]string{
		"https://example.com/x.png": "never fetches", "phone.jpg": "HEIC", "logo.svg": "SVG",
		"gone.png": imageNotFound, "../../../etc/x.png": imageNotFound,
	} {
		if !strings.Contains(left[src], part) {
			t.Errorf("%s: %q, want %q", src, left[src], part)
		}
	}
	if len(left) != 5 {
		t.Errorf("left out %+v", left)
	}

	// An image note gives its own image.
	if got := getImages(t, s, ctx, map[string]any{"path": "p/media/shot.md"}); len(got.Images.Given) != 1 || got.Images.Given[0].Path != "p/attachments/shot.png" {
		t.Errorf("image note: %+v", got.Images)
	}
	// Without images, the list is there and empty.
	if text := resultText(t, mustRes(s.handleGet(ctx, call(map[string]any{"path": "p/docs/other.md", "media": "images"})))); !strings.Contains(text, `"images":{"given":[]}`) {
		t.Errorf("no images: %s", text)
	}
	// The other reads say nothing of images, and keep the structured content.
	for _, media := range []string{"", "keep", "inline"} {
		res := mustRes(s.handleGet(ctx, call(map[string]any{"path": "p/docs/n.md", "media": media})))
		if len(res.Content) != 1 || res.StructuredContent == nil || strings.Contains(resultText(t, res), `"images":{"given"`) {
			t.Errorf("media %q: %d blocks", media, len(res.Content))
		}
	}
}

// An image of a project the token may not read, or hidden from MCP, gets the
// answer of one that does not exist, whatever way the note names it.
func TestMCP_GetMediaImages_OtherProjects(t *testing.T) {
	s, ctx := newScopedServer(t, "p", []string{auth.ScopeRead})
	s.vault.SetMediaNotes(true)
	putFile(t, s, "secret/attachments/s.png", grayPNG(t, 10, 10, 1))
	putFile(t, s, "secret/attachments/s.heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"))
	putFile(t, s, "secret/shot.md", []byte("---\ntype: image\nmedia: secret/attachments/s.png\n---\n"))
	putFile(t, s, "p/shot.md", []byte("---\ntype: image\nmedia: secret/attachments/s.png\n---\n![[p/shot]]\n"))
	indexNote(t, s, "secret/shot.md")
	indexNote(t, s, "p/shot.md")
	forms := []string{"![[%s.png]]", "![[secret/attachments/%s.png]]", "![](%s.png)", "![](/vault-files/secret/attachments/%s.png)",
		"![](../secret/attachments/%s.png)", "![[secret/attachments/%s.heic]]"}
	answer := func(ctx context.Context, name string) string {
		var note strings.Builder
		for _, f := range forms {
			fmt.Fprintf(&note, f+"\n", name)
		}
		putFile(t, s, "p/n.md", []byte(note.String()))
		got := getImages(t, s, ctx, map[string]any{"path": "p/n.md"})
		// The first and the third name the same: once.
		if len(got.Images.Given) != 0 || len(got.Images.LeftOut) != len(forms)-1 {
			t.Errorf("%s: %+v", name, got.Images)
		}
		b, _ := json.Marshal(got.Images)
		return strings.ReplaceAll(string(b), name+".", "NAME.")
	}
	if there, missing := answer(ctx, "s"), answer(ctx, "zz"); there != missing {
		t.Errorf("the answer tells an image that is there:\n%s\n%s", there, missing)
	}
	// The image notes: one of the other project, and one the token reads
	// that points there.
	putFile(t, s, "p/n.md", []byte("![[secret/shot]] ![[shot]]\n"))
	if got := getImages(t, s, ctx, map[string]any{"path": "p/n.md"}); len(got.Images.Given) != 0 {
		t.Errorf("through an image note: %+v", got.Images)
	}
	if got := getImages(t, s, ctx, map[string]any{"path": "p/shot.md"}); len(got.Images.Given) != 0 || reasons(got.Images)["secret/attachments/s.png"] != imageNotFound {
		t.Errorf("an image note of the token's: %+v", got.Images)
	}

	// A token of every project, with the project hidden from MCP.
	all := context.WithValue(context.Background(), tokenCtxKey, auth.AdminToken())
	putFile(t, s, "p/n.md", []byte("![[s.png]]\n"))
	if got := getImages(t, s, all, map[string]any{"path": "p/n.md"}); len(got.Images.Given) != 1 {
		t.Errorf("a token that may: %+v", got.Images)
	}
	store, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("secret", projects.Flags{HiddenFromMCP: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(store)
	if there, missing := answer(all, "s"), answer(all, "zz"); there != missing {
		t.Errorf("a hidden project:\n%s\n%s", there, missing)
	}
}

// A link under attachments/ that leads out of the vault gives nothing.
func TestMCP_GetMediaImages_Symlink(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	outside := filepath.Join(t.TempDir(), "o.png")
	if err := os.WriteFile(outside, grayPNG(t, 10, 10, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	putFile(t, s, "p/attachments/ok.png", grayPNG(t, 10, 10, 2))
	if err := os.Symlink(outside, filepath.Join(s.vault.Root, "p/attachments/o.png")); err != nil {
		t.Skip(err)
	}
	putFile(t, s, "p/n.md", []byte("![[o.png]] ![[ok.png]]\n"))
	got := getImages(t, s, ctx, map[string]any{"path": "p/n.md"})
	if len(got.Images.Given) != 1 || reasons(got.Images)["o.png"] != imageNotFound {
		t.Errorf("%+v", got.Images)
	}
}

func TestMCP_GetMediaImages_Limits(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	note := ""
	for i := range 60 {
		putFile(t, s, fmt.Sprintf("p/attachments/%d.png", i), grayPNG(t, 40, 40, uint8(i)))
		note += fmt.Sprintf("![[%d.png]]\n", i)
	}
	putFile(t, s, "p/n.md", []byte(note))
	one := map[string]any{"path": "p/n.md"}

	got := getImages(t, s, ctx, one)
	if len(got.Images.Given) != 10 || len(got.Images.LeftOut) != maxLeftOutListed || got.Images.MoreLeftOut != 0 ||
		!strings.Contains(reasons(got.Images)["10.png"], "mcp.images_max)") {
		t.Errorf("the default: %d given, %d left out, %d more", len(got.Images.Given), len(got.Images.LeftOut), got.Images.MoreLeftOut)
	}
	s.SetImageLimits(ImageLimits{Max: 3})
	if got = getImages(t, s, ctx, one); len(got.Images.Given) != 3 || got.Images.MoreLeftOut != 7 {
		t.Errorf("max 3: %d given, %d more", len(got.Images.Given), got.Images.MoreLeftOut)
	}
	// Room for two of the images' JPEGs, all about as large.
	res := mustRes(s.handleGet(ctx, call(map[string]any{"path": "p/n.md", "media": "images"})))
	size := base64.StdEncoding.DecodedLen(len(res.Content[1].(mcplib.ImageContent).Data))
	s.SetImageLimits(ImageLimits{Max: 100, MaxBytes: size*5/2 + 1})
	if got = getImages(t, s, ctx, one); len(got.Images.Given) != 2 || !strings.Contains(reasons(got.Images)["2.png"], "mcp.images_max_bytes") {
		t.Errorf("bytes: %d given, %+v", len(got.Images.Given), got.Images.LeftOut[0])
	}
	s.SetImageLimits(ImageLimits{MaxBytes: 1 << 20, MaxPixels: 1599})
	if got = getImages(t, s, ctx, one); len(got.Images.Given) != 0 || !strings.Contains(reasons(got.Images)["0.png"], "mcp.images_max_pixels") {
		t.Errorf("pixels: %+v", got.Images.LeftOut[0])
	}
	s.SetImageLimits(ImageLimits{MaxPixels: 1600, MaxSide: 20})
	if got = getImages(t, s, ctx, one); len(got.Images.Given) != 60 || got.Images.Given[0].Width != 20 {
		t.Errorf("side: %d given, %+v", len(got.Images.Given), got.Images.LeftOut)
	}
}

// The images come with a whole .md note only; the result says so.
func TestMCP_GetMediaImages_WholeNoteOnly(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	s.vault.SetHTMLNotes(true)
	putFile(t, s, "p/attachments/a.png", grayPNG(t, 10, 10, 1))
	putFile(t, s, "p/n.md", []byte("![[a.png]]\n"+strings.Repeat("A line of the note.\n", 2000)))
	putFile(t, s, "p/h.html", []byte("<html><body>![[a.png]]</body></html>"))
	for _, args := range []map[string]any{{"path": "p/n.md"}, {"path": "p/n.md", "max_bytes": 100.0}, {"path": "p/h.html"}} {
		got := getImages(t, s, ctx, args)
		if len(got.blocks) != 0 || !strings.Contains(got.Hint, "no images") {
			t.Errorf("%v: %d images, hint %q", args, len(got.blocks), got.Hint)
		}
	}
	if got := getImages(t, s, ctx, map[string]any{"path": "p/n.md", "raw": true}); len(got.blocks) != 1 || strings.Contains(got.Hint, "no images") {
		t.Errorf("raw: %d images, hint %q", len(got.blocks), got.Hint)
	}
}

// A call that ends while another image is decoded does not wait for it.
func TestMCP_GetMediaImages_Cancelled(t *testing.T) {
	s, ctx := newScopedServer(t, "", []string{auth.ScopeRead})
	putFile(t, s, "p/attachments/a.png", grayPNG(t, 10, 10, 1))
	putFile(t, s, "p/n.md", []byte("![[a.png]]\n"))
	s.imageSlot <- struct{}{}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.handleGet(ctx, call(map[string]any{"path": "p/n.md", "media": "images"})); err == nil {
		t.Error("no error")
	}
}

// Over HTTP the image is a content block of type image.
func TestMCP_GetMediaImages_HTTP(t *testing.T) {
	s, token := serverWithToken(t, "p", []string{auth.ScopeRead})
	putFile(t, s, "p/attachments/a.png", grayPNG(t, 10, 10, 1))
	putFile(t, s, "p/n.md", []byte("![[a.png]]\n"))
	h := s.Handler("/mcp")
	session := postMCP(t, h, token, "", initializeBody).Header().Get("Mcp-Session-Id")
	rec := postMCP(t, h, token, session, rpcToolCall(1, "memory_get", map[string]any{"path": "p/n.md", "media": "images"}))
	var got struct {
		Result struct {
			Content []struct{ Type, MimeType, Data string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if c := got.Result.Content; len(c) != 2 || c[0].Type != "text" || c[1].Type != "image" || c[1].MimeType != "image/jpeg" || c[1].Data == "" {
		t.Errorf("%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "structuredContent") {
		t.Error("structured content beside the images")
	}
}

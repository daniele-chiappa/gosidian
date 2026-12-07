package parser

import (
	"flag"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRenderer_Callout(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(string) string { return "" })

	input := "Prima riga.\n\n> [!warning] Attenzione\n> body line 1\n> body **bold**\n\nDopo.\n"
	out, err := r.Render([]byte(input), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `class="callout callout-warning"`) {
		t.Errorf("missing callout wrapper: %s", out)
	}
	if !strings.Contains(out, "Attenzione") {
		t.Errorf("missing title: %s", out)
	}
	if !strings.Contains(out, "body line 1") {
		t.Errorf("missing body line: %s", out)
	}
	if !strings.Contains(out, "<strong>bold</strong>") {
		t.Errorf("markdown inside callout not rendered: %s", out)
	}
}

func TestRenderer_CalloutUnknownType(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(string) string { return "" })
	out, err := r.Render([]byte("> [!foobar]\n> text\n"), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `callout-foobar`) {
		t.Errorf("unknown type should still emit class: %s", out)
	}
}

func TestRenderer_WikiLinkResolved(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(target string) string {
		if target == "Other" {
			return "folder/other.md"
		}
		return ""
	})
	out, err := r.Render([]byte("See [[Other]] here."), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `href="/notes/folder/other.md"`) {
		t.Errorf("expected resolved href, got: %s", out)
	}
	if !strings.Contains(out, `class="wikilink"`) {
		t.Errorf("expected wikilink class, got: %s", out)
	}
}

func TestRenderer_WikiLinkUnresolved(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(string) string { return "" })
	out, err := r.Render([]byte("Missing: [[Ghost]]"), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "unresolved") {
		t.Errorf("expected unresolved class, got: %s", out)
	}
	if !strings.Contains(out, `/notes/new?title=Ghost`) {
		t.Errorf("expected new-note href, got: %s", out)
	}
}

func TestRenderer_WikiLinkAlias(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(string) string { return "other.md" })
	out, err := r.Render([]byte("[[Other|my alias]]"), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, ">my alias<") {
		t.Errorf("expected alias text, got: %s", out)
	}
}

func TestRenderer_Tag(t *testing.T) {
	r := NewRenderer()
	out, err := r.Render([]byte("Hello #foo world"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `href="/tags/foo"`) {
		t.Errorf("expected tag link, got: %s", out)
	}
}

// A hex color renders as text, not as a link to a tag (IMP-145).
func TestRenderer_ColorIsNotTag(t *testing.T) {
	out, err := NewRenderer().Render([]byte("Brand #AC1F24 and #brand"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `/tags/AC1F24`) || !strings.Contains(out, "Brand #AC1F24 and") || !strings.Contains(out, `href="/tags/brand"`) {
		t.Errorf("render: %s", out)
	}
}

func TestRenderer_BlockReference(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(target string) string {
		if target == "Other" {
			return "folder/other.md"
		}
		return ""
	})
	out, err := r.Render([]byte("Jump to [[Other#Sub Heading]] please."), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `href="/notes/folder/other.md#sub-heading"`) {
		t.Errorf("expected resolved href with anchor, got: %s", out)
	}
}

func TestRenderer_AnchorOnlyReference(t *testing.T) {
	r := NewRenderer()
	out, err := r.Render([]byte("See [[#Local Section]] above."), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `href="#local-section"`) {
		t.Errorf("expected local anchor, got: %s", out)
	}
}

func TestRenderer_SyntaxHighlighting(t *testing.T) {
	r := NewRenderer()
	src := "```go\nfunc main() { println(\"hi\") }\n```\n"
	out, err := r.Render([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	// chroma marks the tokens with classes the SPA colours from the
	// preset's tokens; an inline colour would ignore the theme (IMP-154).
	if !strings.Contains(out, `class="chroma"`) || !strings.Contains(out, `<span class="kd">func</span>`) {
		t.Errorf("expected chroma classes in output, got: %s", out)
	}
	if strings.Contains(out, "style=") {
		t.Errorf("highlighted code carries inline colours: %s", out)
	}
	// A block too wide for the page scrolls, and the keyboard reaches it.
	if !strings.Contains(out, `<pre tabindex="0" class="chroma"><code>`) || !strings.Contains(out, `</code></pre>`) {
		t.Errorf("the code block's <pre> takes no focus: %s", out)
	}
}

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// The rendering of fenced code is fixed by a golden file: the languages,
// unknown ones, the attributes of the info string ({linenos}, {hl_lines},
// {nohl}) and code in lists and callouts. -update rewrites it.
func TestRenderer_CodeBlocksGolden(t *testing.T) {
	src, err := os.ReadFile("testdata/code_blocks.md")
	if err != nil {
		t.Fatal(err)
	}
	out, err := NewRenderer().Render(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	const golden = "testdata/code_blocks.html"
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	got, exp := strings.Split(out, "\n"), strings.Split(string(want), "\n")
	for i := range max(len(got), len(exp)) {
		var g, e string
		if i < len(got) {
			g = got[i]
		}
		if i < len(exp) {
			e = exp[i]
		}
		if g != e {
			t.Fatalf("%s, line %d:\n got %q\nwant %q", golden, i+1, g, e)
		}
	}
}

func BenchmarkRenderer_CodeBlocks(b *testing.B) {
	src, err := os.ReadFile("testdata/code_blocks.md")
	if err != nil {
		b.Fatal(err)
	}
	r := NewRenderer()
	for b.Loop() {
		if _, err := r.Render(src, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func TestRenderer_CodeBlockPreserved(t *testing.T) {
	r := NewRenderer()
	in := "```\n[[NotALink]] #nottag\n```\n"
	out, err := r.Render([]byte(in), ResolverFunc(func(string) string { return "" }))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "wikilink") {
		t.Errorf("wiki-link parsed inside code block: %s", out)
	}
	if strings.Contains(out, `href="/tags/nottag"`) {
		t.Errorf("tag parsed inside code block: %s", out)
	}
	if !strings.Contains(out, "[[NotALink]]") {
		t.Errorf("literal wiki-link text missing: %s", out)
	}
}

// A link to a heading carries the heading as written, so the web UI finds it
// as memory_get_section does: by an ID at its start too (IMP-140).
// A link to a heading of the same note shows "#Intro": no tag link nests in
// it, and tags around it still render (BUG-114, S4-2).
func TestRenderer_HeadingLinkIsNoTag(t *testing.T) {
	out, err := NewRenderer().Render([]byte("Go to [[#Intro]] or #todo."), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `/tags/Intro`) {
		t.Errorf("the heading link became a tag: %s", out)
	}
	if !strings.Contains(out, `href="#intro" data-heading="Intro">#Intro</a>`) || !strings.Contains(out, `href="/tags/todo"`) {
		t.Errorf("render: %s", out)
	}
}

func TestRenderer_WikiLinkHeading(t *testing.T) {
	r := NewRenderer()
	resolver := ResolverFunc(func(target string) string {
		if target == "Other" {
			return "folder/other.md"
		}
		return ""
	})
	out, err := r.Render([]byte("See [[Other#ADR-010]] and [[#Local part|here]]."), resolver)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`href="/notes/folder/other.md#adr-010" data-heading="ADR-010" data-preview-path="folder/other.md"`,
		`href="#local-part" data-heading="Local part">here</a>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in: %s", want, out)
		}
	}
}

// A line with an odd number of backticks keeps them all: each code part
// was written back between two, which added one to the line (`Use ` for
// code` rendered " for code" as code).
func TestProcessOutsideCode_KeepsTheBackticks(t *testing.T) {
	up := strings.ToUpper
	for in, want := range map[string]string{
		"a `b` c":        "A `b` C",
		"Use ` for code": "USE ` for code",
		"x ``a ` b`` y":  "X ``A ` b`` y", // each backtick toggles, as in StripCode
		"```":            "```",
	} {
		if got := processOutsideCode(in, up); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// A note showing the callout syntax in a code block shows it as written.
func TestRenderer_CalloutInsideCodeStaysCode(t *testing.T) {
	r := NewRenderer()
	out, err := r.Render([]byte("```markdown\n> [!warning] Title\n> body\n```\n"), ResolverFunc(func(string) string { return "" }))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "callout-warning") || !strings.Contains(out, "[!warning] Title") {
		t.Errorf("the callout in code was rewritten: %s", out)
	}
}

// The page gives a heading the id that links and the outline give it
// (headingID of its line as written): "BUG-014 — titolo" was bug-014--titolo
// in the page and bug-014-titolo in links, so a link's anchor missed its
// heading (IMP-258). A heading with a link, an alias, a tag, raw HTML or
// angle brackets takes the id of its line, not of what Render wrote there;
// a repeated one takes a number, as goldmark gave it, and one with no
// letter or digit "heading".
func TestRender_HeadingIDsAreTheLinksOnes(t *testing.T) {
	body := "## BUG-014 — titolo\n\n" +
		"## Vedi [[Altra]] e #tag\n\n" +
		"## Vedi [[Altra|alias]]\n\n" +
		"### `code` **forte** A & B\n\n" +
		"## Vec<T>\n\n" +
		"## The `<details>` element\n\n" +
		"## a < b and c > d\n\n" +
		"## Title <small>v2</small>\n\n" +
		"## [[Note]] &amp; more\n\n" +
		"## Ripetuto\n\n## Ripetuto\n\n" +
		"## 日本\n\n" +
		"[[#BUG-014 — titolo]]\n"
	html, err := NewRenderer().Render([]byte(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	seen := map[string]bool{}
	for _, h := range ExtractHeadings([]byte(body)) {
		id := h.ID
		if id == "" {
			id = "heading"
		}
		for n, base := 1, id; seen[id]; n++ {
			id = base + "-" + strconv.Itoa(n)
		}
		seen[id] = true
		want = append(want, id)
	}
	var got []string
	for _, m := range regexp.MustCompile(`<h[1-6] id="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		got = append(got, m[1])
	}
	if !slices.Equal(got, want) {
		t.Errorf("ids\n %q\nwant\n %q", got, want)
	}
	if !strings.Contains(html, `href="#bug-014-titolo"`) {
		t.Errorf("the in-note link is not to bug-014-titolo: %s", html)
	}
}

// A heading the outline does not list, a setext one or one in a quote,
// still takes an id of its text, without the HTML Render wrote in it.
func TestRender_HeadingIDOfAHeadingTheOutlineDoesNotList(t *testing.T) {
	html, err := NewRenderer().Render([]byte("Vedi [[Altra]]\n===\n\n> ## In [[quote]]\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{`id="vedi-altra"`, `id="in-quote"`} {
		if !strings.Contains(html, id) {
			t.Errorf("no %s in %s", id, html)
		}
	}
}

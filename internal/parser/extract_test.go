package parser

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestExtractFrontmatterRaw(t *testing.T) {
	body := []byte("---\ntitle: Hi\ntags: [a, b]\n---\n\nbody text\n")
	raw := ExtractFrontmatterRaw(body)
	if !strings.Contains(raw, "title: Hi") {
		t.Errorf("raw missing title: %q", raw)
	}
	if !strings.Contains(raw, "tags: [a, b]") {
		t.Errorf("raw missing tags: %q", raw)
	}
	if strings.Contains(raw, "---") {
		t.Errorf("raw must not include --- markers: %q", raw)
	}
	if strings.Contains(raw, "body text") {
		t.Errorf("raw must not include body: %q", raw)
	}
	// No frontmatter at all.
	if got := ExtractFrontmatterRaw([]byte("# Just a heading\n")); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

func TestFrontmatterRawForPath(t *testing.T) {
	mdBody := []byte("---\ntitle: Hi\ntags: [a, b]\n---\n\nbody\n")
	htmlBody := []byte("<!--\n---\ntitle: Hi\ntags: [a, b]\n---\n-->\n<html><body>x</body></html>\n")

	cases := []struct {
		name string
		path string
		body []byte
		want string // substring the raw frontmatter must contain ("" = expect empty)
	}{
		{"markdown", "proj/note.md", mdBody, "title: Hi"},
		{"html lower ext", "proj/note.html", htmlBody, "title: Hi"},
		{"html upper ext", "proj/NOTE.HTML", htmlBody, "title: Hi"},
		{"unknown ext falls back to markdown", "proj/note.txt", mdBody, "title: Hi"},
		{"no extension falls back to markdown", "proj/note", mdBody, "title: Hi"},
		{"markdown dispatch ignores comment-wrapped block", "proj/note.md", htmlBody, ""},
		{"html dispatch tolerates bare markdown block", "proj/note.html", mdBody, "title: Hi"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := FrontmatterRawForPath(tc.path, tc.body)
			if tc.want == "" {
				if raw != "" {
					t.Fatalf("FrontmatterRawForPath(%q) = %q, want empty", tc.path, raw)
				}
				return
			}
			if !strings.Contains(raw, tc.want) {
				t.Fatalf("FrontmatterRawForPath(%q) = %q, want substring %q", tc.path, raw, tc.want)
			}
		})
	}

	// The primitive must agree with the kind-specific extractor it dispatches
	// to — same note, same result, regardless of which entry point a consumer
	// uses. This is the invariant that keeps indexer/linter/MCP from drifting.
	if FrontmatterRawForPath("a.md", mdBody) != ExtractFrontmatterRaw(mdBody) {
		t.Error("markdown dispatch disagrees with ExtractFrontmatterRaw")
	}
	if FrontmatterRawForPath("a.html", htmlBody) != ExtractHTMLFrontmatterRaw(htmlBody) {
		t.Error("html dispatch disagrees with ExtractHTMLFrontmatterRaw")
	}
}

func TestParseFrontmatterFields(t *testing.T) {
	raw := "title: The title\ndescription: one-liner\ntype: plan\nstatus: in-progress\nupdated: 2026-04-15\ntags: [foo, bar]\n"
	got := ParseFrontmatterFields(raw)

	if got["title"] != "The title" {
		t.Errorf("title = %v", got["title"])
	}
	if got["description"] != "one-liner" {
		t.Errorf("description = %v", got["description"])
	}
	if got["type"] != "plan" {
		t.Errorf("type = %v", got["type"])
	}
	if got["status"] != "in-progress" {
		t.Errorf("status = %v", got["status"])
	}
	if got["updated"] != "2026-04-15" {
		t.Errorf("updated = %v", got["updated"])
	}
	tags, ok := got["tags"].([]string)
	if !ok {
		t.Fatalf("tags is %T, want []string", got["tags"])
	}
	if !reflect.DeepEqual(tags, []string{"foo", "bar"}) {
		t.Errorf("tags = %v", tags)
	}

	// Empty input → empty map.
	if len(ParseFrontmatterFields("")) != 0 {
		t.Errorf("empty input should produce empty map")
	}

	// Quoted values should have quotes stripped.
	got = ParseFrontmatterFields(`title: "Quoted title"` + "\n")
	if got["title"] != "Quoted title" {
		t.Errorf("quoted title = %v", got["title"])
	}
}

func TestExtract_WikiLinks(t *testing.T) {
	body := []byte(`# Hello
This links to [[Other]] and [[folder/note|alias]].
Also [[   Spaced   ]].
`)
	links, _, _ := Extract(body)
	want := []WikiLinkRef{
		{Target: "Other"},
		{Target: "folder/note", Alias: "alias"},
		{Target: "Spaced"},
	}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("links mismatch:\ngot  %+v\nwant %+v", links, want)
	}
}

func TestExtract_Tags(t *testing.T) {
	body := []byte(`# Notes
Hello #alpha and #beta/sub here.
Mid-word not#atag.
Line start:
#gamma
`)
	_, tags, _ := Extract(body)
	want := []string{"alpha", "beta/sub", "gamma"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("tags mismatch:\ngot  %v\nwant %v", tags, want)
	}
}

// A hex color code is not a tag, whatever its case and length among 3, 4,
// 6 and 8 (IMP-145); a longer or a non-hex word is.
func TestExtract_ColorsAreNotTags(t *testing.T) {
	body := []byte("Brand #AC1F24, text #fff on #F5F6F7, overlay (#c0392b80) and #FFFF; palette #FAFAFA/#EFEFEF/#333.\n" +
		"Tags #topic, #cafebabe1, #fffa0/x, #decaf, #bad-word, #cafe and #feed stay.\n")
	_, tags, _ := Extract(body)
	want := []string{"topic", "cafebabe1", "fffa0/x", "decaf", "bad-word", "cafe", "feed"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("tags mismatch:\ngot  %v\nwant %v", tags, want)
	}
	for tag, want := range map[string]bool{"fff": true, "FAFAFA/": true, "abc//": false, "AC1F24": true, "c0392b80": true, "ab": false, "abcde": false, "abcdefg": false, "fffg": false, "": false,
		// Short lowercase words are tags; a repeated letter, capitals or a
		// digit make a color (BUG-114, S4-5).
		"cafe": false, "feed": false, "add": false, "bad": false, "fede": false, "abcd": false,
		"ffff": true, "eee": true, "ABC": true, "CAFE": true, "fafafa": true, "3a3": true} {
		if got := IsColorTag(tag); got != want {
			t.Errorf("IsColorTag(%q) = %v", tag, got)
		}
	}
}

// A value is quoted only when it opens and closes with the same quote: a
// title that merely ends with a quoted phrase keeps both quotes (BUG-089).
func TestParseFrontmatterFields_Quotes(t *testing.T) {
	cases := map[string]string{
		`title: Sync v1.12 "Agent workflow"`: `Sync v1.12 "Agent workflow"`,
		`title: "Agent workflow" first`:      `"Agent workflow" first`,
		`title: "escaped \"quote\""`:         `escaped "quote"`,
		`title: 'it''s'`:                     `it's`,
		`title: 'single'`:                    `single`,
		`title: it's`:                        `it's`,
		`title: "`:                           `"`,
	}
	for line, want := range cases {
		if got := ParseFrontmatterFields(line + "\n")["title"]; got != want {
			t.Errorf("%s → %q, want %q", line, got, want)
		}
	}
}

// The note title goes through the same unquoting as any other field
// (BUG-089), in markdown and HTML notes alike.
func TestExtract_TitleQuotes(t *testing.T) {
	cases := map[string]string{
		`title: Sync v1.12 "Agent workflow"`: `Sync v1.12 "Agent workflow"`,
		`title: "escaped \"quote\""`:         `escaped "quote"`,
		`title: 'it''s'`:                     `it's`,
		`title: Plain`:                       `Plain`,
	}
	for line, want := range cases {
		if _, _, got := Extract([]byte("---\n" + line + "\n---\n\nbody\n")); got != want {
			t.Errorf("markdown %s → %q, want %q", line, got, want)
		}
		if _, _, got, _ := ExtractHTML([]byte("<!--\n---\n" + line + "\n---\n-->\n<p>x</p>\n")); got != want {
			t.Errorf("html %s → %q, want %q", line, got, want)
		}
	}
	if _, _, got := Extract([]byte("---\ntitle:\ndescription: not the title\n---\n")); got != "" {
		t.Errorf("an empty title took the next line: %q", got)
	}
}

func TestExtractHeadings(t *testing.T) {
	body := []byte("---\ntitle: x\n---\n# Top heading\n\nbody\n\n## Sub one\n### Deep\n\n```\n# fake heading inside code\n```\n\n## Sub due\n")
	hs := ExtractHeadings(body)
	if len(hs) != 4 {
		t.Fatalf("expected 4 headings, got %d: %+v", len(hs), hs)
	}
	want := []struct {
		level int
		text  string
		id    string
	}{
		{1, "Top heading", "top-heading"},
		{2, "Sub one", "sub-one"},
		{3, "Deep", "deep"},
		{2, "Sub due", "sub-due"},
	}
	for i, w := range want {
		if hs[i].Level != w.level || hs[i].Text != w.text || hs[i].ID != w.id {
			t.Errorf("h[%d] = %+v, want %+v", i, hs[i], w)
		}
	}
}

// Inline code in a heading stays in its text (BUG-088): an agent passes the
// outline text to memory_get_section, and the id must match goldmark's.
func TestExtractHeadings_InlineCode(t *testing.T) {
	body := []byte("# Log\n\n## Skill `deploy-lxc` creata\n\none\n\n## `only-code`\n\ntwo\n\n```\n## `fake` in a fence\n```\n")
	hs := ExtractHeadings(body)
	want := []struct{ text, id string }{
		{"Log", "log"},
		{"Skill `deploy-lxc` creata", "skill-deploy-lxc-creata"},
		{"`only-code`", "only-code"},
	}
	if len(hs) != len(want) {
		t.Fatalf("expected %d headings, got %d: %+v", len(want), len(hs), hs)
	}
	for i, w := range want {
		if hs[i].Text != w.text || hs[i].ID != w.id {
			t.Errorf("h[%d] = %+v, want text %q id %q", i, hs[i], w.text, w.id)
		}
		if ExtractSection(body, hs[i].Text) == "" {
			t.Errorf("ExtractSection(%q) found no section", hs[i].Text)
		}
	}
}

func TestHeadingOffsets(t *testing.T) {
	body := []byte("---\ntitle: x\n---\n# Top `code` heading\n\nbody\n\n```\n# fake heading inside code\n```\n\n## Sub è\n")
	hs := ExtractHeadings(body)
	if len(hs) != 2 {
		t.Fatalf("headings %v", hs)
	}
	for i, want := range []string{"# Top `code` heading\n", "## Sub è\n"} {
		if got := string(body[hs[i].Offset:]); !strings.HasPrefix(got, want) {
			t.Errorf("offset %d points at %q, want %q", i, got, want)
		}
	}
}

// headingsOracle is ExtractHeadings as it was: the code blanked over the
// whole body to tell the fenced lines, the text taken from the original.
func headingsOracle(body []byte) []Heading {
	src := string(body)
	off := 0
	if m := frontmatterRe.FindStringSubmatch(src); m != nil {
		off = len(m[0])
		src = src[off:]
	}
	var out []Heading
	orig := strings.Split(src, "\n")
	for n, line := range strings.Split(stripCode(src), "\n") {
		if n >= len(orig) {
			break
		}
		lineOff := off
		off += len(orig[n]) + 1
		if level, _ := parseHeadingLine(line); level == 0 {
			continue
		}
		level, text := parseHeadingLine(orig[n])
		if text == "" {
			continue
		}
		out = append(out, Heading{Level: level, Text: text, ID: headingID(text), Offset: lineOff})
	}
	return out
}

func FuzzExtractHeadings(f *testing.F) {
	for _, s := range []string{"# a\n## b `c`\n", "```\n# x\n```\n# y", "---\nt: 1\n---\n# h", "#`x` y\n# `a", "####### seven\n#\ttab", "~~~\n# in\n~~~~\n# out", "# a\r\n# b\r\n", "````\n```\n# in\n```\n````\n# out"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := ExtractHeadings([]byte(s)), headingsOracle([]byte(s)); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", s, got, want)
		}
	})
}

func TestExtractSection(t *testing.T) {
	body := []byte(`---
title: x
---
# Top

intro

## Auth & Permessi

content one
more

### Sub of auth
nested

## Other

other section

# Another top
final
`)
	cases := []struct {
		head string
		want []string // substrings expected to be present
		miss []string // substrings expected to be absent
	}{
		{"Auth & Permessi", []string{"## Auth & Permessi", "content one", "### Sub of auth", "nested"}, []string{"## Other", "Another top"}},
		{"Other", []string{"## Other", "other section"}, []string{"Auth & Permessi", "Another top"}},
		{"Top", []string{"# Top", "intro", "## Auth & Permessi", "## Other"}, []string{"Another top"}},
		{"missing", nil, nil},
	}
	for _, c := range cases {
		got := ExtractSection(body, c.head)
		if c.want == nil {
			if got != "" {
				t.Errorf("ExtractSection(%q) should be empty, got %q", c.head, got)
			}
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("ExtractSection(%q) missing %q in:\n%s", c.head, w, got)
			}
		}
		for _, m := range c.miss {
			if strings.Contains(got, m) {
				t.Errorf("ExtractSection(%q) should not include %q in:\n%s", c.head, m, got)
			}
		}
	}
}

// Bug #3: \| in a wikilink target (used inside markdown tables to escape the
// pipe so it doesn't terminate a cell) was being captured as a literal
// backslash, leaving the link unresolvable.
func TestExtract_WikiLinkEscapedPipe(t *testing.T) {
	body := []byte("| [[rc/memory/architecture\\|architecture.md]] | row |\n")
	links, _, _ := Extract(body)
	if len(links) != 1 {
		t.Fatalf("expected 1 link, got %d: %+v", len(links), links)
	}
	if links[0].Target != "rc/memory/architecture" {
		t.Errorf("target = %q, want rc/memory/architecture", links[0].Target)
	}
	if links[0].Alias != "architecture.md" {
		t.Errorf("alias = %q, want architecture.md", links[0].Alias)
	}
}

// \| is the markdown-table escape for | so [[a\|b]] inside a cell behaves
// the same as [[a|b]] outside one: target=a, alias=b.
func TestExtract_WikiLinkEscapedPipeWithoutTable(t *testing.T) {
	body := []byte("Reference [[note\\|alias text]] only.")
	links, _, _ := Extract(body)
	if len(links) != 1 || links[0].Target != "note" || links[0].Alias != "alias text" {
		t.Errorf("unexpected: %+v", links)
	}
}

func TestExtract_FrontmatterTags_Inline(t *testing.T) {
	body := []byte("---\ntitle: x\ntags: [rc, agent, permissions]\n---\n# Body\nNo inline tags here.\n")
	_, tags, _ := Extract(body)
	want := []string{"rc", "agent", "permissions"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("tags = %v, want %v", tags, want)
	}
}

func TestExtract_FrontmatterTags_BlockList(t *testing.T) {
	body := []byte("---\ntitle: x\ntags:\n  - rc\n  - \"backend\"\n  - 'auth'\n  - \"#docs\"\n---\nbody\n")
	_, tags, _ := Extract(body)
	want := []string{"rc", "backend", "auth", "docs"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("tags = %v, want %v", tags, want)
	}
}

func TestExtract_FrontmatterTags_Merged(t *testing.T) {
	// Frontmatter says rc + auth, body has #fresh + a duplicate #rc.
	body := []byte("---\ntags: [rc, auth]\n---\nBody with #fresh and another #rc tag.\n")
	_, tags, _ := Extract(body)
	want := []string{"rc", "auth", "fresh"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("tags = %v, want %v", tags, want)
	}
}

func TestExtract_FrontmatterTitle(t *testing.T) {
	body := []byte(`---
title: My Title
other: x
---
# Heading
body`)
	_, _, title := Extract(body)
	if title != "My Title" {
		t.Errorf("title = %q, want %q", title, "My Title")
	}
}

func TestExtract_IgnoresCodeBlocks(t *testing.T) {
	body := []byte("Text [[Real]]\n```\n[[Fake]] #faketag\n```\nAnd `[[inlinefake]]` outside.")
	links, tags, _ := Extract(body)
	for _, l := range links {
		if l.Target == "Fake" || l.Target == "inlinefake" {
			t.Errorf("code-block link leaked: %+v", l)
		}
	}
	for _, tag := range tags {
		if tag == "faketag" {
			t.Errorf("code-block tag leaked: %q", tag)
		}
	}
	if len(links) != 1 || links[0].Target != "Real" {
		t.Errorf("expected only [[Real]], got %+v", links)
	}
}

func TestFrontmatterList(t *testing.T) {
	fm := "title: conventions\ntag_vocabulary: [\"cm:*\", anagrafica]\nother: x\n"
	got := FrontmatterList(fm, "tag_vocabulary")
	want := []string{"cm:*", "anagrafica"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("inline = %v, want %v", got, want)
	}

	fm = "title: c\ntag_vocabulary:\n  - \"cm:*\"\n  - anagrafica\n"
	got = FrontmatterList(fm, "tag_vocabulary")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("block = %v, want %v", got, want)
	}

	if got := FrontmatterList(fm, "absent_key"); got != nil {
		t.Errorf("absent key = %v, want nil", got)
	}
	// Key match is exact and line-anchored: a similarly-prefixed key
	// must not leak into the result.
	fm = "tag_vocabulary_old: [a]\n"
	if got := FrontmatterList(fm, "tag_vocabulary"); got != nil {
		t.Errorf("prefixed key = %v, want nil", got)
	}
}

// A "## Heading" line inside a fenced code block is content, not a section
// boundary (BUG-043): it must neither start nor end a section.
func TestExtractSection_IgnoresFencedHeadings(t *testing.T) {
	body := []byte("# Skill\n\nExample note:\n\n```markdown\n## Trigger phrase\nfenced decoy\n```\n\n## Trigger phrase\n\nreal trigger\n\n```\n## Steps\nstill inside\n```\n\nafter fence\n\n## Steps\n\nreal steps\n")
	got := ExtractSection(body, "Trigger phrase")
	for _, want := range []string{"real trigger", "still inside", "after fence"} {
		if !strings.Contains(got, want) {
			t.Errorf("section missing %q:\n%s", want, got)
		}
	}
	for _, miss := range []string{"fenced decoy", "real steps"} {
		if strings.Contains(got, miss) {
			t.Errorf("section wrongly contains %q:\n%s", miss, got)
		}
	}
}

func TestWikiLinks(t *testing.T) {
	got := WikiLinks(`[[p/a]], [[p/b|B]] and [[Some Note\|Alias]]`)
	want := []WikiLinkRef{{Target: "p/a"}, {Target: "p/b", Alias: "B"}, {Target: "Some Note", Alias: "Alias"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if WikiLinks("no links") != nil {
		t.Error("a value without links has none")
	}
}

// A heading can be named by its start, an ID alone, when that names one
// heading; otherwise the candidates come back (IMP-130).
func TestResolveHeading(t *testing.T) {
	body := []byte("---\ntitle: x\n---\n# Bugs\n\n## BUG-014 — CI duplicated\n\ntext\n\n## BUG-0140 — another\n\n### OQ-006: four things\n\n## Notes (draft)\n\n## IMP-1 (old)\n\n## IMP-1 (new)\n\n## ADR-026 — Access\n\n### ADR-026 — addendum one\n\n### ADR-026 — addendum two\n\n```\n## BUG-099 — in a fence\n```\n")
	for _, c := range []struct {
		in, want   string
		candidates []string
	}{
		{"BUG-014", "BUG-014 — CI duplicated", nil},
		{"bug-014 — ci duplicated", "BUG-014 — CI duplicated", nil},
		{"OQ-006", "OQ-006: four things", nil},
		{"Notes", "Notes (draft)", nil},
		{"IMP-1", "", []string{"IMP-1 (old)", "IMP-1 (new)"}}, // same level
		{"ADR-026", "ADR-026 — Access", nil},                  // over its addenda
		{"duplicated", "", []string{"BUG-014 — CI duplicated"}},
		{"BUG-099", "", nil}, // inside a code fence
		{"nothing", "", nil},
	} {
		got, cands := ResolveHeading(body, c.in)
		if got != c.want || !reflect.DeepEqual(cands, c.candidates) {
			t.Errorf("ResolveHeading(%q) = %q %v, want %q %v", c.in, got, cands, c.want, c.candidates)
		}
	}
}

// A fence of four backticks holds a ``` sample, and a "## …" line after it
// is still code: the section runs on to the real heading (BUG-114, S4-9).
func TestFences_MatchCharAndLength(t *testing.T) {
	lines := strings.Split("````md\n```go\nx\n```\n## not a heading\n````\n## Real\n~~~\n```\n~~~\nend", "\n")
	got := fencedLines(lines)
	want := []bool{true, true, true, true, true, true, false, true, true, true, false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fenced = %v\nwant     %v", got, want)
	}
}

// TitleForPath is the title the indexer stores of a note, read from its
// text alone: the frontmatter's title, in the markdown block or in the
// leading comment of an HTML note, or "" when there is none (IMP-219).
func TestTitleForPath(t *testing.T) {
	for _, tc := range []struct {
		path, body, want string
	}{
		{"p/a.md", "---\ntitle: \"Nota delta\"\ntags: [x]\n---\n# Heading\n", "Nota delta"},
		{"p/a.md", "# Only a heading\n", ""},
		{"p/a.md", "---\ntags: [x]\n---\nbody\n", ""},
		{"p/a.md", "---\ntitle: Plan: one\nbad: [\n---\n", "Plan: one"},
		{"p/r.html", "<!--\n---\ntitle: Report\n---\n-->\n<h1>x</h1>\n", "Report"},
		{"p/r.html", "---\ntitle: Bare\n---\n<p>x</p>\n", "Bare"},
	} {
		if got := TitleForPath(tc.path, []byte(tc.body)); got != tc.want {
			t.Errorf("TitleForPath(%s, %q) = %q, want %q", tc.path, tc.body, got, tc.want)
		}
		// The indexer reads the same title.
		_, _, title := Extract([]byte(tc.body))
		if strings.HasSuffix(tc.path, ".html") {
			_, _, title, _ = ExtractHTML([]byte(tc.body))
		}
		if title != tc.want {
			t.Errorf("the indexer reads %q of %q, want %q", title, tc.body, tc.want)
		}
	}
}

// A frontmatter whose closing --- ends the note, without a newline after
// it, is one: the frontmatter writer and the vault read it so, and the
// index saw no title, tags or fields in it.
func TestFrontmatter_ClosedAtTheEnd(t *testing.T) {
	body := []byte("---\ntitle: Hello\ntags: [a]\n---")
	if _, tags, title := Extract(body); title != "Hello" || len(tags) != 1 || tags[0] != "a" {
		t.Errorf("title %q, tags %v", title, tags)
	}
	if got := BodyAfterFrontmatter(body); got != "" {
		t.Errorf("body %q", got)
	}
	if got := ExtractFrontmatterRaw([]byte("---\r\ntitle: Hi\r\n---")); got != "title: Hi" {
		t.Errorf("raw %q", got)
	}
}

// A note that starts with a UTF-8 byte order mark, as some editors on
// Windows write it, has its frontmatter read: its title, tags and fields
// were lost, and the frontmatter went into the body and the page as text
// (IMP-258).
func TestExtractNote_FrontmatterAfterABOM(t *testing.T) {
	body := []byte("\uFEFF---\ntitle: Con BOM\ntags: [p, type:doc]\nstatus: done\n---\n# Titolo\n\nTesto #dopo.\n")
	x := ExtractNote(body)
	if x.Title != "Con BOM" {
		t.Errorf("title %q, want Con BOM", x.Title)
	}
	if !slices.Contains(x.Tags, "type:doc") || !slices.Contains(x.Tags, "dopo") {
		t.Errorf("tags %q, want type:doc and dopo", x.Tags)
	}
	if got := x.Frontmatter.Fields()["status"]; got != "done" {
		t.Errorf("status %v, want done", got)
	}
	if strings.Contains(x.Body, "title:") || !strings.HasPrefix(x.Body, "# Titolo") {
		t.Errorf("body %q, want the text after the frontmatter", x.Body)
	}
	if hs := ExtractHeadings(body); len(hs) != 1 || hs[0].Text != "Titolo" {
		t.Errorf("headings %+v, want Titolo", hs)
	}
	html, err := NewRenderer().Render(body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "title:") || strings.Contains(html, "<hr") {
		t.Errorf("the page shows the frontmatter: %s", html)
	}
}

// A note with a byte order mark and no frontmatter has its first heading
// read: the mark before its # made it a paragraph on the page, and left it
// out of the outline and of the sections (IMP-258).
func TestHeadings_FirstLineAfterABOM(t *testing.T) {
	body := []byte("\uFEFF# Titolo\n\nTesto.\n\n## Due\n")
	hs := ExtractHeadings(body)
	if len(hs) != 2 || hs[0].Text != "Titolo" || hs[0].Offset != len("\uFEFF") {
		t.Errorf("headings %+v, want Titolo at 3, then Due", hs)
	}
	if got := ExtractSection(body, "Titolo"); !strings.HasPrefix(got, "# Titolo") {
		t.Errorf("section %q, want the one of Titolo", got)
	}
	html, err := NewRenderer().Render(body, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, `<h1 id="titolo">Titolo</h1>`) {
		t.Errorf("no heading Titolo on the page: %s", html)
	}
}

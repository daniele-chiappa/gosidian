package parser

import (
	"bytes"
	stdhtml "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

// Resolver maps a wiki-link target to a vault-relative path. Returns empty
// string when the target cannot be resolved.
type Resolver interface {
	Resolve(target string) string
}

// ImageResolver maps an Obsidian image-embed target (`![[target]]`) to a URL
// — an attachment path or a media note's image. Returns "" when it cannot be
// resolved. A Resolver that also implements ImageResolver enables `![[...]]`
// embeds in Render; resolvers that don't leave them untouched (backward-compat).
type ImageResolver interface {
	ResolveImage(target string) string
}

// imageEmbedRe matches the Obsidian transclusion/embed syntax `![[target]]`
// (optionally `![[target|alias]]`). The leading `!` distinguishes it from a
// plain wiki-link so it is handled before wikiLinkRe.
var imageEmbedRe = regexp.MustCompile(`!\[\[([^\]]+)\]\]`)

// Renderer renders markdown to HTML, converting [[wiki-links]] via the given
// resolver. Tags `#tag` are rendered as links to /tags/{tag}. Standard Markdown
// (GFM) is rendered via goldmark.
type Renderer struct {
	md goldmark.Markdown
}

func NewRenderer() *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			extension.Typographer,
			highlighting{},
		),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		// Raw HTML in a note passes through, as in Obsidian: the output is
		// not safe to show as it is. The SPA sanitizes it with DOMPurify
		// (web/src/components/domain/sanitizePreview.ts); a new consumer
		// of Render must sanitize too (IMP-128).
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
	)
	return &Renderer{md: md}
}

// codePre wraps a highlighted block as chroma did until v2.2: the <pre>
// takes tabindex="0", so a block too wide for the page scrolls with the
// keyboard too. chroma's own wrapper no longer sets it.
type codePre struct{}

func (codePre) Start(code bool, styleAttr string) string {
	if code {
		return `<pre tabindex="0"` + styleAttr + `><code>`
	}
	return `<pre tabindex="0"` + styleAttr + `>`
}

func (codePre) End(code bool) string {
	if code {
		return `</code></pre>`
	}
	return `</pre>`
}

// Render converts the body to HTML after pre-processing wiki-links and tags.
// Wiki-links and tags are rewritten before goldmark sees them, which is
// simpler than writing a goldmark extension and good enough for our needs.
// The body may contain frontmatter; it's stripped.
func (r *Renderer) Render(body []byte, resolver Resolver) (string, error) {
	src := afterFrontmatter(string(body))

	// Rewrite Obsidian-style callouts (> [!warning] Title ...) into HTML
	// wrappers BEFORE the wiki-link / tag pass so the callout body is still
	// plain markdown when those rewrites run.
	src = preprocessCallouts(src)
	written := headingLines(src)

	// Image embeds (`![[image]]`) are resolved first, BEFORE the wiki-link pass,
	// so the leading `!` + inner `[[...]]` aren't mistaken for a plain wiki-link.
	// Only active when the resolver also resolves images; an unresolved embed is
	// left as-is (falls through to the wiki-link handling below).
	imgResolver, hasImg := resolver.(ImageResolver)

	// Replace wiki-links and tags outside code regions.
	src = processOutsideCode(src, func(segment string) string {
		if hasImg {
			segment = imageEmbedRe.ReplaceAllStringFunc(segment, func(match string) string {
				sub := imageEmbedRe.FindStringSubmatch(match)
				target, alias := SplitWikiLink(sub[1])
				if u := imgResolver.ResolveImage(target); u != "" {
					return "![" + alias + "](" + u + ")"
				}
				return match
			})
		}
		segment = wikiLinkRe.ReplaceAllStringFunc(segment, func(match string) string {
			sub := wikiLinkRe.FindStringSubmatch(match)
			target, alias := SplitWikiLink(sub[1])

			// Optional #heading suffix → block/heading reference.
			heading := ""
			if i := strings.Index(target, "#"); i >= 0 {
				heading = target[i+1:]
				target = strings.TrimSpace(target[:i])
			}

			text := alias
			if text == "" {
				if heading != "" && target == "" {
					text = "#" + heading
				} else if heading != "" {
					text = target + " › " + heading
				} else {
					text = target
				}
			}
			resolved := ""
			if target != "" && resolver != nil {
				resolved = resolver.Resolve(target)
			}
			class := "wikilink"
			var href string
			extraAttr := ""
			if heading != "" {
				// The heading as written: the web UI finds it the way
				// memory_get_section does (its text, an ID at its start),
				// which the slug of the href cannot (IMP-140).
				extraAttr = ` data-heading="` + stdhtml.EscapeString(heading) + `"`
			}
			if target == "" && heading != "" {
				// In-note jump: just an anchor on the current page.
				href = "#" + headingID(heading)
			} else if resolved == "" {
				class += " unresolved"
				href = "/notes/new?title=" + url.QueryEscape(target)
			} else {
				href = "/notes/" + urlEscapePath(resolved)
				if heading != "" {
					href += "#" + headingID(heading)
				}
				// Emit the resolved vault path as a data attribute so the
				// client-side wikilink-preview script can fetch an excerpt.
				extraAttr += ` data-preview-path="` + stdhtml.EscapeString(resolved) + `"`
			}
			return `<a class="` + class + `" href="` + href + `"` + extraAttr + `>` + stdhtml.EscapeString(text) + `</a>`
		})
		// Not inside a link's text: [[#Intro]] reads "#Intro", and a tag
		// link nested in it sent the click to the tag page (BUG-114, S4-2).
		segment = outsideAnchors(segment, linkInlineTags)
		return segment
	})

	var buf bytes.Buffer
	ids := headingIDs{of: map[string]string{}, seen: map[string]bool{}}
	if lines := headingLines(src); len(lines) == len(written) {
		for i, l := range lines {
			if _, ok := ids.of[l]; !ok {
				ids.of[l] = headingID(written[i])
			}
		}
	}
	ctx := parser.NewContext(parser.WithIDs(ids))
	if err := r.md.Convert([]byte(src), &buf, parser.WithContext(ctx)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// headingIDs gives the headings of the page the ids that links and the
// outline use, headingID of the heading's line as the note has it: goldmark
// gave its own, "BUG-014 — titolo" was bug-014--titolo in the page and
// bug-014-titolo in links, so a link's anchor missed its heading (IMP-258).
// goldmark passes the line after Render wrote its links and tags in it, so
// of maps each heading's line as written by Render to the id of its line in
// the note. A heading the outline does not list (setext, in a quote) takes
// the id of its line without Render's tags. A repeated id takes a number, as
// goldmark's did, and one with no letter or digit is "heading".
type headingIDs struct {
	of   map[string]string
	seen map[string]bool
}

func (ids headingIDs) Generate(value []byte, _ ast.NodeKind) []byte {
	id, ok := ids.of[string(value)]
	if !ok {
		text := string(value)
		if strings.IndexByte(text, '<') >= 0 {
			text = stdhtml.UnescapeString(htmlTagRe.ReplaceAllString(text, ""))
		}
		id = headingID(text)
	}
	if id == "" {
		id = "heading"
	}
	if ids.seen[id] {
		for n := 1; ; n++ {
			if next := id + "-" + strconv.Itoa(n); !ids.seen[next] {
				id = next
				break
			}
		}
	}
	ids.seen[id] = true
	return []byte(id)
}

func (ids headingIDs) Put(value []byte) { ids.seen[string(value)] = true }

// headingLines is the text of each heading line of src outside code, as
// ExtractHeadings reads it.
func headingLines(src string) []string {
	var out []string
	var fences Fences
	for line := range strings.SplitSeq(src, "\n") {
		if fences.Code(line) {
			continue
		}
		if level, text := parseHeadingLine(line); level > 0 && text != "" {
			out = append(out, text)
		}
	}
	return out
}

// linkInlineTags makes each #tag of s, color codes aside, a link to its tag
// page.
func linkInlineTags(s string) string {
	var b strings.Builder
	last := 0
	eachInlineTag(s, func(at int, tag string) {
		if IsColorTag(tag) {
			return
		}
		b.WriteString(s[last:at])
		b.WriteString(`<a class="tag" href="/tags/` + url.PathEscape(tag) + `">#` + stdhtml.EscapeString(tag) + `</a>`)
		last = at + 1 + len(tag)
	})
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// outsideAnchors applies fn to the parts of s outside its <a …>…</a>
// elements, which it leaves as they are.
func outsideAnchors(s string, fn func(string) string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "<a ")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "</a>")
		if j < 0 {
			break
		}
		end := i + j + len("</a>")
		b.WriteString(fn(s[:i]))
		b.WriteString(s[i:end])
		s = s[end:]
	}
	b.WriteString(fn(s))
	return b.String()
}

// processOutsideCode walks the source and applies fn to slices outside of
// fenced and inline code regions.
func processOutsideCode(src string, fn func(string) string) string {
	var out strings.Builder
	lines := strings.Split(src, "\n")
	var fences Fences
	for i, line := range lines {
		if fences.Code(line) {
			out.WriteString(line)
			if i < len(lines)-1 {
				out.WriteByte('\n')
			}
			continue
		}
		// Split line on backticks, transforming only even (non-code) parts.
		for j, p := range strings.Split(line, "`") {
			if j > 0 {
				out.WriteByte('`')
			}
			if j%2 == 0 {
				p = fn(p)
			}
			out.WriteString(p)
		}
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

var calloutFirstRe = regexp.MustCompile(`^> \[!(\w+)\][ \t]*(.*)$`)

// preprocessCallouts rewrites Obsidian-style callout blockquotes into a
// <div class="callout callout-<kind>"> wrapper with the body re-emitted as
// plain markdown (so goldmark still renders links, bold, code inside it).
//
// Input:
//
//	> [!warning] Attenzione
//	> first line **bold**
//	> second line
//
// Output:
//
//	<div class="callout callout-warning">
//	<div class="callout-title">⚠ Attenzione</div>
//
//	first line **bold**
//	second line
//
//	</div>
//
// The blank lines around the inner body are required so goldmark re-enters
// markdown mode inside the HTML block.
func preprocessCallouts(src string) string {
	lines := strings.Split(src, "\n")
	var out []string
	// A callout in a code block is code: a note showing the syntax.
	var fences Fences
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if fences.Code(line) {
			out = append(out, line)
			continue
		}
		m := calloutFirstRe.FindStringSubmatch(line)
		if m == nil {
			out = append(out, line)
			continue
		}
		kind := strings.ToLower(m[1])
		title := strings.TrimSpace(m[2])
		if title == "" {
			title = calloutDefaultTitle(kind)
		}

		// Collect consecutive blockquote lines after the marker line.
		j := i + 1
		var bodyLines []string
		for j < len(lines) {
			l := lines[j]
			if strings.HasPrefix(l, "> ") {
				bodyLines = append(bodyLines, strings.TrimPrefix(l, "> "))
				j++
				continue
			}
			if l == ">" {
				bodyLines = append(bodyLines, "")
				j++
				continue
			}
			break
		}

		out = append(out, `<div class="callout callout-`+kind+`">`)
		out = append(out, `<div class="callout-title">`+calloutIcon(kind)+` `+stdhtml.EscapeString(title)+`</div>`)
		out = append(out, "")
		out = append(out, bodyLines...)
		out = append(out, "")
		out = append(out, `</div>`)
		i = j - 1
	}
	return strings.Join(out, "\n")
}

func calloutIcon(kind string) string {
	switch kind {
	case "note", "info":
		return "ℹ"
	case "tip", "hint":
		return "💡"
	case "warning", "caution":
		return "⚠"
	case "danger", "error", "bug":
		return "⛔"
	case "success", "done":
		return "✓"
	case "important", "star":
		return "★"
	case "plan":
		return "📋"
	case "adr":
		return "🧭"
	case "skill":
		return "🛠"
	case "quote":
		return "❝"
	case "example":
		return "✎"
	default:
		return "ℹ"
	}
}

func calloutDefaultTitle(kind string) string {
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

func urlEscapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

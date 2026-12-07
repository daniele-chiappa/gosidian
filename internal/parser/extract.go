package parser

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// wiki-link: [[target]] or [[target|alias]]. Captures the entire inner
// content as a single group; target/alias splitting happens in
// SplitWikiLink so we can honor the \| escape sequence used inside
// markdown tables (where a literal | would otherwise terminate a cell).
var wikiLinkRe = regexp.MustCompile(`\[\[([^\]]+)\]\]`)

// lineFrontmatterList is the line reader's FrontmatterList (see
// FrontmatterEntries for the reader of record): a list-valued field by key,
// read forgivingly, in either form:
//
//	tags: [foo, bar]
//	tags: foo, bar
//	tags:
//	  - foo
//	  - bar
//
// Each value is trimmed and any leading '#' is stripped. Quotes (single or
// double) around values are removed. Returns nil when the key is absent or
// has no values.
func lineFrontmatterList(fm, key string) []string {
	var out []string
	lines := strings.Split(fm, "\n")
	for i := 0; i < len(lines); i++ {
		rest, ok := strings.CutPrefix(lines[i], key+":")
		if !ok {
			continue
		}
		if rest = strings.TrimSpace(rest); rest != "" {
			// Inline form. Drop optional brackets, then split on comma.
			rest = strings.TrimPrefix(rest, "[")
			rest = strings.TrimSuffix(rest, "]")
			for _, tok := range strings.Split(rest, ",") {
				if t := normalizeTag(tok); t != "" {
					out = append(out, t)
				}
			}
		} else {
			// Block form: subsequent indented `- value` lines.
			for j := i + 1; j < len(lines); j++ {
				next := strings.TrimSpace(lines[j])
				if !strings.HasPrefix(next, "-") {
					break
				}
				if t := normalizeTag(strings.TrimPrefix(next, "-")); t != "" {
					out = append(out, t)
				}
			}
		}
		break
	}
	return out
}

func normalizeTag(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`)
	s = strings.TrimPrefix(s, "#")
	return strings.TrimSpace(s)
}

// WikiLinks returns the [[wikilinks]] of s, in order: a frontmatter value,
// for instance, where the body's code rules do not apply.
func WikiLinks(s string) []WikiLinkRef {
	var out []WikiLinkRef
	for _, m := range wikiLinkRe.FindAllStringSubmatch(s, -1) {
		target, alias := SplitWikiLink(m[1])
		out = append(out, WikiLinkRef{Target: target, Alias: alias})
	}
	return out
}

// SplitWikiLink takes the raw content between [[ and ]] and returns
// (target, alias). The \| sequence is recognized as a markdown-table escape
// for the pipe and treated identically to a regular | alias separator —
// matching Obsidian's behavior for wikilinks placed inside table cells.
func SplitWikiLink(content string) (target, alias string) {
	content = strings.ReplaceAll(content, `\|`, "|")
	parts := strings.SplitN(content, "|", 2)
	target = strings.TrimSpace(parts[0])
	if len(parts) == 2 {
		alias = strings.TrimSpace(parts[1])
	}
	return target, alias
}

// eachInlineTag calls fn with each #tag of s, in order: at is the offset of
// its '#', tag what follows it. A tag comes at the start of s or after ASCII
// whitespace, '>' or '(', starts with a letter or '_', and goes on with
// letters, digits, '_', '-' and '/': what the pattern
// (^|[\s>(])#([\p{L}_][\p{L}\p{N}_\-/]*) finds, scanned from '#' to '#'
// instead of tried at every byte (a fifth of a note's extraction).
func eachInlineTag(s string, fn func(at int, tag string)) {
	for i := 0; i < len(s); {
		k := strings.IndexByte(s[i:], '#')
		if k < 0 {
			return
		}
		at := i + k
		i = at + 1
		if at > 0 {
			switch s[at-1] {
			case ' ', '\t', '\n', '\f', '\r', '>', '(':
			default:
				continue
			}
		}
		end := i
		for end < len(s) {
			r, w := utf8.DecodeRuneInString(s[end:])
			if !unicode.IsLetter(r) && r != '_' && (end == i || !unicode.IsNumber(r) && r != '-' && r != '/') {
				break
			}
			end += w
		}
		if end > i {
			fn(at, s[i:end])
			i = end
		}
	}
}

// IsColorTag reports whether an inline #tag is a hex color code, such as
// #AC1F24 or #fff: a word of 3, 4, 6 or 8 hex digits is no tag (IMP-145),
// nor is one followed by a slash, as in a list of colors (#FAFAFA/#EFEFEF),
// in the text of a note and in the tags it is listed by. Obsidian makes a
// tag of those starting with a letter. A short word of lowercase letters
// is a tag, though, unless all its letters are one: #cafe, #feed, #add and
// #bad were lost as colors, while #fff, #ABC and #FAFAFA stay colors
// (BUG-114, S4-5). Words of 6 or 8 letters a-f (#decade) stay colors.
func IsColorTag(tag string) bool {
	tag = strings.TrimSuffix(tag, "/")
	switch len(tag) {
	case 3, 4, 6, 8:
	default:
		return false
	}
	digit, lower, same := false, false, true
	for i := 0; i < len(tag); i++ {
		c := tag[i]
		switch {
		case '0' <= c && c <= '9':
			digit = true
		case 'a' <= c && c <= 'f':
			lower = true
		case 'A' <= c && c <= 'F':
		default:
			return false
		}
		if c != tag[0] {
			same = false
		}
	}
	return digit || len(tag) >= 6 || same || !lower
}

// bom is the UTF-8 byte order mark some editors on Windows write first.
const bom = "\uFEFF"

// afterFrontmatter is src without its frontmatter, or without a byte order
// mark that starts a note with none: the mark before a first heading made
// it text (IMP-258).
func afterFrontmatter(src string) string {
	if m := frontmatterRe.FindStringIndex(src); m != nil {
		return src[m[1]:]
	}
	return strings.TrimPrefix(src, bom)
}

// frontmatter: lines between --- / --- at top; the closing --- may end the
// note, as the frontmatter writer and the vault read it. A UTF-8 byte order
// mark may come first, as some editors on Windows write it: its frontmatter
// was lost to the readers and shown as text (IMP-258).
var frontmatterRe = regexp.MustCompile(`(?s)\A(?:\x{FEFF})?---\r?\n(.*?)\r?\n---(?:\r?\n|\z)`)
var frontTitleRe = regexp.MustCompile(`(?m)^title:[ \t]*(.*)$`)
var frontScalarRe = regexp.MustCompile(`(?m)^([a-zA-Z_][\w-]*):\s*(.*)$`)

// ExtractFrontmatterRaw returns the YAML block between --- / --- markers at
// the top of body, with the enclosing markers stripped. Returns "" if no
// frontmatter is present.
func ExtractFrontmatterRaw(body []byte) string {
	m := frontmatterRe.FindSubmatchIndex(body)
	if m == nil {
		return ""
	}
	return string(body[m[2]:m[3]]) // a copy of the block, not of the note
}

// FrontmatterRawForPath returns a note's raw YAML frontmatter, dispatching on
// note kind by extension exactly as the indexer does (index.extractForPath):
// .html notes carry the block inside a leading <!-- --> comment, every other
// note uses the markdown --- ... --- convention. This is the single detection
// path shared by the indexer, the linter and the MCP tools, so they can never
// disagree on whether the same note has frontmatter or what its tags are. The
// returned string feeds ParseFrontmatterFields regardless of note kind.
func FrontmatterRawForPath(path string, body []byte) string {
	if strings.HasSuffix(strings.ToLower(path), ".html") {
		return ExtractHTMLFrontmatterRaw(body)
	}
	return ExtractFrontmatterRaw(body)
}

// TitleForPath returns the title of a note's frontmatter, or "" when it has
// none: the title the indexer stores of it, which falls back to the file
// name (index.Extract). A note read off the vault is named by its file; this
// gives the title a reader of it is shown (IMP-219).
func TitleForPath(path string, body []byte) string {
	return ReadFrontmatter(FrontmatterRawForPath(path, body)).Title()
}

// BodyAfterFrontmatter returns the markdown body that follows the top
// frontmatter block (--- ... ---), or the whole input when there is no
// frontmatter. Used when promoting a foreign agent file: the frontmatter is
// rebuilt while the body is preserved verbatim.
func BodyAfterFrontmatter(body []byte) string {
	loc := frontmatterRe.FindIndex(body)
	if loc == nil {
		return string(body)
	}
	return string(body[loc[1]:])
}

// lineParseFrontmatterFields is the line reader's ParseFrontmatterFields,
// used when the frontmatter is not valid YAML (IMP-138). It extracts the
// common scalar fields and `tags` from a raw frontmatter block (the string
// returned by ExtractFrontmatterRaw).
//
// Supported fields: title, description, type, status, updated, created,
// tags (array). Any other top-level scalar key is also captured as a string.
// Returns an empty map for empty input. This is a best-effort parser — it
// does not depend on a real YAML library and handles the frontmatter style
// used throughout gosidian.
func lineParseFrontmatterFields(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}

	// Tags first (inline and block forms alike).
	if tags := lineFrontmatterList(raw, "tags"); len(tags) > 0 {
		out["tags"] = tags
	}

	// Scalar fields: capture every `key: value` pair where value is non-empty.
	// Skip the `tags` key (already handled above and value may span lines).
	// Skip keys that start with a dash (list markers) handled elsewhere.
	lines := strings.Split(raw, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		// Skip indented list continuations.
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		m := frontScalarRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key := m[1]
		if key == "tags" {
			continue
		}
		val := strings.TrimSpace(m[2])
		// A bare "key:" with no value may indicate a block list (e.g.
		// related_commits:\n  - abc) or an empty field — skip both.
		if val == "" {
			continue
		}
		out[key] = unquoteScalar(val)
	}
	return out
}

// lineExtractFrontmatterBlock is the line reader's ExtractFrontmatterBlock.
// It parses an optional indented nested block under
// `key:` in a raw frontmatter string and returns its immediate sub-keys. A
// scalar sub-value is returned as string; a sub-value in list form (inline
// "[a, b]", CSV, or block "- x" lines) is returned as []string. Returns nil
// when the key is absent or carries an inline (non-block) value. Same custom,
// dependency-free style as ParseFrontmatterFields.
//
// Example:
//
//	harness:
//	  name: frontend-engineer
//	  tools: [Read, Edit]
//	  model: sonnet
//
// → {"name":"frontend-engineer", "tools":["Read","Edit"], "model":"sonnet"}
func lineExtractFrontmatterBlock(raw, key string) map[string]any {
	lines := strings.Split(raw, "\n")
	prefix := key + ":"
	out := map[string]any{}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		// The block key must be a top-level (column 0) frontmatter key.
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		if strings.TrimSpace(strings.TrimPrefix(line, prefix)) != "" {
			return nil // inline value → not a block
		}
		// Collect indented children until indentation returns to column 0.
		for j := i + 1; j < len(lines); j++ {
			child := lines[j]
			if strings.TrimSpace(child) == "" {
				continue
			}
			if !(strings.HasPrefix(child, " ") || strings.HasPrefix(child, "\t")) {
				break
			}
			sm := frontScalarRe.FindStringSubmatch(strings.TrimSpace(child))
			if sm == nil {
				continue // e.g. a "- item" line consumed by the list branch below
			}
			sk, sv := sm[1], strings.TrimSpace(sm[2])
			switch {
			case sv == "":
				// Block list: gather subsequent "- x" lines.
				var list []string
				for k := j + 1; k < len(lines); k++ {
					t := strings.TrimSpace(lines[k])
					if !strings.HasPrefix(t, "-") {
						break
					}
					if v := normalizeTag(strings.TrimPrefix(t, "-")); v != "" {
						list = append(list, v)
					}
				}
				out[sk] = list
			case strings.HasPrefix(sv, "["):
				inner := strings.TrimSuffix(strings.TrimPrefix(sv, "["), "]")
				var list []string
				for _, tok := range strings.Split(inner, ",") {
					if v := normalizeTag(tok); v != "" {
						list = append(list, v)
					}
				}
				out[sk] = list
			default:
				out[sk] = strings.Trim(sv, `"'`)
			}
		}
		break
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Heading is one entry in a note's table of contents.
type Heading struct {
	Level  int    // 1..6
	Text   string // human text without the leading #s
	ID     string // anchor id, see headingID
	Offset int    // byte offset in the body of the heading's line
}

// ExtractHeadings returns the list of ATX-style headings (#, ##, …) in the
// given markdown body, in document order, those of fenced code aside. The
// text is the line's, inline code included (BUG-088).
func ExtractHeadings(body []byte) []Heading {
	src := string(body)
	off := 0
	if m := frontmatterRe.FindStringIndex(src); m != nil {
		off = m[1]
	} else if strings.HasPrefix(src, bom) {
		off = len(bom)
	}
	src = src[off:]
	var out []Heading
	var fences Fences
	for line := range strings.SplitSeq(src, "\n") {
		lineOff := off
		off += len(line) + 1
		if fences.Code(line) {
			continue
		}
		if level, text := parseHeadingLine(line); level > 0 && text != "" {
			out = append(out, Heading{Level: level, Text: text, ID: headingID(text), Offset: lineOff})
		}
	}
	return out
}

// ExtractSection returns the slice of body that belongs to the given heading
// — that is, from the heading line itself up to (but not including) the next
// heading at the same level or a higher (smaller-number) level. Match is
// case-insensitive and trims surrounding whitespace. Returns "" when the
// heading is not found. Frontmatter is stripped before scanning.
func ExtractSection(body []byte, heading string) string {
	src := afterFrontmatter(string(body))
	heading = strings.TrimSpace(heading)
	if heading == "" {
		return ""
	}
	headingLower := strings.ToLower(heading)

	lines := strings.Split(src, "\n")
	fenced := fencedLines(lines)
	startIdx := -1
	startLevel := 0
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		level, text := parseHeadingLine(line)
		if level == 0 {
			continue
		}
		if strings.ToLower(text) == headingLower {
			startIdx = i
			startLevel = level
			break
		}
	}
	if startIdx < 0 {
		return ""
	}
	endIdx := len(lines)
	for j := startIdx + 1; j < len(lines); j++ {
		if fenced[j] {
			continue
		}
		level, _ := parseHeadingLine(lines[j])
		if level > 0 && level <= startLevel {
			endIdx = j
			break
		}
	}
	return strings.Join(lines[startIdx:endIdx], "\n")
}

// headingSeps are what may follow an ID at the start of a heading, so the ID
// alone names it: "BUG-014 — …", "OQ-006: …", "IMP-1 (…)".
var headingSeps = []string{" — ", " – ", " - ", ": ", ":", " ("}

// ResolveHeading finds the heading of body that heading names, for a reader
// who may know only its start (IMP-130): the heading itself, matched as
// ExtractSection does, or else the heading that starts with it followed by a
// separator such as " — " or ":". When several start so, the one of the
// highest level wins if no other shares that level ("ADR-026 — …" over its
// "### ADR-026 — addendum"). With no such heading, or no single winner,
// resolved is "" and candidates lists the headings to choose from: those
// starting with it, or else up to five that contain it.
func ResolveHeading(body []byte, heading string) (resolved string, candidates []string) {
	src := string(body)
	if m := frontmatterRe.FindStringSubmatch(src); m != nil {
		src = src[len(m[0]):]
	}
	want := strings.ToLower(strings.TrimSpace(heading))
	if want == "" {
		return "", nil
	}
	lines := strings.Split(src, "\n")
	fenced := fencedLines(lines)
	var prefixed, containing []string
	var levels []int // of prefixed
	for i, line := range lines {
		if fenced[i] {
			continue
		}
		level, text := parseHeadingLine(line)
		if level == 0 {
			continue
		}
		lower := strings.ToLower(text)
		if lower == want {
			return text, nil
		}
		if rest, ok := strings.CutPrefix(lower, want); ok && hasSepPrefix(rest) {
			prefixed = append(prefixed, text)
			levels = append(levels, level)
		} else if strings.Contains(lower, want) && len(containing) < 5 {
			containing = append(containing, text)
		}
	}
	if len(prefixed) > 0 {
		top, at := slices.Min(levels), -1
		for i, l := range levels {
			if l == top {
				if at >= 0 {
					return "", prefixed // two at the highest level
				}
				at = i
			}
		}
		return prefixed[at], nil
	}
	return "", containing
}

func hasSepPrefix(s string) bool {
	for _, sep := range headingSeps {
		if strings.HasPrefix(s, sep) {
			return true
		}
	}
	return false
}

// fencedLines marks the lines that sit inside a ``` or ~~~ code fence
// (delimiters included): a "## …" line in there is content, not a heading.
// The lines themselves are kept, so section offsets stay intact.
func fencedLines(lines []string) []bool {
	out := make([]bool, len(lines))
	var f Fences
	for i, line := range lines {
		out[i] = f.Code(line)
	}
	return out
}

// parseHeadingLine returns the heading level (1-6) and trimmed text for an
// ATX heading line, or 0 when the line is not a heading.
func parseHeadingLine(line string) (int, string) {
	i := 0
	for i < len(line) && line[i] == '#' && i < 6 {
		i++
	}
	if i == 0 || i >= len(line) || line[i] != ' ' {
		return 0, ""
	}
	return i, strings.TrimSpace(line[i+1:])
}

// headingID is the anchor id of a heading's text: lowercase ASCII letters
// and digits, each run of other characters one dash. The page gives its
// headings the same ids (headingIDs).
func headingID(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := b.String()
	for len(out) > 0 && out[len(out)-1] == '-' {
		out = out[:len(out)-1]
	}
	return out
}

// Extraction is what ExtractNote reads off a markdown note.
type Extraction struct {
	Links []WikiLinkRef
	Tags  []string
	// Title is the frontmatter's title, or "".
	Title string
	// Frontmatter is the frontmatter read (ExtractFrontmatterRaw), Body the
	// text after it (BodyAfterFrontmatter).
	Frontmatter Frontmatter
	Body        string
}

// ExtractNote parses a markdown body (raw bytes): its wiki-links, tags and
// frontmatter-provided title, with the frontmatter it read and the body
// after it, so the index does not read the frontmatter again for each of
// its questions.
//
// We intentionally use regex instead of goldmark AST walking for extraction,
// because it sidesteps code-span/fence edge cases at a small cost in accuracy.
// Code fences are stripped before scanning.
func ExtractNote(body []byte) Extraction {
	src := string(body)
	var x Extraction
	if m := frontmatterRe.FindStringSubmatchIndex(src); m != nil {
		x.Frontmatter = ReadFrontmatter(src[m[2]:m[3]])
		src = src[m[1]:]
	}
	x.Body = src
	x.Title = x.Frontmatter.Title()

	// strip fenced code blocks ``` ... ``` and inline `...`
	stripped := stripCode(src)

	for _, m := range wikiLinkRe.FindAllStringSubmatch(stripped, -1) {
		target, alias := SplitWikiLink(m[1])
		if target == "" {
			continue
		}
		x.Links = append(x.Links, WikiLinkRef{Target: target, Alias: alias})
	}

	seen := map[string]struct{}{}
	// Frontmatter tags first so the source-of-truth ordering (file → body)
	// is preserved when both forms are present.
	add := func(t string) {
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		x.Tags = append(x.Tags, t)
	}
	for _, t := range x.Frontmatter.Tags() {
		add(t)
	}
	eachInlineTag(stripped, func(_ int, t string) {
		if !IsColorTag(t) {
			add(t)
		}
	})
	return x
}

// StripCode returns s with fenced code blocks (``` / ~~~) and inline `code`
// spans blanked to whitespace, so regex-based text scanning does not match
// inside code. Exposed for reuse by the lint package's unlinked-mentions rule.
func StripCode(s string) string { return stripCode(s) }

func stripCode(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	var fences Fences
	lines := strings.Split(s, "\n")
	for _, line := range lines {
		if fences.Code(line) {
			out.WriteByte('\n')
			continue
		}
		// inline code: replace `...` with spaces of equal length
		line = replaceInlineCode(line)
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

func replaceInlineCode(line string) string {
	var b strings.Builder
	b.Grow(len(line))
	in := false
	for _, r := range line {
		if r == '`' {
			in = !in
			b.WriteByte(' ')
			continue
		}
		if in {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Importance returns the frontmatter's `importance` scalar, clamped to
// [1,5]. Missing or unparseable values return 3, the convention's default,
// so an unannotated note ranks and filters as "normal".
func (f Frontmatter) Importance() int {
	var v string
	if f.lines {
		v, _ = f.Fields()["importance"].(string)
	} else if e, ok := entry(f.entries, "importance"); ok && e.Kind == FMScalar {
		v = e.Text // what Fields gives it, without the map of all of them
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 3
	}
	return min(max(n, 1), 5)
}

// lineHasFrontmatterKey is the line reader's HasFrontmatterKey: whether raw
// frontmatter carries key as a top-level entry, whatever its shape.
func lineHasFrontmatterKey(raw, key string) bool {
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, key+":") {
			return true
		}
	}
	return false
}

// lineFrontmatterTitle is the line reader's title: the title key of raw
// frontmatter, unquoted like any other scalar (BUG-089), or "".
func lineFrontmatterTitle(raw string) string {
	if tm := frontTitleRe.FindStringSubmatch(raw); tm != nil {
		return unquoteScalar(strings.TrimSpace(tm[1]))
	}
	return ""
}

// unquoteScalar strips the quotes around a frontmatter scalar. A
// double-quoted value is decoded so escaped quotes and backslashes written by
// a YAML emitter round-trip; a single-quoted one turns each doubled single
// quote back into one. Only a value that opens and closes with the same quote
// is quoted: `say "hi"` is plain text and keeps its quotes (BUG-089).
func unquoteScalar(val string) string {
	if len(val) < 2 {
		return val
	}
	switch first, last := val[0], val[len(val)-1]; {
	case first == '"' && last == '"':
		if u, err := strconv.Unquote(val); err == nil {
			return u
		}
		return val[1 : len(val)-1]
	case first == '\'' && last == '\'':
		return strings.ReplaceAll(val[1:len(val)-1], "''", "'")
	}
	return val
}

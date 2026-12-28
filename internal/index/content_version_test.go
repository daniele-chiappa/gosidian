package index

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

// extractionDigests pins, for each ContentVersion, the digest of the rows an
// upsert stores for goldenCorpus. When the parser or the extraction change
// what gets stored, TestContentVersion_Golden fails: bump ContentVersion and
// add its digest here (keep the old ones, they document what changed when).
var extractionDigests = map[int]string{
	1: "0e5de1601a3a29c6a327b48a787955b77441b9fc022868d9426e5ebf0086cf1a",
	// 2: a value is unquoted only when it opens and closes with the same
	// quote (BUG-089); the corpus gained such a value.
	2: "7950a173024cbf8b1b8f01c3e9f9e17312bd57aab9f865034018abc34825d2b6",
	// 3: the note title is unquoted the same way (BUG-089); the corpus
	// gained a note whose title ends with a quoted phrase.
	3: "0644b06a40dd8b5dda7504f0c024af4dbc1eb24edc364fbb7d5161dc7cacea59",
	// 4: one frontmatter reader, YAML with the line reader as a fallback
	// (IMP-138 P3); the corpus gained a note with the cases it reads its own
	// way.
	4: "068ae4ad97d624b328d22c54be740248378c98e48e7c0e34f205ab14ea627b1a",
	// 5: the wikilinks of the frontmatter's values are links, with their
	// field (IMP-127 iteration 2); the corpus gained a note with relations.
	// The body's links dump as before, so without the fmlink rows the
	// digest is still the one of 4.
	5: "e53f97b421217f141c235fb8f684764e173dcebe2727fb3ad2b39f72fba18717",
	// 6: a hex color code is not a tag (IMP-145); the corpus gained a note
	// with colors and with tags of their look that are not colors.
	6: "ca9060ccb40ea22719d12d265005a2a8b13b1b21d8f6ee7bdeb3b836d64066d3",
	// 7: a color followed by a slash is a color too (#FAFAFA/#EFEFEF,
	// IMP-145); the corpus gained such a list.
	7: "3637b94e7932d7766cf23201dcd41e0755559311fb6e5f2bc594b54d75538378",
	// 8: the FTS reads a link as its words, the alias or the file name and
	// heading, not its path (IMP-120); in the body, the HTML text and the
	// meta column. The corpus already had every kind of link.
	8: "86975a51a19bdc44f2641a66951aa95d927979c7c733400f48791a83965becd4",
	// 9: a short word of lowercase letters is a tag, not a color (#cafe,
	// BUG-114 S4-5); the corpus gained one.
	9: "4f32086ff6d60eacbee1723c93379aa81ad643fefd50adbc4c1beace9dbc1cf7",
	// 10: the [[links]] of a ```diagram block are links of the note
	// (ADR-036); the corpus gained a diagram, and a code sample of one,
	// whose link is not.
	10: "065cbc0cbb875c315c30df7ad87cac17efd6646f5ef59aa317154572ac190b3b",
	// 11: a note with a valid version is searched by that version's text
	// (SetSearchText, IMP-201); the corpus has none, its rows are the same.
	11: "065cbc0cbb875c315c30df7ad87cac17efd6646f5ef59aa317154572ac190b3b",
	// 12: the notes of a ```calendar block's events are links of the note
	// (IMP-240); the corpus gained a calendar.
	12: "5dd0b9989e236bcd46ff51e3f70145396815d19798c22a1f4ad3dedb0c60646f",
	// 13: ```js``` is inline code, not a fence that hides the rest of the
	// note, and a frontmatter may end the note; the corpus gained both.
	13: "78dcf365bc3272e930a0a64d114f47b5ea9780bf563fd9b010ad0405b77c6b30",
	// 14: a frontmatter after a UTF-8 byte order mark is read (IMP-258);
	// the corpus gained a note with one.
	14: "460c6050a76bf880e0e6d2a6952253c30586d8ed37e5e88f3f95c887e6ba2ab9",
}

// goldenCorpus covers every extracted row kind: title from frontmatter and
// from H1, tags inline and in frontmatter, namespaced tags, importance, list
// and scalar fields, dates and numbers, a field and a title ending with a
// quoted phrase (BUG-089), wikilinks with alias, fragment, same-note anchor
// and embed, an HTML note, and the cases the YAML reader reads its own way
// (IMP-138): an unquoted [[wikilink]], a comma inside a quoted list item, a
// trailing comment, a block scalar, a number kept as text; and relations,
// links in frontmatter values (a list with an alias, a link in inline code
// and one in a nested map, which are not links); and hex colors, which are
// not tags (IMP-145), but for a short lowercase word (BUG-114); and a
// diagram whose node links a note (ADR-036); and a calendar whose event
// links one (IMP-240); and a ```js``` run inline, and a frontmatter that
// ends the note; and a note that starts with a byte order mark (IMP-258).
var goldenCorpus = []NoteDoc{
	{Path: "p/plan.md", Title: "plan", Body: "---\ntitle: The plan\ntags: [p, type:plan, status:draft]\nimportance: 4\nupdated: 2026-09-28\nimplements_imp:\n  - IMP-104\n  - IMP-099\nratio: 0.5\nsubtitle: Sync v1.12 \"Agent workflow\"\n---\n\n# Heading\n\nSee [[p/bugs#BUG-065|the bug]], [[#Heading]], [[Other Note]] and ![[img.webp]].\n\nInline #topic/sub and #todo.\n"},
	{Path: "p/bugs.md", Title: "bugs", Body: "# Bug tracker\n\n## BUG-065\n\nNo frontmatter, [[p/plan]] back.\n"},
	{Path: "p/sync.md", Title: "sync", Body: "---\ntitle: Sync v1.12 \"Agent workflow\"\n---\n\nBody.\n"},
	{Path: "p/reader.md", Title: "reader", Body: "---\ntitle: Reader cases\ntags: [p, type:doc]\nrelated: [[p/plan]]\naliases: [\"a, b\", c]\nstatus: open # a comment\nsummary: |\n  two\n  lines\ncode: 007\n---\n\nBody.\n"},
	{Path: "p/relations.md", Title: "relations", Body: "---\ntitle: Relations\ntags: [p, type:doc]\nrelated: [\"[[p/plan|The plan]]\", \"[[p/bugs#BUG-065]]\"]\norigin: \"[[p/sync]]\"\ndescription: \"a `[[p/plan]]` sample\"\nharness:\n  link: \"[[p/reader]]\"\n---\n\nBody with [[p/plan]].\n"},
	{Path: "p/brand.md", Title: "brand", Body: "# Brand\n\nRed #AC1F24, white #fff, #topic/brand and #cafebabe1; palette #FAFAFA/#EFEFEF; a #cafe.\n"},
	{Path: "p/diagram.md", Title: "diagram", Body: "# Diagram\n\n```diagram\nkind: flow\nnodes:\n  - {id: a, label: Start, link: \"[[p/plan]]\"}\n  - {id: b, link: \"https://example.com\"}\nedges: [\"a -> b\"]\n```\n\n````md\n```diagram\nkind: flow\nnodes:\n  - {id: c, link: \"[[p/bugs]]\"}\n```\n````\n"},
	{Path: "p/calendar.md", Title: "calendar", Body: "---\ntype: calendar\n---\n\n```calendar\nevents:\n  - {title: Review, date: 2026-12-03, note: \"[[p/bugs]]\"}\n```\n"},
	{Path: "p/inline.md", Title: "inline", Body: "Write ```js``` inline.\n\nThen [[p/plan]] and #after.\n"},
	{Path: "p/end.md", Title: "end", Body: "---\ntitle: Ends here\ntags: [p, type:doc]\n---"},
	{Path: "p/bom.md", Title: "bom", Body: "\uFEFF---\ntitle: After a BOM\ntags: [p, type:doc]\nimportance: 3\nrelated: \"[[p/plan]]\"\n---\n\nBody #bom.\n"},
	{Path: "p/report.html", Title: "report", Body: "<!--\n---\ntitle: Report\ntags: [p, type:doc]\n---\n-->\n<html><body><h1>Report</h1><p>Links <a href=\"x\">out</a> and [[p/plan]].</p></body></html>\n"},
}

func TestContentVersion_Golden(t *testing.T) {
	idx := openTest(t)
	for _, d := range goldenCorpus {
		d.ModTime, d.Size = 1, int64(len(d.Body))
		if err := idx.UpsertUnresolved(d); err != nil {
			t.Fatalf("upsert %s: %v", d.Path, err)
		}
	}
	got := extractionDigest(t, idx.db)
	want, ok := extractionDigests[ContentVersion]
	if !ok || got != want {
		t.Fatalf("the rows extracted from goldenCorpus changed (digest %s, pinned for ContentVersion %d: %q).\n"+
			"If the change is intended, bump index.ContentVersion to %d and add %d: %q to extractionDigests,\n"+
			"so that existing indexes re-extract every note at the next start.",
			got, ContentVersion, want, ContentVersion+1, ContentVersion+1, got)
	}
}

// extractionDigest hashes every row derived from the notes' content, in a
// stable order. Resolution (links.target_path) is left out on purpose: the
// boot scan re-resolves every link at each start.
func extractionDigest(t *testing.T, db *sql.DB) string {
	t.Helper()
	var b strings.Builder
	dump := func(label, q string) {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatalf("%s: %v", label, err)
			}
			b.WriteString(label)
			for _, v := range vals {
				fmt.Fprintf(&b, "\x1f%v:%s", v.Valid, v.String)
			}
			b.WriteByte('\n')
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
	}
	dump("note", `SELECT path, title, importance FROM notes ORDER BY path`)
	dump("link", `SELECT n.path, l.target, l.alias FROM links l JOIN notes n ON n.id = l.src_id WHERE l.field IS NULL ORDER BY n.path, l.target, l.alias`)
	dump("fmlink", `SELECT n.path, l.field, l.target, l.alias FROM links l JOIN notes n ON n.id = l.src_id WHERE l.field IS NOT NULL ORDER BY n.path, l.field, l.target, l.alias`)
	dump("tag", `SELECT n.path, t.tag FROM tags t JOIN notes n ON n.id = t.note_id ORDER BY n.path, t.tag`)
	dump("field", `SELECT n.path, f.key, f.value, f.num, f.date, f.source FROM note_fields f JOIN notes n ON n.id = f.note_id ORDER BY n.path, f.key, f.value, f.source`)
	dump("fts", `SELECT n.path, f.title, f.meta, f.body FROM notes_fts f JOIN notes n ON n.id = f.rowid ORDER BY n.path`)
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// A diagram's node links its note: the link is the note's, resolved and a
// backlink of the target; a link in a code sample of a diagram is not
// (ADR-036).
func TestDiagramLinks(t *testing.T) {
	idx := openTest(t)
	for _, d := range goldenCorpus {
		d.ModTime, d.Size = 1, int64(len(d.Body))
		if err := idx.Upsert(d); err != nil {
			t.Fatal(err)
		}
	}
	out, err := idx.Outlinks("p/diagram.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Target != "p/plan" || out[0].TargetPath != "p/plan.md" {
		t.Fatalf("outlinks = %+v", out)
	}
	back, err := idx.Backlinks("p/plan.md", nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range back {
		if b.Path == "p/diagram.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("p/plan.md has no backlink from the diagram: %+v", back)
	}
}

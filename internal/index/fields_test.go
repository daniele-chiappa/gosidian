package index

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/parser"
)

func TestExtractFields(t *testing.T) {
	meta := strings.Join([]string{
		"title: Payments v2",
		"description: Paylane v2: 3-D Secure, behind a flag", // unquoted colon: strict YAML rejects it
		"type: plan",
		"importance: 4",
		"updated: 2026-09-21",
		"claimed_at: 2026-09-21T10:30:00Z",
		"related_commits: [abc123, def456]",
		"implements_imp:",
		"  - IMP-095",
		"  - IMP-016",
		"harness:",
		"  cli: claude",
		"tags: [tidewater, type:plan, status:in-progress, topic:payments]",
	}, "\n")
	tags := []string{"tidewater", "type:plan", "status:in-progress", "topic:payments"}
	got := map[string][]string{}
	sources := map[string]string{}
	var nums, dates []string
	for _, f := range extractFields(parser.ReadFrontmatter(meta), tags) {
		got[f.key] = append(got[f.key], f.value)
		sources[f.key] = f.source
		if f.num != nil {
			nums = append(nums, f.key)
		}
		if f.date != nil {
			dates = append(dates, f.key+"="+f.date.(string))
		}
	}
	want := map[string][]string{
		"title":           {"Payments v2"},
		"description":     {"Paylane v2: 3-D Secure, behind a flag"},
		"type":            {"plan"},
		"importance":      {"4"},
		"updated":         {"2026-09-21"},
		"claimed_at":      {"2026-09-21T10:30:00Z"},
		"related_commits": {"abc123", "def456"},
		"implements_imp":  {"IMP-095", "IMP-016"},
		"tags":            {"tidewater", "type:plan", "status:in-progress", "topic:payments"},
		"status":          {"in-progress"}, // from the tag: no status field
		"topic":           {"payments"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fields:\n got %v\nwant %v", got, want)
	}
	if sources["status"] != "tag" || sources["type"] != "field" || sources["implements_imp"] != "list" {
		t.Errorf("sources = %v", sources)
	}
	if !reflect.DeepEqual(nums, []string{"importance"}) {
		t.Errorf("numeric fields = %v", nums)
	}
	if !reflect.DeepEqual(dates, []string{"updated=2026-09-21", "claimed_at=2026-09-21T10:30:00Z"}) {
		t.Errorf("date fields = %v", dates)
	}
}

func TestExtractFields_FieldWinsOverTag(t *testing.T) {
	got := map[string][]string{}
	for _, f := range extractFields(parser.ReadFrontmatter("status: done\ntags: [status:draft]"), []string{"status:draft"}) {
		got[f.key] = append(got[f.key], f.value)
	}
	if !reflect.DeepEqual(got["status"], []string{"done"}) {
		t.Errorf("status = %v, want the field's value only", got["status"])
	}
}

// seedQuery builds a small vault: plans in two projects, a skill, a note
// with status only as a tag and one without any status.
func seedQuery(t *testing.T) *Index {
	t.Helper()
	idx := openTest(t)
	notes := []struct {
		path, body string
		mtime      int64
	}{
		{"alpha/plans/a.md", "---\ntitle: Plan A\ntype: plan\nstatus: draft\nimportance: 4\nupdated: 2026-09-01\nimplements_imp: [IMP-001]\ntags: [type:plan, status:draft]\n---\n\n# A\n", 10},
		{"alpha/plans/b.md", "---\ntitle: Plan B\ntype: plan\nstatus: in-progress\nimportance: 2\nupdated: 2026-09-20\ntags: [type:plan, status:in-progress]\n---\n\n# B\n", 30},
		{"alpha/plans/c.md", "---\ntitle: Plan C\ntype: plan\nupdated: 2026-08-15\ntags: [type:plan, status:draft, topic:search]\n---\n\n# C\n", 20},
		{"alpha/skills/deploy.md", "---\ntitle: Deploy\ntype: skill\ndescription: Deploy the stack to staging\nupdated: 2026-09-21T09:00:00Z\ntags: [type:skill]\n---\n\n# Deploy\n", 40},
		{"beta/plans/d.md", "---\ntitle: Plan D\ntype: plan\nstatus: draft\nimportance: 5\nupdated: 2026-09-25\ntags: [type:plan]\n---\n\n# D\n", 50},
		{"hidden/plans/e.md", "---\ntitle: Plan E\ntype: plan\nstatus: draft\ntags: [type:plan]\n---\n\n# E\n", 60},
	}
	for _, n := range notes {
		if err := idx.Upsert(NoteDoc{Path: n.path, Title: n.path, Body: n.body, ModTime: n.mtime, Size: int64(len(n.body))}); err != nil {
			t.Fatal(err)
		}
	}
	return idx
}

func queryPaths(t *testing.T, idx *Index, opts QueryOptions) ([]string, int) {
	t.Helper()
	hits, total, err := idx.Query(opts)
	if err != nil {
		t.Fatalf("query %+v: %v", opts, err)
	}
	var out []string
	for _, h := range hits {
		out = append(out, h.Path)
	}
	return out, total
}

func cond(field, op string, values ...string) FieldCond {
	return FieldCond{Field: field, Op: op, Values: values}
}

func TestQuery_Conditions(t *testing.T) {
	idx := seedQuery(t)
	scope := QueryOptions{Exclude: []string{"hidden"}, Sort: "path"}
	cases := []struct {
		name  string
		where []FieldCond
		want  []string
	}{
		{"status from field or tag", []FieldCond{cond("status", "eq", "draft")},
			[]string{"alpha/plans/a.md", "alpha/plans/c.md", "beta/plans/d.md"}},
		{"eq ignores case", []FieldCond{cond("type", "eq", "SKILL")}, []string{"alpha/skills/deploy.md"}},
		{"ne includes notes without the field", []FieldCond{cond("status", "ne", "draft")},
			[]string{"alpha/plans/b.md", "alpha/skills/deploy.md"}},
		{"in", []FieldCond{cond("status", "in", "in-progress", "done")}, []string{"alpha/plans/b.md"}},
		{"exists", []FieldCond{cond("importance", "exists")},
			[]string{"alpha/plans/a.md", "alpha/plans/b.md", "beta/plans/d.md"}},
		{"exists false", []FieldCond{cond("type", "eq", "plan"), cond("importance", "exists", "false")},
			[]string{"alpha/plans/c.md"}},
		{"number", []FieldCond{cond("importance", "gte", "4")}, []string{"alpha/plans/a.md", "beta/plans/d.md"}},
		{"date after", []FieldCond{cond("updated", "gt", "2026-09-19")},
			[]string{"alpha/plans/b.md", "alpha/skills/deploy.md", "beta/plans/d.md"}},
		{"bare day covers a datetime", []FieldCond{cond("updated", "lte", "2026-09-21")},
			[]string{"alpha/plans/a.md", "alpha/plans/b.md", "alpha/plans/c.md", "alpha/skills/deploy.md"}},
		{"list element", []FieldCond{cond("implements_imp", "eq", "IMP-001")}, []string{"alpha/plans/a.md"}},
		{"tags as a list", []FieldCond{cond("tags", "eq", "topic:search")}, []string{"alpha/plans/c.md"}},
		{"contains", []FieldCond{cond("description", "contains", "STAGING")}, []string{"alpha/skills/deploy.md"}},
		{"conditions combine", []FieldCond{cond("type", "eq", "plan"), cond("status", "eq", "draft"), cond("importance", "gte", "4")},
			[]string{"alpha/plans/a.md", "beta/plans/d.md"}},
	}
	for _, tc := range cases {
		opts := scope
		opts.Where = tc.where
		got, total := queryPaths(t, idx, opts)
		if !reflect.DeepEqual(got, tc.want) || total != len(tc.want) {
			t.Errorf("%s: got %v (total %d), want %v", tc.name, got, total, tc.want)
		}
	}
}

func TestQuery_ScopeSortLimitFields(t *testing.T) {
	idx := seedQuery(t)
	plans := []FieldCond{cond("type", "eq", "plan")}

	got, _ := queryPaths(t, idx, QueryOptions{Projects: []string{"alpha"}, Where: plans, Sort: "path"})
	if !reflect.DeepEqual(got, []string{"alpha/plans/a.md", "alpha/plans/b.md", "alpha/plans/c.md"}) {
		t.Errorf("project scope: %v", got)
	}
	if got, total := queryPaths(t, idx, QueryOptions{Paths: []string{"alpha/plans/b.md", "beta/plans/d.md", "nope.md"}, Sort: "path"}); !reflect.DeepEqual(got, []string{"alpha/plans/b.md", "beta/plans/d.md"}) || total != 2 {
		t.Errorf("paths: %v (total %d)", got, total)
	}
	if got, total := queryPaths(t, idx, QueryOptions{Projects: []string{}, Where: plans}); got != nil || total != 0 {
		t.Errorf("empty project list must match nothing: %v %d", got, total)
	}
	if got, _ := queryPaths(t, idx, QueryOptions{Exclude: []string{"hidden"}, Where: plans}); len(got) != 4 || got[0] != "beta/plans/d.md" {
		t.Errorf("default sort is newest modification first: %v", got)
	}

	// A field sort puts the notes without it last, in both directions.
	got, _ = queryPaths(t, idx, QueryOptions{Exclude: []string{"hidden"}, Where: plans, Sort: "importance", Desc: true})
	if !reflect.DeepEqual(got, []string{"beta/plans/d.md", "alpha/plans/a.md", "alpha/plans/b.md", "alpha/plans/c.md"}) {
		t.Errorf("importance desc: %v", got)
	}
	got, _ = queryPaths(t, idx, QueryOptions{Exclude: []string{"hidden"}, Where: plans, Sort: "importance"})
	if !reflect.DeepEqual(got, []string{"alpha/plans/b.md", "alpha/plans/a.md", "beta/plans/d.md", "alpha/plans/c.md"}) {
		t.Errorf("importance asc: %v", got)
	}
	got, _ = queryPaths(t, idx, QueryOptions{Exclude: []string{"hidden"}, Where: plans, Sort: "updated", Desc: true})
	if !reflect.DeepEqual(got, []string{"beta/plans/d.md", "alpha/plans/b.md", "alpha/plans/a.md", "alpha/plans/c.md"}) {
		t.Errorf("updated desc: %v", got)
	}

	hits, total, err := idx.Query(QueryOptions{Exclude: []string{"hidden"}, Where: plans, Sort: "updated", Desc: true,
		Limit: 2, Fields: []string{"status", "updated", "implements_imp", "missing"}})
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || len(hits) != 2 {
		t.Fatalf("limit: %d hits, total %d", len(hits), total)
	}
	if !reflect.DeepEqual(hits[0].Fields, map[string][]string{"status": {"draft"}, "updated": {"2026-09-25"}}) {
		t.Errorf("fields of d: %v", hits[0].Fields)
	}
	if hits[0].Lists != nil {
		t.Errorf("d has no list among the fields asked: %v", hits[0].Lists)
	}
	if hits[1].Title != "Plan B" || hits[1].ModTime != 30 {
		t.Errorf("hit b: %+v", hits[1])
	}
}

// The total is of every match whatever the page: short, full, the last one or
// past the end.
func TestQuery_TotalOfAnyPage(t *testing.T) {
	idx := seedQuery(t)
	for limit := 1; limit <= 6; limit++ {
		for offset := 0; offset <= 6; offset++ {
			hits, total, err := idx.Query(QueryOptions{Exclude: []string{"hidden"}, Sort: "path", Limit: limit, Offset: offset})
			if err != nil || total != 5 || len(hits) != min(limit, max(5-offset, 0)) {
				t.Errorf("limit %d, offset %d: %d notes of %d, %v", limit, offset, len(hits), total, err)
			}
		}
	}
	if hits, total, err := idx.Query(QueryOptions{Projects: []string{"nope"}, Offset: 2}); err != nil || total != 0 || hits != nil {
		t.Errorf("no note, past the end: %v %d %v", hits, total, err)
	}
}

// QueryAll gives what one query without a limit would, across its pages.
func TestQueryAll(t *testing.T) {
	idx := seedQuery(t)
	defer func(n int) { queryAllPage = n }(queryAllPage)
	opts := QueryOptions{Exclude: []string{"hidden"}, Sort: "path", Fields: []string{"status"}, Limit: 1, Offset: 3}
	want, total, err := idx.Query(QueryOptions{Exclude: opts.Exclude, Sort: opts.Sort, Fields: opts.Fields, Limit: 100})
	if err != nil || total != 5 {
		t.Fatalf("%d notes: %v", total, err)
	}
	for queryAllPage = 1; queryAllPage <= 6; queryAllPage++ {
		if got, err := idx.QueryAll(opts); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("pages of %d: %v %v, want %v", queryAllPage, got, err, want)
		}
	}
	if got, err := idx.QueryAll(QueryOptions{Projects: []string{"nope"}}); err != nil || got != nil {
		t.Errorf("no note: %v %v", got, err)
	}
	if _, err := idx.QueryAll(QueryOptions{Where: []FieldCond{cond("status", "like", "x")}}); !errors.Is(err, ErrBadQuery) {
		t.Errorf("a bad condition: %v", err)
	}
}

func TestQuery_ListsStayLists(t *testing.T) {
	idx := seedQuery(t)
	hits, _, err := idx.Query(QueryOptions{Where: []FieldCond{cond("implements_imp", "exists")}, Fields: []string{"implements_imp", "status"}})
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits %v, err %v", hits, err)
	}
	if !hits[0].Lists["implements_imp"] || hits[0].Lists["status"] || !reflect.DeepEqual(hits[0].Fields["implements_imp"], []string{"IMP-001"}) {
		t.Errorf("lists %v fields %v", hits[0].Lists, hits[0].Fields)
	}
}

func TestQuery_BadConditions(t *testing.T) {
	idx := seedQuery(t)
	for _, c := range []FieldCond{
		cond("status", "like", "d%"),
		cond("", "eq", "x"),
		cond("status", "eq"),
		cond("status", "eq", "a", "b"),
		cond("importance", "gt"),
		cond("status", "exists", "maybe"),
		cond("description", "contains", " "),
	} {
		if _, _, err := idx.Query(QueryOptions{Where: []FieldCond{c}}); !errors.Is(err, ErrBadQuery) {
			t.Errorf("%+v: err = %v, want ErrBadQuery", c, err)
		}
	}
	many := make([]FieldCond, MaxQueryConds+1)
	for k := range many {
		many[k] = cond("type", "exists")
	}
	if _, _, err := idx.Query(QueryOptions{Where: many}); !errors.Is(err, ErrBadQuery) {
		t.Errorf("too many conditions: %v", err)
	}
}

func TestQuery_FieldsFollowTheNote(t *testing.T) {
	idx := seedQuery(t)
	upsert(t, idx, "alpha/plans/a.md", "A", "---\ntype: plan\nstatus: done\n---\n\n# A\n")
	if got, _ := queryPaths(t, idx, QueryOptions{Where: []FieldCond{cond("status", "eq", "done")}}); !reflect.DeepEqual(got, []string{"alpha/plans/a.md"}) {
		t.Errorf("after update: %v", got)
	}
	if err := idx.Delete("alpha/plans/a.md"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := idx.db.QueryRow(`SELECT COUNT(*) FROM note_fields f LEFT JOIN notes n ON n.id = f.note_id WHERE n.id IS NULL`).Scan(&n); err != nil || n != 0 {
		t.Errorf("orphan field rows after delete: %d (%v)", n, err)
	}
}

func TestOpen_MigratesV1Index(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	idx, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := idx.db.Exec(`DROP TABLE note_fields; PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	idx.Close()

	idx, err = Open(path)
	if err != nil {
		t.Fatalf("open v1 index: %v", err)
	}
	defer idx.Close()
	var v int
	if err := idx.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != schemaVersion {
		t.Fatalf("user_version = %d (%v), want %d", v, err, schemaVersion)
	}
	upsert(t, idx, "p/a.md", "A", "---\nstatus: done\n---\n\nbody")
	if got, _ := queryPaths(t, idx, QueryOptions{Where: []FieldCond{cond("status", "eq", "done")}}); len(got) != 1 {
		t.Errorf("query after migration: %v", got)
	}
	var tbl sql.NullString
	_ = idx.db.QueryRow(`SELECT name FROM sqlite_master WHERE name = 'note_fields'`).Scan(&tbl)
	if tbl.String != "note_fields" {
		t.Error("note_fields missing after migration")
	}
}

// A select sorts by the position of its value among the options, not by
// text; a value outside the options comes after them both ways, a note
// without the field last; the limit applies after the sort.
func TestQuery_SortOrder(t *testing.T) {
	idx := openTest(t)
	for path, prio := range map[string]string{"p/r/a.md": "high", "p/r/b.md": "low", "p/r/c.md": "medium", "p/r/d.md": "urgent", "p/r/e.md": ""} {
		body := "---\ntitle: " + path + "\n"
		if prio != "" {
			body += "priority: " + prio + "\n"
		}
		body += "---\n"
		if err := idx.Upsert(NoteDoc{Path: path, Title: path, Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	opts := QueryOptions{Folders: []string{"p/r"}, Sort: "priority", SortOrder: []string{"low", "medium", "high"}}
	if got, _ := queryPaths(t, idx, opts); !reflect.DeepEqual(got, []string{"p/r/b.md", "p/r/c.md", "p/r/a.md", "p/r/d.md", "p/r/e.md"}) {
		t.Errorf("asc = %v", got)
	}
	opts.Desc = true
	if got, _ := queryPaths(t, idx, opts); !reflect.DeepEqual(got, []string{"p/r/a.md", "p/r/c.md", "p/r/b.md", "p/r/d.md", "p/r/e.md"}) {
		t.Errorf("desc = %v", got)
	}
	opts.Limit = 1
	if got, total := queryPaths(t, idx, opts); !reflect.DeepEqual(got, []string{"p/r/a.md"}) || total != 5 {
		t.Errorf("limit 1 = %v (total %d)", got, total)
	}
	// Without an order, the text order of today.
	if got, _ := queryPaths(t, idx, QueryOptions{Folders: []string{"p/r"}, Sort: "priority"}); !reflect.DeepEqual(got, []string{"p/r/a.md", "p/r/b.md", "p/r/c.md", "p/r/d.md", "p/r/e.md"}) {
		t.Errorf("text order = %v", got)
	}
}

// multiKeyIndex: rows with a status, a select priority, an estimate, some
// without a field.
func multiKeyIndex(t *testing.T) *Index {
	t.Helper()
	idx := openTest(t)
	for path, fm := range map[string]string{
		"p/r/a.md": "status: open\npriority: low\nestimate: 10\n",
		"p/r/b.md": "status: open\npriority: high\nestimate: 9\n",
		"p/r/c.md": "status: done\npriority: high\nestimate: 2\n",
		"p/r/d.md": "status: open\nestimate: 9\n",
		"p/r/e.md": "priority: low\n",
		"p/r/f.md": "status: open\npriority: [low, high]\nestimate: 9\n",
	} {
		body := "---\ntitle: " + path + "\n" + fm + "---\n"
		if err := idx.Upsert(NoteDoc{Path: path, Title: path, Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	return idx
}

// Each key orders the ties of the one before, a select by its options, the
// notes without a key's field last within the ties; a path key ends the
// sort (IMP-143).
func TestQuery_MultiKeySort(t *testing.T) {
	idx := multiKeyIndex(t)
	prio := []string{"low", "medium", "high"}
	for _, tc := range []struct {
		keys []SortKey
		want string
	}{
		{[]SortKey{{Field: "status"}, {Field: "priority", Desc: true, Order: prio}}, "c f b a d e"},
		{[]SortKey{{Field: "status", Desc: true}, {Field: "estimate"}, {Field: "path", Desc: true}}, "f d b a c e"},
		{[]SortKey{{Field: "estimate", Desc: true}, {Field: "priority", Order: prio}}, "a f b d c e"},
		{[]SortKey{{Field: "path", Desc: true}, {Field: "status"}}, "f e d c b a"},
	} {
		opts := QueryOptions{Folders: []string{"p/r"}}
		opts.SetSortKeys(tc.keys)
		got, _ := queryPaths(t, idx, opts)
		if g := strings.ReplaceAll(strings.ReplaceAll(strings.Join(got, " "), "p/r/", ""), ".md", ""); g != tc.want {
			t.Errorf("%s = %s, want %s", SortString(tc.keys), g, tc.want)
		}
	}
	opts := QueryOptions{Folders: []string{"p/r"}, Sort: "status", ThenBy: make([]SortKey, MaxSortKeys)}
	if _, _, err := idx.Query(opts); !errors.Is(err, ErrBadQuery) {
		t.Errorf("%d keys: %v", MaxSortKeys+1, err)
	}
	// Refused whatever the query finds: a folder with no notes too.
	opts.Folders = []string{"p/none"}
	if _, _, err := idx.Query(opts); !errors.Is(err, ErrBadQuery) {
		t.Errorf("%d keys over no note: %v", MaxSortKeys+1, err)
	}
}

// SortHits orders hits as the query does, on the values they carry: the
// sort of the rows by a rollup (IMP-143).
func TestSortHits_AsQuery(t *testing.T) {
	idx := multiKeyIndex(t)
	prio := []string{"low", "medium", "high"}
	for _, keys := range [][]SortKey{
		nil,
		{{Field: "status"}, {Field: "priority", Desc: true, Order: prio}},
		{{Field: "status", Desc: true}, {Field: "estimate"}, {Field: "path", Desc: true}},
		{{Field: "estimate", Desc: true}, {Field: "priority", Order: prio}},
		{{Field: "priority", Desc: true}, {Field: "title"}},
		{{Field: "priority"}, {Field: "estimate", Desc: true}},
	} {
		opts := QueryOptions{Folders: []string{"p/r"}, Fields: []string{"status", "priority", "estimate"}}
		opts.SetSortKeys(keys)
		want, _, err := idx.Query(opts)
		if err != nil {
			t.Fatal(err)
		}
		got := slices.Clone(want)
		slices.Reverse(got)
		SortHits(got, keys)
		for i := range got {
			if got[i].Path != want[i].Path {
				t.Errorf("%s: SortHits %v, query %v", SortString(keys), hitPaths(got), hitPaths(want))
				break
			}
		}
	}
}

func hitPaths(hits []QueryHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Path
	}
	return out
}

func TestParseSort(t *testing.T) {
	for _, tc := range []struct{ sort, order, want string }{
		{"", "", ""},
		{"plans", "", "plans desc"},
		{"plans desc, id", "", "plans desc, id desc"},
		{" title , path desc ", "", "title asc, path desc"},
		{"a, b desc", "asc", "a asc, b desc"},
		{"a asc,b,c DESC,title", "", "a asc, b desc, c desc, title asc"},
	} {
		keys, err := ParseSort(tc.sort, tc.order)
		if err != nil || SortString(keys) != tc.want {
			t.Errorf("ParseSort(%q, %q) = %q %v, want %q", tc.sort, tc.order, SortString(keys), err, tc.want)
		}
	}
	for _, tc := range []struct{ sort, order, msg string }{
		{"a, , b", "", "an empty key"},
		{"a b c", "", "a key is a field, then asc or desc"},
		{"a sideways", "", "order is asc or desc"},
		{"a, b, c, d, e", "", "at most 4 keys"},
		{"", "up", "order is asc or desc"},
	} {
		if _, err := ParseSort(tc.sort, tc.order); !errors.Is(err, ErrBadQuery) || !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("ParseSort(%q, %q) err = %v, want %q", tc.sort, tc.order, err, tc.msg)
		}
	}
	if got := DefaultQueryFields(nil, "plans desc, title, id asc"); !slices.Equal(got, []string{"plans", "id"}) {
		t.Errorf("default fields = %v", got)
	}
}

// SortHits orders values the index does not read as numbers, dates written
// two ways, lists that mix kinds and letters outside ASCII as the query
// does (IMP-162, S4-15).
func TestSortHits_AsQueryOnOddValues(t *testing.T) {
	idx := openTest(t)
	for k, v := range []string{"NaN", "Inf", "0x10", "2026-10-05T10:00", "2026-10-05 09:00", "10", "9", "Éclair", "eclair", "[b, 2026-01-01]", "[3, x]", "[low, odd]", "[odd]"} {
		body := fmt.Sprintf("---\ntitle: n%02d\nv: %s\npriority: %s\n---\n", k, v, v)
		upsert(t, idx, fmt.Sprintf("q/n%02d.md", k), fmt.Sprintf("n%02d", k), body)
	}
	for _, keys := range [][]SortKey{
		{{Field: "v"}}, {{Field: "v", Desc: true}},
		{{Field: "priority", Order: []string{"low", "high"}}}, {{Field: "priority", Desc: true, Order: []string{"low", "high"}}},
	} {
		opts := QueryOptions{Folders: []string{"q"}, Fields: []string{"v", "priority"}, Limit: 50}
		opts.SetSortKeys(keys)
		want, _, err := idx.Query(opts)
		if err != nil {
			t.Fatal(err)
		}
		got := slices.Clone(want)
		slices.Reverse(got)
		SortHits(got, keys)
		if !slices.Equal(hitPaths(got), hitPaths(want)) {
			t.Errorf("%s:\nSortHits %v\nquery    %v", SortString(keys), hitPaths(got), hitPaths(want))
		}
	}
}

// A sort by a field asks each note for its values with subqueries on
// note_id and key: they must use note_fields_note_key, never walk the key's
// values in note_fields_key, which made a sort grow with the square of the
// notes (BUG-135: 4000 notes, 3 s against 18 ms).
func TestSortPlan_NoteKeyIndex(t *testing.T) {
	idx := openTest(t)
	for i := 0; i < 50; i++ {
		upsert(t, idx, fmt.Sprintf("p/n%02d.md", i), fmt.Sprintf("n%d", i),
			fmt.Sprintf("---\ncreated: 2026-10-%02dT10:00:00Z\npriority: %d\nstatus: open\n---\n", 1+i%28, i%5))
	}
	for _, k := range []SortKey{
		{Field: "created", Desc: true},
		{Field: "created"},
		{Field: "status", Order: []string{"open", "done"}},
	} {
		order, args := sortSQL([]SortKey{k})
		rows, err := idx.db.Query("EXPLAIN QUERY PLAN SELECT n.id FROM notes n WHERE 1=1 ORDER BY "+order+" LIMIT 50", args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		joined := strings.Join(plan, "\n")
		for _, step := range plan {
			if strings.HasPrefix(step, "SEARCH f") && !strings.Contains(step, "note_fields_note_key (note_id=? AND key=?)") {
				t.Errorf("sort %+v: a subquery does not look the note's field up by note and key: %s\n%s", k, step, joined)
			}
		}
		if !strings.Contains(joined, "note_fields_note_key") {
			t.Errorf("sort %+v: no subquery on note_fields_note_key:\n%s", k, joined)
		}
	}
}

// A condition field = value starts from the notes that have the value
// (note_fields_value_ci), not from every note of the scope: the check of a
// project's databases ran at every write and asked all of them (IMP-185).
func TestQueryPlan_EqFromValueIndex(t *testing.T) {
	idx := openTest(t)
	for i := 0; i < 50; i++ {
		typ := "doc"
		if i == 7 {
			typ = "Database"
		}
		upsert(t, idx, fmt.Sprintf("p/n%02d.md", i), fmt.Sprintf("n%d", i), fmt.Sprintf("---\ntype: %s\n---\n", typ))
	}
	for _, c := range []FieldCond{
		{Field: "type", Op: OpEq, Values: []string{"database"}},
		{Field: "type", Op: OpIn, Values: []string{"database", "table"}},
	} {
		where, args := scopeClause([]string{"p"}, nil)
		sqlc, cargs, err := condSQL(c, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		q := `SELECT n.id FROM notes n WHERE 1=1` + where + " AND " + sqlc
		all := append(append([]any{}, args...), cargs...)
		rows, err := idx.db.Query("EXPLAIN QUERY PLAN "+q, all...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		joined := strings.Join(plan, "\n")
		if !strings.Contains(joined, "note_fields_value_ci (key=? AND value=?)") || strings.Contains(joined, "SCAN n") {
			t.Errorf("%s %v: the plan does not start from the notes that have the value:\n%s", c.Op, c.Values, joined)
		}
		// The value still compares without case.
		if got, _ := queryPaths(t, idx, QueryOptions{Projects: []string{"p"}, Where: []FieldCond{c}}); !slices.Equal(got, []string{"p/n07.md"}) {
			t.Errorf("%s %v: got %v, want the one database", c.Op, c.Values, got)
		}
	}
}

// A value more notes have than the scope holds is asked of each note of
// the scope, from note_fields_note_key: SQLite builds the whole list of the
// notes with a value before it uses it, and status = open over a database's
// folder read every open note of the vault. A rare value still starts from
// its notes (IMP-185); a query that starts from the notes linking to one
// asks each of them. The notes found stay the same.
func TestQueryPlan_CommonValueNoteByNote(t *testing.T) {
	idx := openTest(t)
	for i := 0; i < 60; i++ {
		upsert(t, idx, fmt.Sprintf("p/n%02d.md", i), fmt.Sprintf("n%d", i), "---\ntype: doc\nstatus: open\n---\n")
	}
	upsert(t, idx, "p/db.md", "db", "---\ntype: database\n---\n")
	upsert(t, idx, "p/db/a.md", "a", "---\nstatus: open\nrelated: [\"[[p/db]]\"]\n---\n")
	upsert(t, idx, "p/db/b.md", "b", "---\nstatus: done\nrelated: [\"[[p/db]]\"]\n---\n")
	if err := idx.ResolveAll(); err != nil {
		t.Fatal(err)
	}
	open := FieldCond{Field: "status", Op: OpEq, Values: []string{"open"}}
	for _, c := range []struct {
		name   string
		opts   QueryOptions
		byNote bool
		want   []string
	}{
		{"a folder, a common value", QueryOptions{Folders: []string{"p/db"}, Where: []FieldCond{open}}, true, []string{"p/db/a.md"}},
		{"a project, a rare value", QueryOptions{Projects: []string{"p"}, Where: []FieldCond{{Field: "type", Op: OpEq, Values: []string{"database"}}}}, false, []string{"p/db.md"}},
		{"a project, a common value", QueryOptions{Projects: []string{"p"}, Where: []FieldCond{{Field: "status", Op: OpEq, Values: []string{"done"}}}}, false, []string{"p/db/b.md"}},
		{"links, a common value", QueryOptions{Projects: []string{"p"}, Where: []FieldCond{{Field: "related", Op: OpContains, Values: []string{"p/db.md"}, Link: true}, open}}, true, []string{"p/db/a.md"}},
	} {
		where, args, err := idx.querySQL(c.opts)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := idx.db.Query("EXPLAIN QUERY PLAN SELECT COUNT(*) FROM notes n WHERE 1=1"+where, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		joined := strings.Join(plan, "\n")
		if fromValue := strings.Contains(joined, "note_fields_value_ci"); fromValue == c.byNote {
			t.Errorf("%s: note by note %v, but the plan is:\n%s", c.name, c.byNote, joined)
		}
		got, _ := queryPaths(t, idx, c.opts)
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// BenchmarkSortHits sorts 500 rows on a field of dates and one of numbers,
// as a view sorted on a rollup does.
func BenchmarkSortHits(b *testing.B) {
	hits := make([]QueryHit, 500)
	for k := range hits {
		hits[k] = QueryHit{Path: fmt.Sprintf("p/n%03d.md", k), Fields: map[string][]string{
			"due":    {fmt.Sprintf("2026-%02d-%02d", k%12+1, k%28+1)},
			"effort": {fmt.Sprint(k * 7 % 101), fmt.Sprint(k % 13)},
		}}
	}
	keys := []SortKey{{Field: "due"}, {Field: "effort", Desc: true}}
	work := make([]QueryHit, len(hits))
	for b.Loop() {
		copy(work, hits)
		SortHits(work, keys)
	}
}

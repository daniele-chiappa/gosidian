package views

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/dbschema"
	"github.com/gosidian/gosidian/internal/index"
)

// calIndex: plans with a due day, some with an end, one without a day, one
// done, and the folder's index, which is no row.
func calIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Open(filepath.Join(t.TempDir(), "idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { idx.Close() })
	for p, body := range map[string]string{
		"p/plans/a.md":      "---\ntitle: A\ntype: plan\nstatus: open\ndue: 2026-11-24\n---\n",
		"p/plans/b.md":      "---\ntitle: B\ntype: plan\nstatus: open\ndue: 2026-11-20\ndue_end: 2026-11-25\nname: Bee\n---\n",
		"p/plans/c.md":      "---\ntitle: C\ntype: plan\nstatus: done\ndue: 2026-11-26\n---\n",
		"p/plans/d.md":      "---\ntitle: D\ntype: plan\nstatus: open\n---\n",
		"p/plans/e.md":      "---\ntitle: E\ntype: plan\nstatus: open\ndue: 2026-12-10\n---\n",
		"p/plans/f.md":      "---\ntitle: F\ntype: plan\nstatus: open\ndue: 2026-11-10\ndue_end: 2026-11-15\n---\n",
		"p/plans/README.md": "---\ntitle: Plans\ndue: 2026-11-24\n---\n",
	} {
		if err := idx.Upsert(index.NoteDoc{Path: p, Title: strings.TrimSuffix(filepath.Base(p), ".md"), Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	return idx
}

func rowsOf(t *testing.T, c Context, q QueryFunc, s calendar.Source, from, to string) []calendar.Row {
	t.Helper()
	f, _ := calendar.ParseDate(from)
	l, _ := calendar.ParseDate(to)
	rows, _, err := CalendarRows(c, q)(0, s, f, l, 0)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func rowNames(rows []calendar.Row) string {
	var out []string
	for _, r := range rows {
		s := filepath.Base(r.Path) + ":" + r.Title + ":" + r.Start.String()
		if r.End != r.Start {
			s += ".." + r.End.String()
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// A source's rows are the notes of its folder whose days touch the range:
// a first day in it, or an end in it or after; where filters them as a
// view's; title names the field of the title.
func TestCalendarRows(t *testing.T) {
	idx := calIndex(t)
	q := QueryFunc(idx.Query)
	c := Context{This: ThisFields("p/cal.md", nil)}
	src := calendar.Source{From: "p/plans", Date: "due", End: "due_end", Title: "name", Where: []string{"status = open"}}
	got := rowNames(rowsOf(t, c, q, src, "2026-11-22", "2026-11-28"))
	if want := "b.md:Bee:2026-11-20..2026-11-25 a.md:A:2026-11-24"; got != want {
		t.Errorf("rows:\n got %s\nwant %s", got, want)
	}
	// Without an end, only the first day counts.
	got = rowNames(rowsOf(t, c, q, calendar.Source{From: "p/plans", Date: "due"}, "2026-11-22", "2026-11-28"))
	if want := "README.md:Plans:2026-11-24 a.md:A:2026-11-24 c.md:C:2026-11-26"; got != want {
		t.Errorf("without end:\n got %s\nwant %s", got, want)
	}
}

// With the database's schema, only its rows (rows: {type: plan}): the
// folder's index is none. A date that is a rollup is refused; CanWrite
// says which rows move.
func TestCalendarRows_Schema(t *testing.T) {
	idx := calIndex(t)
	schema, err := dbschema.Parse("p/plans.md", "type: database\nsource: p/plans\nrows: {type: plan}\nfields:\n  due: {type: date}\n  bugs: {type: rollup, from: p/bugs, where: [plan contains this]}\n")
	if err != nil {
		t.Fatal(err)
	}
	c := Context{
		This:     ThisFields("p/cal.md", nil),
		Schema:   func(f string) *dbschema.Schema { return map[string]*dbschema.Schema{"p/plans": schema}[f] },
		CanWrite: func(p string) bool { return p == "p/plans/a.md" },
	}
	rows := rowsOf(t, c, idx.Query, calendar.Source{From: "p/plans", Date: "due"}, "2026-11-22", "2026-11-28")
	if got := rowNames(rows); got != "a.md:A:2026-11-24 c.md:C:2026-11-26" {
		t.Errorf("rows of the schema: %s", got)
	}
	if !rows[0].Movable || rows[1].Movable {
		t.Errorf("movable: %+v", rows)
	}
	_, _, err = CalendarRows(c, idx.Query)(0, calendar.Source{From: "p/plans", Date: "bugs"}, calendar.Date{Y: 2026, M: 11, D: 1}, calendar.Date{Y: 2026, M: 11, D: 30}, 0)
	if err == nil || !strings.Contains(err.Error(), "rollup") {
		t.Errorf("a rollup as date: %v", err)
	}
	_, _, err = CalendarRows(c, idx.Query)(0, calendar.Source{From: "p/plans", Date: "due", Where: []string{"status ~ open"}}, calendar.Date{Y: 2026, M: 11, D: 1}, calendar.Date{Y: 2026, M: 11, D: 30}, 0)
	if err == nil || !strings.Contains(err.Error(), "field op value") {
		t.Errorf("a condition that does not read: %v", err)
	}
}

// max caps the rows; more says there were more.
func TestCalendarRows_Max(t *testing.T) {
	idx := calIndex(t)
	rows, more, err := CalendarRows(Context{}, idx.Query)(0, calendar.Source{From: "p/plans", Date: "due"}, calendar.Date{Y: 2026, M: 11, D: 1}, calendar.Date{Y: 2026, M: 12, D: 31}, 2)
	if err != nil || len(rows) != 2 || !more {
		t.Errorf("rows %d, more %v, err %v", len(rows), more, err)
	}
}

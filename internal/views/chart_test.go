package views

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/index"
)

// dayIndex holds a watch's day notes, as the zepp plugin writes them: a
// day without its night (no sleep_min), a day with no date, and two notes
// of one week for the averages.
func dayIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Open(filepath.Join(t.TempDir(), "idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { idx.Close() })
	notes := map[string]string{
		"p/days/2026-12-01.md": "---\ndate: 2026-12-01\nweek: W49\nsleep_min: 480\nreadiness: 90\nhrv: 70\nhrv_min: 60\nhrv_max: 80\nkind: rest\n---\n",
		"p/days/2026-12-02.md": "---\ndate: 2026-12-02\nweek: W49\nreadiness: 85\nhrv: 72\nhrv_min: 65\nhrv_max: 79\nkind: run\n---\n",
		"p/days/2026-12-04.md": "---\ndate: 2026-12-04\nweek: W49\nsleep_min: 470\nreadiness: 92\nhrv: 75\nhrv_min: 66\nhrv_max: 90\nkind: run\n---\n",
		"p/days/2026-12-05.md": "---\ndate: 2026-12-05\nweek: W49\nsleep_min: 510\nreadiness: 94\nhrv: 77\nhrv_min: 68\nhrv_max: 88\nkind: rest\n---\n",
		"p/days/undated.md":    "---\nsleep_min: 400\nweek: W48\n---\n",
	}
	for p, body := range notes {
		if err := idx.Upsert(index.NoteDoc{Path: p, Title: strings.TrimSuffix(filepath.Base(p), ".md"), Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
	}
	return idx
}

func chartOf(t *testing.T, idx *index.Index, spec string, c Context) (*Result, *Chart) {
	t.Helper()
	r, err := compute(spec, c, idx.Query)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	ch := r.Chart()
	if ch == nil {
		t.Fatal("no chart")
	}
	return r, ch
}

func values(s Series) string {
	out := make([]string, len(s.Values))
	for i, v := range s.Values {
		out[i] = chartNumber(v)
		if v == nil {
			out[i] = "-"
		}
	}
	return strings.Join(out, ",")
}

func TestParseChart_Errors(t *testing.T) {
	for spec, want := range map[string]string{
		"from: p/days\nas: chart":                                              "needs x",
		"from: p/days\nas: chart\nx: date\ncolumns: [a]":                       "columns does not work",
		"from: p/days\nas: chart\nchart: pie\nx: date":                         `"pie" is not line, bar or point`,
		"from: p/days\nas: chart\nchart: point\nx: date":                       "point needs y",
		"from: p/days\nas: chart\nchart: point\nx: date\ny: a\naggregate: sum": "aggregate does not work with chart: point",
		"from: p/days\nas: chart\nx: date\ny: [a, b]\ngroup_by: kind":          "takes one y",
		"from: p/days\nas: chart\nchart: bar\nx: date\ny: a\nband: [l, h]":     "band shades the range around one line",
		"from: p/days\nas: chart\nx: date\ny: a\nband: [l]":                    "band: two fields",
		"from: p/days\nas: chart\nx: date\naggregate: sum":                     "aggregate: sum needs y",
		"from: p/days\nas: chart\nx: date\ny: a\naggregate: median":            `"median" is not avg`,
		"from: p/days\nas: chart\nx: date\ny: title":                           `"title" is the note's`,
		"from: p/days\nas: chart\nx: date\ny: [a, a]":                          `"a" is named twice`,
		"from: p/days\nx: date":                                                "work only with as: chart",
		"from: p/days\nas: table\ngroup_by: kind":                              "as: board, as: count or as: chart",
	} {
		_, err := Parse(spec, Context{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", spec, err, want)
		}
	}
}

// A line of each y along the days: the dates in order, a gap where a day
// has no value, the note behind each value; the undated note left out.
func TestChart_Lines(t *testing.T) {
	idx := dayIndex(t)
	r, ch := chartOf(t, idx, "from: p/days\nas: chart\nx: date\ny: [sleep_min, readiness]", Context{})
	if r.Spec.Limit != index.QueryMaxLimit || r.Spec.Sort != "date" || !r.Spec.Desc {
		t.Errorf("reads %d notes by %s desc=%v, want the most by the latest date", r.Spec.Limit, r.Spec.Sort, r.Spec.Desc)
	}
	if ch.Kind != "line" || ch.XType != "date" || ch.Aggregate != "avg" || ch.Notes != 5 || ch.Skipped != 1 {
		t.Errorf("chart %+v", ch)
	}
	if got := strings.Join(ch.Xs, ","); got != "2026-12-01,2026-12-02,2026-12-04,2026-12-05" {
		t.Errorf("xs %s", got)
	}
	if len(ch.Series) != 2 || ch.Series[0].Name != "sleep_min" || values(ch.Series[0]) != "480,-,470,510" || values(ch.Series[1]) != "90,85,92,94" {
		t.Errorf("series %+v", ch.Series)
	}
	if ch.Series[0].Paths[2] != "p/days/2026-12-04.md" || ch.Series[0].N[1] != 1 {
		t.Errorf("paths %v, n %v", ch.Series[0].Paths, ch.Series[0].N)
	}
	md := r.Markdown()
	for _, want := range []string{
		"_Chart, line: sleep_min, readiness by date._",
		"| date | sleep_min | readiness |",
		"| 2026-12-02 |  | 85 |",
		"| 2026-12-05 | 510 | 94 |",
		"_1 notes without a date left out._",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

// Bars that count the notes of each priority, a series of each status, in
// the order of the options of the database's schema.
func TestChart_CountBars(t *testing.T) {
	idx := testIndex(t)
	r, ch := chartOf(t, idx, "from: p/docs/improvements\nas: chart\nx: priority\ngroup_by: status", schemaContext(t))
	if ch.Kind != "bar" || ch.XType != "category" || ch.Aggregate != "count" {
		t.Errorf("chart %+v", ch)
	}
	if got := strings.Join(ch.Xs, ","); got != "low,high" {
		t.Errorf("xs %s", got)
	}
	if len(ch.Series) != 2 || ch.Series[0].Name != "open" || values(ch.Series[0]) != "1,1" || ch.Series[1].Name != "done" || values(ch.Series[1]) != "1,-" {
		t.Errorf("series %+v", ch.Series)
	}
	md := r.Markdown()
	if !strings.Contains(md, "_Chart, bar: notes by priority, a series of each status._") || !strings.Contains(md, "| priority | open | done |") || !strings.Contains(md, "| low | 1 | 1 |") {
		t.Errorf("markdown:\n%s", md)
	}
	d := r.Data(Context{})
	if d.As != "chart" || d.Chart != ch || d.Rows != nil || d.Columns != nil || d.Group == nil || d.Group.Name != "status" {
		t.Errorf("data %+v", d)
	}
	b, _ := json.Marshal(d)
	if !strings.Contains(string(b), `"values":[1,null]`) {
		t.Errorf("a missing value is not null: %s", b)
	}
}

// Notes that share an x are averaged, or summed; the table says how.
func TestChart_Aggregate(t *testing.T) {
	idx := dayIndex(t)
	r, ch := chartOf(t, idx, "from: p/days\nas: chart\nchart: bar\nx: week\ny: sleep_min", Context{})
	if got := strings.Join(ch.Xs, ","); got != "W48,W49" || values(ch.Series[0]) != "400,486.67" || ch.Series[0].N[1] != 4 || ch.Series[0].Paths[1] != "" {
		t.Errorf("xs %s, series %+v", got, ch.Series[0])
	}
	if md := r.Markdown(); !strings.Contains(md, "avg of sleep_min by week") {
		t.Errorf("markdown:\n%s", md)
	}
	_, ch = chartOf(t, idx, "from: p/days\nas: chart\nchart: bar\nx: week\ny: sleep_min\naggregate: sum", Context{})
	if values(ch.Series[0]) != "400,1460" {
		t.Errorf("sum %s", values(ch.Series[0]))
	}
	_, ch = chartOf(t, idx, "from: p/days\nas: chart\nchart: bar\nx: week\ny: sleep_min\naggregate: count", Context{})
	if values(ch.Series[0]) != "1,3" {
		t.Errorf("count of the values %s", values(ch.Series[0]))
	}
}

// The band around a line: the lowest low and the highest high at each x.
func TestChart_Band(t *testing.T) {
	idx := dayIndex(t)
	r, ch := chartOf(t, idx, "from: p/days\nas: chart\nx: date\ny: hrv\nband: [hrv_min, hrv_max]", Context{})
	s := ch.Series[0]
	if len(ch.Band) != 2 || chartNumber(s.Low[0]) != "60" || chartNumber(s.High[2]) != "90" {
		t.Errorf("band %+v", s)
	}
	if md := r.Markdown(); !strings.Contains(md, "| date | hrv | hrv_min | hrv_max |") || !strings.Contains(md, "| 2026-12-04 | 75 | 66 | 90 |") {
		t.Errorf("markdown:\n%s", md)
	}
}

// Each note a point at its x and y, a series of each group, in x order.
func TestChart_Points(t *testing.T) {
	idx := dayIndex(t)
	r, ch := chartOf(t, idx, "from: p/days\nas: chart\nchart: point\nx: sleep_min\ny: readiness\ngroup_by: kind", Context{})
	if ch.XType != "number" || len(ch.Series) != 2 {
		t.Fatalf("chart %+v", ch)
	}
	rest := ch.Series[0]
	if rest.Name != "rest" || len(rest.Points) != 2 || rest.Points[0].X != "480" || rest.Points[1].Path != "p/days/2026-12-05.md" {
		t.Errorf("rest %+v", rest)
	}
	// The undated note has a sleep_min but no readiness: no point. A point
	// links its note as a table's row does: without .md (IMP-162).
	if len(ch.Series[1].Points) != 1 {
		t.Errorf("run %+v", ch.Series[1])
	}
	if md := r.Markdown(); !strings.Contains(md, "| note | sleep_min | readiness | kind |") || !strings.Contains(md, "| [[p/days/2026-12-05\\|2026-12-05]] | 510 | 94 | rest |") {
		t.Errorf("markdown:\n%s", md)
	}
}

// Cut to fit a session file, a chart of dates keeps its latest rows.
func TestChart_MarkdownWithin(t *testing.T) {
	idx := dayIndex(t)
	r, _ := chartOf(t, idx, "from: p/days\nas: chart\nx: date\ny: readiness", Context{})
	full := r.Markdown()
	cut := r.MarkdownWithin(len(full) - 10)
	if !strings.Contains(cut, "| 2026-12-05 | 94 |") || strings.Contains(cut, "| 2026-12-01 |") || !strings.Contains(cut, "_Showing the latest") {
		t.Errorf("cut:\n%s", cut)
	}
}

// Past eight groups, the ones with the fewest notes draw as one series.
func TestChart_FoldsOther(t *testing.T) {
	idx, err := index.Open(filepath.Join(t.TempDir(), "idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { idx.Close() })
	for i := 0; i < 12; i++ {
		// Group g0 has 12 notes, g1 11 … g9 3, g10 2, g11 1.
		for j := 0; j <= 11-i; j++ {
			p := fmt.Sprintf("p/n/%d-%d.md", i, j)
			body := fmt.Sprintf("---\nday: 2026-12-0%d\ng: g%d\nv: %d\n---\n", 1+j%3, i, j)
			if err := idx.Upsert(index.NoteDoc{Path: p, Title: p, Body: body, ModTime: 1, Size: int64(len(body))}); err != nil {
				t.Fatal(err)
			}
		}
	}
	r, ch := chartOf(t, idx, "from: p/n\nas: chart\nx: day\ngroup_by: g", Context{})
	if len(ch.Series) != MaxChartY {
		t.Fatalf("%d series", len(ch.Series))
	}
	last := ch.Series[MaxChartY-1]
	if !last.Other || last.Name != OtherSeries || ch.Series[0].Name != "g0" || ch.Series[6].Name != "g6" {
		t.Errorf("series %v %v %v", ch.Series[0].Name, ch.Series[6].Name, last)
	}
	// g7 to g11: 5+4+3+2+1 notes.
	total := 0.0
	for _, v := range last.Values {
		if v != nil {
			total += *v
		}
	}
	if total != 15 || !strings.Contains(r.Markdown(), "| (other) |") {
		t.Errorf("other counts %v:\n%s", total, r.Markdown())
	}
}

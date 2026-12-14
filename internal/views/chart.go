package views

// Charts (IMP-171): a view with as: chart computes the points of a line,
// bar or point chart from the notes it lists, the same way the other views
// list them. The web UI draws them; agents read them as a table.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/index"
)

// MaxChartY bounds the fields a chart draws along its y axis, and its
// series: past it, the smaller groups of group_by draw as one, Other.
const MaxChartY = 8

// OtherSeries names the series of the groups past MaxChartY.
const OtherSeries = "(other)"

var (
	chartKinds      = []string{"line", "bar", "point"}
	chartAggregates = []string{"avg", "sum", "min", "max", "count"}
)

// ChartSpec is what a chart draws: X along the horizontal axis, the Y
// fields (none: the notes counted at each x), combined by Aggregate when
// notes share an x; Band, a low and a high field, shades the range around
// a line.
type ChartSpec struct {
	Kind      string // line, bar or point
	X         string
	Y         []string
	Aggregate string // avg, sum, min, max or count; "" for a point chart
	Band      []string
}

// fieldNames reads a key that names one field or several: a name, names
// separated by commas, or a list.
func fieldNames(v any, key string) ([]string, error) {
	var parts []string
	switch t := v.(type) {
	case nil:
		return nil, nil
	case string:
		parts = strings.Split(t, ",")
	case []any:
		for _, e := range t {
			parts = append(parts, fmt.Sprint(e))
		}
	default:
		return nil, fmt.Errorf("%s: %v is not a field or a list of fields", key, t)
	}
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if slices.Contains(out, p) {
			return nil, fmt.Errorf("%s: %q is named twice", key, p)
		}
		out = append(out, p)
	}
	return out, nil
}

// parseChart reads the chart keys of a spec with as: chart, and sets what
// the view reads: the chart's fields, up to the most notes a query gives,
// from the latest x when the spec sets no sort.
func parseChart(r rawSpec, s *Spec, sorted bool) error {
	c := &ChartSpec{Kind: strings.TrimSpace(r.Chart), X: strings.TrimSpace(r.X), Aggregate: strings.TrimSpace(r.Aggregate)}
	var err error
	if c.Y, err = fieldNames(r.Y, "y"); err != nil {
		return err
	}
	if c.Band, err = fieldNames(r.Band, "band"); err != nil {
		return err
	}
	if c.X == "" {
		return errors.New("as: chart needs x: the field along the horizontal axis, a date, a number or a category")
	}
	if len(r.Columns) > 0 {
		return errors.New("columns does not work with as: chart: x, y and band name what it reads")
	}
	if c.Kind == "" {
		c.Kind = "line"
		if len(c.Y) == 0 {
			c.Kind = "bar"
		}
	}
	if !slices.Contains(chartKinds, c.Kind) {
		return fmt.Errorf("chart: %q is not line, bar or point", c.Kind)
	}
	if len(c.Y) > MaxChartY {
		return fmt.Errorf("y: at most %d fields", MaxChartY)
	}
	for _, f := range append(slices.Clone(c.Y), c.Band...) {
		if builtin[f] {
			return fmt.Errorf("y and band take fields with numbers: %q is the note's", f)
		}
	}
	switch {
	case c.Kind == "point" && len(c.Y) == 0:
		return errors.New("chart: point needs y: each note is a point at its x and its y")
	case c.Kind == "point" && c.Aggregate != "":
		return errors.New("aggregate does not work with chart: point: each note is a point")
	case s.GroupBy != "" && len(c.Y) > 1:
		return errors.New("group_by makes a series of each of its values: it takes one y, or none to count the notes")
	}
	if c.Kind != "point" {
		if c.Aggregate == "" {
			c.Aggregate = "avg"
			if len(c.Y) == 0 {
				c.Aggregate = "count"
			}
		}
		if !slices.Contains(chartAggregates, c.Aggregate) {
			return fmt.Errorf("aggregate: %q is not avg, sum, min, max or count", c.Aggregate)
		}
		if len(c.Y) == 0 && c.Aggregate != "count" {
			return fmt.Errorf("aggregate: %s needs y; without y the chart counts the notes", c.Aggregate)
		}
	}
	if len(c.Band) > 0 && len(c.Band) != 2 {
		return errors.New("band: two fields, the low and the high (band: [hrv_min, hrv_max])")
	}
	if len(c.Band) > 0 && (c.Kind != "line" || len(c.Y) != 1 || s.GroupBy != "") {
		return errors.New("band shades the range around one line: it takes chart: line, one y and no group_by")
	}
	s.Chart = c
	cols := []string{c.X}
	for _, f := range append(append(slices.Clone(c.Y), c.Band...), s.GroupBy) {
		if f != "" && !slices.Contains(cols, f) {
			cols = append(cols, f)
		}
	}
	s.Columns = cols
	if r.Limit <= 0 {
		s.Limit = index.QueryMaxLimit
	}
	if !sorted && c.X != "title" && c.X != "path" {
		s.setSortKeys([]index.SortKey{{Field: c.X, Desc: true}})
	}
	return nil
}

// Chart is a computed chart. A line or bar chart has a value of each
// series at each of Xs; a point chart has its notes as Points.
type Chart struct {
	Kind string `json:"kind"`
	// XType is how the axis reads X: date, number or category.
	XType     string   `json:"x_type"`
	X         Column   `json:"x"`
	Y         []Column `json:"y,omitempty"`
	Aggregate string   `json:"aggregate,omitempty"`
	Band      []Column `json:"band,omitempty"`
	// Xs are the values along the axis, in order: the dates and numbers
	// ascending, the categories in the order of the field's options, then
	// the others alphabetically, then "" for the notes without one.
	Xs     []string `json:"xs,omitempty"`
	Series []Series `json:"series"`
	// Notes is how many notes the chart read, Skipped how many of them it
	// left out: no x a date or number axis could place.
	Notes   int `json:"notes"`
	Skipped int `json:"skipped,omitempty"`
}

// Series is one line, one set of bars or one set of points: a y field, or
// a value of group_by ("" for the notes without one); Other is the series
// of the groups past MaxChartY.
type Series struct {
	Name  string `json:"name"`
	Other bool   `json:"other,omitempty"`
	// Values, aligned with Xs, are nil where no note had a value: a gap,
	// never a zero. Low and High are the band around them; N counts the
	// notes behind each value, and Paths names the note when it is one.
	Values []*float64 `json:"values,omitempty"`
	Low    []*float64 `json:"low,omitempty"`
	High   []*float64 `json:"high,omitempty"`
	N      []int      `json:"n,omitempty"`
	Paths  []string   `json:"paths,omitempty"`
	Points []Point    `json:"points,omitempty"`
}

// Point is a note of a point chart.
type Point struct {
	X     string  `json:"x"`
	Y     float64 `json:"y"`
	Path  string  `json:"path"`
	Title string  `json:"title"`
}

// chartX reads the axis value of a note: its values, several for a list
// field.
func chartX(h index.QueryHit, x string) []string {
	switch x {
	case "modified":
		return []string{clock.NoteDate(time.Unix(h.ModTime, 0))}
	case "title":
		return []string{rowTitle(h)}
	case "path":
		return []string{h.Path}
	}
	var out []string
	for _, v := range h.Fields[x] {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// number reads a field's number, if it holds one.
func number(h index.QueryHit, field string) (float64, bool) {
	vs := h.Fields[field]
	if len(vs) == 0 {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(vs[0]), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// xType is how the axis reads x: from the schema of the database the view
// lists, else from the values, dates when every one is, numbers when every
// one is, categories otherwise.
func (r *Result) xType() string {
	x := r.Spec.Chart.X
	switch x {
	case "modified":
		return "date"
	case "title", "path":
		return "category"
	}
	if r.Schema != nil {
		if f, ok := r.Schema.Field(x); ok {
			switch f.Type {
			case "date":
				return "date"
			case "number":
				return "number"
			case "rollup", "list", "text":
			default:
				return "category"
			}
		}
	}
	date, num, seen := true, true, false
	for _, h := range r.Hits {
		for _, v := range chartX(h, x) {
			seen = true
			if _, ok := clock.SortKey(v); !ok {
				date = false
			}
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				num = false
			}
		}
	}
	switch {
	case seen && date:
		return "date"
	case seen && num:
		return "number"
	}
	return "category"
}

// chartAcc gathers the notes of one series at one x.
type chartAcc struct {
	n, notes        int
	sum, min, max   float64
	low, high       float64
	hasLow, hasHigh bool
	path            string
}

func (a *chartAcc) add(v float64) {
	if a.n == 0 || v < a.min {
		a.min = v
	}
	if a.n == 0 || v > a.max {
		a.max = v
	}
	a.sum += v
	a.n++
}

func (a *chartAcc) value(agg string) *float64 {
	var v float64
	switch agg {
	case "count":
		v = float64(a.n)
		return &v
	case "sum":
		v = a.sum
	case "min":
		v = a.min
	case "max":
		v = a.max
	default:
		v = a.sum / float64(a.n)
	}
	if a.n == 0 {
		return nil
	}
	return &v
}

// Chart computes the chart of a view with as: chart, once.
func (r *Result) Chart() *Chart {
	if r.Spec.Chart == nil {
		return nil
	}
	if r.chart != nil {
		return r.chart
	}
	cs := r.Spec.Chart
	ch := &Chart{Kind: cs.Kind, XType: r.xType(), X: r.column(cs.X), Aggregate: cs.Aggregate, Notes: len(r.Hits)}
	for _, y := range cs.Y {
		ch.Y = append(ch.Y, r.column(y))
	}
	for _, b := range cs.Band {
		ch.Band = append(ch.Band, r.column(b))
	}
	p := r.chartPlan(ch.XType)
	if cs.Kind == "point" {
		r.pointSeries(ch, p)
	} else {
		r.aggregateSeries(ch, p)
	}
	r.chart = ch
	return ch
}

// chartPlan is how a chart reads its rows: its series, a y field each or a
// value of group_by each, the groups past MaxChartY folded into one.
type chartPlan struct {
	cs     *ChartSpec
	xType  string
	group  string
	names  []string
	folded map[string]bool // the groups drawn as Other
}

// chartPlan is the plan of r's chart, whose axis is of type xType.
func (r *Result) chartPlan(xType string) chartPlan {
	cs := r.Spec.Chart
	p := chartPlan{cs: cs, xType: xType, group: r.Spec.GroupBy, folded: map[string]bool{}}
	switch {
	case p.group != "":
		counts := r.Counts()
		if len(counts) > MaxChartY {
			// The groups with the most notes keep a series each, in their
			// order; the others draw as one.
			top := slices.Clone(counts)
			sort.SliceStable(top, func(i, j int) bool { return top[i].Count > top[j].Count })
			kept := map[string]bool{}
			for _, c := range top[:MaxChartY-1] {
				kept[c.Value] = true
			}
			for _, c := range counts {
				if !kept[c.Value] {
					p.folded[c.Value] = true
				}
			}
		}
		for _, c := range counts {
			if !p.folded[c.Value] {
				p.names = append(p.names, c.Value)
			}
		}
		if len(p.folded) > 0 {
			p.names = append(p.names, OtherSeries)
		}
	case len(cs.Y) > 0:
		p.names = cs.Y
	default:
		p.names = []string{""}
	}
	return p
}

// seriesOf names the series the row h is in.
func (p chartPlan) seriesOf(h index.QueryHit) []string {
	if p.group == "" {
		return p.names
	}
	vs := h.Fields[p.group]
	if len(vs) == 0 {
		vs = []string{""}
	}
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		if p.folded[v] {
			v = OtherSeries
		}
		out = append(out, v)
	}
	return slices.Compact(slices.Sorted(slices.Values(out)))
}

// yOf is the field the series draws, "" for a count of its notes.
func (p chartPlan) yOf(series string) string {
	switch {
	case p.group != "" && len(p.cs.Y) == 1:
		return p.cs.Y[0]
	case p.group != "":
		return ""
	}
	return series
}

// keyOf is the key an x value orders by, false when the value is not of
// the axis's type.
func (p chartPlan) keyOf(v string) (string, bool) {
	switch p.xType {
	case "date":
		return clock.SortKey(v)
	case "number":
		f, err := strconv.ParseFloat(v, 64)
		return strconv.FormatFloat(f, 'g', -1, 64), err == nil
	}
	return v, true
}

// other reports whether name is the series of the folded groups.
func (p chartPlan) other(name string) bool { return len(p.folded) > 0 && name == OtherSeries }

// pointSeries draws a point for each row and each of its series with a y.
func (r *Result) pointSeries(ch *Chart, p chartPlan) {
	bySeries := map[string][]Point{}
	for _, h := range r.Hits {
		xs := chartX(h, p.cs.X)
		if len(xs) == 0 || ch.XType != "category" && !validKey(p.keyOf, xs[0]) {
			ch.Skipped++
			continue
		}
		for _, name := range p.seriesOf(h) {
			y, ok := number(h, p.yOf(name))
			if !ok {
				continue
			}
			bySeries[name] = append(bySeries[name], Point{X: xs[0], Y: y, Path: h.Path, Title: rowTitle(h)})
		}
	}
	for _, name := range p.names {
		pts := bySeries[name]
		if ch.XType != "category" {
			sort.SliceStable(pts, func(i, j int) bool { return axisLess(ch.XType, pts[i].X, pts[j].X) })
		}
		// A series with nothing to draw has no place in the legend.
		if len(pts) > 0 {
			ch.Series = append(ch.Series, Series{Name: name, Other: p.other(name), Points: pts})
		}
	}
}

// aggregateSeries reduces the rows of each series at each x of the axis to
// one value (the chart's aggregate), with its band.
func (r *Result) aggregateSeries(ch *Chart, p chartPlan) {
	cs := p.cs
	label := map[string]string{} // key → the value as first written
	accs := map[string]map[string]*chartAcc{}
	for _, name := range p.names {
		accs[name] = map[string]*chartAcc{}
	}
	for _, h := range r.Hits {
		xs := chartX(h, cs.X)
		if ch.XType != "category" {
			if len(xs) > 0 {
				xs = xs[:1]
			}
			if len(xs) == 0 || !validKey(p.keyOf, xs[0]) {
				ch.Skipped++
				continue
			}
		} else if len(xs) == 0 {
			xs = []string{""}
		}
		series := p.seriesOf(h)
		for _, x := range slices.Compact(slices.Sorted(slices.Values(xs))) {
			k, _ := p.keyOf(x)
			if _, ok := label[k]; !ok {
				label[k] = x
			}
			for _, name := range series {
				a := accs[name][k]
				if a == nil {
					a = &chartAcc{}
					accs[name][k] = a
				}
				a.notes++
				if a.notes == 1 {
					a.path = h.Path
				} else {
					a.path = ""
				}
				if y := p.yOf(name); y == "" {
					a.add(1)
				} else if v, ok := number(h, y); ok {
					a.add(v)
				}
				if len(cs.Band) == 2 {
					if v, ok := number(h, cs.Band[0]); ok && (!a.hasLow || v < a.low) {
						a.low, a.hasLow = v, true
					}
					if v, ok := number(h, cs.Band[1]); ok && (!a.hasHigh || v > a.high) {
						a.high, a.hasHigh = v, true
					}
				}
			}
		}
	}
	keys := make([]string, 0, len(label))
	for k := range label {
		keys = append(keys, k)
	}
	switch ch.XType {
	case "category":
		keys = r.categoryOrder(keys)
	case "number":
		sort.Slice(keys, func(i, j int) bool {
			a, _ := strconv.ParseFloat(keys[i], 64)
			b, _ := strconv.ParseFloat(keys[j], 64)
			return a < b
		})
	default:
		sort.Strings(keys)
	}
	for _, k := range keys {
		ch.Xs = append(ch.Xs, label[k])
	}
	for _, name := range p.names {
		s := Series{Name: name, Other: p.other(name), Values: make([]*float64, len(keys)), N: make([]int, len(keys)), Paths: make([]string, len(keys))}
		if len(cs.Band) == 2 {
			s.Low, s.High = make([]*float64, len(keys)), make([]*float64, len(keys))
		}
		for i, k := range keys {
			a := accs[name][k]
			if a == nil {
				continue
			}
			s.Values[i], s.N[i], s.Paths[i] = a.value(cs.Aggregate), a.notes, a.path
			if a.hasLow {
				s.Low[i] = &a.low
			}
			if a.hasHigh {
				s.High[i] = &a.high
			}
		}
		if !slices.ContainsFunc(s.Values, func(v *float64) bool { return v != nil }) {
			continue // nothing to draw
		}
		if !slices.ContainsFunc(s.Paths, func(v string) bool { return v != "" }) {
			s.Paths = nil
		}
		ch.Series = append(ch.Series, s)
	}
}

func validKey(keyOf func(string) (string, bool), v string) bool {
	_, ok := keyOf(v)
	return ok
}

// axisLess orders two values of a date or number axis.
func axisLess(xType, a, b string) bool {
	if xType == "number" {
		x, _ := strconv.ParseFloat(a, 64)
		y, _ := strconv.ParseFloat(b, 64)
		return x < y
	}
	ka, _ := clock.SortKey(a)
	kb, _ := clock.SortKey(b)
	return ka < kb
}

// categoryOrder orders the categories of the axis as a count orders its
// groups: the field's options, then the other values alphabetically, then
// "" for the notes without one.
func (r *Result) categoryOrder(keys []string) []string {
	var order []string
	if r.Schema != nil {
		order = r.Schema.OptionOrder(r.Spec.Chart.X)
		if f, ok := r.Schema.Field(r.Spec.Chart.X); ok && f.Type == "checkbox" {
			order = []string{"false", "true"}
		}
	}
	var out, extra []string
	for _, o := range order {
		if slices.Contains(keys, o) && !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	for _, k := range keys {
		if k != "" && !slices.Contains(out, k) {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	out = append(out, extra...)
	if slices.Contains(keys, "") {
		out = append(out, "")
	}
	return out
}

// chartNumber writes a value of a chart's table: whole, or with up to two
// decimals.
func chartNumber(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(math.Round(*v*100)/100, 'f', -1, 64)
}

// chartCaption says what a chart draws, for agents.
func (r *Result) chartCaption(ch *Chart) string {
	cs := r.Spec.Chart
	what := "notes"
	if len(cs.Y) > 0 {
		what = strings.Join(cs.Y, ", ")
		if cs.Kind != "point" && cs.Aggregate != "avg" || slices.ContainsFunc(ch.Series, func(s Series) bool { return slices.ContainsFunc(s.N, func(n int) bool { return n > 1 }) }) {
			what = cs.Aggregate + " of " + what
		}
	}
	caption := fmt.Sprintf("_Chart, %s: %s by %s", cs.Kind, what, cs.X)
	if r.Spec.GroupBy != "" {
		caption += ", a series of each " + r.Spec.GroupBy
	}
	if len(cs.Band) == 2 {
		caption += fmt.Sprintf(", the band from %s to %s", cs.Band[0], cs.Band[1])
	}
	return caption + "._"
}

// chartRows is the table of a chart for agents: its header, then a row of
// each x (a note of each for a point chart).
func (r *Result) chartRows(ch *Chart) (header string, rows []string) {
	cs := r.Spec.Chart
	group := r.Spec.GroupBy
	seriesName := func(s Series) string {
		switch {
		case group != "" && s.Name == "":
			return "(no " + group + ")"
		case group != "":
			return tableSafe(s.Name)
		case s.Name == "":
			return "notes"
		}
		return tableSafe(s.Name)
	}
	row := func(cells []string) string { return "| " + strings.Join(cells, " | ") + " |" }
	if cs.Kind == "point" {
		y := tableSafe(cs.Y[0])
		if len(cs.Y) > 1 {
			y = "value"
		}
		cells := []string{"note", tableSafe(cs.X), y}
		if group != "" {
			cells = append(cells, tableSafe(group))
		}
		header = row(cells) + "\n|" + strings.Repeat("---|", len(cells))
		for _, s := range ch.Series {
			for _, p := range s.Points {
				v := p.Y
				cells := []string{noteLink(p.Path, p.Title), tableSafe(p.X), chartNumber(&v)}
				if group != "" {
					cells = append(cells, seriesName(s))
				} else if len(ch.Series) > 1 {
					cells[2] += " (" + tableSafe(s.Name) + ")"
				}
				rows = append(rows, row(cells))
			}
		}
		return header, rows
	}
	if len(ch.Series) == 0 {
		return "", nil
	}
	cells := []string{tableSafe(cs.X)}
	for _, s := range ch.Series {
		cells = append(cells, seriesName(s))
	}
	if len(cs.Band) == 2 {
		cells = append(cells, tableSafe(cs.Band[0]), tableSafe(cs.Band[1]))
	}
	header = row(cells) + "\n|" + strings.Repeat("---|", len(cells))
	for i, x := range ch.Xs {
		if x == "" {
			x = "(no value)"
		}
		cells := []string{tableSafe(x)}
		for _, s := range ch.Series {
			cells = append(cells, chartNumber(s.Values[i]))
		}
		if len(cs.Band) == 2 {
			cells = append(cells, chartNumber(ch.Series[0].Low[i]), chartNumber(ch.Series[0].High[i]))
		}
		rows = append(rows, row(cells))
	}
	return header, rows
}

// chartMarkdown is a chart for agents, its rows held to about budget bytes
// (no limit when budget <= 0): on a date or number axis the latest rows
// stay.
func (r *Result) chartMarkdown(budget int) string {
	ch := r.Chart()
	var b strings.Builder
	b.WriteString(r.chartCaption(ch) + "\n\n")
	header, rows := r.chartRows(ch)
	if len(rows) == 0 {
		return b.String() + "_No values to draw._\n"
	}
	var foot []string
	if r.Total > len(r.Hits) {
		foot = append(foot, fmt.Sprintf("_Drawn from %d of %d notes._", len(r.Hits), r.Total))
	}
	if ch.Skipped > 0 {
		foot = append(foot, fmt.Sprintf("_%d notes without a %s left out._", ch.Skipped, r.Spec.Chart.X))
	}
	kept := rows
	if budget > 0 {
		// What stays besides the rows: the caption, the header, the notes
		// under the table and the one that says the rows were cut.
		room := budget - b.Len() - len(header) - 2 - len(fmt.Sprintf("_Showing the latest %d of %d rows, cut to fit._", len(rows), len(rows)))
		for _, f := range foot {
			room -= len(f) + 1
		}
		n, size := 0, 0
		latest := ch.XType != "category" && r.Spec.Chart.Kind != "point"
		for i := range rows {
			j := i
			if latest {
				j = len(rows) - 1 - i
			}
			if size+len(rows[j])+1 > room && n > 0 {
				break
			}
			size += len(rows[j]) + 1
			n++
		}
		if n < len(rows) {
			if latest {
				kept = rows[len(rows)-n:]
			} else {
				kept = rows[:n]
			}
			which := "first"
			if latest {
				which = "latest"
			}
			foot = append(foot, fmt.Sprintf("_Showing the %s %d of %d rows, cut to fit._", which, n, len(rows)))
		}
	}
	b.WriteString(header + "\n")
	for _, l := range kept {
		b.WriteString(l + "\n")
	}
	if len(foot) > 0 {
		b.WriteString("\n" + strings.Join(foot, "\n") + "\n")
	}
	return b.String()
}

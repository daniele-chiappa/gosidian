package views

import (
	"fmt"

	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/index"
)

// CalendarRows gives the rows the sources of a calendar bring (IMP-240,
// F4): the notes of a source's folder as a view of it lists them, the
// database's rows only and its where, read with q, the reader's query.
// A row is in a range when its days touch it: its first day in it, or,
// with an end field, a first day before it and a last day in it or after.
// c is the context of the note holding the calendar: this is that note,
// and CanWrite says which rows the reader may move.
func CalendarRows(c Context, q QueryFunc) calendar.Rows {
	return func(_ int, src calendar.Source, from, to calendar.Date, max int) ([]calendar.Row, bool, error) {
		s, err := sourceSpec(src, c)
		if err != nil {
			return nil, false, err
		}
		var conds []index.FieldCond
		if c.Schema != nil {
			schema := c.Schema(schemaFolder(s.From[0]))
			for _, name := range []string{src.Date, src.End} {
				if len(RollupFields(schema, name)) > 0 {
					return nil, false, fmt.Errorf("%q is a rollup, computed when the rows are read: a row's days are fields it holds", name)
				}
			}
			if schema != nil {
				for _, kv := range schema.RowConds() {
					conds = append(conds, index.FieldCond{Field: kv[0], Op: index.OpEq, Values: []string{kv[1]}})
				}
			}
		}
		conds = append(conds, s.Where...)
		fields := []string{src.Date}
		for _, f := range []string{src.End, src.Title} {
			if f != "" && f != src.Date {
				fields = append(fields, f)
			}
		}
		if max <= 0 || max > index.QueryMaxLimit {
			max = index.QueryMaxLimit
		}
		run := func(extra ...index.FieldCond) ([]index.QueryHit, int, error) {
			w := append(append([]index.FieldCond{}, conds...), extra...)
			if len(w) > index.MaxQueryConds {
				return nil, 0, fmt.Errorf("where: at most %d conditions, the two of the days among them", index.MaxQueryConds)
			}
			return q(index.QueryOptions{Folders: s.From, Where: w, Sort: src.Date, Limit: max, Fields: fields})
		}
		day := func(op string, d calendar.Date, field string) index.FieldCond {
			return index.FieldCond{Field: field, Op: op, Values: []string{d.String()}}
		}
		// The rows that start in the range.
		hits, total, err := run(day(index.OpGte, from, src.Date), day(index.OpLte, to, src.Date))
		if err != nil {
			return nil, false, err
		}
		more := total > len(hits)
		if src.End != "" && len(hits) < max {
			// The rows that start before it and end in it or after.
			before, n, err := run(day(index.OpLt, from, src.Date), day(index.OpGte, from, src.End))
			if err != nil {
				return nil, false, err
			}
			more = more || n > len(before)
			hits = append(before, hits...)
		}
		out := make([]calendar.Row, 0, len(hits))
		for _, h := range hits {
			dateValue, endValue := field(h, src.Date), field(h, src.End)
			start, end, ok := calendar.RowDays(dateValue, endValue)
			if !ok {
				continue
			}
			title := rowTitle(h)
			if src.Title != "" {
				if t := field(h, src.Title); t != "" {
					title = t
				}
			}
			out = append(out, calendar.Row{
				Path: h.Path, Title: title, Start: start, End: end,
				Movable:   c.CanWrite != nil && c.CanWrite(h.Path),
				DateValue: dateValue, EndValue: endValue,
			})
		}
		if len(out) > max {
			out, more = out[:max], true
		}
		return out, more, nil
	}
}

// SourceProblems are the problems of a calendar's sources that its reader
// does not see: conditions that do not read as a view's, on the line of
// their source. c is the context of the note holding the calendar.
func SourceProblems(cal *calendar.Calendar, c Context) []calendar.Problem {
	if cal == nil {
		return nil
	}
	var out []calendar.Problem
	for _, src := range cal.Sources {
		if !src.Valid() {
			continue
		}
		if _, err := sourceSpec(src, c); err != nil {
			out = append(out, calendar.Problem{Line: src.Line, Msg: fmt.Sprintf("the source of %s: %v", src.From, err)})
		}
	}
	return out
}

// sourceSpec reads a calendar's source as the view of its folder.
func sourceSpec(src calendar.Source, c Context) (*Spec, error) {
	where := make([]any, len(src.Where))
	for i, w := range src.Where {
		where[i] = w
	}
	return parseRaw(rawSpec{From: src.From, Where: where}, c)
}

package views

import (
	"strconv"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/dbschema"
	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/parser"
)

// Data is a computed view in the form the web UI's editors use (IMP-127
// phase 5): typed columns, the notes with their field values, and for a
// board its columns in order.
type Data struct {
	As      string   `json:"as,omitempty"`
	Columns []Column `json:"columns,omitempty"`
	// Group describes the group_by field of a board, a count or a chart,
	// and Groups the values of a board's columns in order ("" for the notes
	// without one).
	Group  *Column  `json:"group,omitempty"`
	Groups []string `json:"groups,omitempty"`
	// Lanes are the columns of a ```board block, with their states and
	// limits (IMP-216): Groups are their names, then the closed cards
	// without a column ("").
	Lanes []fleet.Column `json:"lanes,omitempty"`
	// Board is their board's flow and iteration (IMP-216 phase 2).
	Board *BoardState `json:"board,omitempty"`
	// Counts are the groups of a count view (as: count with group_by).
	Counts []Count `json:"counts,omitempty"`
	// Chart is the chart of a view with as: chart (IMP-171); Group is its
	// group_by field, and it has no rows.
	Chart *Chart `json:"chart,omitempty"`
	Rows  []Row  `json:"rows,omitempty"`
	Total int    `json:"total"`
	// Database and Source name the database the view lists, when it lists
	// the rows of one.
	Database string `json:"database,omitempty"`
	Source   string `json:"source,omitempty"`
	// Defaults holds the values a new row made from the view starts with:
	// those its eq and in filters ask of a declared field, so the row shows
	// in the view. Creatable reports whether the reader may add rows.
	Defaults  map[string]any `json:"defaults,omitempty"`
	Creatable bool           `json:"creatable,omitempty"`
	// Error is why the view could not be computed; the rest is empty.
	Error string `json:"error,omitempty"`
}

// Column is a column of a view. Type, Options and Required come from the
// schema of the database the view lists; Type is "" for title, path and
// modified, and for a field the schema does not declare.
type Column struct {
	Name     string   `json:"name"`
	Type     string   `json:"type,omitempty"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required,omitempty"`
	// Label, Labels and OptionLabels name the field and its options in
	// the web UI, as the schema declares them (IMP-220).
	Label        string                       `json:"label,omitempty"`
	Labels       map[string]string            `json:"labels,omitempty"`
	OptionLabels map[string]map[string]string `json:"option_labels,omitempty"`
}

// FieldColumn is the column of a field the schema declares.
func FieldColumn(f dbschema.Field) Column {
	return Column{
		Name: f.Name, Type: f.Type, Options: f.Options, Required: f.Required,
		Label: f.Label, Labels: f.Labels, OptionLabels: f.OptionLabels,
	}
}

// Row is a note a view lists. Fields holds the fields the view reads, as
// the index reads them: a string, or a list of strings for a list field.
type Row struct {
	Path     string         `json:"path"`
	Title    string         `json:"title"`
	Modified string         `json:"modified"`
	Fields   map[string]any `json:"fields"`
	// Links holds the wikilinks of each field's values, in order: a
	// relation, say. The web UI shows them as links, as the HTML does.
	Links    map[string][]Link `json:"links,omitempty"`
	Writable bool              `json:"writable"`
}

// Link is a wikilink in a field value. Path is the note it resolves to for
// the reader, "" when it names no note the reader may see.
type Link struct {
	Text string `json:"text"`
	Path string `json:"path,omitempty"`
}

// Data returns the view in the form the web UI's editors use; c.CanWrite
// marks the rows the reader may edit.
func (r *Result) Data(c Context) Data {
	d := Data{As: r.Spec.As, Total: r.Total}
	if r.Schema != nil {
		d.Database, d.Source = r.Schema.Path, r.Schema.Source
		d.Defaults = r.defaults()
		d.Creatable = c.CanWrite != nil && c.CanWrite(r.Schema.Source+"/_.md")
	}
	if r.Spec.As == "count" { // a count shows no rows
		if r.Spec.GroupBy != "" {
			g := r.column(r.Spec.GroupBy)
			d.Group = &g
			d.Counts = r.Counts()
		}
		return d
	}
	if r.Spec.As == "chart" {
		if r.Spec.GroupBy != "" {
			g := r.column(r.Spec.GroupBy)
			d.Group = &g
		}
		d.Chart = r.Chart()
		return d
	}
	for _, name := range r.Spec.Columns {
		d.Columns = append(d.Columns, r.column(name))
	}
	if r.Spec.As == "board" {
		g := r.column(r.Spec.GroupBy)
		d.Group = &g
		groups, _ := r.Groups()
		for _, gr := range groups {
			d.Groups = append(d.Groups, gr.Value)
		}
		d.Lanes, d.Board = r.Spec.Lanes, r.Board
	}
	d.Rows = make([]Row, 0, len(r.Hits))
	// Each link once for the table: its rows link the same notes again and
	// again.
	c.Resolve = memoLinks(c.Resolve)
	for _, h := range r.Hits {
		fields := h.FieldValues()
		if fields == nil {
			fields = map[string]any{}
		}
		d.Rows = append(d.Rows, Row{
			Path:     h.Path,
			Title:    rowTitle(h),
			Modified: clock.NoteDate(time.Unix(h.ModTime, 0)),
			Fields:   fields,
			Links:    fieldLinks(h, c),
			Writable: c.CanWrite != nil && c.CanWrite(h.Path),
		})
	}
	return d
}

// memoLinks is Memo for Context.Resolve: each target once per project, the
// part of from that counts.
func memoLinks(resolve func(from, target string) string) func(from, target string) string {
	if resolve == nil {
		return nil
	}
	seen := map[[2]string]string{}
	return func(from, target string) string {
		key := [2]string{from[:strings.IndexByte(from, '/')+1], target}
		p, ok := seen[key]
		if !ok {
			p = resolve(from, target)
			seen[key] = p
		}
		return p
	}
}

// fieldLinks lists the wikilinks of each field of h, resolved with
// c.Resolve; nil when no value holds one.
func fieldLinks(h index.QueryHit, c Context) map[string][]Link {
	var out map[string][]Link
	for name, values := range h.Fields {
		for _, v := range values {
			for _, l := range parser.WikiLinks(v) {
				text := l.Alias
				if text == "" {
					text = l.Target
				}
				link := Link{Text: text}
				if c.Resolve != nil {
					link.Path = c.Resolve(h.Path, l.Target)
				}
				if out == nil {
					out = map[string][]Link{}
				}
				out[name] = append(out[name], link)
			}
		}
	}
	return out
}

// defaults reads the values of a new row off the view's filters: for each
// declared field (but id and title, which the row's name and title give)
// the value of its first eq filter, or the first of an in filter, typed as
// the schema declares it; for a filter on a relation (related contains
// this), the link to its note. A value the schema would refuse is left out.
func (r *Result) defaults() map[string]any {
	var out map[string]any
	for _, w := range r.Spec.Where {
		link := w.Link && w.Op == index.OpContains
		if w.Op != index.OpEq && w.Op != index.OpIn && !link || len(w.Values) == 0 || w.Field == "id" || builtin[w.Field] {
			continue
		}
		f, ok := r.Schema.Field(w.Field)
		if _, done := out[w.Field]; !ok || done {
			continue
		}
		var v any = w.Values[0]
		if w.Link {
			v = linkTo(w.Values[0])
		}
		switch f.Type {
		case "checkbox":
			b, err := strconv.ParseBool(w.Values[0])
			if err != nil {
				continue
			}
			v = b
		case "number":
			n, err := strconv.ParseFloat(w.Values[0], 64)
			if err != nil {
				continue
			}
			v = n
		case "multi-select", "list":
			v = []any{v}
		}
		if len(r.Schema.CheckEdit(r.Schema.Source+"/_.md", map[string]any{w.Field: v}, nil)) > 0 {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[w.Field] = v
	}
	return out
}

func (r *Result) column(name string) Column {
	col := Column{Name: name}
	if r.Schema == nil || builtin[name] && name != "title" {
		return col
	}
	if f, ok := r.Schema.Field(name); ok {
		return FieldColumn(f)
	}
	return col
}

func rowTitle(h index.QueryHit) string {
	if h.Title != "" {
		return h.Title
	}
	return h.Path
}

package v1

import (
	"net/http"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/views"
)

// calendarRequest asks the times of the calendars of a note, or of a
// calendar's YAML not saved yet, in a range of days (IMP-240): the web UI
// draws them, and computes no repeat by itself.
type calendarRequest struct {
	// Path is the note whose ```calendar blocks are read, when YAML is
	// empty; with YAML, the note it is of, this to its sources' where.
	Path string `json:"path,omitempty"`
	// YAML is one calendar as the editor holds it, and Line its block's
	// line, given back.
	YAML *string `json:"yaml,omitempty"`
	Line int     `json:"line,omitempty"`
	// From and To are the first and last day, YYYY-MM-DD, both included.
	From string `json:"from"`
	To   string `json:"to"`
	// Max caps the times of each calendar; default and at most
	// calendar.MaxOccurrences.
	Max int `json:"max,omitempty"`
}

type calendarResponse struct {
	Calendars []calendar.BlockTimes `json:"calendars"`
}

// handleCalendar is POST /api/v1/calendar.
func (r *Router) handleCalendar(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body calendarRequest
	if err := DecodeJSON(req, &body); err != nil {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
		return
	}
	from, ok1 := calendar.ParseDate(body.From)
	to, ok2 := calendar.ParseDate(body.To)
	switch {
	case !ok1 || !ok2:
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "from and to are days, YYYY-MM-DD")
		return
	case to.Before(from):
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "to is before from")
		return
	case from.DaysTo(to) >= calendar.MaxRangeDays:
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "the range is longer than ten years")
		return
	}
	p := principalFromContext(req)
	rel := strings.TrimSpace(body.Path)
	if body.YAML != nil {
		if len(*body.YAML) > calendar.MaxBytes {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeValidationFormat, "the calendar is too large")
			return
		}
		var content []byte
		if rel != "" && r.canSee(p, rel) {
			if note, err := r.deps.Vault.Load(rel); err == nil {
				content = note.Content
			}
		} else {
			rel = ""
		}
		rows := r.calendarRows(p, rel, content)
		WriteJSON(w, http.StatusOK, calendarResponse{Calendars: []calendar.BlockTimes{calendar.TimesOf(*body.YAML, body.Line, from, to, body.Max, rows)}})
		return
	}
	if rel == "" {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "path or yaml is required")
		return
	}
	if !r.canSee(p, rel) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "note not found")
		return
	}
	note, err := r.deps.Vault.Load(rel)
	if err != nil {
		writeLoadError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, calendarResponse{Calendars: calendar.NoteTimes(note.Content, from, to, body.Max, r.calendarRows(p, rel, note.Content))})
}

// calendarRows reads the rows the sources of a calendar of the note at rel
// bring (IMP-240, F4), with the reader's scope, as its views: this is the
// note, and a row the reader may write is movable. "" for rel is a
// calendar not saved yet. Nil without an index.
func (r *Router) calendarRows(p authz.Principal, rel string, content []byte) calendar.Rows {
	if r.deps.Index == nil {
		return nil
	}
	c := views.Context{
		This:     views.ThisFields(rel, parser.ParseFrontmatterFields(parser.FrontmatterRawForPath(rel, content))),
		Today:    time.Now(),
		Schema:   r.viewSchema(p),
		CanWrite: r.viewCanWrite(p),
		Resolve:  previewResolver{r: r, p: p}.Resolve,
	}
	return views.CalendarRows(c, r.viewQuery(p))
}

package v1

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/calfeed"
	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/ratelimit"
)

// The .ics import into a calendar being edited, and the calendar links:
// GET /cal/<secret>.ics gives the calendars of a note to a phone's
// calendar, read only (IMP-240, F3). The links are off unless the admin
// turns them on ([calendar] feeds): then Deps.CalendarFeeds is the store.

// FeedPath is where the links are served, outside /api and /mcp.
const FeedPath = "/cal/"

const (
	// feedMissWindow and feedMissMax cap the secrets a peer may try that
	// are no link.
	feedMissWindow = time.Minute
	feedMissMax    = 30
	// DefaultFeedRequestsPerHour is how often one link may be read.
	DefaultFeedRequestsPerHour = 60
	// maxImportBody caps the body of an import: the .ics and the calendar.
	maxImportBody = calendar.MaxICSBytes*2 + calendar.MaxBytes*2
)

type calendarImportRequest struct {
	// ICS is the file's text; YAML the calendar it goes into, as the
	// editor holds it, empty for a new one.
	ICS  string `json:"ics"`
	YAML string `json:"yaml"`
}

type calendarImportResponse struct {
	// YAML is the calendar with the events added, not saved.
	YAML string `json:"yaml"`
	*calendar.ImportResult
	Events int `json:"events"`
}

// handleCalendarImport is POST /api/v1/calendar/import: the events of an
// .ics added to a calendar being edited. Nothing is saved: the editor shows
// the calendar, and saves it as any change.
func (r *Router) handleCalendarImport(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxImportBody)
	dec := json.NewDecoder(req.Body)
	dec.DisallowUnknownFields()
	var body calendarImportRequest
	if err := dec.Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "the file is too large")
			return
		}
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
		return
	}
	var into *calendar.Calendar
	if strings.TrimSpace(body.YAML) != "" {
		c, problems := calendar.Parse(body.YAML)
		if c == nil {
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, "the calendar does not read: "+problems[0].String())
			return
		}
		into = c
	}
	res, err := calendar.ImportICS([]byte(body.ICS), into)
	if err != nil {
		WriteError(w, http.StatusBadRequest, CodeValidationFormat, "not an iCalendar file: "+err.Error())
		return
	}
	src := calendar.Write(res.Calendar)
	if len(src) > calendar.MaxBytes {
		WriteError(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "the calendar would be larger than "+strconv.Itoa(calendar.MaxBytes>>10)+" KiB")
		return
	}
	WriteJSON(w, http.StatusOK, calendarImportResponse{YAML: src, ImportResult: res, Events: len(res.Calendar.Events)})
}

// feedOut is a link as its account sees it: the address only when it is
// made.
type feedOut struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	// URL is the path of the link, /cal/<secret>.ics, given once.
	URL string `json:"url,omitempty"`
}

type feedsResponse struct {
	// Enabled says the instance gives links.
	Enabled bool     `json:"enabled"`
	Feed    *feedOut `json:"feed"`
}

// handleCalendarFeeds is /api/v1/calendar/feeds: GET ?path= the link of a
// note for the account, POST {path} a new one in its place, DELETE ?id=
// one revoked (the account's, or any for the admin).
func (r *Router) handleCalendarFeeds(w http.ResponseWriter, req *http.Request) {
	store := r.deps.CalendarFeeds
	user := UserFromContext(req.Context())
	if user == nil || user.isAnonymous() {
		WriteError(w, http.StatusForbidden, CodeAuthForbidden, "an account's own")
		return
	}
	switch req.Method {
	case http.MethodGet:
		out := feedsResponse{Enabled: store != nil}
		if store != nil {
			if f, ok := store.Of(strings.TrimSpace(req.URL.Query().Get("path")), user.ID); ok {
				out.Feed = &feedOut{ID: f.ID, Created: f.Created}
			}
		}
		WriteJSON(w, http.StatusOK, out)
	case http.MethodPost:
		if store == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "the calendar links are off on this instance")
			return
		}
		var body struct {
			Path string `json:"path"`
		}
		if err := DecodeJSON(req, &body); err != nil {
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, err.Error())
			return
		}
		rel := strings.TrimSpace(body.Path)
		if rel == "" || !r.canSee(user.principal(), rel) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "note not found")
			return
		}
		note, err := r.deps.Vault.Load(rel)
		if err != nil {
			writeLoadError(w, err)
			return
		}
		if len(calendar.Find(note.Content)) == 0 {
			WriteError(w, http.StatusBadRequest, CodeValidationFormat, "the note has no calendar")
			return
		}
		f, secret, err := store.Create(note.Path, user.ID)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, CodeServerInternal, "the link was not saved")
			return
		}
		r.auditNote(req, audit.ActionCalendarFeedCreate, user, f.Path, f.ID, 0)
		WriteJSON(w, http.StatusCreated, feedOut{ID: f.ID, Created: f.Created, URL: FeedPath + secret + ".ics"})
	case http.MethodDelete:
		if store == nil {
			WriteError(w, http.StatusNotFound, CodeNotFound, "the calendar links are off on this instance")
			return
		}
		f, ok := store.Get(strings.TrimSpace(req.URL.Query().Get("id")))
		if !ok || (f.UserID != user.ID && !user.principal().CanAdmin()) {
			WriteError(w, http.StatusNotFound, CodeNotFound, "no such link")
			return
		}
		if _, _, err := store.Revoke(f.ID); err != nil {
			WriteError(w, http.StatusInternalServerError, CodeServerInternal, "the link was not revoked")
			return
		}
		r.auditNote(req, audit.ActionCalendarFeedRevoke, user, f.Path, f.ID, 0)
		w.WriteHeader(http.StatusNoContent)
	default:
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
	}
}

type adminFeed struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	UserID   string    `json:"user_id"`
	Username string    `json:"username,omitempty"`
	Created  time.Time `json:"created"`
}

// handleAdminCalendarFeeds is GET /api/v1/admin/calendar-feeds, the links
// of the instance for the admin, who revokes them with DELETE
// /api/v1/calendar/feeds?id=.
func (r *Router) handleAdminCalendarFeeds(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		WriteError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
		return
	}
	out := struct {
		Enabled bool        `json:"enabled"`
		Feeds   []adminFeed `json:"feeds"`
	}{Enabled: r.deps.CalendarFeeds != nil, Feeds: []adminFeed{}}
	if r.deps.CalendarFeeds != nil {
		for _, f := range r.deps.CalendarFeeds.All() {
			a := adminFeed{ID: f.ID, Path: f.Path, UserID: f.UserID, Created: f.Created}
			if u, ok := r.deps.Auth.WebAuth.UserByID(f.UserID); ok {
				a.Username = u.Username
			}
			out.Feeds = append(out.Feeds, a)
		}
	}
	WriteJSON(w, http.StatusOK, out)
}

// CalendarFeedHandler serves FeedPath: GET /cal/<secret>.ics, the
// calendars of the link's note as .ics. The account that asked for the
// link must still be there, enabled, and read the note; a link read too
// often waits. Each read goes in the audit.
func (r *Router) CalendarFeedHandler() http.Handler {
	perHour := r.deps.CalendarFeedRate
	if perHour <= 0 {
		perHour = DefaultFeedRequestsPerHour
	}
	misses := ratelimit.New(feedMissWindow, feedMissMax)
	reads := ratelimit.New(time.Hour, perHour)
	notFound := func(w http.ResponseWriter) { http.Error(w, "not found", http.StatusNotFound) }
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		applySecurityHeaders(w)
		w.Header().Set("X-Robots-Tag", "noindex")
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		store := r.deps.CalendarFeeds
		if store == nil {
			notFound(w)
			return
		}
		secret, ok := strings.CutSuffix(strings.TrimPrefix(req.URL.Path, FeedPath), ".ics")
		var f calfeed.Feed
		if ok {
			f, ok = store.Lookup(secret)
		}
		if !ok {
			if !misses.Allow(clientIP(req), time.Now()) {
				w.Header().Set("Retry-After", "60")
				http.Error(w, "too many requests", http.StatusTooManyRequests)
				return
			}
			notFound(w)
			return
		}
		if !reads.Allow(f.ID, time.Now()) {
			w.Header().Set("Retry-After", "600")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		u, ok := r.deps.Auth.WebAuth.UserByID(f.UserID)
		reader := &RequestUser{ID: f.UserID}
		if ok {
			reader = &RequestUser{ID: u.ID, Username: u.Username, Role: u.Role, Restricted: u.Restricted}
		}
		if !ok || !u.Enabled() || !r.canSee(reader.principal(), f.Path) {
			r.auditNote(req, audit.ActionCalendarFeedDenied, reader, f.Path, f.ID, 0)
			notFound(w)
			return
		}
		note, err := r.deps.Vault.Load(f.Path)
		if err != nil {
			notFound(w)
			return
		}
		var cals []*calendar.Calendar
		var rows []calendar.SourceRow
		readRows := r.calendarRows(reader.principal(), f.Path, note.Content)
		for _, b := range calendar.Find(note.Content) {
			c, _ := calendar.Parse(b.Src)
			cals = append(cals, c)
			rows = append(rows, feedRows(c, readRows)...)
		}
		body := calendar.ExportICS(cals, calendar.ExportOptions{
			Name: note.DisplayTitle(), UIDSuffix: f.ID + "@gosidian", Stamp: note.ModTime, Rows: rows,
		})
		sum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(sum[:12]) + `"`
		h := w.Header()
		h.Set("ETag", etag)
		h.Set("Cache-Control", "private, no-cache")
		h.Set("Content-Type", "text/calendar; charset=utf-8")
		h.Set("Content-Disposition", `inline; filename="calendar.ics"`)
		r.auditNote(req, audit.ActionCalendarFeedRead, reader, f.Path, f.ID, int64(len(body)))
		if inm := req.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		if req.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	})
}

// feedRowsFrom and feedRowsTo are the days of the rows a link gives, from
// today: a source's rows of the past year and the coming nine, the ten
// years of calendar.MaxRangeDays.
const (
	feedRowsFrom = -366
	feedRowsTo   = calendar.MaxRangeDays - 367
)

// feedRows reads the rows the sources of c bring to its link, read with
// the scope of the link's account: those of the past year and after, at
// most calendar.MaxSourceRows each. A source that does not read gives
// none.
func feedRows(c *calendar.Calendar, read calendar.Rows) []calendar.SourceRow {
	if c == nil || read == nil {
		return nil
	}
	today := calendar.DateOf(clock.Now())
	var out []calendar.SourceRow
	for i, s := range c.Sources {
		if !s.Valid() {
			continue
		}
		got, _, err := read(i, s, today.AddDays(feedRowsFrom), today.AddDays(feedRowsTo), calendar.MaxSourceRows)
		if err != nil {
			continue
		}
		for _, row := range got {
			out = append(out, calendar.SourceRow{Source: s, Row: row})
		}
	}
	return out
}

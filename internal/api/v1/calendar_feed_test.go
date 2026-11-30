package v1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/calfeed"
	"github.com/gosidian/gosidian/internal/projects"
)

const feedNote = "---\ntitle: Turni\ntype: calendar\n---\n\n```calendar\ntimezone: Europe/Rome\nevents:\n" +
	"  - {title: Turno, id: turno, date: 2026-11-23, time: 08:00-14:00, repeat: week}\n```\n"

// POST /api/v1/calendar/import adds an .ics to the calendar being edited,
// and saves nothing (IMP-240, F3).
func TestCalendar_Import(t *testing.T) {
	f := newNotesFixture(t)
	ics := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:a\r\nSUMMARY:Riunione\r\nDTSTART;TZID=Europe/Rome:20261124T100000\r\nDTEND;TZID=Europe/Rome:20261124T110000\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	body, _ := json.Marshal(calendarImportRequest{ICS: ics, YAML: "calendar: 1\ntimezone: Europe/Rome\nevents:\n  - title: Turno\n    date: 2026-11-23\n"})
	w := f.doAuthRecorder(http.MethodPost, "/api/v1/calendar/import", string(body), nil)
	if w.code != http.StatusOK {
		t.Fatalf("%d %s", w.code, w.body)
	}
	var out struct {
		YAML   string `json:"yaml"`
		Added  int    `json:"added"`
		Events int    `json:"events"`
	}
	_ = json.Unmarshal([]byte(w.body), &out)
	if out.Added != 1 || out.Events != 2 || !strings.HasSuffix(out.YAML, "  - title: Riunione\n    id: riunione\n    date: 2026-11-24\n    time: 10:00-11:00\n") {
		t.Errorf("%+v", out)
	}
	for _, bad := range []calendarImportRequest{{ICS: "nope"}, {ICS: ics, YAML: "calendar: 3\n"}} {
		b, _ := json.Marshal(bad)
		if w := f.doAuthRecorder(http.MethodPost, "/api/v1/calendar/import", string(b), nil); w.code != http.StatusBadRequest {
			t.Errorf("%+v: %d", bad, w.code)
		}
	}
}

// feed reads a link as a phone's calendar does, without a token.
func feed(h http.Handler, path string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCalendar_Feeds(t *testing.T) {
	f := newNotesFixture(t)
	f.seedNote(t, "Alpha/turni.md", feedNote)
	f.seedNote(t, "Alpha/plain.md", "# no calendar\n")

	// Off: the links are not given.
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/calendar/feeds?path=Alpha/turni.md", "", nil); w.code != http.StatusOK || !strings.Contains(w.body, `"enabled":false`) {
		t.Errorf("off: %d %s", w.code, w.body)
	}
	if w := f.doAuthRecorder(http.MethodPost, "/api/v1/calendar/feeds", `{"path":"Alpha/turni.md"}`, nil); w.code != http.StatusNotFound {
		t.Errorf("off, post: %d", w.code)
	}
	if w := feed(f.router.CalendarFeedHandler(), "/cal/x.ics", nil); w.Code != http.StatusNotFound {
		t.Errorf("off, read: %d", w.Code)
	}

	store, err := calfeed.Open(filepath.Join(t.TempDir(), "calendar-feeds.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.router.deps.CalendarFeeds = store
	f.router.deps.CalendarFeedRate = 3
	h := f.router.CalendarFeedHandler()

	w := f.doAuthRecorder(http.MethodPost, "/api/v1/calendar/feeds", `{"path":"Alpha/turni.md"}`, nil)
	var made feedOut
	if w.code != http.StatusCreated || json.Unmarshal([]byte(w.body), &made) != nil || !strings.HasPrefix(made.URL, "/cal/") {
		t.Fatalf("create: %d %s", w.code, w.body)
	}
	if w := f.doAuthRecorder(http.MethodGet, "/api/v1/calendar/feeds?path=Alpha/turni.md", "", nil); !strings.Contains(w.body, `"id":"`+made.ID+`"`) || strings.Contains(w.body, "/cal/") {
		t.Errorf("get shows %s", w.body)
	}
	if w := f.doAuthRecorder(http.MethodPost, "/api/v1/calendar/feeds", `{"path":"Alpha/plain.md"}`, nil); w.code != http.StatusBadRequest {
		t.Errorf("a note without a calendar: %d", w.code)
	}

	got := feed(h, made.URL, nil)
	if got.Code != http.StatusOK || got.Header().Get("Content-Type") != "text/calendar; charset=utf-8" || got.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("read: %d %v", got.Code, got.Header())
	}
	body := got.Body.String()
	for _, want := range []string{"X-WR-CALNAME:Turni\r\n", "UID:turno." + made.ID + "@gosidian\r\n", "RRULE:FREQ=WEEKLY;WKST=MO\r\n", "BEGIN:VTIMEZONE\r\nTZID:Europe/Rome\r\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	if again := feed(h, made.URL, map[string]string{"If-None-Match": got.Header().Get("ETag")}); again.Code != http.StatusNotModified {
		t.Errorf("if-none-match: %d", again.Code)
	}
	// Three reads an hour: the fourth waits.
	if third := feed(h, made.URL, nil); third.Code != http.StatusOK {
		t.Errorf("third: %d", third.Code)
	}
	if fourth := feed(h, made.URL, nil); fourth.Code != http.StatusTooManyRequests || fourth.Header().Get("Retry-After") == "" {
		t.Errorf("fourth: %d", fourth.Code)
	}
	for _, bad := range []string{"/cal/", "/cal/x.ics", strings.TrimSuffix(made.URL, ".ics"), made.URL + "x"} {
		if w := feed(h, bad, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	if w := httptest.NewRecorder(); true {
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, made.URL, nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("post: %d", w.Code)
		}
	}

	// A member's link stops when the member may no longer read the note.
	f.setVisibility(t, "Alpha", projects.VisibilityInternal)
	bob, bobBearer := f.memberUser(t, "bob")
	w = f.req(t, http.MethodPost, "/api/v1/calendar/feeds", `{"path":"Alpha/turni.md"}`, bobBearer)
	var bobs feedOut
	if w.code != http.StatusCreated || json.Unmarshal([]byte(w.body), &bobs) != nil {
		t.Fatalf("bob: %d %s", w.code, w.body)
	}
	if w := feed(h, bobs.URL, nil); w.Code != http.StatusOK {
		t.Errorf("bob's link: %d", w.Code)
	}
	// Bob may not revoke the owner's link.
	if w := f.req(t, http.MethodDelete, "/api/v1/calendar/feeds?id="+made.ID, "", bobBearer); w.code != http.StatusNotFound {
		t.Errorf("bob revokes the owner's: %d", w.code)
	}
	f.setVisibility(t, "Alpha", projects.VisibilityPrivate)
	if w := feed(h, bobs.URL, nil); w.Code != http.StatusNotFound {
		t.Errorf("bob, the project private: %d", w.Code)
	}
	f.setVisibility(t, "Alpha", projects.VisibilityInternal)
	if err := f.webauth.DisableUser(bob.ID); err != nil {
		t.Fatal(err)
	}
	if w := feed(h, bobs.URL, nil); w.Code != http.StatusNotFound {
		t.Errorf("bob disabled: %d", w.Code)
	}

	// The admin sees both links and revokes bob's.
	w = f.doAuthRecorder(http.MethodGet, "/api/v1/admin/calendar-feeds", "", nil)
	if w.code != http.StatusOK || !strings.Contains(w.body, `"username":"bob"`) || !strings.Contains(w.body, `"username":"owner"`) {
		t.Errorf("admin: %d %s", w.code, w.body)
	}
	if w := f.doAuthRecorder(http.MethodDelete, "/api/v1/calendar/feeds?id="+bobs.ID, "", nil); w.code != http.StatusNoContent {
		t.Errorf("admin revokes: %d", w.code)
	}
	if _, ok := store.Get(bobs.ID); ok {
		t.Error("bob's link is still there")
	}
	// The audit has the reads and the refusals.
	var actions []string
	_ = f.auditLog.Each(func(e audit.Entry) { actions = append(actions, string(e.Action)) })
	joined := strings.Join(actions, " ")
	for _, a := range []string{"calendar_feed_create", "calendar_feed_read", "calendar_feed_denied", "calendar_feed_revoke"} {
		if !strings.Contains(joined, a) {
			t.Errorf("no %s in the audit", a)
		}
	}
}

// A link gives the rows its calendar's sources bring too, read with the
// scope of the link's account (IMP-240, F4).
func TestCalendar_FeedRows(t *testing.T) {
	f := newNotesFixture(t)
	soon := time.Now().AddDate(0, 0, 3).Format(time.DateOnly)
	f.seedNote(t, "Alpha/plans/a.md", "---\ntitle: Plan A\ndue: "+soon+"\n---\n")
	f.seedNote(t, "Beta/plans/b.md", "---\ntitle: Plan B\ndue: "+soon+"\n---\n")
	f.seedNote(t, "Alpha/cal.md", "---\ntitle: Scadenze\ntype: calendar\n---\n\n```calendar\nevents: []\nsources:\n  - {from: Alpha/plans, date: due}\n  - {from: Beta/plans, date: due}\n```\n")
	store, err := calfeed.Open(filepath.Join(t.TempDir(), "calendar-feeds.json"))
	if err != nil {
		t.Fatal(err)
	}
	f.router.deps.CalendarFeeds = store
	h := f.router.CalendarFeedHandler()
	link := func(bearer string) string {
		t.Helper()
		w := f.req(t, http.MethodPost, "/api/v1/calendar/feeds", `{"path":"Alpha/cal.md"}`, bearer)
		var made feedOut
		if w.code != http.StatusCreated || json.Unmarshal([]byte(w.body), &made) != nil {
			t.Fatalf("create: %d %s", w.code, w.body)
		}
		return feed(h, made.URL, nil).Body.String()
	}
	day := "DTSTART;VALUE=DATE:" + strings.ReplaceAll(soon, "-", "") + "\r\n"
	if body := link(f.bearer); !strings.Contains(body, "SUMMARY:Plan A\r\n") || !strings.Contains(body, "SUMMARY:Plan B\r\n") || !strings.Contains(body, day) {
		t.Errorf("the owner's link:\n%s", body)
	}
	f.setVisibility(t, "Alpha", projects.VisibilityInternal)
	f.setVisibility(t, "Beta", projects.VisibilityPrivate)
	_, bobBearer := f.memberUser(t, "bob")
	if body := link(bobBearer); !strings.Contains(body, "SUMMARY:Plan A\r\n") || strings.Contains(body, "Plan B") {
		t.Errorf("bob's link:\n%s", body)
	}
}

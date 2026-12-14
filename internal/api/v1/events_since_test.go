package v1

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/server/events"
	"github.com/gosidian/gosidian/internal/webauth"
)

// A page reads its notes first and opens its event stream a moment later
// (a third of a second in the web UI, which asks the other tabs first): what
// changed in between never arrived, and its tables stayed as they were
// (BUG-168). The API's answers say the number of the hub's last event, the
// stream given that number sends what happened since.

// flushProbe records how many subscriptions the hub had when the handler
// first flushed: the moment the client sees the stream open.
type flushProbe struct {
	*httptest.ResponseRecorder
	hub   *events.Hub
	once  sync.Once
	first chan int
}

func (p *flushProbe) Flush() {
	p.once.Do(func() { p.first <- p.hub.SubCount() })
	p.ResponseRecorder.Flush()
}

func TestEvents_SubscribedBeforeConnected(t *testing.T) {
	f := newAdminFixture(t)
	hub := f.router.deps.Events
	probe := &flushProbe{ResponseRecorder: httptest.NewRecorder(), hub: hub, first: make(chan int, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/events?token="+f.bearer+"&topics=note", nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.router.ServeHTTP(probe, req)
	}()
	select {
	case n := <-probe.first:
		if n != 1 {
			t.Errorf("the stream said connected with %d subscriptions: an event published then was lost", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the stream never flushed")
	}
	cancel()
	<-done
}

// openStream opens the stream as the bearer with the query, past its
// ": connected" frame.
func openStream(t *testing.T, srv *httptest.Server, bearer, query string) *bufio.Reader {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/events?token="+bearer+"&"+query, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", res.StatusCode)
	}
	reader := bufio.NewReader(res.Body)
	if frame := readSSEFrame(t, reader, 2*time.Second); !strings.HasPrefix(frame, ": connected") {
		t.Fatalf("first frame %q", frame)
	}
	return reader
}

func TestEvents_SinceReplaysWhatTheStreamMissed(t *testing.T) {
	srv, f := startEventsServer(t)
	hub := f.router.deps.Events
	cursor := hub.Seq()
	hub.Publish(events.TopicTree, map[string]string{"action": "create", "path": "p/a.md"})
	hub.Publish(events.TopicJob, map[string]string{"action": "start", "project": "p"}) // a topic it did not ask for
	hub.Publish(events.TopicNote, map[string]string{"action": "update", "path": "p/b.md"})

	reader := openStream(t, srv, f.bearer, "topics=tree,note&since="+strconv.FormatUint(cursor, 10))
	first := readSSEFrame(t, reader, 2*time.Second)
	if !strings.Contains(first, "event: tree") || !strings.Contains(first, "p/a.md") || !strings.Contains(first, "id: "+strconv.FormatUint(cursor+1, 10)) {
		t.Fatalf("first frame %q, want the tree event %d", first, cursor+1)
	}
	second := readSSEFrame(t, reader, 2*time.Second)
	if !strings.Contains(second, "event: note") || !strings.Contains(second, "p/b.md") {
		t.Fatalf("second frame %q, want the note event", second)
	}
	// Then the live events, none of the replayed ones again.
	hub.Publish(events.TopicNote, map[string]string{"action": "update", "path": "p/c.md"})
	if live := readSSEFrame(t, reader, 2*time.Second); !strings.Contains(live, "p/c.md") {
		t.Fatalf("live frame %q, want p/c.md", live)
	}
}

// Without since nothing is replayed, as before.
func TestEvents_NoSinceNoReplay(t *testing.T) {
	srv, f := startEventsServer(t)
	hub := f.router.deps.Events
	hub.Publish(events.TopicNote, map[string]string{"action": "update", "path": "p/old.md"})
	reader := openStream(t, srv, f.bearer, "topics=note")
	waitSubscribers(t, hub, 1)
	hub.Publish(events.TopicNote, map[string]string{"action": "update", "path": "p/new.md"})
	if frame := readSSEFrame(t, reader, 2*time.Second); !strings.Contains(frame, "p/new.md") {
		t.Fatalf("frame %q, want the live p/new.md only", frame)
	}
}

// A replayed event goes to who may see it, as a live one (BUG-054).
func TestEvents_SinceReplaysOnlyWhatTheReaderMaySee(t *testing.T) {
	srv, f := startEventsServer(t)
	f.seedNote(t, "Open/y.md", "# y")
	f.seedNote(t, "Secret/x.md", "# x")
	if err := f.projects.Set("Open", projects.Flags{Visibility: projects.VisibilityPublic}); err != nil {
		t.Fatal(err)
	}
	guest, err := f.webauth.AddUser("g1", "guest-pass-1234", webauth.RoleGuest)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.webauth.SetRestricted(guest.ID, false); err != nil {
		t.Fatal(err)
	}
	bearer, _, err := f.spaTokens.Create(guest.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	hub := f.router.deps.Events
	cursor := hub.Seq()
	hub.Publish(events.TopicNote, map[string]string{"action": "create", "path": "Secret/x.md"})
	hub.Publish(events.TopicNote, map[string]string{"action": "create", "path": "Open/y.md"})

	reader := openStream(t, srv, bearer, "topics=note&since="+strconv.FormatUint(cursor, 10))
	frame := readSSEFrame(t, reader, 2*time.Second)
	if strings.Contains(frame, "Secret") || !strings.Contains(frame, "Open/y.md") {
		t.Fatalf("frame %q, want Open/y.md and nothing of Secret", frame)
	}
}

// A cursor the hub no longer reaches back to, or one of another run of the
// server: the stream says resync, and the page reads again what it shows.
func TestEvents_SinceTooOldSaysResync(t *testing.T) {
	srv, f := startEventsServer(t)
	hub := f.router.deps.Events
	cursor := hub.Seq()
	for i := 0; i < 300; i++ { // past the hub's 256
		hub.Publish(events.TopicNote, map[string]string{"action": "update", "path": "p/a.md"})
	}
	for _, since := range []uint64{cursor, hub.Seq() + 10} {
		reader := openStream(t, srv, f.bearer, "topics=note&since="+strconv.FormatUint(since, 10))
		if frame := readSSEFrame(t, reader, 2*time.Second); !strings.Contains(frame, "event: resync") {
			t.Errorf("since %d: frame %q, want a resync", since, frame)
		}
	}
}

// Every answer to a session carries the number of the hub's last event when
// it was made; an answer to nobody, none.
func TestAPI_AnswersCarryTheEventsSeq(t *testing.T) {
	f := newAdminFixture(t)
	hub := f.router.deps.Events
	hub.Publish(events.TopicNote, map[string]string{"action": "update", "path": "p/a.md"})
	get := func(path string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+f.bearer)
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		return w
	}
	want := strconv.FormatUint(hub.Seq(), 10)
	if got := get("/api/v1/me", true).Header().Get("X-Events-Seq"); got != want {
		t.Errorf("X-Events-Seq=%q, want %q", got, want)
	}
	if got := get("/api/v1/version", false).Header().Get("X-Events-Seq"); got != "" {
		t.Errorf("an answer to nobody carries X-Events-Seq=%q", got)
	}
}

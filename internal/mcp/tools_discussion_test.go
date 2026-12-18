package mcp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/server/events"
)

const testDiscussion = "---\ntitle: rag\ntype: discussion\n---\n\n# Il RAG in due\n\n```discussion\nteam: squadra\ntopic: Come dividere il RAG\n```\n"

// seedDiscussion creates the team p/squadra (capo, its coordinator, and
// dev) and the discussion p/discussioni/rag.md.
func seedDiscussion(t *testing.T, s *Server, ctx context.Context) string {
	t.Helper()
	team := strings.Replace(testFleetTeam, "```team\n", "```team\napprovers: [alice]\n", 1)
	for rel, body := range map[string]string{"p/squadra.md": team, "p/discussioni/rag.md": testDiscussion} {
		if res, _ := s.handleCreate(ctx, call(map[string]any{"path": rel, "content": body})); res.IsError {
			t.Fatalf("seed %s: %s", rel, expectError(t, res))
		}
	}
	return "p/discussioni/rag.md"
}

func discussionCall(t *testing.T, s *Server, ctx context.Context, args map[string]any) discussion.Page {
	t.Helper()
	res, err := s.handleDiscussion(ctx, call(args))
	if err != nil {
		t.Fatal(err)
	}
	var page discussion.Page
	decodeResult(t, res, &page)
	return page
}

func discussionPost(t *testing.T, s *Server, ctx context.Context, rel, as, text string) discussion.Message {
	t.Helper()
	res, err := s.handleDiscussion(ctx, call(map[string]any{"path": rel, "action": "post", "as": as, "text": text}))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Message discussion.Message `json:"message"`
	}
	decodeResult(t, res, &out)
	return out.Message
}

// Two roles speak in a discussion: each message in the note of the day,
// with its author, the token beside it and the mentions it makes; a read
// from a message's id gives the ones after it.
func TestDiscussion_PostAndRead(t *testing.T) {
	s, _, dir := newTestServer(t)
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	page := discussionCall(t, s, ctx, map[string]any{"path": rel})
	if page.Topic != "Come dividere il RAG" || page.Status != discussion.StatusOpen || page.Chair != "capo" ||
		page.Roles["capo"] != discussion.LevelChair || page.Roles["dev"] != discussion.LevelMember || len(page.Messages) != 0 {
		t.Fatalf("page = %+v", page)
	}
	first := discussionPost(t, s, ctx, rel, "dev", "Propongo due archivi, @capo: che ne dici? Chiedo anche ad @alice.")
	if first.Author != "dev" || first.Level != discussion.LevelMember || first.By == "" || !slices.Equal(first.To, []string{"capo", "alice"}) {
		t.Errorf("first = %+v", first)
	}
	second := discussionPost(t, s, ctx, rel, "capo", "Sì, @dev: scrivi il piano.")
	day := discussion.DayPath("p/discussioni/rag", first.At)
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(day)))
	if err != nil || !strings.Contains(string(raw), "type: discussion-day") || !strings.Contains(string(raw), "**capo** ·") {
		t.Fatalf("the day's note: %v\n%s", err, raw)
	}
	page = discussionCall(t, s, ctx, map[string]any{"path": rel})
	if len(page.Messages) != 2 || page.Messages[0].ID != first.ID || page.Next != second.ID {
		t.Fatalf("read = %+v", page)
	}
	page = discussionCall(t, s, ctx, map[string]any{"path": rel, "since": first.ID})
	if len(page.Messages) != 1 || page.Messages[0].Text != "Sì, @dev: scrivi il piano." {
		t.Errorf("since the first = %+v", page.Messages)
	}
	page = discussionCall(t, s, ctx, map[string]any{"path": rel, "limit": 1})
	if len(page.Messages) != 1 || page.Messages[0].ID != second.ID || !page.More {
		t.Errorf("the last one = %+v", page)
	}
}

// A wait returns as soon as a message comes, and with none at its end.
func TestDiscussion_Wait(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.SetEvents(events.New(events.HubOptions{}))
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	first := discussionPost(t, s, ctx, rel, "dev", "uno")
	start := time.Now()
	page := discussionCall(t, s, ctx, map[string]any{"path": rel, "action": "wait", "since": first.ID, "timeout_s": 1})
	if len(page.Messages) != 0 || page.Next != first.ID || time.Since(start) < 900*time.Millisecond {
		t.Errorf("a wait with nothing new = %+v after %s", page, time.Since(start))
	}
	got := make(chan discussion.Page, 1)
	go func() {
		got <- discussionCall(t, s, ctx, map[string]any{"path": rel, "action": "wait", "since": first.ID, "timeout_s": 20})
	}()
	time.Sleep(200 * time.Millisecond)
	discussionPost(t, s, ctx, rel, "capo", "due")
	select {
	case page := <-got:
		if len(page.Messages) != 1 || page.Messages[0].Text != "due" {
			t.Errorf("the wait = %+v", page)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait did not return on a message")
	}
}

// The levels: a role pauses nothing, the chair does; in a pause the roles
// are silent and the people speak; a closed discussion takes nobody's.
func TestDiscussion_StatusAndLevels(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	status := func(as, st string) string {
		res, _ := s.handleDiscussion(ctx, call(map[string]any{"path": rel, "action": "status", "as": as, "status": st}))
		if res.IsError {
			return expectError(t, res)
		}
		return ""
	}
	if msg := status("dev", "paused"); !strings.Contains(msg, "only the chair") {
		t.Errorf("dev pauses: %q", msg)
	}
	if msg := status("capo", "paused"); msg != "" {
		t.Fatalf("capo pauses: %q", msg)
	}
	if page := discussionCall(t, s, ctx, map[string]any{"path": rel}); page.Status != discussion.StatusPaused {
		t.Errorf("status = %q", page.Status)
	}
	res, _ := s.handleDiscussion(ctx, call(map[string]any{"path": rel, "action": "post", "as": "dev", "text": "posso?"}))
	if msg := expectError(t, res); !strings.Contains(msg, "paused") {
		t.Errorf("dev in a pause: %q", msg)
	}
	if _, _, err := s.DiscussionPost(ctx, "bob", false, rel, "Una persona parla anche in pausa.", "", "high"); err != nil {
		t.Errorf("a person in a pause: %v", err)
	}
	if err := s.DiscussionStatus(ctx, "bob", false, rel, "closed"); err == nil {
		t.Error("bob, at 50, closes the discussion")
	}
	if err := s.DiscussionStatus(ctx, "alice", false, rel, "closed"); err != nil {
		t.Errorf("alice, an approver, closes: %v", err)
	}
	if _, _, err := s.DiscussionPost(ctx, "alice", false, rel, "ancora", "", ""); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("a post in a closed discussion: %v", err)
	}
	page, err := s.DiscussionRead(ctx, "alice", false, rel, "", 0)
	if err != nil || page.You == nil || page.You.Level != discussion.LevelOwner || len(page.Messages) != 1 || page.Messages[0].Priority != "high" ||
		!page.Messages[0].Person || page.Messages[0].Author != "bob" {
		t.Errorf("alice reads: %+v %v", page, err)
	}
}

func TestDiscussion_Refusals(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	for want, args := range map[string]map[string]any{
		"as: the role you speak as":      {"path": rel, "action": "post", "text": "x"},
		`as "ghost": no role`:            {"path": rel, "action": "post", "as": "ghost", "text": "x"},
		"text: the message is empty":     {"path": rel, "action": "post", "as": "dev", "text": "  "},
		"priority: low, normal or high":  {"path": rel, "action": "post", "as": "dev", "text": "x", "priority": "urgent"},
		"reply_to":                       {"path": rel, "action": "post", "as": "dev", "text": "x", "reply_to": "nope"},
		`since "x"`:                      {"path": rel, "since": "x"},
		`action "shout"`:                 {"path": rel, "action": "shout"},
		"is no discussion":               {"path": "p/squadra.md"},
		"status: open, paused or closed": {"path": rel, "action": "status", "as": "capo", "status": "gone"},
	} {
		res, _ := s.handleDiscussion(ctx, call(args))
		if msg := expectError(t, res); !strings.Contains(msg, want) {
			t.Errorf("%v: %q, want %q", args, msg, want)
		}
	}
}

// A discussion whose block names a role the team has not is saved with a
// notice that says so.
func TestDiscussion_WriteNotice(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	seedDiscussion(t, s, ctx)
	res, err := callNotesMiddleware(s.handleCreate)(ctx, call(map[string]any{"path": "p/d2.md",
		"content": "---\ntype: discussion\n---\n\n```discussion\nteam: squadra\nparticipants: [dev, ghost]\n```\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(t, res); !strings.Contains(text, "ghost is no role of p/squadra.md") {
		t.Errorf("no notice: %s", text)
	}
}

// A discussion of people alone takes the messages of people and reads its
// topic from the note's title; a token writes nothing in it.
func TestDiscussion_People(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	if res, _ := s.handleCreate(ctx, call(map[string]any{"path": "p/caffe.md",
		"content": "---\ntitle: La macchina del caffè\ntype: discussion\n---\n\n```discussion\nmoderators: [anna]\n```\n"})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	if _, _, err := s.DiscussionPost(ctx, "bob", false, "p/caffe.md", "Si è rotta di nuovo.", "", ""); err != nil {
		t.Fatal(err)
	}
	m, wake, err := s.DiscussionPost(ctx, "carla", false, "p/caffe.md", "@bob ho chiamato il tecnico, @anna lo sa.", "", "")
	if err != nil || !slices.Equal(m.To, []string{"bob", "anna"}) || len(wake.(DiscussionWake).Woke) != 0 {
		t.Fatalf("carla: %+v %+v %v", m, wake, err)
	}
	if err := s.DiscussionStatus(ctx, "bob", false, "p/caffe.md", "closed"); err == nil {
		t.Error("bob closes")
	}
	if err := s.DiscussionStatus(ctx, "anna", false, "p/caffe.md", "paused"); err != nil {
		t.Errorf("anna, a moderator: %v", err)
	}
	page, _ := s.DiscussionRead(ctx, "anna", false, "p/caffe.md", "", 0)
	if page.Topic != "La macchina del caffè" || page.You.Level != discussion.LevelOwner || !slices.Equal(page.People, []string{"bob", "carla"}) {
		t.Errorf("page %+v", page)
	}
	res, _ := s.handleDiscussion(ctx, call(map[string]any{"path": "p/caffe.md", "action": "post", "as": "dev", "text": "x"}))
	if msg := expectError(t, res); !strings.Contains(msg, "without a team") {
		t.Errorf("a token: %q", msg)
	}
}

package mcp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/server/events"
	"github.com/gosidian/gosidian/internal/webauth"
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

// A token an account owns speaks as that account: by default in a
// discussion without a team, and with as its name in a team's, beside the
// roles; the token is stamped beside the person, and an owner speaks at
// 100. A run's token and one no account owns speak as roles only. A
// person's wait for itself ends on a message that mentions them.
func TestDiscussion_TokenSpeaksAsItsAccount(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.SetEvents(events.New(events.HubOptions{}))
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	if res, _ := s.handleCreate(ctx, call(map[string]any{"path": "p/caffe.md",
		"content": "---\ntitle: La macchina del caffè\ntype: discussion\n---\n\n```discussion\nmoderators: [anna]\n```\n"})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	s.SetAccounts(func() []Account {
		return []Account{
			{Name: "carol", Principal: authz.Principal{UserID: "u-carol", Role: webauth.RoleMember}},
			{Name: "olga", Principal: authz.Principal{UserID: "u-olga", Role: webauth.RoleOwner}},
		}
	})
	owned := func(id, owner, kind string) context.Context {
		tok := projectToken(id, owner+"-cli")
		tok.OwnerUserID, tok.Kind = "u-"+owner, kind
		return ctxWithToken(tok)
	}
	carol, olga := owned("t1", "carol", ""), owned("t2", "olga", auth.KindOAuth)
	post := func(ctx context.Context, rel, as, text string) (discussion.Message, string) {
		t.Helper()
		res, err := s.handleDiscussion(ctx, call(map[string]any{"path": rel, "action": "post", "as": as, "text": text}))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			return discussion.Message{}, expectError(t, res)
		}
		var out struct {
			Message discussion.Message `json:"message"`
		}
		decodeResult(t, res, &out)
		return out.Message, ""
	}
	if m, msg := post(carol, "p/caffe.md", "", "Il tecnico viene domani."); msg != "" || m.Author != "carol" || !m.Person || m.By != "carol-cli@t1" || m.Level != discussion.LevelMember {
		t.Errorf("carol without a team: %+v %q", m, msg)
	}
	if _, msg := post(carol, "p/caffe.md", "dev", "x"); !strings.Contains(msg, "has no roles") {
		t.Errorf("a role without a team: %q", msg)
	}
	if _, msg := post(carol, rel, "", "x"); !strings.Contains(msg, "or your token's account carol") {
		t.Errorf("no as with a team: %q", msg)
	}
	if m, msg := post(carol, rel, "carol", "Io preferisco un archivio solo."); msg != "" || m.Author != "carol" || !m.Person || m.By != "carol-cli@t1" {
		t.Errorf("carol as herself: %+v %q", m, msg)
	}
	if m, _ := post(carol, rel, "dev", "Come dev."); m.Author != "dev" || m.Person {
		t.Errorf("carol's token as a role: %+v", m)
	}
	if m, msg := post(olga, rel, "olga", "Va bene, @carol."); msg != "" || m.Level != discussion.LevelOwner || !slices.Equal(m.To, []string{"carol"}) {
		t.Errorf("olga, an owner: %+v %q", m, msg)
	}
	if res, _ := s.handleDiscussion(olga, call(map[string]any{"path": rel, "action": "status", "as": "olga", "status": "paused"})); res.IsError {
		t.Errorf("olga pauses: %s", expectError(t, res))
	}
	for name, c := range map[string]context.Context{"a run's": owned("t3", "carol", auth.KindRun), "the CLI's": ctxWithToken(projectToken("t4", "cli"))} {
		if _, msg := post(c, "p/caffe.md", "", "x"); !strings.Contains(msg, "belongs to no account, or is a run's") {
			t.Errorf("%s token: %q", name, msg)
		}
	}
	// carol waits for herself: bob's mention ends it.
	page := discussionCall(t, s, carol, map[string]any{"path": "p/caffe.md", "limit": 1})
	done := make(chan discussion.Page, 1)
	go func() {
		done <- discussionCall(t, s, carol, map[string]any{"path": "p/caffe.md", "action": "wait", "for": "carol", "since": page.Next, "timeout_s": 10})
	}()
	time.Sleep(200 * time.Millisecond)
	if _, _, err := s.DiscussionPost(ctx, "bob", false, "p/caffe.md", "Nessuno la usa oggi.", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.DiscussionPost(ctx, "bob", false, "p/caffe.md", "@carol a che ora viene?", "", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if len(got.Messages) == 0 || !slices.Contains(got.Messages[len(got.Messages)-1].To, "carol") || len(got.Listening) != 0 {
			t.Errorf("carol's wait: %+v", got)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("carol's wait did not end")
	}
	res, _ := s.handleDiscussion(carol, call(map[string]any{"path": "p/caffe.md", "action": "wait", "for": "olga", "timeout_s": 1}))
	if msg := expectError(t, res); !strings.Contains(msg, "nor your token's account") {
		t.Errorf("a wait for another: %q", msg)
	}
}

// The messages of a day are in the order of their ids, which is what a
// reader's cursor follows, also when many write at once or the clock went
// back: else one of them would never be read.
func TestDiscussion_IdsFollowTheNote(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 8 {
				if _, _, err := s.DiscussionPost(ctx, "alice", false, rel, "ciao", "", ""); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	page := discussionCall(t, s, ctx, map[string]any{"path": rel, "limit": 200})
	if len(page.Messages) != 32 || !slices.IsSortedFunc(page.Messages, func(a, b discussion.Message) int { return strings.Compare(a.ID, b.ID) }) {
		t.Fatalf("%d messages, in the order %+v", len(page.Messages), page.Messages)
	}
	// The hour the clock repeats: the last message is an hour ahead.
	d, err := s.loadDiscussion(rel)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	day := discussion.DayPath(d.spec.Messages.Folder, now)
	ahead := discussion.Message{ID: now.Format("20060102") + "-235959.000-ffff", At: now, Author: "alice", Person: true, Text: "prima"}
	note, err := s.vault.Load(day)
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := s.handleUpdate(ctx, call(map[string]any{"path": day, "content": string(note.Content) + string(discussion.Render(ahead))})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	m := discussionPost(t, s, ctx, rel, "dev", "dopo")
	page = discussionCall(t, s, ctx, map[string]any{"path": rel, "since": ahead.ID})
	if len(page.Messages) != 1 || page.Messages[0].ID != m.ID {
		t.Fatalf("after %s: %+v, want %s", ahead.ID, page.Messages, m.ID)
	}
}

// A mention past the first page ends a resident's wait: it reads on.
func TestDiscussion_WaitReadsPastAPage(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.SetEvents(events.New(events.HubOptions{}))
	ctx := context.Background()
	rel := seedDiscussion(t, s, ctx)
	d, err := s.loadDiscussion(rel)
	if err != nil {
		t.Fatal(err)
	}
	first := discussionPost(t, s, ctx, rel, "dev", "uno")
	for _, text := range []string{"due", "tre", "@capo?"} {
		discussionPost(t, s, ctx, rel, "dev", text)
	}
	start := time.Now()
	page, err := s.waitDiscussion(ctx, d, "capo", first.ID, 1, 20*time.Second)
	if err != nil || !page.More || time.Since(start) > 10*time.Second {
		t.Errorf("%+v, %v after %s", page, err, time.Since(start))
	}
}

// The days past keep go to the trash; a note of the folder with a day's
// name that holds no messages, as a journal's, stays.
func TestDiscussion_KeepLeavesOtherNotes(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	old := time.Now().AddDate(0, 0, -30)
	for rel, body := range map[string]string{
		"p/diario/rag.md":                   "---\ntype: discussion\n---\n\n```discussion\ntopic: x\nmessages: {folder: diario, keep: 2d}\n```\n",
		"p/diario/2020-01-02.md":            "---\ntitle: Diario\n---\n\nUna giornata.\n",
		discussion.DayPath("p/diario", old): string(discussion.NewDay("p/diario/rag.md", old)),
	} {
		if res, _ := s.handleCreate(ctx, call(map[string]any{"path": rel, "content": body})); res.IsError {
			t.Fatal(expectError(t, res))
		}
	}
	if _, _, err := s.DiscussionPost(ctx, "alice", false, "p/diario/rag.md", "ciao", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.vault.Load(discussion.DayPath("p/diario", old)); err == nil {
		t.Error("the old day of the discussion stayed")
	}
	if _, err := s.vault.Load("p/diario/2020-01-02.md"); err != nil {
		t.Errorf("the journal's note: %v", err)
	}
}

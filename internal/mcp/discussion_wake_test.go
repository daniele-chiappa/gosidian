package mcp

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/server/events"
)

const wakeTeam = "---\ntitle: squadra\ntype: team\n---\n\n```team\ncoordinator: capo\napprovers: [alice]\nroles:\n" +
	"  capo:\n    run: fake.run\n    delegates_to: [dev]\n  dev:\n    run: fake.run\n  knowledge:\n    run: fake.run\n```\n"

const wakePipeline = "---\ntitle: Discuss\ntype: pipeline\n---\n\n```pipeline\ntrigger: {on: discussion, team: squadra}\nnodes:\n  - {id: reply, use: discussion.reply}\n```\n"

// fakeAgent answers for the roles as a woken agent would, and keeps the
// prompts it was given.
type fakeAgent struct {
	mu      sync.Mutex
	prompts map[string][]string
	answer  func(role string) string
}

func (f *fakeAgent) Run(_ context.Context, _ *pipeline.Env, with map[string]any) (any, error) {
	prompt, _ := with["prompt"].(string)
	role := ""
	if _, after, ok := strings.Cut(prompt, `You are the role "`); ok {
		role, _, _ = strings.Cut(after, `"`)
	}
	f.mu.Lock()
	f.prompts[role] = append(f.prompts[role], prompt)
	f.mu.Unlock()
	return map[string]any{"text": f.answer(role), "cost": 0.01}, nil
}

func (f *fakeAgent) promptsOf(role string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.prompts[role]...)
}

func wakeServer(t *testing.T, block string, answer func(role string) string) (*Server, *fakeAgent) {
	t.Helper()
	s, e := pipelineServer(t)
	agent := &fakeAgent{prompts: map[string][]string{}, answer: answer}
	e.Types().Register("fake.run", agent)
	ctx := context.Background()
	for path, content := range map[string]string{
		"p/squadra.md":           wakeTeam,
		"p/pipelines/discuss.md": wakePipeline,
		"p/rag.md":               "---\ntitle: rag\ntype: discussion\n---\n\n```discussion\nteam: squadra\ntopic: Il RAG in due\n" + block + "```\n",
	} {
		if res, err := s.handleCreate(ctx, call(map[string]any{"path": path, "content": content})); err != nil || res.IsError {
			t.Fatalf("create %s: %v %+v", path, err, res)
		}
	}
	return s, agent
}

func waitDiscussionFor(t *testing.T, s *Server, ok func(discussion.Page) bool) discussion.Page {
	t.Helper()
	var page discussion.Page
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		page, _ = s.DiscussionRead(context.Background(), "alice", false, "p/rag.md", "", 0)
		if ok(page) {
			return page
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the discussion did not get there: %+v", page)
	return page
}

// A person calls dev; dev answers and calls the chair, which calls dev
// back: the agents answer one another through the pipeline, each given
// what it has not seen, until the agents' turns in a row reach max_turns
// and the server pauses the discussion and says why.
func TestDiscussion_WakeChainAndMaxTurns(t *testing.T) {
	s, agent := wakeServer(t, "limits: {max_turns: 3, cooldown: 0s}\n", func(role string) string {
		if role == "dev" {
			return "Ecco il piano. @capo che ne pensi?"
		}
		return "Bene, @dev: vai avanti."
	})
	ctx := context.Background()
	first, wake, err := s.DiscussionPost(ctx, "bob", false, "p/rag.md", "Ciao @dev, proponi un piano.", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if w := wake.(DiscussionWake); len(w.Woke) != 1 || w.Woke[0] != "dev" {
		t.Fatalf("woke %+v", w)
	}
	page := waitDiscussionFor(t, s, func(p discussion.Page) bool { return p.Status == discussion.StatusPaused })
	var authors []string
	for _, m := range page.Messages {
		authors = append(authors, m.Author)
	}
	if strings.Join(authors, ",") != "bob,dev,capo,dev,gosidian" || !page.Messages[4].System || !strings.Contains(page.Messages[4].Text, "max_turns") {
		t.Fatalf("messages: %v\n%+v", authors, page.Messages)
	}
	if m := page.Messages[1]; m.Re != first.ID || !strings.HasPrefix(m.By, "run:") || m.Level != discussion.LevelMember {
		t.Errorf("dev's answer = %+v", m)
	}
	// dev's second call: what it had not seen, the chair's message, and
	// the one that answered, its own, from earlier; not the person's first.
	prompts := agent.promptsOf("dev")
	if len(prompts) != 2 {
		t.Fatalf("dev was woken %d times", len(prompts))
	}
	if !strings.Contains(prompts[0], "Ciao @dev, proponi un piano.") || !strings.Contains(prompts[0], "A mention (@name) of one of these roles wakes its agent: capo.") {
		t.Errorf("the first prompt:\n%s", prompts[0])
	}
	if strings.Contains(prompts[1], "Ciao @dev") || !strings.Contains(prompts[1], "Bene, @dev: vai avanti.") || !strings.Contains(prompts[1], "The message it answers, from earlier") {
		t.Errorf("the second prompt:\n%s", prompts[1])
	}
	if len(agent.promptsOf("capo")) != 1 || len(agent.promptsOf("knowledge")) != 0 {
		t.Errorf("capo %d, knowledge %d", len(agent.promptsOf("capo")), len(agent.promptsOf("knowledge")))
	}
	// Paused, an agent's message wakes nobody; a person's opens it again.
	if err := s.DiscussionStatus(ctx, "alice", false, "p/rag.md", "open"); err != nil {
		t.Fatal(err)
	}
	if _, wake, _ := s.DiscussionPost(ctx, "alice", false, "p/rag.md", "@capo chiudi tu.", "", ""); len(wake.(DiscussionWake).Woke) != 1 {
		t.Errorf("after the pause: %+v", wake)
	}
}

// An agent that has nothing to add writes nothing; a role past its
// messages of the day is not woken, and the answer says why.
func TestDiscussion_NoReplyAndPerAgent(t *testing.T) {
	s, agent := wakeServer(t, "limits: {per_agent: 1, cooldown: 0s}\n", func(role string) string {
		if role == "knowledge" {
			return "NO REPLY"
		}
		return "Fatto."
	})
	ctx := context.Background()
	_, wake, _ := s.DiscussionPost(ctx, "bob", false, "p/rag.md", "@knowledge e @dev?", "", "")
	if w := wake.(DiscussionWake); len(w.Woke) != 2 {
		t.Fatalf("woke %+v", w)
	}
	waitDiscussionFor(t, s, func(p discussion.Page) bool { return len(p.Messages) == 2 && len(agent.promptsOf("knowledge")) == 1 })
	time.Sleep(200 * time.Millisecond)
	page, _ := s.DiscussionRead(ctx, "bob", false, "p/rag.md", "", 0)
	if len(page.Messages) != 2 || page.Messages[1].Author != "dev" {
		t.Fatalf("messages %+v", page.Messages)
	}
	_, wake, _ = s.DiscussionPost(ctx, "bob", false, "p/rag.md", "@dev ancora?", "", "")
	if w := wake.(DiscussionWake); len(w.Woke) != 0 || !strings.Contains(w.Held["dev"], "per_agent") {
		t.Errorf("held %+v", w)
	}
}

// A woken role within its cooldown runs later: its steps wait.
func TestDiscussion_Cooldown(t *testing.T) {
	s, _ := wakeServer(t, "limits: {cooldown: 1h}\n", func(string) string { return "ok" })
	ctx := context.Background()
	s.DiscussionPost(ctx, "bob", false, "p/rag.md", "@dev uno", "", "")
	waitDiscussionFor(t, s, func(p discussion.Page) bool { return len(p.Messages) == 2 })
	_, wake, _ := s.DiscussionPost(ctx, "bob", false, "p/rag.md", "@dev due", "", "")
	if w := wake.(DiscussionWake); len(w.Woke) != 1 {
		t.Fatalf("woke %+v", w)
	}
	time.Sleep(500 * time.Millisecond)
	if page, _ := s.DiscussionRead(ctx, "bob", false, "p/rag.md", "", 0); len(page.Messages) != 3 {
		t.Errorf("the second answer came within the cooldown: %d messages", len(page.Messages))
	}
}

// A resident role listens itself: its wait ends on a message that
// mentions it, not on another, and the page says when it last listened.
func TestDiscussion_ResidentWait(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.SetEvents(events.New(events.HubOptions{}))
	ctx := context.Background()
	for path, content := range map[string]string{
		"p/squadra.md": wakeTeam,
		"p/rag.md":     "---\ntitle: rag\ntype: discussion\n---\n\n```discussion\nteam: squadra\nresident: [knowledge]\n```\n",
	} {
		if res, _ := s.handleCreate(ctx, call(map[string]any{"path": path, "content": content})); res.IsError {
			t.Fatalf("create %s: %s", path, expectError(t, res))
		}
	}
	first := discussionPost(t, s, ctx, "p/rag.md", "dev", "inizio")
	got := make(chan discussion.Page, 1)
	go func() {
		got <- discussionCall(t, s, ctx, map[string]any{"path": "p/rag.md", "action": "wait", "for": "knowledge", "since": first.ID, "timeout_s": 20})
	}()
	time.Sleep(200 * time.Millisecond)
	discussionPost(t, s, ctx, "p/rag.md", "dev", "@capo una cosa")
	select {
	case p := <-got:
		t.Fatalf("the wait ended on a message for capo: %+v", p)
	case <-time.After(300 * time.Millisecond):
	}
	if page := discussionCall(t, s, ctx, map[string]any{"path": "p/rag.md"}); page.Listening["knowledge"].IsZero() {
		t.Errorf("knowledge does not listen: %+v", page.Listening)
	}
	discussionPost(t, s, ctx, "p/rag.md", "capo", "@knowledge cerca le fonti")
	select {
	case p := <-got:
		if len(p.Messages) != 2 || p.Messages[1].Text != "@knowledge cerca le fonti" {
			t.Errorf("the wait = %+v", p.Messages)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the resident's wait did not end on its mention")
	}
	res, _ := s.handleDiscussion(ctx, call(map[string]any{"path": "p/rag.md", "action": "wait", "for": "dev"}))
	if msg := expectError(t, res); !strings.Contains(msg, "no resident role") {
		t.Errorf("for dev: %q", msg)
	}
}

// From the conversation to the work: a person's /task creates the team's
// task for the role, says so in the discussion and does not wake the role
// in it too; a role gives tasks only to those it delegates to; the chair
// decides and closes with a summary.
func TestDiscussion_Commands(t *testing.T) {
	s, agent := wakeServer(t, "limits: {cooldown: 0s}\n", func(string) string { return "ok" })
	ctx := context.Background()
	_, wake, err := s.DiscussionPost(ctx, "bob", false, "p/rag.md", "/task @dev Scrivere il piano\n\nDue archivi, con le date.", "", "")
	if err != nil {
		t.Fatal(err)
	}
	w := wake.(DiscussionWake)
	if w.Command == nil || w.Command.Task == "" || w.Command.Error != "" || len(w.Woke) != 0 {
		t.Fatalf("the task: %+v", w)
	}
	task, _, err := s.fleetRead(w.Command.Task)
	if err != nil || task.Assignee != "dev" || task.Team != "p/squadra.md" || task.Title != "Scrivere il piano" {
		t.Fatalf("task %+v %v", task, err)
	}
	page, _ := s.DiscussionRead(ctx, "bob", false, "p/rag.md", "", 0)
	if len(page.Messages) != 2 || !page.Messages[1].System || !strings.Contains(page.Messages[1].Text, w.Command.Task[:len(w.Command.Task)-3]) {
		t.Fatalf("messages %+v", page.Messages)
	}
	time.Sleep(200 * time.Millisecond)
	if len(agent.promptsOf("dev")) != 0 {
		t.Error("the task's role was woken in the discussion too")
	}
	// dev gives no task to capo; dev does not decide.
	for text, want := range map[string]string{"/task @capo Rivedere": "does not give tasks to capo", "/decide Basta": "only the chair"} {
		res, _ := s.handleDiscussion(ctx, call(map[string]any{"path": "p/rag.md", "action": "post", "as": "dev", "text": text}))
		if msg := expectError(t, res); !strings.Contains(msg, want) {
			t.Errorf("%q: %q", text, msg)
		}
	}
	res, _ := s.handleDiscussion(ctx, call(map[string]any{"path": "p/rag.md", "action": "post", "as": "capo", "text": "/decide Due archivi, uno per manuale."}))
	resultText(t, res)
	if _, _, err := s.DiscussionPost(ctx, "alice", false, "p/rag.md", "/close Deciso: due archivi.", "", ""); err != nil {
		t.Fatal(err)
	}
	note := readNote(t, s, "p/rag.md")
	if !strings.Contains(note, "## Decisions\n\n- ") || !strings.Contains(note, "Due archivi, uno per manuale. (capo)") ||
		!strings.Contains(note, "## Summary\n\nDeciso: due archivi.\n") || !strings.Contains(note, "status: closed") {
		t.Errorf("the note:\n%s", note)
	}
}

func readNote(t *testing.T, s *Server, rel string) string {
	t.Helper()
	n, err := s.vault.Load(rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(n.Content)
}

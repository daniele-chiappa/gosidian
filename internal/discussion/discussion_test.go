package discussion

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/fleet"
)

func team() fleet.Team {
	return fleet.Team{Path: "p/squadra.md", Coordinator: "capo", Approvers: []string{"alice"},
		Roles: []fleet.Role{{Name: "capo", DelegatesTo: []string{"dev"}}, {Name: "dev"}, {Name: "knowledge"}, {Name: "reviewer"}}}
}

func TestParse_Defaults(t *testing.T) {
	s, problems := Parse("team: \"[[squadra]]\"\ntopic: Il RAG in due\n", "p/discussioni/rag.md")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if s.Team != "p/squadra.md" || s.Topic != "Il RAG in due" || s.Wake != WakeMention {
		t.Errorf("spec = %+v", s)
	}
	if s.Messages.Folder != "p/discussioni/rag" || s.Messages.Keep != 0 {
		t.Errorf("messages = %+v", s.Messages)
	}
	if s.Limits != (Limits{MaxTurns: DefaultMaxTurns, PerAgent: DefaultPerAgent, Cooldown: DefaultCooldown}) {
		t.Errorf("limits = %+v", s.Limits)
	}
	s, problems = Parse("team: \"[[p/squadre/rag|la squadra]]\"\nmessages: {folder: chat/rag, keep: 30d}\nlimits: {max_turns: 4, cooldown: 2m, day_usd: 1.5}\nwake: chair\n", "p/rag.md")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if s.Team != "p/squadre/rag.md" || s.Messages.Folder != "p/chat/rag" || s.Messages.Keep != 30*24*time.Hour ||
		s.Limits.MaxTurns != 4 || s.Limits.Cooldown != 2*time.Minute || s.Limits.DayUSD != 1.5 || s.Wake != WakeChair {
		t.Errorf("spec = %+v", s)
	}
}

func TestParse_Problems(t *testing.T) {
	for src, want := range map[string]string{
		"topic: x\nchair: capo\n":                          "chair: roles of a team",
		"team: \"[[q/squadra]]\"\n":                        "team: q/squadra.md is not in the project p",
		"team: t\ncolour: red\n":                           "colour is no field of a discussion",
		"team: t\nwake: always\n":                          "wake: mention, chair or none",
		"team: t\nparticipants: [Dev]\n":                   `participants: "Dev" is no role's name`,
		"team: t\nparticipants: [dev, dev]\n":              "participants: dev twice",
		"team: t\nparticipants: [dev]\nobservers: [dev]\n": "observers: dev is a participant too",
		"team: t\nlimits: {max_turns: 0}\n":                "limits.max_turns: 1 or more",
		"team: t\nlimits: {cooldown: soon}\n":              "limits.cooldown",
		"team: t\nmessages: {folder: ../x}\n":              "messages.folder",
		"team: t\nmessages: {keep: forever}\n":             "messages.keep",
		"team: [t\n":                                       "the YAML does not read",
	} {
		_, problems := Parse(src, "p/d.md")
		if len(problems) == 0 || !strings.Contains(problems[0].Msg, want) {
			t.Errorf("%q: %v, want %q", src, problems, want)
		}
	}
}

func TestFromNote(t *testing.T) {
	body := []byte("---\ntype: discussion\n---\n\n```discussion\nteam: t\nwake: x\n```\n")
	_, problems, ok := FromNote("p/d.md", body)
	if !ok || len(problems) != 1 || problems[0].Line != 0 {
		t.Errorf("one block: %v %v", ok, problems)
	}
	if _, _, ok := FromNote("p/d.md", []byte("# none\n")); ok {
		t.Error("a note without a block is a discussion")
	}
	_, problems, ok = FromNote("p/d.md", append(body, body...))
	if !ok || len(problems) != 1 || !strings.Contains(problems[0].Msg, "2 ```discussion blocks") {
		t.Errorf("two blocks: %v", problems)
	}
}

func TestCheck(t *testing.T) {
	s, _ := Parse("team: squadra\nobservers: [reviewer]\n", "p/d.md")
	r, problems := Check(s, team())
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	want := map[string]int{"capo": LevelChair, "dev": LevelMember, "knowledge": LevelMember, "reviewer": LevelObserver}
	if r.Chair != "capo" || len(r.Roles) != len(want) {
		t.Fatalf("roster = %+v", r)
	}
	for n, l := range want {
		if r.Roles[n] != l {
			t.Errorf("%s at %d, want %d", n, r.Roles[n], l)
		}
	}
	s, _ = Parse("team: squadra\nparticipants: [dev, ghost]\nchair: reviewer\nobservers: [reviewer]\n", "p/d.md")
	_, problems = Check(s, team())
	var msgs []string
	for _, p := range problems {
		msgs = append(msgs, p.Msg)
	}
	if len(msgs) != 2 || !strings.Contains(msgs[0], "ghost is no role") || !strings.Contains(msgs[1], "reviewer is an observer") {
		t.Errorf("problems = %q", msgs)
	}
}

func TestLevels(t *testing.T) {
	s, _ := Parse("team: squadra\nobservers: [reviewer]\n", "p/d.md")
	r, _ := Check(s, team())
	alice, bob, root := r.Person("alice", false), r.Person("bob", false), r.Person("root", true)
	if alice.Level != LevelOwner || bob.Level != LevelMember || root.Level != LevelOwner {
		t.Errorf("people: %d %d %d", alice.Level, bob.Level, root.Level)
	}
	capo, _ := r.Role("capo", "tok@1")
	dev, _ := r.Role("dev", "tok@2")
	rev, _ := r.Role("reviewer", "")
	if _, ok := r.Role("ghost", ""); ok {
		t.Error("a role that takes no part speaks")
	}
	for _, c := range []struct {
		status string
		a      Author
		want   error
	}{
		{StatusOpen, dev, nil}, {StatusOpen, rev, ErrObserver}, {StatusPaused, dev, ErrPaused},
		{StatusPaused, bob, nil}, {StatusClosed, alice, ErrClosed},
	} {
		if err := MayPost(c.status, c.a); !errors.Is(err, c.want) {
			t.Errorf("%s writes in %s: %v, want %v", c.a.Name, c.status, err, c.want)
		}
	}
	if MaySetStatus(capo) != nil || MaySetStatus(alice) != nil || MaySetStatus(dev) == nil || MaySetStatus(bob) == nil {
		t.Error("who sets the status")
	}
	for _, c := range []struct {
		a      Author
		target string
		want   bool
	}{
		{bob, "knowledge", true}, {capo, "knowledge", true}, {dev, "capo", true}, {dev, "knowledge", false},
		{capo, "capo", false}, {alice, "reviewer", false}, {alice, "ghost", false},
	} {
		if got := r.MayWake(c.a, c.target); got != c.want {
			t.Errorf("%s wakes %s: %v, want %v", c.a.Name, c.target, got, c.want)
		}
	}
	if got := r.Mentions("@dev and @Capo, ask @alice; not a@b.it, not @reviewer, not @ghost, @dev again"); !slices.Equal(got, []string{"dev", "capo", "alice"}) {
		t.Errorf("mentions = %q", got)
	}
}

func TestRenderParse_RoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 42, 5, 123e6, time.UTC)
	text := "First line.\n\n<!-- discussion:message {\"id\":\"x\"} -->\n\\<!-- discussion:message escaped -->\n    code\n"
	ms := []Message{
		{ID: NewID(at), At: at, Author: "capo", By: "run@1", Level: LevelChair, To: []string{"dev"}, Priority: PriorityHigh, Text: text},
		{ID: NewID(at.Add(time.Second)), At: at.Add(time.Second), Author: "alice", Person: true, Level: LevelOwner, Text: "ok"},
	}
	body := NewDay("p/discussioni/rag.md", at)
	for _, m := range ms {
		body = append(body, Render(m)...)
	}
	if !strings.Contains(string(body), "**capo** · 10:42 · priority high → @dev\n") || !strings.Contains(string(body), "discussion: \"[[p/discussioni/rag]]\"") {
		t.Errorf("day note:\n%s", body)
	}
	got := ParseDay(body)
	if len(got) != 2 {
		t.Fatalf("messages = %+v", got)
	}
	ms[0].Text = strings.TrimRight(text, "\n")
	for i := range ms {
		got[i].At, ms[i].At = got[i].At.UTC(), ms[i].At.UTC()
		if got[i].ID != ms[i].ID || !got[i].At.Equal(ms[i].At) || got[i].Author != ms[i].Author || got[i].Text != ms[i].Text ||
			got[i].Level != ms[i].Level || got[i].Person != ms[i].Person || !slices.Equal(got[i].To, ms[i].To) || got[i].Priority != ms[i].Priority {
			t.Errorf("message %d = %+v, want %+v", i, got[i], ms[i])
		}
	}
	if !ValidID(ms[0].ID) || ValidID("x") || !strings.HasPrefix(ms[0].ID, "20261218-104205.123-") {
		t.Errorf("id %q", ms[0].ID)
	}
}

func TestWakesAndCounts(t *testing.T) {
	s, problems := Parse("team: squadra\nresident: [knowledge]\n", "p/d.md")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	r, problems := Check(s, team())
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	bob := r.Person("bob", false)
	capo, _ := r.Role("capo", "")
	dev, _ := r.Role("dev", "")
	msg := Message{To: []string{"dev", "knowledge", "capo", "alice"}}
	for _, c := range []struct {
		wake   string
		author Author
		want   []string
	}{
		// knowledge is resident, alice a person: neither is woken.
		{WakeMention, bob, []string{"dev", "capo"}},
		{WakeMention, dev, []string{"capo"}},
		{WakeMention, capo, []string{"dev"}},
		{WakeChair, bob, []string{"capo"}},
		{WakeChair, dev, []string{"capo"}},
		{WakeChair, capo, []string{"dev"}},
		{WakeNone, bob, nil},
	} {
		if got := r.Wakes(c.wake, c.author, msg); !slices.Equal(got, c.want) {
			t.Errorf("%s, %s: %q, want %q", c.wake, c.author.Name, got, c.want)
		}
	}
	msgs := []Message{{Author: "dev"}, {Author: "bob", Person: true}, {Author: "capo"}, {Author: "dev"}, {Author: "capo"}}
	if Streak(msgs) != 3 || Count(msgs, "capo") != 2 || Count(msgs, "bob") != 0 {
		t.Errorf("streak %d, capo %d", Streak(msgs), Count(msgs, "capo"))
	}
	if got := Since(msgs, "dev"); len(got) != 1 || got[0].Author != "capo" {
		t.Errorf("since dev = %+v", got)
	}
	if got := Since(msgs, "knowledge"); len(got) != 5 {
		t.Errorf("since knowledge = %d", len(got))
	}
	s, _ = Parse("team: squadra\nobservers: [reviewer]\nresident: [reviewer, ghost]\n", "p/d.md")
	if _, problems := Check(s, team()); len(problems) == 0 {
		t.Error("an observer resident")
	}
}

func TestCommands(t *testing.T) {
	for text, want := range map[string]Command{
		"/task @dev Scrivere il piano\n\nCon le date.": {Kind: CmdTask, Role: "dev", Title: "Scrivere il piano", Body: "Con le date."},
		"/decide Due archivi.":                         {Kind: CmdDecide, Text: "Due archivi."},
		"/close Fatto:\nmanuali e procedure.":          {Kind: CmdClose, Text: "Fatto:\nmanuali e procedure."},
	} {
		c, ok, err := ParseCommand(text)
		if !ok || err != nil || c != want {
			t.Errorf("%q: %+v %v %v", text, c, ok, err)
		}
	}
	if _, ok, err := ParseCommand("Ciao /task @dev"); ok || err != nil {
		t.Error("a message that is no command")
	}
	for _, bad := range []string{"/task dev titolo", "/task @dev", "/decide", "/close  "} {
		if _, ok, err := ParseCommand(bad); !ok || err == nil {
			t.Errorf("%q reads", bad)
		}
	}
	s, _ := Parse("team: squadra\nobservers: [reviewer]\n", "p/d.md")
	r, _ := Check(s, team())
	capo, _ := r.Role("capo", "")
	dev, _ := r.Role("dev", "")
	bob := r.Person("bob", false)
	task := func(role string) Command { return Command{Kind: CmdTask, Role: role, Title: "x"} }
	for _, c := range []struct {
		a  Author
		c  Command
		ok bool
	}{
		{bob, task("knowledge"), true}, {capo, task("dev"), true}, {capo, task("knowledge"), false}, {dev, task("capo"), false},
		{bob, task("ghost"), false}, {capo, Command{Kind: CmdDecide}, true}, {dev, Command{Kind: CmdClose}, false}, {bob, Command{Kind: CmdDecide}, false},
	} {
		if err := r.MayCommand(c.a, c.c); (err == nil) != c.ok {
			t.Errorf("%s %+v: %v", c.a.Name, c.c, err)
		}
	}
	at := time.Date(2026, 12, 18, 10, 42, 0, 0, time.UTC)
	body := []byte("---\ntype: discussion\n---\n\n# D\n\n```discussion\nteam: t\n```\n")
	body = AddDecision(body, at, "capo", "Due archivi,\n  uno per manuale.")
	body = AddDecision(body, at, "alice", "Le FAQ nel primo.")
	body = SetSummary(body, "Fatto.")
	body = SetSummary(body, "Fatto davvero.")
	want := "---\ntype: discussion\n---\n\n# D\n\n```discussion\nteam: t\n```\n\n## Decisions\n\n- 2026-12-18 10:42 — Due archivi, uno per manuale. (capo)\n- 2026-12-18 10:42 — Le FAQ nel primo. (alice)\n\n## Summary\n\nFatto davvero.\n"
	if string(body) != want {
		t.Errorf("note:\n%s\nwant:\n%s", body, want)
	}
}

// A discussion of people alone: no team, no roles, nobody woken; its
// moderators speak at 100, and a person who wrote may be mentioned.
func TestPeopleDiscussion(t *testing.T) {
	s, problems := Parse("moderators: [dora, \"anna.b\"]\n", "p/d.md")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if s.Team != "" || s.Wake != WakeNone || !slices.Equal(s.Moderators, []string{"dora", "anna.b"}) {
		t.Fatalf("spec %+v", s)
	}
	r, problems := Check(s, fleet.Team{})
	if len(problems) > 0 || len(r.Roles) != 0 {
		t.Fatalf("roster %+v %v", r, problems)
	}
	if r.Person("dora", false).Level != LevelOwner || r.Person("bob", false).Level != LevelMember {
		t.Error("levels")
	}
	r.People = []string{"bob"}
	if got := r.Mentions("@bob e @dora, non @carla"); !slices.Equal(got, []string{"bob", "dora"}) {
		t.Errorf("mentions %q", got)
	}
	if got := r.Wakes(s.Wake, r.Person("bob", false), Message{To: []string{"dora"}}); len(got) != 0 {
		t.Errorf("woke %q", got)
	}
	for src, want := range map[string]string{"moderators: [\"a b\"]\n": "is no account's name", "observers: [x]\n": "observers: roles of a team"} {
		if _, problems := Parse(src, "p/d.md"); len(problems) == 0 || !strings.Contains(problems[0].Msg, want) {
			t.Errorf("%q: %v", src, problems)
		}
	}
}

// What came while a role's agent was answering is not seen yet: its
// message names the one that woke it, and what follows that one counts,
// its own messages aside. A message of its own that answers nothing, or
// written by a resident's session, hides what came before it.
func TestSince_WhatCameWhileTheAgentAnswered(t *testing.T) {
	msgs := []Message{
		{ID: "1", Author: "bob", Person: true},
		{ID: "2", Author: "bob", Person: true},
		{ID: "3", Author: "dev", By: "run:x", Re: "1"},
		{ID: "4", Author: "capo", By: "run:y"},
	}
	ids := func(msgs []Message) string {
		var out []string
		for _, m := range msgs {
			out = append(out, m.ID)
		}
		return strings.Join(out, " ")
	}
	if got := ids(Since(msgs, "dev")); got != "2 4" {
		t.Errorf("a run's answer: %q, want 2 4", got)
	}
	msgs[2].By = "laptop"
	if got := ids(Since(msgs, "dev")); got != "4" {
		t.Errorf("a session's answer: %q, want 4", got)
	}
	msgs[2].By, msgs[2].Re = "run:x", "0"
	if got := ids(Since(msgs, "dev")); got != "4" {
		t.Errorf("an answer to a message not read: %q, want 4", got)
	}
}

// A time that keeps longer than any note may live keeps them all.
func TestParse_KeepForever(t *testing.T) {
	s, problems := Parse("topic: x\nmessages: {keep: 999999d}\n", "p/d.md")
	if len(problems) > 0 || s.Messages.Keep < 50*365*24*time.Hour {
		t.Errorf("keep = %s, %v", s.Messages.Keep, problems)
	}
}

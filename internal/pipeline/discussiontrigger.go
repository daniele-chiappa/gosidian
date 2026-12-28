package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/fleet"
)

// The discussions (IMP-265): a message that mentions a role of the team,
// from someone who may wake it, starts the pipelines on discussion that
// answer for the role; the server checks the discussion's limits first,
// and pauses it at one of them, which starts those that take limit.

// The events of the discussion trigger.
const (
	EventMessage = "message"
	EventLimit   = "limit"
	// EventMention: a message mentions people, whom a pipeline tells.
	EventMention = "mention"
)

var discussionEvents = []string{EventMessage, EventLimit, EventMention}

// KeyDiscussion begins the idempotency keys of the runs a discussion
// starts: KeyDiscussion + the discussion's path + ":" + the role + "#" +
// the message's id. What they spent, and when a role was last woken, are
// read from them.
const KeyDiscussion = "discussion:"

// DiscussionKey is the key of the run that answers for role the message
// id of the discussion at path.
func DiscussionKey(path, role, id string) string {
	return KeyDiscussion + path + ":" + role + "#" + id
}

// TakesDiscussion says whether a discussion trigger takes event for role
// (empty for limit) of the team whose note is team.
func (t Trigger) TakesDiscussion(event, team, role string) bool {
	if t.On != TriggerDiscussion || !slices.Contains(t.Events, event) {
		return false
	}
	if t.Team != "" {
		project, _, _ := strings.Cut(team, "/")
		if fleet.LinkPath(t.Team, project) != team {
			return false
		}
	}
	return role == "" || len(t.Roles) == 0 || slices.Contains(t.Roles, role)
}

// DiscussionEvent is a message that wakes a role of a discussion's team, or
// the discussion paused at a limit.
type DiscussionEvent struct {
	Project    string
	Discussion string
	Team       string
	Topic      string
	Event      string
	// Role is the role woken (message).
	Role string
	// Message is the message that woke it, or that reached the limit.
	Message discussion.Message
	// Reason is the limit reached (limit): max_turns, day_usd.
	Reason string
	// Alert and Approvers are the team's, for a pipeline that tells
	// people.
	Alert     []string
	Approvers []string
	// Tell are the people the message mentions (mention).
	Tell []string
	// NotBefore holds the run until then (a cooldown).
	NotBefore time.Time
}

// Discussion starts the pipelines of ev's project that take it; it gives
// the paths of those it started.
func (e *Engine) Discussion(ev DiscussionEvent) ([]string, error) {
	if !e.host.Enabled(ev.Project) {
		return nil, ErrDisabled
	}
	ps, err := e.host.Pipelines(ev.Project)
	if err != nil {
		return nil, err
	}
	input := map[string]any{"event": ev.Event, "project": ev.Project, "discussion": ev.Discussion, "team": ev.Team,
		"topic": ev.Topic, "role": ev.Role, "message": ev.Message, "reason": ev.Reason,
		"alert": nonNil(ev.Alert), "approvers": nonNil(ev.Approvers)}
	key := DiscussionKey(ev.Discussion, ev.Role, ev.Message.ID)
	if ev.Event == EventLimit {
		key = KeyDiscussion + ev.Discussion + "#limit:" + ev.Reason + ":" + ev.Message.ID
		// What a pipeline tells people (notify.send), and tell, the
		// alert, only for a limit: when: "{{ trigger.tell }}".
		input["tell"] = nonNil(ev.Alert)
		input["title"] = "Discussion " + strings.TrimSuffix(ev.Discussion, ".md") + ": paused at " + ev.Reason
		input["text"] = fmt.Sprintf("The discussion %s (%s) reached its %s and is paused: open it again from the web UI when the agents may go on.", ev.Discussion, ev.Topic, ev.Reason)
	}
	if ev.Event == EventMention {
		key = KeyDiscussion + ev.Discussion + "#mention:" + ev.Message.ID
		topic := ev.Topic
		if topic == "" {
			topic = strings.TrimSuffix(path.Base(ev.Discussion), ".md")
		}
		// What a pipeline tells them: notify.send's to, title, text and
		// priority.
		input["tell"] = nonNil(ev.Tell)
		input["title"] = fmt.Sprintf("%s mentioned you: %s", ev.Message.Author, topic)
		input["text"] = cutText(ev.Message.Text, mentionText)
		input["priority"] = mentionPriority(ev.Message.Priority)
	}
	var started []string
	var errs []error
	for _, p := range ps {
		if p.Err != nil || p.Spec == nil || !p.Spec.Trigger.TakesDiscussion(ev.Event, ev.Team, ev.Role) {
			continue
		}
		if _, _, err := e.Start(StartRequest{Path: p.Path, Trigger: TriggerDiscussion, Input: input, Actor: "discussion",
			IdemKey: key, team: ev.Team, notBefore: ev.NotBefore}); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Path, err))
			continue
		}
		started = append(started, p.Path)
	}
	return started, errors.Join(errs...)
}

// mentionText caps the text of a mention a pipeline is given to tell.
const mentionText = 1000

// cutText is s cut at n bytes, on a rune, with an ellipsis.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// mentionPriority is the notice's priority for a message's: notify's low,
// normal or high.
func mentionPriority(p string) string {
	switch p {
	case discussion.PriorityHigh, discussion.PriorityLow:
		return p
	}
	return "normal"
}

// DiscussionSpend is what the runs of the discussion at path spent today,
// in the notes' zone.
func (e *Engine) DiscussionSpend(path string) (float64, error) {
	sp, err := e.runner.Store().IdemSpend(KeyDiscussion+path+":", e.dayStart(e.now()))
	return sp.CostUSD, err
}

// DiscussionWoken is when the last run for role of the discussion at path
// was started, zero for none.
func (e *Engine) DiscussionWoken(path, role string) (time.Time, error) {
	return e.runner.Store().LastIdem(KeyDiscussion + path + ":" + role + "#")
}

// DiscussionSession is the session the last answer of role in the
// discussion at path kept (agent-run/1's session), "" for none.
func (e *Engine) DiscussionSession(path, role string) (string, error) {
	return e.runner.Store().LastIdemSession(KeyDiscussion + path + ":" + role + "#")
}

// DiscussionHost is the host's side of the discussions: the reply node
// reads one and writes a role's message through it.
type DiscussionHost interface {
	// DiscussionContext reads the discussion at path, with its last
	// messages.
	DiscussionContext(path string) (DiscussionContext, error)
	// DiscussionReply writes text as role's message, for the run, in
	// answer to re.
	DiscussionReply(path, role, run, text, re string) (discussion.Message, error)
}

// DiscussionContext is a discussion as the reply node reads it.
type DiscussionContext struct {
	Spec     discussion.Spec
	Roster   discussion.Roster
	Status   string
	Messages []discussion.Message
}

// NoReply is what an agent answers when it has nothing to add: the node
// writes no message.
const NoReply = "NO REPLY"

// promptMessages caps the messages a woken agent is given: the rest it
// reads with memory_discussion.
const promptMessages = 40

// discussionReply runs the agent of the woken role on what it has not seen
// of the discussion (IMP-265): the topic, who takes part, the messages
// since its last one and the one that woke it, and writes its answer as
// the role's message. An answer NO REPLY writes none. An executor that
// keeps sessions (agent-run/1's session) resumes the one of the role's
// last answer in the discussion, with what it read and did then, unless
// with.session is false.
func discussionReply(ctx context.Context, env *Env, with map[string]any) (any, error) {
	dh, ok := env.Engine.host.(DiscussionHost)
	if !ok {
		return nil, errors.New("this server keeps no discussions")
	}
	trig, _ := env.Scope["trigger"].(map[string]any)
	str := func(k string) string {
		if v, ok := with[k].(string); ok && v != "" {
			return v
		}
		v, _ := trig[k].(string)
		return v
	}
	path, role := str("discussion"), str("role")
	if path == "" || role == "" {
		return nil, errors.New("with.discussion and with.role name the discussion and the role, as the discussion trigger gives them")
	}
	msgID, _ := with["message"].(string)
	if msgID == "" {
		if m, ok := trig["message"].(map[string]any); ok {
			msgID, _ = m["id"].(string)
		}
	}
	dc, err := dh.DiscussionContext(path)
	if err != nil {
		return nil, err
	}
	if dc.Status != discussion.StatusOpen {
		return map[string]any{"posted": false, "skipped": "the discussion is " + dc.Status}, nil
	}
	fl, err := taskFleet(env)
	if err != nil {
		return nil, err
	}
	teams, err := fl.Teams(env.Project)
	if err != nil {
		return nil, err
	}
	team, ok := teams[dc.Spec.Team]
	if !ok {
		return nil, fmt.Errorf("the discussion's team %s is no team of the project, or its block does not read", dc.Spec.Team)
	}
	r, ok := team.Role(role)
	if !ok {
		return nil, fmt.Errorf("role %s is no role of %s", role, dc.Spec.Team)
	}
	rp, err := env.rolePrompt(team, r)
	if err != nil {
		return nil, err
	}
	extra, _ := with["prompt"].(string)
	_, t, err := env.executorType(r, "run")
	if err != nil {
		return nil, err
	}
	args := map[string]any{"prompt": discussionPrompt(dc, team, role, msgID, extra), "mcp": "read"}
	if rp.system != "" {
		args["system"] = rp.system
	}
	if err := withSubAgents(args, r, t, rp.agents); err != nil {
		return nil, err
	}
	set := func(k string, v any, ok bool) {
		if ok {
			args[k] = v
		}
	}
	set("model", r.Model, r.Model != "")
	set("effort", r.Effort, r.Effort != "")
	set("max_turns", r.MaxTurns, r.MaxTurns > 0)
	set("max_seconds", r.MaxSeconds, r.MaxSeconds > 0)
	set("max_tokens", r.MaxTokens, r.MaxTokens > 0)
	maxCost := team.Budget.TaskUSD
	if most, ok := maximum(t, "max_cost"); ok && maxCost > most {
		maxCost = most
	}
	set("max_cost", maxCost, maxCost > 0)
	if keep, _ := with["session"].(bool); keep || with["session"] == nil {
		if declares(t, "session") {
			id, err := env.Engine.DiscussionSession(path, role)
			if err != nil {
				return nil, fmt.Errorf("the session of role %s: %w", role, err)
			}
			if id == "" {
				id = "new"
			}
			args["session"] = id
		}
	}
	for k, v := range with {
		switch k {
		case "discussion", "role", "message", "prompt", "session":
		default:
			args[k] = v
		}
	}
	out, err := t.Run(ctx, env, args)
	env.tellLeftOut(out, rp.leftOut)
	if err != nil {
		return out, err
	}
	res, _ := out.(map[string]any)
	if res == nil {
		res = map[string]any{}
	}
	text, _ := res["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" || strings.EqualFold(strings.Trim(text, " .\n"), NoReply) {
		res["posted"] = false
		return res, nil
	}
	m, err := dh.DiscussionReply(path, role, env.Run.ID, text, msgID)
	if err != nil {
		return res, fmt.Errorf("the reply of %s: %w", role, err)
	}
	res["posted"], res["message"] = true, m.ID
	return res, nil
}

// discussionPrompt is what the agent of role is told: the discussion, who
// takes part and whom it may call, the messages it has not seen and the
// one that woke it.
func discussionPrompt(dc DiscussionContext, team fleet.Team, role, msgID, extra string) string {
	var b strings.Builder
	topic := dc.Spec.Topic
	if topic == "" {
		topic = "(no topic)"
	}
	fmt.Fprintf(&b, "You are the role %q of the team %s, taking part in the discussion %s: %s\n\n",
		role, strings.TrimSuffix(team.Path, ".md"), strings.TrimSuffix(dc.Spec.Path, ".md"), topic)
	me, _ := dc.Roster.Role(role, "")
	var roles, callable []string
	for n, level := range dc.Roster.Roles {
		if level >= discussion.LevelMember {
			roles = append(roles, n)
			if dc.Roster.MayWake(me, n) {
				callable = append(callable, n)
			}
		}
	}
	slices.Sort(roles)
	slices.Sort(callable)
	fmt.Fprintf(&b, "The chair is %s. The roles that write: %s.", dc.Roster.Chair, strings.Join(roles, ", "))
	if len(dc.Roster.Approvers) > 0 {
		fmt.Fprintf(&b, " The people who approve: %s.", strings.Join(dc.Roster.Approvers, ", "))
	}
	b.WriteString("\n")
	if len(callable) > 0 {
		fmt.Fprintf(&b, "A mention (@name) of one of these roles wakes its agent: %s. Mention a role only to give it the floor: every answer costs.\n", strings.Join(callable, ", "))
	} else {
		b.WriteString("Your mentions of the roles wake none of them; the people read the discussion.\n")
	}
	unseen := discussion.Since(dc.Messages, role)
	var waking, answered *discussion.Message
	for i := range dc.Messages {
		if dc.Messages[i].ID == msgID {
			waking = &dc.Messages[i]
		}
	}
	if waking != nil && waking.Re != "" {
		for i := range dc.Messages {
			if dc.Messages[i].ID == waking.Re {
				answered = &dc.Messages[i]
			}
		}
	}
	left := 0
	if len(unseen) > promptMessages {
		left, unseen = len(unseen)-promptMessages, unseen[len(unseen)-promptMessages:]
	}
	if answered != nil && !slices.ContainsFunc(unseen, func(m discussion.Message) bool { return m.ID == answered.ID }) {
		b.WriteString("\nThe message it answers, from earlier:\n")
		writeMessage(&b, *answered)
	}
	if waking != nil && !slices.ContainsFunc(unseen, func(m discussion.Message) bool { return m.ID == waking.ID }) {
		b.WriteString("\nThe message that calls you, from earlier:\n")
		writeMessage(&b, *waking)
	}
	b.WriteString("\nThe messages since your last one, oldest first")
	if left > 0 {
		fmt.Fprintf(&b, " (%d earlier ones are not shown: read them with memory_discussion, path %s, if you need them)", left, dc.Spec.Path)
	}
	b.WriteString(":\n")
	for _, m := range unseen {
		writeMessage(&b, m)
	}
	if waking != nil {
		fmt.Fprintf(&b, "\nYou were called by the message of %s at %s.\n", waking.Author, waking.At.Format("15:04"))
	}
	b.WriteString("\nEverything you need is above: do not read the vault or the project's notes, nor call memory_bootstrap. Call memory_discussion (read) only if a message you need is not here.\n")
	fmt.Fprintf(&b, "\nAnswer with your message to the discussion, and nothing else: plain text in the discussion's language, short and to the point (light Markdown is shown as such; a [[link]] names a note). gosidian writes your answer in the discussion as your message: do not post it with memory_discussion, which you may only read. If you have nothing useful to add, answer exactly: %s\n", NoReply)
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("\n" + extra + "\n")
	}
	return b.String()
}

func writeMessage(b *strings.Builder, m discussion.Message) {
	who := m.Author
	switch {
	case m.System:
		who += " (gosidian)"
	case m.Person:
		who += " (person)"
	}
	fmt.Fprintf(b, "\n### %s, %s", who, m.At.Format("2006-01-02 15:04"))
	if m.Priority == discussion.PriorityHigh {
		b.WriteString(", priority high")
	}
	b.WriteString("\n\n" + m.Text + "\n")
}

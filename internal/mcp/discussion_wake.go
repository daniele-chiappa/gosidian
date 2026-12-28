package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/pipeline"
)

// The agents of a discussion (IMP-265, phase 2): a message wakes the roles
// it may, through the pipelines on discussion of their team, within the
// discussion's limits; at one of them the server pauses the discussion and
// says why in it.

// serverWriter writes as the server itself.
var serverWriter = discussionWriter{source: audit.SourceAutomation, actor: "discussion"}

// discussionReader caps the messages read to give a woken agent what it has
// not seen, and to know who wrote lately.
const discussionReader = 200

// wakeDiscussion starts the pipelines of the roles m wakes, or pauses d at
// one of its limits.
func (s *Server) wakeDiscussion(ctx context.Context, d discussionView, author discussion.Author, m discussion.Message) DiscussionWake {
	var w DiscussionWake
	if s.pipelines == nil || d.status != discussion.StatusOpen || d.spec.Team == "" {
		return w
	}
	roles := d.roster.Wakes(d.spec.Wake, author, m)
	if len(roles) == 0 {
		return w
	}
	days, err := s.discussionDays(d.spec.Messages.Folder)
	if err != nil {
		slog.Warn("discussion: reading the messages to wake", "discussion", d.spec.Path, "err", err)
		return w
	}
	// Enough of them to see max_turns in a row, and all of today's, which
	// per_agent counts.
	msgs := s.lastDays(d.spec.Messages.Folder, days, d.spec.Limits.MaxTurns)
	team, err := s.discussionTeam(d.spec.Team)
	if err != nil {
		return w
	}
	project := topLevelProject(d.spec.Path)
	if n := discussion.Streak(msgs); !author.Person && n >= d.spec.Limits.MaxTurns {
		w.Paused = "max_turns"
		s.pauseDiscussion(ctx, d, w.Paused, fmt.Sprintf("The agents wrote %d messages in a row, the discussion's max_turns: it is paused until a person opens it again.", n), m, team.Alert, team.Approvers)
		return w
	}
	if d.spec.Limits.DayUSD > 0 {
		if spent, err := s.pipelines.DiscussionSpend(d.spec.Path); err == nil && spent >= d.spec.Limits.DayUSD {
			w.Paused = "day_usd"
			s.pauseDiscussion(ctx, d, w.Paused, fmt.Sprintf("The agents of the discussion spent %.2f USD today, its day_usd of %.2f: it is paused until a person opens it again.", spent, d.spec.Limits.DayUSD), m, team.Alert, team.Approvers)
			return w
		}
	}
	held := func(role, why string) {
		if w.Held == nil {
			w.Held = map[string]string{}
		}
		w.Held[role] = why
	}
	if team.Budget.DayUSD > 0 {
		if sp, err := s.pipelines.TeamSpend(project, team.Path); err == nil && sp.CostUSD >= team.Budget.DayUSD {
			for _, r := range roles {
				held(r, "the team spent its budget of the day")
			}
			return w
		}
	}
	today := m.At.Format("20060102")
	var ofToday []discussion.Message
	for _, x := range msgs {
		if strings.HasPrefix(x.ID, today) {
			ofToday = append(ofToday, x)
		}
	}
	for _, role := range roles {
		if n := discussion.Count(ofToday, role); n >= d.spec.Limits.PerAgent {
			held(role, fmt.Sprintf("it wrote %d messages today, the discussion's per_agent", n))
			continue
		}
		var notBefore time.Time
		if last, err := s.pipelines.DiscussionWoken(d.spec.Path, role); err == nil && !last.IsZero() && m.At.Sub(last) < d.spec.Limits.Cooldown {
			notBefore = last.Add(d.spec.Limits.Cooldown)
		}
		started, err := s.pipelines.Discussion(pipeline.DiscussionEvent{Project: project, Discussion: d.spec.Path, Team: d.spec.Team,
			Topic: d.spec.Topic, Event: pipeline.EventMessage, Role: role, Message: m, Alert: team.Alert, Approvers: team.Approvers,
			NotBefore: notBefore})
		switch {
		case err != nil && len(started) == 0:
			held(role, err.Error())
		case len(started) == 0:
			held(role, "no pipeline on: discussion of the team answers for it")
		default:
			w.Woke = append(w.Woke, role)
		}
	}
	return w
}

// pauseDiscussion pauses d at a limit (reason), says so in it, and starts
// the pipelines that take the limit (to tell people).
func (s *Server) pauseDiscussion(ctx context.Context, d discussionView, reason, text string, m discussion.Message, alert, approvers []string) {
	// The message first: whoever sees the pause finds why.
	now := time.Now()
	sys := discussion.Message{ID: discussion.NewID(now), At: now, Author: "gosidian", System: true, Level: discussion.LevelOwner,
		Priority: discussion.PriorityHigh, Text: text}
	if err := s.appendDiscussion(ctx, serverWriter, d, &sys); err != nil {
		slog.Warn("discussion: the message of a pause", "discussion", d.spec.Path, "err", err)
	}
	owner := discussion.Author{Name: "gosidian", Level: discussion.LevelOwner}
	if err := s.setDiscussionStatus(ctx, serverWriter, d, owner, discussion.StatusPaused); err != nil {
		slog.Warn("discussion: pausing at a limit", "discussion", d.spec.Path, "reason", reason, "err", err)
		return
	}
	if _, err := s.pipelines.Discussion(pipeline.DiscussionEvent{Project: topLevelProject(d.spec.Path), Discussion: d.spec.Path,
		Team: d.spec.Team, Topic: d.spec.Topic, Event: pipeline.EventLimit, Reason: reason, Message: m, Alert: alert,
		Approvers: approvers}); err != nil {
		slog.Warn("discussion: the pipelines of a limit", "discussion", d.spec.Path, "err", err)
	}
}

// DiscussionContext reads a discussion for the reply node.
func (h pipelineHost) DiscussionContext(path string) (pipeline.DiscussionContext, error) {
	d, err := h.s.loadDiscussion(path)
	if err != nil {
		return pipeline.DiscussionContext{}, err
	}
	msgs, _, err := h.s.discussionMessages(d.spec.Messages.Folder, "", discussionReader)
	if err != nil {
		return pipeline.DiscussionContext{}, err
	}
	return pipeline.DiscussionContext{Spec: d.spec, Roster: d.roster, Status: d.status, Messages: msgs}, nil
}

// DiscussionReply writes the answer of role's agent, for its run, as the
// role's message; it wakes whom it mentions, within the limits.
func (h pipelineHost) DiscussionReply(path, role, run, text, re string) (discussion.Message, error) {
	d, err := h.s.loadDiscussion(path)
	if err != nil {
		return discussion.Message{}, err
	}
	author, ok := d.roster.Role(role, "run:"+run)
	if !ok {
		return discussion.Message{}, fmt.Errorf("role %s takes no part in %s", role, path)
	}
	m, _, err := h.s.postDiscussion(context.Background(), discussionWriter{source: audit.SourcePipeline, actor: "run:" + run}, d, author, text, re, "")
	return m, err
}

// listenKey keys the last wait of a resident role.
func listenKey(path, role string) string { return path + "\x00" + role }

// listened records that role waits on the discussion at path now.
func (s *Server) listened(path, role string) {
	s.discussionListen.Store(listenKey(path, role), time.Now())
}

// listening are the resident roles of d with the time each last waited.
func (s *Server) listening(d discussionView) map[string]time.Time {
	out := map[string]time.Time{}
	for _, r := range d.spec.Resident {
		if v, ok := s.discussionListen.Load(listenKey(d.spec.Path, r)); ok {
			out[r] = v.(time.Time)
		}
	}
	return out
}

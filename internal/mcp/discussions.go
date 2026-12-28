package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/frontmatter"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/server/events"
	"github.com/gosidian/gosidian/internal/vault"
)

// The discussions (IMP-265): notes type: discussion whose messages the
// server writes, a note per day, for the roles of a team and the people of
// the project, at the levels the team gives them.

// discussionView is a discussion as its notes say it now.
type discussionView struct {
	spec   discussion.Spec
	roster discussion.Roster
	status string
	// title is the note's: the topic of a block that gives none.
	title string
}

func discussionErr(status int, format string, args ...any) error {
	return &discussion.Error{Status: status, Msg: fmt.Sprintf(format, args...)}
}

// loadDiscussion reads the discussion of rel, its team and its status.
func (s *Server) loadDiscussion(rel string) (discussionView, error) {
	note, err := s.vault.Load(rel)
	if err != nil {
		return discussionView{}, discussionErr(404, "%s: no such note", rel)
	}
	raw := parser.FrontmatterRawForPath(rel, note.Content)
	if !parser.HasType(raw, discussion.NoteType) {
		return discussionView{}, discussionErr(400, "%s is no discussion (type: discussion)", rel)
	}
	spec, problems, ok := discussion.FromNote(rel, note.Content)
	if !ok {
		return discussionView{}, discussionErr(400, "%s has no ```discussion block", rel)
	}
	if len(problems) > 0 {
		return discussionView{}, discussionErr(400, "the ```discussion block of %s does not read: %s", rel, problems[0])
	}
	var team fleet.Team
	if spec.Team != "" {
		if team, err = s.discussionTeam(spec.Team); err != nil {
			return discussionView{}, err
		}
	}
	roster, problems := discussion.Check(spec, team)
	if len(problems) > 0 {
		return discussionView{}, discussionErr(400, "the discussion %s does not fit its team: %s", rel, problems[0])
	}
	status := fmString(parser.ParseFrontmatterFields(raw), "status")
	if !discussion.ValidStatus(status) {
		status = discussion.StatusOpen
	}
	return discussionView{spec: spec, roster: roster, status: status, title: note.DisplayTitle()}, nil
}

// discussionTeam reads the team note at rel.
func (s *Server) discussionTeam(rel string) (fleet.Team, error) {
	note, err := s.vault.Load(rel)
	if err != nil {
		return fleet.Team{}, discussionErr(400, "the team %s: no such note", rel)
	}
	blocks := fleet.Find(note.Content)
	if len(blocks) != 1 {
		return fleet.Team{}, discussionErr(400, "%s is no team (one ```team block)", rel)
	}
	t, problems := fleet.ParseWith(blocks[0].Src, rel, s.fleetProfiles())
	if len(problems) > 0 {
		return fleet.Team{}, discussionErr(400, "the team %s does not read: %s", rel, problems[0].Msg)
	}
	return t, nil
}

// page is d's page of messages after since, at most limit of them.
func (s *Server) discussionPage(d discussionView, since string, limit int) (discussion.Page, error) {
	msgs, more, err := s.discussionMessages(d.spec.Messages.Folder, since, limit)
	if err != nil {
		return discussion.Page{}, err
	}
	next := since
	if len(msgs) > 0 {
		next = msgs[len(msgs)-1].ID
	}
	return discussion.Page{Path: d.spec.Path, Team: d.spec.Team, Folder: d.spec.Messages.Folder, Topic: cmp.Or(d.spec.Topic, d.title), Status: d.status,
		Chair: d.roster.Chair, Roles: d.roster.Roles, Approvers: d.roster.Approvers, Moderators: d.roster.Moderators,
		People: peopleOf(msgs), Wake: d.spec.Wake,
		Resident: d.spec.Resident, Listening: s.listening(d), Messages: msgs, Next: next, More: more}, nil
}

var dayNoteRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\.md$`)

// discussionDays are the notes of a discussion's messages, one per day,
// oldest first.
func (s *Server) discussionDays(folder string) ([]string, error) {
	abs, err := s.vault.Abs(folder)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && dayNoteRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out, nil
}

// discussionMessages are the messages after since (all, when empty) of the
// notes of folder, the first limit of them, or the last limit without
// since; more says some were left out.
func (s *Server) discussionMessages(folder, since string, limit int) ([]discussion.Message, bool, error) {
	days, err := s.discussionDays(folder)
	if err != nil {
		return nil, false, err
	}
	if since == "" {
		out := s.lastDays(folder, days, limit)
		if len(out) > limit {
			return out[len(out)-limit:], true, nil
		}
		return out, false, nil
	}
	var out []discussion.Message
	first := since[:4] + "-" + since[4:6] + "-" + since[6:8] + ".md"
	for _, day := range days {
		if day < first {
			continue
		}
		note, err := s.vault.Load(folder + "/" + day)
		if err != nil {
			continue
		}
		for _, m := range discussion.ParseDay(note.Content) {
			if m.ID > since {
				out = append(out, m)
			}
		}
		if len(out) > limit {
			return out[:limit], true, nil
		}
	}
	return out, false, nil
}

// lastDays are the messages of the last of folder's days, whole, as many
// days as hold more than n messages.
func (s *Server) lastDays(folder string, days []string, n int) []discussion.Message {
	var out []discussion.Message
	for i := len(days) - 1; i >= 0 && len(out) <= n; i-- {
		note, err := s.vault.Load(folder + "/" + days[i])
		if err != nil {
			continue
		}
		out = append(discussion.ParseDay(note.Content), out...)
	}
	return out
}

// discussionWriter is who writes for an author: a token (the limiter
// counts it), or the server for a person of the web UI, a run or itself
// (source and actor, for the audit).
type discussionWriter struct {
	tok    *auth.Token
	source audit.Source
	actor  string
}

func personWriter(person string) discussionWriter {
	return discussionWriter{source: audit.SourceHTTP, actor: person}
}

func (w discussionWriter) noteWrite(nw noteWrite) noteWrite {
	if w.tok == nil {
		nw.automation, nw.source, nw.actor = true, cmp.Or(w.source, audit.SourceHTTP), w.actor
	}
	return nw
}

// DiscussionWake is what a message woke (IMP-265, phase 2): the roles
// whose pipelines it started, those it did not wake and why, and the limit
// that paused the discussion.
type DiscussionWake struct {
	Woke   []string          `json:"woke,omitempty"`
	Held   map[string]string `json:"held,omitempty"`
	Paused string            `json:"paused,omitempty"`
	// Told are the people the message mentions whom the project's
	// pipelines tell (event mention).
	Told []string `json:"told,omitempty"`
	// Command is what the message's command did (phase 3).
	Command *DiscussionCommand `json:"command,omitempty"`
}

// DiscussionCommand is the outcome of a message's command: the task it
// created, or why it failed after the message was written.
type DiscussionCommand struct {
	Kind  string `json:"kind"`
	Task  string `json:"task,omitempty"`
	Error string `json:"error,omitempty"`
}

// postDiscussion writes author's message in d, at the end of its note of
// the day, then wakes the roles it should.
func (s *Server) postDiscussion(ctx context.Context, w discussionWriter, d discussionView, author discussion.Author, text, re, priority string) (discussion.Message, DiscussionWake, error) {
	cmd, isCmd, err := discussion.ParseCommand(text)
	if err != nil {
		return discussion.Message{}, DiscussionWake{}, discussionErr(400, "%s", err)
	}
	if isCmd {
		if err := discussion.MayPost(d.status, author); err != nil {
			return discussion.Message{}, DiscussionWake{}, discussionErr(403, "%s", err)
		}
		if err := d.roster.MayCommand(author, cmd); err != nil {
			return discussion.Message{}, DiscussionWake{}, discussionErr(403, "%s", err)
		}
	}
	m, err := s.writeDiscussionMessage(ctx, w, d, author, text, re, priority)
	if err != nil {
		return m, DiscussionWake{}, err
	}
	if !isCmd {
		wake := s.wakeDiscussion(ctx, d, author, m)
		wake.Told = s.tellMentioned(d, author, m)
		return m, wake, nil
	}
	done := s.discussionCommand(ctx, w, d, author, m, cmd)
	var wake DiscussionWake
	switch cmd.Kind {
	case discussion.CmdClose:
	case discussion.CmdTask:
		// The task's role works on the task: its mention does not wake
		// it in the discussion too.
		woken := m
		woken.To = slices.DeleteFunc(slices.Clone(m.To), func(n string) bool { return n == cmd.Role })
		wake = s.wakeDiscussion(ctx, d, author, woken)
	default:
		wake = s.wakeDiscussion(ctx, d, author, m)
	}
	wake.Command = &done
	wake.Told = s.tellMentioned(d, author, m)
	return m, wake, nil
}

// discussionCommand does what m's command says: a task for a role, a
// decision in the discussion's note, the discussion closed with a summary.
func (s *Server) discussionCommand(ctx context.Context, w discussionWriter, d discussionView, author discussion.Author, m discussion.Message, cmd discussion.Command) DiscussionCommand {
	out := DiscussionCommand{Kind: cmd.Kind}
	fail := func(err error) DiscussionCommand {
		out.Error = err.Error()
		slog.Warn("discussion: a command", "discussion", d.spec.Path, "command", cmd.Kind, "err", err)
		return out
	}
	switch cmd.Kind {
	case discussion.CmdTask:
		tw := taskWrite{tok: w.tok, actor: w.actor, source: w.source, person: w.tok == nil && w.source == audit.SourceHTTP}
		body := strings.TrimSpace(cmd.Body + "\n\nFrom the discussion " + fleet.Link(d.spec.Path) + ", the message of " + author.Name + " at " + m.At.Format("2006-01-02 15:04") + " (" + m.ID + ").")
		t, err := s.fleetCreate(ctx, tw, topLevelProject(d.spec.Path), fleet.NewTask{Title: cmd.Title, Body: body, Team: d.spec.Team,
			Assignee: cmd.Role, Status: fleet.Submitted})
		if err != nil {
			var werr *writeError
			if errors.As(err, &werr) {
				err = errors.New(werr.msg)
			}
			return fail(err)
		}
		out.Task = t.Path
		if s.pipelines != nil {
			s.pipelines.KickTasks()
		}
		now := time.Now()
		sys := discussion.Message{ID: discussion.NewID(now), At: now, Author: "gosidian", System: true, Level: discussion.LevelOwner, Re: m.ID,
			Text: fmt.Sprintf("Task %s for %s, from %s: %s", fleet.Link(t.Path), cmd.Role, author.Name, cmd.Title)}
		if err := s.appendDiscussion(ctx, serverWriter, d, &sys); err != nil {
			slog.Warn("discussion: the message of a task", "discussion", d.spec.Path, "err", err)
		}
	case discussion.CmdDecide, discussion.CmdClose:
		_, werr := s.writeNote(ctx, w.tok, w.noteWrite(noteWrite{rel: d.spec.Path, mode: writeReplace, action: audit.ActionUpdate,
			content: func(existing *vault.Note) ([]byte, error) {
				if cmd.Kind == discussion.CmdDecide {
					return discussion.AddDecision(existing.Content, m.At, author.Name, cmd.Text), nil
				}
				return frontmatter.SetKeys(discussion.SetSummary(existing.Content, cmd.Text), []frontmatter.Field{{Key: "status", Value: discussion.StatusClosed}}, nil)
			}}))
		if werr != nil {
			return fail(errors.New(werr.msg))
		}
	}
	return out
}

// writeDiscussionMessage is postDiscussion's message, written.
func (s *Server) writeDiscussionMessage(ctx context.Context, w discussionWriter, d discussionView, author discussion.Author, text, re, priority string) (discussion.Message, error) {
	if err := discussion.MayPost(d.status, author); err != nil {
		return discussion.Message{}, discussionErr(403, "%s", err)
	}
	text = strings.TrimRight(strings.TrimSpace(text), "\n")
	switch {
	case text == "":
		return discussion.Message{}, discussionErr(400, "text: the message is empty")
	case len(text) > discussion.MaxText:
		return discussion.Message{}, discussionErr(400, "text: at most %d bytes", discussion.MaxText)
	case re != "" && !discussion.ValidID(re):
		return discussion.Message{}, discussionErr(400, "reply_to %q: the id of a message", re)
	}
	switch priority = strings.TrimSpace(priority); priority {
	case "", discussion.PriorityNormal:
		priority = ""
	case discussion.PriorityLow, discussion.PriorityHigh:
	default:
		return discussion.Message{}, discussionErr(400, "priority: low, normal or high")
	}
	// The people who wrote lately may be mentioned too, and every account
	// that reads the project.
	if recent, _, err := s.discussionMessages(d.spec.Messages.Folder, "", discussionReader); err == nil {
		d.roster.People = peopleOf(recent)
	}
	d.roster.Members = s.readersOf(topLevelProject(d.spec.Path))
	now := time.Now()
	m := discussion.Message{ID: discussion.NewID(now), At: now, Author: author.Name, Person: author.Person,
		By: author.By, Level: author.Level, To: d.roster.Mentions(text), Re: re, Priority: priority, Text: text}
	if err := s.appendDiscussion(ctx, w, d, &m); err != nil {
		return discussion.Message{}, err
	}
	if d.spec.Messages.Keep > 0 {
		s.pruneDiscussion(d.spec.Messages.Folder, now.Add(-d.spec.Messages.Keep), cmp.Or(author.By, author.Name))
	}
	return m, nil
}

// appendDiscussion writes m at the end of its day's note, its id after
// those of the messages there.
func (s *Server) appendDiscussion(ctx context.Context, w discussionWriter, d discussionView, m *discussion.Message) error {
	now := m.At
	day := discussion.DayPath(d.spec.Messages.Folder, now)
	_, werr := s.writeNote(ctx, w.tok, w.noteWrite(noteWrite{rel: day, mode: writeUpsert,
		content: func(existing *vault.Note) ([]byte, error) {
			body := discussion.NewDay(d.spec.Path, now)
			if existing != nil {
				body = existing.Content
				if msgs := discussion.ParseDay(body); len(msgs) > 0 {
					m.ID = discussion.IDAfter(m.ID, msgs[len(msgs)-1].ID)
				}
				if len(body) > 0 && body[len(body)-1] != '\n' {
					body = append(body, '\n')
				}
			}
			return append(body, discussion.Render(*m)...), nil
		}}))
	if werr != nil {
		return discussionErr(werr.status, "%s", werr.msg)
	}
	return nil
}

// pruneDiscussion moves to the trash the notes of folder's days before
// cutoff's.
func (s *Server) pruneDiscussion(folder string, cutoff time.Time, actor string) {
	days, err := s.discussionDays(folder)
	if err != nil {
		return
	}
	last := cutoff.Format("2006-01-02") + ".md"
	for _, day := range days {
		if day >= last {
			return
		}
		// The folder may be a journal's, whose notes have the same names.
		if note, err := s.vault.Load(folder + "/" + day); err != nil || !parser.HasType(parser.FrontmatterRawForPath(note.Path, note.Content), discussion.DayType) {
			continue
		}
		if err := s.discardNote(folder+"/"+day, audit.SourceAutomation, "discussion:"+actor); err != nil {
			slog.Warn("discussion: the old messages stay", "note", folder+"/"+day, "err", err)
		}
	}
}

// setDiscussionStatus pauses, opens or closes d for author.
func (s *Server) setDiscussionStatus(ctx context.Context, w discussionWriter, d discussionView, author discussion.Author, status string) error {
	if !discussion.ValidStatus(status) {
		return discussionErr(400, "status: open, paused or closed")
	}
	if err := discussion.MaySetStatus(author); err != nil {
		return discussionErr(403, "%s", err)
	}
	if status == d.status {
		return nil
	}
	_, werr := s.writeNote(ctx, w.tok, w.noteWrite(noteWrite{rel: d.spec.Path, mode: writeReplace, action: audit.ActionUpdate,
		content: func(existing *vault.Note) ([]byte, error) {
			return frontmatter.SetKeys(existing.Content, []frontmatter.Field{{Key: "status", Value: status}}, nil)
		}}))
	if werr != nil {
		return discussionErr(werr.status, "%s", werr.msg)
	}
	return nil
}

// waitDiscussion waits, up to timeout, for a message of d after since or a
// change of its note, then reads on from since. With role, a resident's
// wait, only a message that mentions it (or a change of the note) ends it,
// and the role is recorded as listening.
func (s *Server) waitDiscussion(ctx context.Context, d discussionView, role, since string, limit int, timeout time.Duration) (discussion.Page, error) {
	// A resident role is listening; a person's wait is not.
	if slices.Contains(d.spec.Resident, role) {
		s.listened(d.spec.Path, role)
		defer s.listened(d.spec.Path, role)
	}
	calls := func(p discussion.Page) bool {
		if role == "" {
			return len(p.Messages) > 0
		}
		// With more after the page, a mention may be there: the caller reads
		// on.
		return p.More || slices.ContainsFunc(p.Messages, func(m discussion.Message) bool { return slices.Contains(m.To, role) })
	}
	if s.events == nil {
		return s.discussionPage(d, since, limit)
	}
	folder := d.spec.Messages.Folder + "/"
	sub := s.events.Subscribe(events.TopicNote)
	defer sub.Unsubscribe()
	page, err := s.discussionPage(d, since, limit)
	if err != nil || calls(page) {
		return page, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-sub.Ch:
			if !ok {
				return page, nil
			}
			var p notePayload
			if json.Unmarshal(ev.Data, &p) != nil || p.Source == "watcher" ||
				(p.Path != d.spec.Path && !strings.HasPrefix(p.Path, folder)) {
				continue
			}
			if p.Path == d.spec.Path {
				// The status or the block changed: read the discussion again.
				if nd, err := s.loadDiscussion(d.spec.Path); err == nil {
					d = nd
				}
				return s.discussionPage(d, since, limit)
			}
			if page, err = s.discussionPage(d, since, limit); err != nil || calls(page) {
				return page, err
			}
		case <-timer.C:
			return page, nil
		case <-ctx.Done():
			return page, nil
		}
	}
}

// DiscussionRead is a discussion's page for the person of the web UI, who
// reads the project: You is the level the person speaks at.
func (s *Server) DiscussionRead(ctx context.Context, person string, owner bool, rel, since string, limit int) (discussion.Page, error) {
	d, err := s.loadDiscussion(rel)
	if err != nil {
		return discussion.Page{}, err
	}
	if since != "" && !discussion.ValidID(since) {
		return discussion.Page{}, discussionErr(400, "since %q: the id of a message", since)
	}
	page, err := s.discussionPage(d, since, clampLimit(limit))
	if err == nil {
		you := d.roster.Person(person, owner)
		page.You = &you
		// Whom the person's message may mention, besides who takes part.
		page.Members = s.readersOf(topLevelProject(d.spec.Path))
	}
	return page, err
}

// DiscussionPost writes a message of the person of the web UI, who writes
// in the project.
func (s *Server) DiscussionPost(ctx context.Context, person string, owner bool, rel, text, re, priority string) (discussion.Message, any, error) {
	d, err := s.loadDiscussion(rel)
	if err != nil {
		return discussion.Message{}, nil, err
	}
	return s.postDiscussion(ctx, personWriter(person), d, d.roster.Person(person, owner), text, re, priority)
}

// DiscussionStatus pauses, opens or closes a discussion for the person of
// the web UI.
func (s *Server) DiscussionStatus(ctx context.Context, person string, owner bool, rel, status string) error {
	d, err := s.loadDiscussion(rel)
	if err != nil {
		return err
	}
	return s.setDiscussionStatus(ctx, personWriter(person), d, d.roster.Person(person, owner), status)
}

const (
	discussionLimit    = 50
	discussionMaxLimit = 200
)

func clampLimit(n int) int {
	switch {
	case n <= 0:
		return discussionLimit
	case n > discussionMaxLimit:
		return discussionMaxLimit
	}
	return n
}

// peopleOf are the accounts that wrote msgs, in the order they first wrote.
func peopleOf(msgs []discussion.Message) []string {
	var out []string
	for _, m := range msgs {
		if m.Person && !slices.Contains(out, m.Author) {
			out = append(out, m.Author)
		}
	}
	return out
}

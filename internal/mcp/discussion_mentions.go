package mcp

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/pipeline"
)

// The people a discussion's message mentions (IMP-265): any account that
// reads the discussion's project may be mentioned, and those mentioned
// are told, through the project's pipelines on discussion that take the
// event mention (notify.send to the phone), unless they have the
// discussion open in the web UI.

// seenFor is how long a person counts as looking at a discussion after
// the web UI last said it was open and in sight (it says so every minute).
const seenFor = 2 * time.Minute

// accountName is a name a message can mention (@name).
var accountName = regexp.MustCompile(`^([a-z][a-z0-9_.-]*[a-z0-9]|[a-z])$`)

// readersOf are the enabled accounts that read project, by name, sorted:
// those a message may mention.
func (s *Server) readersOf(project string) []string {
	if s.accounts == nil || s.projects == nil {
		return nil
	}
	cfg := s.projects.AccessConfig()
	var out []string
	for _, a := range s.accounts() {
		if accountName.MatchString(a.Name) && a.Principal.Level(project, cfg) >= authz.LevelRead {
			out = append(out, a.Name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// DiscussionSeen says that person has the discussion at rel open in the web
// UI, in sight: for a while a mention does not tell them.
func (s *Server) DiscussionSeen(_ context.Context, person, rel string) error {
	d, err := s.loadDiscussion(rel)
	if err != nil {
		return err
	}
	s.discussionSeen.Store(listenKey(d.spec.Path, person), time.Now())
	return nil
}

// looking says whether person had the discussion at path open in sight
// within seenFor of now.
func (s *Server) looking(path, person string, now time.Time) bool {
	v, ok := s.discussionSeen.Load(listenKey(path, person))
	return ok && now.Sub(v.(time.Time)) < seenFor
}

// tellMentioned starts the project's pipelines that tell the people m
// mentions (event mention), but its author and those looking at the
// discussion; it gives whom they tell.
func (s *Server) tellMentioned(d discussionView, author discussion.Author, m discussion.Message) []string {
	if s.pipelines == nil {
		return nil
	}
	var tell []string
	for _, n := range d.roster.Told(author, m) {
		if !s.looking(d.spec.Path, n, m.At) {
			tell = append(tell, n)
		}
	}
	if len(tell) == 0 {
		return nil
	}
	started, err := s.pipelines.Discussion(pipeline.DiscussionEvent{Project: topLevelProject(d.spec.Path), Discussion: d.spec.Path,
		Team: d.spec.Team, Topic: d.spec.Topic, Event: pipeline.EventMention, Message: m, Tell: tell})
	if err != nil && len(started) == 0 {
		if !errors.Is(err, pipeline.ErrDisabled) {
			slog.Warn("discussion: the pipelines of a mention", "discussion", d.spec.Path, "err", err)
		}
		return nil
	}
	if len(started) == 0 {
		return nil
	}
	return tell
}

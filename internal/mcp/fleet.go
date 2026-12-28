package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/vault"
)

// The teams of agents and their tasks in the vault (IMP-195): what the
// task tools, the task trigger and the task nodes read and write. Every
// write of a task goes through writeNote, under the note's lock.

// notesOfType lists the notes of project, of every project for "", whose
// frontmatter says type typ and meets conds.
func (s *Server) notesOfType(project, typ string, conds ...index.FieldCond) ([]string, error) {
	opts := index.QueryOptions{Where: append([]index.FieldCond{{Field: "type", Op: index.OpEq, Values: []string{typ}}}, conds...), Sort: "path"}
	if project != "" {
		opts.Projects = []string{project}
	}
	hits, err := s.index.QueryAll(opts)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Path
	}
	return out, nil
}

// fleetTeams are the teams of project whose block reads, by path.
func (s *Server) fleetTeams(project string) (map[string]fleet.Team, error) {
	paths, err := s.notesOfType(project, fleet.TeamType)
	if err != nil {
		return nil, err
	}
	out := map[string]fleet.Team{}
	for _, p := range paths {
		note, err := s.vault.Load(p)
		if err != nil {
			continue
		}
		blocks := fleet.Find(note.Content)
		if len(blocks) != 1 {
			continue
		}
		if t, problems := fleet.ParseWith(blocks[0].Src, p, s.fleetProfiles()); len(problems) == 0 {
			out[p] = t
		}
	}
	return out, nil
}

// fleetProfiles reads the profiles the roles of a team name (IMP-233).
func (s *Server) fleetProfiles() fleet.Profiles {
	return fleet.ProfilesFrom(func(p string) ([]byte, error) {
		n, err := s.vault.Load(p)
		if err != nil {
			return nil, err
		}
		return n.Content, nil
	})
}

// fleetTasks are the tasks of project.
func (s *Server) fleetTasks(project string) ([]fleet.Task, error) {
	return s.fleetTasksIn(project, func(string) bool { return true })
}

// fleetTasksIn are the tasks of project whose state want takes, read off the
// index: the file of a task in another state is not read. The closed ones
// are most of a project's, and a list of the open ones read them all.
func (s *Server) fleetTasksIn(project string, want func(status string) bool) ([]fleet.Task, error) {
	hits, err := s.index.QueryAll(index.QueryOptions{Projects: []string{project}, Fields: []string{fleet.KeyStatus}, Sort: "path",
		Where: []index.FieldCond{{Field: "type", Op: index.OpEq, Values: []string{fleet.TaskType}}}})
	if err != nil {
		return nil, err
	}
	s.tasksMu.Lock()
	kept := s.tasksRead[project]
	s.tasksMu.Unlock()
	next := make(map[string]readTask, len(hits))
	out := make([]fleet.Task, 0, len(hits))
	for _, h := range hits {
		k, ok := kept[h.Path]
		if ok {
			next[h.Path] = k
		}
		if st := h.Fields[fleet.KeyStatus]; len(st) == 1 && !h.Lists[fleet.KeyStatus] && !want(strings.TrimSpace(st[0])) {
			continue
		}
		if k, ok = s.readTaskNote(h.Path, k); !ok {
			continue
		}
		next[h.Path] = k
		out = append(out, k.copy())
	}
	s.tasksMu.Lock()
	if s.tasksRead == nil {
		s.tasksRead = map[string]map[string]readTask{}
	}
	s.tasksRead[project] = next
	s.tasksMu.Unlock()
	return out, nil
}

// readTask is a task as its note of that time and size reads. A listing
// reads every task of its project, most of them closed long ago, at each
// tick of the pipelines and each move of a card: a note that did not change
// is not read again.
type readTask struct {
	task fleet.Task
	mod  time.Time
	size int64
}

// settled is how old a note's last change is for its time to tell it from
// the next one: two writes close together may leave the same.
const settled = 2 * time.Second

// readTaskNote is the task at rel, k when its note is still the one k read.
func (s *Server) readTaskNote(rel string, k readTask) (readTask, bool) {
	if !k.mod.IsZero() {
		if abs, err := s.vault.Abs(rel); err == nil {
			if st, err := os.Stat(abs); err == nil && st.ModTime().Equal(k.mod) && st.Size() == k.size {
				return k, true
			}
		}
	}
	at := time.Now()
	note, err := s.vault.Load(rel)
	if err != nil {
		return readTask{}, false
	}
	k = readTask{task: fleet.ReadTask(rel, note.Content), mod: note.ModTime, size: note.Size}
	if at.Sub(k.mod) < settled {
		k.mod = time.Time{}
	}
	return k, true
}

// copy is the task for a caller, who may change its lists.
func (k readTask) copy() fleet.Task {
	t := k.task
	t.DependsOn, t.For = slices.Clone(t.DependsOn), slices.Clone(t.For)
	t.Paths, t.Forbid = slices.Clone(t.Paths), slices.Clone(t.Forbid)
	return t
}

// fleetRead reads one task.
func (s *Server) fleetRead(rel string) (fleet.Task, []byte, error) {
	note, err := s.vault.Load(rel)
	if err != nil {
		return fleet.Task{}, nil, err
	}
	if !fleet.IsTask(parser.FrontmatterRawForPath(rel, note.Content)) {
		return fleet.Task{}, nil, fmt.Errorf("%s is no task (type: task)", rel)
	}
	return fleet.ReadTask(rel, note.Content), note.Content, nil
}

// taskWrite is how a task is written: by a token (the limiter counts it),
// by the server for a run (actor) or as itself (actor and source), or for
// a person of the web UI (actor, person) who saw the note at ifMatch.
type taskWrite struct {
	tok     *auth.Token
	actor   string
	source  audit.Source
	person  bool
	ifMatch string
}

func (w taskWrite) noteWrite(nw noteWrite) noteWrite {
	switch {
	case w.person:
		nw.automation, nw.source, nw.actor, nw.ifMatch = true, audit.SourceHTTP, w.actor, w.ifMatch
	case w.tok == nil:
		nw.automation, nw.source, nw.actor, nw.batched = true, cmp.Or(w.source, audit.SourcePipeline), w.actor, true
	}
	return nw
}

// fleetUpdate rewrites a task under its note's lock. build's
// pipeline.ErrTaskSkip writes nothing and comes back as it is; its other
// errors refuse, as a *writeError of kind writeContent.
func (s *Server) fleetUpdate(ctx context.Context, w taskWrite, rel string, build func(fleet.Task, []byte) ([]byte, error)) (fleet.Task, error) {
	var out fleet.Task
	skipped := false
	_, werr := s.writeNote(ctx, w.tok, w.noteWrite(noteWrite{rel: rel, mode: writeReplace, action: audit.ActionUpdate,
		content: func(note *vault.Note) ([]byte, error) {
			if !fleet.IsTask(parser.FrontmatterRawForPath(rel, note.Content)) {
				return nil, contentError("%s is no task (type: task)", rel)
			}
			out = fleet.ReadTask(rel, note.Content)
			b, err := build(out, note.Content)
			switch {
			case errors.Is(err, pipeline.ErrTaskSkip):
				skipped = true
				return nil, errSkipWrite
			case err != nil:
				return nil, contentError("%s", err.Error())
			}
			out = fleet.ReadTask(rel, b)
			return b, nil
		}}))
	switch {
	case werr != nil:
		return fleet.Task{}, werr
	case skipped:
		return out, pipeline.ErrTaskSkip
	}
	s.kickTasks()
	return out, nil
}

// fleetCreate writes a new task of project, at the first path free: two of
// the same title in the same second are two tasks.
func (s *Server) fleetCreate(ctx context.Context, w taskWrite, project string, n fleet.NewTask) (fleet.Task, error) {
	at := clock.Now()
	content := n.Render(project, at)
	first := fleet.TaskPath(project, n.Title, at)
	rel := first
	for i := 2; ; i++ {
		_, werr := s.writeNote(ctx, w.tok, w.noteWrite(noteWrite{rel: rel, mode: writeCreate, action: audit.ActionCreate,
			content: fixedContent(content), schemaCheck: true}))
		if werr == nil {
			break
		}
		if werr.kind != writeExists {
			return fleet.Task{}, werr
		}
		rel = strings.TrimSuffix(first, ".md") + fmt.Sprintf("-%d.md", i)
	}
	s.kickTasks()
	return fleet.ReadTask(rel, content), nil
}

// kickTasks tells the task trigger a task was written.
func (s *Server) kickTasks() {
	if s.pipelines != nil {
		s.pipelines.KickTasks()
	}
}

// taskLease is how long an outside agent holds a task without a heartbeat.
func (s *Server) taskLease() time.Duration {
	if s.pipelines != nil {
		if l := s.pipelines.Config().Tasks.Lease; l > 0 {
			return l
		}
	}
	return 15 * time.Minute
}

// taskMaxAttempts is the attempts of a task before an ended lease fails
// it, [agents] max_attempts.
func (s *Server) taskMaxAttempts() int {
	if s.pipelines != nil {
		if n := s.pipelines.Config().Tasks.MaxAttempts; n > 0 {
			return n
		}
	}
	return 3
}

// The fleet of the pipelines' host (pipeline.Fleet).

func (h pipelineHost) Teams(project string) (map[string]fleet.Team, error) {
	return h.s.fleetTeams(project)
}

func (h pipelineHost) Tasks(project string) ([]fleet.Task, error) { return h.s.fleetTasks(project) }

func (h pipelineHost) ReadTask(rel string) (fleet.Task, []byte, error) { return h.s.fleetRead(rel) }

func (h pipelineHost) UpdateTask(rel string, build func(fleet.Task, []byte) ([]byte, error), actor string) (fleet.Task, error) {
	t, err := h.s.engineUpdate(context.Background(), taskWrite{actor: actor}, rel, build)
	var werr *writeError
	if errors.As(err, &werr) {
		return t, errors.New(werr.msg)
	}
	return t, err
}

func (h pipelineHost) CreateTask(project string, n fleet.NewTask, actor string) (fleet.Task, error) {
	w := taskWrite{actor: actor}
	in, ranks, unlock := h.s.subCard(context.Background(), project, &n)
	defer unlock()
	t, err := h.s.fleetCreate(context.Background(), w, project, n)
	if err == nil {
		err = h.s.renumber(context.Background(), w, in, ranks)
	}
	var werr *writeError
	if errors.As(err, &werr) {
		return t, errors.New(werr.msg)
	}
	return t, err
}

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/projects"
)

const testFleetTeam = "---\ntitle: squadra\ntype: team\ntags: [p, type:team]\n---\n\n# squadra\n\n```team\ncoordinator: capo\nroles:\n" +
	"  capo:\n    run: claude.run\n    delegates_to: [dev]\n  dev:\n    run: claude.run\n    writes: [p/kb]\n```\n"

// seedFleet creates the team p/squadra and a task p/tasks/a.md, through
// the tools so the index has them.
func seedFleet(t *testing.T, s *Server, ctx context.Context, task string) string {
	t.Helper()
	for rel, body := range map[string]string{"p/squadra.md": testFleetTeam, "p/tasks/a.md": task} {
		if res, _ := s.handleCreate(ctx, call(map[string]any{"path": rel, "content": body})); res.IsError {
			t.Fatalf("seed %s: %s", rel, expectError(t, res))
		}
	}
	return "p/tasks/a.md"
}

func fleetTask(status, extra string) string {
	return "---\ntitle: pagina\ntype: task\nstatus: " + status + "\nteam: \"[[p/squadra]]\"\nassignee: dev\n" + extra + "tags: [p, type:task]\n---\n\n# pagina\n\nFai la pagina.\n"
}

func taskOf(t *testing.T, s *Server, rel string) fleet.Task {
	t.Helper()
	task, _, err := s.fleetRead(rel)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTaskTools_ClaimHeartbeatUpdateComplete(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	rel := seedFleet(t, s, ctx, fleetTask("submitted", ""))
	holder := tokenIdentity(auth.AdminToken())

	resultText(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel}))))
	task := taskOf(t, s, rel)
	if task.Status != fleet.Working || task.ClaimedBy != holder || task.Attempts != 1 || task.LeaseUntil.IsZero() {
		t.Fatalf("claimed: %+v", task)
	}
	if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, "status working") {
		t.Fatalf("second claim: %s", msg)
	}
	before := task.LeaseUntil
	resultText(t, mustCall(s.handleTaskHeartbeat(ctx, call(map[string]any{"path": rel}))))
	if after := taskOf(t, s, rel).LeaseUntil; after.Before(before) {
		t.Fatalf("lease went back: %v < %v", after, before)
	}
	resultText(t, mustCall(s.handleTaskUpdate(ctx, call(map[string]any{"path": rel, "status": "review", "message": "Guarda la PR."}))))
	if task = taskOf(t, s, rel); task.Status != fleet.Review {
		t.Fatalf("updated: %+v", task)
	}
	if msg := expectError(t, mustCall(s.handleTaskUpdate(ctx, call(map[string]any{"path": rel, "status": "completed"})))); !strings.Contains(msg, "closing a task completes it") {
		t.Fatalf("update to completed: %s", msg)
	}
	resultText(t, mustCall(s.handleTaskComplete(ctx, call(map[string]any{"path": rel, "report": "Pagina fatta."}))))
	task = taskOf(t, s, rel)
	note, _ := s.vault.Load(rel)
	if task.Status != fleet.Completed || task.ClaimedBy != "" || !strings.Contains(string(note.Content), "## Report\n\nPagina fatta.") ||
		!strings.Contains(string(note.Content), "Guarda la PR.") {
		t.Fatalf("completed: %+v\n%s", task, note.Content)
	}
}

func TestTaskTools_OnlyTheHolderMovesATask(t *testing.T) {
	s, _, _ := newTestServer(t)
	rel := seedFleet(t, s, context.Background(), fleetTask("working", "claimed_by: someone@else\n"))
	msg := expectError(t, mustCall(s.handleTaskComplete(context.Background(), call(map[string]any{"path": rel, "report": "x"}))))
	if !strings.Contains(msg, "held by someone@else") {
		t.Fatalf("complete by another: %s", msg)
	}
	run := &auth.Token{ID: "r1", Name: "run-x-n", Kind: auth.KindRun, RunID: "x", Projects: []string{"p"}, Scopes: []string{auth.ScopeRead}}
	for name, h := range map[string]toolFn{"update": s.handleTaskUpdate, "complete": s.handleTaskComplete, "claim": s.handleTaskClaim, "heartbeat": s.handleTaskHeartbeat} {
		msg = expectError(t, mustCall(h(ctxWithToken(run), call(map[string]any{"path": rel, "status": "working", "report": "x"}))))
		if !strings.Contains(msg, "its pipeline moves and closes the task") {
			t.Fatalf("%s by a run's agent: %s", name, msg)
		}
	}
}

func TestTaskTools_CreateChecksTheTeam(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	obj := seedFleet(t, s, ctx, "---\ntitle: obiettivo\ntype: task\nstatus: working\nteam: \"[[p/squadra]]\"\nassignee: capo\ntags: [p, type:task]\n---\n\n# obiettivo\n")
	res := mustCall(s.handleTaskCreate(ctx, call(map[string]any{"project": "p", "team": "[[p/squadra]]", "assignee": "dev",
		"title": "La pagina", "body": "Fai la pagina.", "parent": "[[p/tasks/a]]", "paths": []any{"web/"}, "budget_usd": 1.5})))
	var out struct {
		Task fleet.Task `json:"task"`
	}
	if err := json.Unmarshal([]byte(resultText(t, res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Task.Parent != obj || out.Task.Status != fleet.Submitted || out.Task.BudgetUSD != 1.5 || !strings.HasPrefix(out.Task.Path, "p/tasks/") {
		t.Fatalf("created: %+v", out.Task)
	}
	for name, args := range map[string]map[string]any{
		"no team":       {"project": "p", "team": "altra", "assignee": "dev", "title": "x"},
		"no role":       {"project": "p", "team": "squadra", "assignee": "ops", "title": "x"},
		"two levels":    {"project": "p", "team": "squadra", "assignee": "dev", "title": "x", "parent": out.Task.Path},
		"no dependency": {"project": "p", "team": "squadra", "assignee": "dev", "title": "x", "depends_on": []any{"p/tasks/zz"}},
		"its objective": {"project": "p", "team": "squadra", "assignee": "dev", "title": "x", "parent": obj, "depends_on": []any{obj}},
		"no title":      {"project": "p", "team": "squadra", "assignee": "dev"},
	} {
		if res := mustCall(s.handleTaskCreate(ctx, call(args))); !res.IsError {
			t.Errorf("%s: created", name)
		}
	}
	// A run token without a team's run behind it creates none.
	run := &auth.Token{ID: "r1", Name: "run-x-n", Kind: auth.KindRun, RunID: "x", Projects: []string{"p"}, Scopes: []string{auth.ScopeRead}}
	msg := expectError(t, mustCall(s.handleTaskCreate(ctxWithToken(run), call(map[string]any{"project": "p", "team": "squadra", "assignee": "dev", "title": "x"}))))
	if !strings.Contains(msg, "runs no pipelines") {
		t.Fatalf("run token: %s", msg)
	}
}

func TestTaskTools_ListAndCreateTeam(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	res := mustCall(s.handleCreateTeam(ctx, call(map[string]any{"project": "p", "name": "squadra", "roles": []any{"capo", "dev", "test"}, "coordinator": "capo"})))
	text := resultText(t, res)
	for _, want := range []string{"p/squadra.md", "p/tasks.md", "p/squadra-tasks.md", "p/pipelines/squadra-work.md", "p/pipelines/squadra-coordinate.md",
		"p/agents/capo.md", "p/agents/dev.md", "p/agents/test.md"} {
		if !strings.Contains(text, want) {
			t.Fatalf("written lacks %s: %s", want, text)
		}
	}
	// The starter profiles (IMP-233), with the team's executor; a role that
	// takes one reads with it, and the lint finds nothing in them.
	for _, name := range []string{"developer", "reviewer", "analyst"} {
		p := "p/profiles/" + name + ".md"
		if !strings.Contains(text, p) {
			t.Fatalf("written lacks %s: %s", p, text)
		}
		n, err := s.vault.Load(p)
		if err != nil || !strings.Contains(string(n.Content), "```profile\nrun: claude.run\n") || !strings.Contains(string(n.Content), "type: profile") {
			t.Fatalf("%s: %v\n%s", p, err, n.Content)
		}
		if problems := fleet.CheckProfile(fleet.FindProfiles(n.Content)[0].Src, p); len(problems) > 0 {
			t.Errorf("%s: %v", p, problems)
		}
	}
	if res, _ := s.handleEdit(ctx, call(map[string]any{"path": "p/squadra.md", "old_string": "  test:\n", "new_string": "  test:\n    profile: reviewer\n"})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	teams, err := s.fleetTeams("p")
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := teams["p/squadra.md"].Role("test"); !ok || !r.Review || r.Access != fleet.AccessRead || r.Profile != "p/profiles/reviewer.md" {
		t.Fatalf("test with the reviewer's profile: %+v %v", r, ok)
	}
	if res := mustCall(s.handleCreateTeam(ctx, call(map[string]any{"project": "p", "name": "squadra"}))); !res.IsError {
		t.Fatal("the same team twice")
	}
	if res := mustCall(s.handleCreateTeam(ctx, call(map[string]any{"project": "p", "name": "terza", "roles": []any{"dev"}, "coordinator": "capo"}))); !res.IsError {
		t.Fatal("a coordinator that is no role")
	}
	// A second team keeps the database and the agent notes there are.
	text = resultText(t, mustCall(s.handleCreateTeam(ctx, call(map[string]any{"project": "p", "name": "altra"}))))
	if strings.Contains(text, "p/tasks.md") || strings.Contains(text, "p/agents/dev.md") || strings.Contains(text, "p/profiles/") {
		t.Fatalf("written again: %s", text)
	}
	if res, _ := s.handleCreate(ctx, call(map[string]any{"path": "p/tasks/a.md", "content": fleetTask("submitted", "")})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	var out struct {
		Teams []map[string]any `json:"teams"`
		Tasks []fleet.Task     `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(resultText(t, mustCall(s.handleTasks(ctx, call(map[string]any{"project": "p", "team": "squadra"}))))), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Teams) != 1 || len(out.Tasks) != 1 || out.Tasks[0].Assignee != "dev" {
		t.Fatalf("tasks: %+v", out)
	}
}

// A task for a room is an objective of the room's team, for its
// coordinator, under the objective of the team that delegates; the room's
// roles take sub-tasks of it, the one sub-task that has some (IMP-233).
func TestTaskTools_ARoomsObjective(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	squadra := strings.Replace(strings.Replace(testFleetTeam, "```team\n", "```team\nrooms:\n  front: \"[[p/front]]\"\n", 1), "delegates_to: [dev]", "delegates_to: [dev, front]", 1)
	front := "---\ntitle: front\ntype: team\n---\n\n```team\ncoordinator: lead\nroles:\n  lead:\n    run: claude.run\n    delegates_to: [ui]\n  ui:\n    run: claude.run\n```\n"
	for rel, body := range map[string]string{"p/squadra.md": squadra, "p/front.md": front} {
		if res, _ := s.handleCreate(ctx, call(map[string]any{"path": rel, "content": body})); res.IsError {
			t.Fatalf("seed %s: %s", rel, expectError(t, res))
		}
	}
	create := func(args map[string]any) (fleet.Task, string) {
		t.Helper()
		args["project"] = "p"
		res := mustCall(s.handleTaskCreate(ctx, call(args)))
		if res.IsError {
			return fleet.Task{}, expectError(t, res)
		}
		var out struct {
			Task fleet.Task `json:"task"`
		}
		if err := json.Unmarshal([]byte(resultText(t, res)), &out); err != nil {
			t.Fatal(err)
		}
		return out.Task, ""
	}
	obj, msg := create(map[string]any{"team": "squadra", "assignee": "capo", "title": "obiettivo"})
	if msg != "" {
		t.Fatal(msg)
	}
	room, msg := create(map[string]any{"team": "squadra", "assignee": "front", "title": "la pagina", "parent": obj.Path})
	if msg != "" || room.Team != "p/front.md" || room.Assignee != "lead" || room.Parent != obj.Path {
		t.Fatalf("the room's objective: %+v %s", room, msg)
	}
	if ui, msg := create(map[string]any{"team": "front", "assignee": "ui", "title": "il bottone", "parent": room.Path}); msg != "" || ui.Parent != room.Path || ui.Team != "p/front.md" {
		t.Fatalf("the room's task: %+v %s", ui, msg)
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"team": "squadra", "assignee": "dev", "title": "x", "parent": room.Path}, "is itself a sub-task"},
		{map[string]any{"team": "squadra", "assignee": "nessuno", "title": "x"}, "is no role nor room of p/squadra.md"},
		{map[string]any{"team": "front", "assignee": "ui", "title": "x", "parent": obj.Path}, "is a task of another team"},
	} {
		if _, msg := create(c.args); !strings.Contains(msg, c.want) {
			t.Errorf("%v: %q, want %q", c.args, msg, c.want)
		}
	}
}

// The task trigger through the vault's own host: it takes a ready objective
// for its coordinator's run, whose run token gives tasks only to the roles
// it delegates to, under its own task, and moves none.
func TestTaskTools_ACoordinatorsRunDelegates(t *testing.T) {
	s, _, _ := newTestServer(t)
	pstore, err := projects.Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := pstore.Set("p", projects.Flags{UsePipelines: true}); err != nil {
		t.Fatal(err)
	}
	s.SetProjects(pstore)
	s.SetPipelinesSwitch(true)
	ctx := context.Background()
	obj := seedFleet(t, s, ctx, "---\ntitle: obiettivo\ntype: task\nstatus: submitted\nteam: \"[[p/squadra]]\"\nassignee: capo\ntags: [p, type:task]\n---\n\n# obiettivo\n")
	coordina := "---\ntype: pipeline\n---\n\n```pipeline\ntrigger: {on: task, roles: [capo]}\nnodes:\n  - {id: w, use: wait.call}\n```\n"
	if res, _ := s.handleCreate(ctx, call(map[string]any{"path": "p/pipelines/coordina.md", "content": coordina})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	store, err := jobs.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	runner := jobs.NewRunner(store, jobs.Options{Workers: 1, Poll: 10 * time.Millisecond, Lease: time.Minute})
	e := pipeline.New(s.PipelineHost(), runner, pipeline.Config{Location: time.UTC}, nil, nil)
	s.SetPipelines(e)
	e.TickTasks()
	o := taskOf(t, s, obj)
	runID, ok := strings.CutPrefix(o.ClaimedBy, "run-")
	if o.Status != fleet.Working || !ok || o.Attempts != 1 {
		t.Fatalf("objective: %+v", o)
	}
	run := ctxWithToken(&auth.Token{ID: "r1", Name: "run-" + runID + "-w", Kind: auth.KindRun, RunID: runID, Projects: []string{"p"}, Scopes: []string{auth.ScopeRead}})
	var out struct {
		Task fleet.Task `json:"task"`
	}
	if err := json.Unmarshal([]byte(resultText(t, mustCall(s.handleTaskCreate(run, call(map[string]any{"project": "p", "team": "squadra", "assignee": "dev", "title": "La pagina"}))))), &out); err != nil {
		t.Fatal(err)
	}
	if out.Task.Parent != obj || out.Task.Assignee != "dev" {
		t.Fatalf("sub-task: %+v", out.Task)
	}
	if msg := expectError(t, mustCall(s.handleTaskCreate(run, call(map[string]any{"project": "p", "team": "squadra", "assignee": "capo", "title": "x"})))); !strings.Contains(msg, "does not give tasks to capo") {
		t.Fatalf("to itself: %s", msg)
	}
	if msg := expectError(t, mustCall(s.handleTaskCreate(run, call(map[string]any{"project": "p", "team": "squadra", "assignee": "dev", "title": "x", "parent": out.Task.Path})))); !strings.Contains(msg, "a sub-task of your own task") {
		t.Fatalf("under another task: %s", msg)
	}
	// It moves no task, its own neither: its pipeline does.
	if msg := expectError(t, mustCall(s.handleTaskComplete(run, call(map[string]any{"path": obj, "report": "fatto"})))); !strings.Contains(msg, "its pipeline moves and closes") {
		t.Fatalf("complete its own: %s", msg)
	}
	if o = taskOf(t, s, obj); o.Status != fleet.Working || o.ClaimedBy != "run-"+runID {
		t.Fatalf("objective: %+v", o)
	}
	// Its run's role writes nowhere: a write token is not for it.
	if paths, scoped, err := e.RunWritePaths(runID); err != nil || !scoped || len(paths) != 0 {
		t.Fatalf("write paths %v %v %v", paths, scoped, err)
	}
	// Its role names no tools: its tokens see every plugin of the project
	// (IMP-233).
	if tools, limited, err := e.RunTools(runID); err != nil || limited || tools != nil {
		t.Fatalf("tools %v %v %v", tools, limited, err)
	}
	if tools, limited, err := e.RunTools("none"); err == nil || limited || tools != nil {
		t.Fatalf("a run that is none: %v %v %v", tools, limited, err)
	}
}

// What a run's token writes is kept for the gate of its task, until the
// run ends; another token's writes are not.
func TestTaskTools_ARunsWritesAreKeptForItsGate(t *testing.T) {
	s, _, _ := newTestServer(t)
	store, err := jobs.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	runner := jobs.NewRunner(store, jobs.Options{Workers: 1, Poll: 10 * time.Millisecond, Lease: time.Minute})
	e := pipeline.New(s.PipelineHost(), runner, pipeline.Config{Location: time.UTC}, nil, nil)
	s.SetPipelines(e)
	run := ctxWithToken(&auth.Token{ID: "r1", Name: "run-x-agent", Kind: auth.KindRun, RunID: "x", Projects: []string{"p"},
		Scopes: []string{auth.ScopeRead, auth.ScopeWrite}, WritePaths: []string{"p/kb/"}})
	if res, _ := s.handleCreate(run, call(map[string]any{"path": "p/kb/nota.md", "content": "# nota\n"})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	if res, _ := s.handleAppend(run, call(map[string]any{"path": "p/kb/nota.md", "content": "altro"})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	other := ctxWithToken(&auth.Token{ID: "w1", Name: "w", Projects: []string{"p"}, Scopes: []string{auth.ScopeRead, auth.ScopeWrite}})
	if res, _ := s.handleCreate(other, call(map[string]any{"path": "p/kb/altra.md", "content": "# altra\n"})); res.IsError {
		t.Fatal(expectError(t, res))
	}
	if got := e.RunWrites("x"); len(got) != 1 || got[0] != "p/kb/nota.md" {
		t.Fatalf("run x wrote %v", got)
	}
}

// Tasks created at once with one title are as many tasks, and an objective
// gets no more sub-tasks than it may have.
func TestTaskTools_CreateConcurrently(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.SetWriteLimits(1000, 0)
	ctx := context.Background()
	obj := seedFleet(t, s, ctx, strings.Replace(fleetTask("working", ""), "assignee: dev", "assignee: capo", 1))
	create := func(title, parent string) *mcplib.CallToolResult {
		return mustRes(s.handleTaskCreate(ctx, call(map[string]any{"project": "p", "team": "squadra", "assignee": "dev", "title": title, "parent": parent})))
	}
	atOnce := func(title, parent string) (made int, refused []string) {
		const n = 8
		var wg sync.WaitGroup
		results := make([]*mcplib.CallToolResult, n)
		for i := range n {
			wg.Go(func() { results[i] = create(title, parent) })
		}
		wg.Wait()
		for _, r := range results {
			if r.IsError {
				refused = append(refused, expectError(t, r))
			} else {
				made++
			}
		}
		return made, refused
	}
	if made, refused := atOnce("the same", ""); made != 8 {
		t.Errorf("same title: %d created of 8: %q", made, refused)
	}
	for i := range s.taskMax() - 2 {
		resultText(t, create(fmt.Sprintf("sub %d", i), obj))
	}
	made, refused := atOnce("one more", obj)
	if made != 2 {
		t.Errorf("two places left: %d created", made)
	}
	for _, msg := range refused {
		if !strings.Contains(msg, "max_tasks") {
			t.Errorf("refused: %s", msg)
		}
	}
}

// A list by state is the same whether the index or the file tells it, and a
// claim waits for its project's tasks alone.
func TestTaskTools_ListByStateAndDependencies(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	seedFleet(t, s, ctx, fleetTask("submitted", "depends_on: [\"[[p/tasks/b]]\"]\n"))
	for rel, body := range map[string]string{
		"p/tasks/b.md": fleetTask("completed", ""),
		"p/tasks/c.md": fleetTask("working", ""),
		"p/tasks/d.md": fleetTask("\" failed \"", ""),
		"p/tasks/e.md": fleetTask("[completed]", ""),
		"p/tasks/f.md": fleetTask("submitted", "depends_on: [\"[[p/tasks/c]]\"]\n"),
		"p/tasks/g.md": fleetTask("submitted", "depends_on: [\"[[q/tasks/x]]\"]\n"),
		"p/tasks/h.md": fleetTask("submitted", "depends_on: [\"[[p/../q/tasks/x]]\"]\n"),
		"q/tasks/x.md": fleetTask("completed", ""),
	} {
		if err := s.writeAndIndex(rel, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for status, want := range map[string]string{
		"open":      "a c e f g h",
		"all":       "a b c d e f g h",
		"completed": "b",
		"failed":    "d",
		"working":   "c",
	} {
		var out struct{ Tasks []struct{ Path string } }
		decodeResult(t, mustCall(s.handleTasks(ctx, call(map[string]any{"project": "p", "status": status}))), &out)
		var got []string
		for _, x := range out.Tasks {
			got = append(got, strings.TrimSuffix(strings.TrimPrefix(x.Path, "p/tasks/"), ".md"))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("status %q: %v, want %s", status, got, want)
		}
	}
	for rel, want := range map[string]string{
		"p/tasks/f.md": "waits for p/tasks/c.md (working)",
		"p/tasks/g.md": "waits for q/tasks/x.md, which is no task",
		"p/tasks/h.md": "which is no task",
	} {
		if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, want) {
			t.Errorf("%s: %s", rel, msg)
		}
	}
	resultText(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": "p/tasks/a.md"}))))
}

// A task whose agent went silent is taken again by its path, also where no
// pipeline runs to give it back; at the last attempt it fails.
func TestTaskTools_AnEndedLeaseLetsAnotherClaim(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	rel := seedFleet(t, s, ctx, fleetTask("submitted", ""))
	resultText(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel}))))
	pastLease(t, s, rel, 1)
	other := ctxWithToken(&auth.Token{ID: "w1", Name: "altro", Projects: []string{"p"}, Scopes: []string{auth.ScopeRead, auth.ScopeWrite}})
	resultText(t, mustCall(s.handleTaskClaim(other, call(map[string]any{"path": rel}))))
	task := taskOf(t, s, rel)
	if task.Status != fleet.Working || task.Attempts != 2 || !strings.HasPrefix(task.ClaimedBy, "altro") || !task.LeaseUntil.After(time.Now()) {
		t.Fatalf("claimed again: %+v", task)
	}
	if note := readNote(t, s, rel); !strings.Contains(note, "without a heartbeat (attempt 1 of 3)") {
		t.Fatalf("the note:\n%s", note)
	}
	resultText(t, mustCall(s.handleTaskUpdate(other, call(map[string]any{"path": rel, "status": "review", "message": "Guarda."}))))
	pastLease(t, s, rel, 2)
	if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, "status review") {
		t.Fatalf("a task that waits for a person: %s", msg)
	}
	resultText(t, mustCall(s.handleTaskUpdate(other, call(map[string]any{"path": rel, "status": "working"}))))
	pastLease(t, s, rel, 3)
	if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, "attempt 3 of 3") {
		t.Fatalf("at the last attempt: %s", msg)
	}
	if task = taskOf(t, s, rel); task.Status != fleet.Failed || task.ClaimedBy != "" {
		t.Fatalf("at the last attempt: %+v", task)
	}
}

// setStatus writes a task's status as a person does in its note.
func setStatus(t *testing.T, s *Server, rel, status string, unset ...string) {
	t.Helper()
	out, err := fleet.Set([]byte(readNote(t, s, rel)), map[string]any{fleet.KeyStatus: status}, unset...)
	if err != nil {
		t.Fatal(err)
	}
	resultText(t, mustCall(s.handleUpdate(context.Background(), call(map[string]any{"path": rel, "content": string(out)}))))
}

// An agent that asked and went away leaves no holder for the answer to
// reach: put back to working, another agent takes the task by its path, and
// memory_tasks says so. A person's own task and an objective that waits for
// its sub-tasks are nobody's to take.
func TestTaskTools_AnAnswerWithoutItsHolderIsTakenAgain(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	rel := seedFleet(t, s, ctx, fleetTask("input-required", "attempts: 1\n"))
	if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, "status input-required, it waits for a person") {
		t.Fatalf("while a person decides: %s", msg)
	}
	setStatus(t, s, rel, fleet.Working)
	if out := resultText(t, mustCall(s.handleTasks(ctx, call(map[string]any{"project": "p"})))); !strings.Contains(out, "held by nobody") {
		t.Fatalf("the list says nothing: %s", out)
	}
	resultText(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel}))))
	if task := taskOf(t, s, rel); task.Status != fleet.Working || task.ClaimedBy == "" || task.Attempts != 2 {
		t.Fatalf("taken again: %+v", task)
	}
	setStatus(t, s, rel, fleet.Working, fleet.KeyClaimedBy, fleet.KeyLeaseUntil, fleet.KeyAttempts)
	if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, "status working") {
		t.Fatalf("a person's own task: %s", msg)
	}
	sub := "---\ntitle: sub\ntype: task\nstatus: submitted\nparent: \"[[" + strings.TrimSuffix(rel, ".md") + "]]\"\n---\n"
	resultText(t, mustCall(s.handleCreate(ctx, call(map[string]any{"path": "p/tasks/sub.md", "content": sub}))))
	out, err := fleet.Set([]byte(readNote(t, s, rel)), map[string]any{fleet.KeyAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	resultText(t, mustCall(s.handleUpdate(ctx, call(map[string]any{"path": rel, "content": string(out)}))))
	if msg := expectError(t, mustCall(s.handleTaskClaim(ctx, call(map[string]any{"path": rel})))); !strings.Contains(msg, "status working") {
		t.Fatalf("an objective: %s", msg)
	}
}

// The tasks kept from one listing to the next follow their notes: changed
// by the server or on disk, taken away, and never changed by a caller.
func TestFleetTasks_KeptTasksFollowTheirNotes(t *testing.T) {
	s, _, dir := newTestServer(t)
	ctx := context.Background()
	rel := seedFleet(t, s, ctx, fleetTask("submitted", "depends_on: [\"[[p/tasks/b]]\"]\n"))
	disk := filepath.Join(dir, filepath.FromSlash(rel))
	read := func() fleet.Task {
		t.Helper()
		tasks, err := s.fleetTasks("p")
		if err != nil || len(tasks) != 1 {
			t.Fatalf("%d tasks, %v", len(tasks), err)
		}
		return tasks[0]
	}
	s.vault.SetCacheSize(0)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(disk, old, old); err != nil {
		t.Fatal(err)
	}
	read().DependsOn[0] = "changed by who asked"
	if s.tasksRead["p"][rel].mod.IsZero() {
		t.Error("an old note's task is not kept")
	}
	if got := read(); got.Status != fleet.Submitted || got.DependsOn[0] != "p/tasks/b.md" {
		t.Fatalf("read again: %+v", got)
	}
	// The same size: its time tells.
	raw, err := os.ReadFile(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disk, []byte(strings.Replace(string(raw), "assignee: dev", "assignee: ops", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Assignee != "ops" {
		t.Fatalf("changed on disk: %+v", got)
	}
	// Two changes within the resolution of the file's time.
	now := time.Now()
	for _, who := range []string{"dev", "ops"} {
		if err := os.WriteFile(disk, []byte(strings.Replace(string(raw), "assignee: dev", "assignee: "+who, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(disk, now, now); err != nil {
			t.Fatal(err)
		}
		if got := read(); got.Assignee != who {
			t.Fatalf("changed twice at once: %+v, want %s", got, who)
		}
	}
	if res := mustCall(s.handleDelete(ctx, call(map[string]any{"path": rel}))); res.IsError {
		t.Fatal(expectError(t, res))
	}
	if tasks, _ := s.fleetTasks("p"); len(tasks) != 0 || len(s.tasksRead["p"]) != 0 {
		t.Fatalf("after the delete: %d tasks, %d kept", len(tasks), len(s.tasksRead["p"]))
	}
}

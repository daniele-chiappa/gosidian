package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/parser"
)

// The task nodes (IMP-195): task.context reads the task a run holds, with
// its team, role, agent and the reports it builds on, and writes the
// prompt of its agent; task.update moves it while the run works on it;
// task.complete closes it with the report. Only the run that holds a task
// moves or closes it.

func taskFleet(env *Env) (Fleet, error) {
	fl, ok := env.Engine.host.(Fleet)
	if !ok {
		return nil, errors.New("this server keeps no tasks")
	}
	return fl, nil
}

// taskPath is the task a node names (with.task: its vault path, or its
// path in the project), or the one its run's trigger gave.
func taskPath(env *Env, with map[string]any) (string, error) {
	p, _ := with["task"].(string)
	if p == "" {
		if tr, ok := env.Scope["trigger"].(map[string]any); ok {
			p, _ = tr["task"].(string)
		}
	}
	p = fleet.LinkPath(p, env.Project)
	if p == "" {
		return "", errors.New("with.task: the task's note (the task trigger gives {{ trigger.task }})")
	}
	if !strings.HasPrefix(p, env.Project+"/") {
		// Relative to the project, as the other nodes name notes.
		p = env.Project + "/" + p
	}
	return p, nil
}

// taskOutput is a task as the task nodes give it.
func taskOutput(t fleet.Task) map[string]any {
	return map[string]any{"path": t.Path, "title": t.Title, "status": t.Status, "assignee": t.Assignee, "team": t.Team,
		"parent": t.Parent, "depends_on": nonNil(t.DependsOn), "paths": nonNil(t.Paths), "forbid": nonNil(t.Forbid),
		"budget_usd": t.BudgetUSD, "cost_usd": t.CostUSD, "tokens": t.Tokens, "attempts": t.Attempts, "rounds": t.Rounds, "branch": t.Branch}
}

func nonNil(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

func roleOutput(r fleet.Role) map[string]any {
	return map[string]any{"name": r.Name, "agent": r.Agent, "run": r.Run, "model": r.Model, "effort": r.Effort,
		"max_turns": r.MaxTurns, "max_seconds": r.MaxSeconds, "max_tokens": r.MaxTokens, "access": r.Access, "repo": r.Repo, "host": r.Host,
		"paths": nonNil(r.Paths), "forbid": nonNil(r.Forbid), "checks": r.Checks, "writes": nonNil(r.Writes),
		"preview": r.Preview, "delegates_to": nonNil(r.DelegatesTo), "approve": r.Approve, "review": r.Review,
		"guide": r.Guide, "skills": nonNil(r.Skills), "agents": nonNil(r.Agents), "tools": toolsOutput(r.Tools)}
}

// toolsOutput is a role's tools for a node's output: nil (every plugin of
// the project) stays nil, a list stays a list.
func toolsOutput(ts []string) any {
	if ts == nil {
		return nil
	}
	return nonNil(ts)
}

// body is a note's text below its frontmatter and its title.
func body(content []byte) string { return untitled(parser.BodyAfterFrontmatter(content)) }

// untitled is a note's body without its title, the # heading it starts
// with.
func untitled(b string) string {
	b = strings.TrimLeft(b, "\n")
	if strings.HasPrefix(b, "# ") {
		if i := strings.IndexByte(b, '\n'); i >= 0 {
			b = b[i+1:]
		} else {
			b = ""
		}
	}
	return strings.TrimSpace(b)
}

// AgentPrompt is the system prompt of an agent note (IMP-195): its body
// below its title. link names it as a link or a path, in the project or
// relative to it.
func (env *Env) AgentPrompt(link string) (string, error) {
	p := fleet.LinkPath(link, env.Project)
	if p == "" {
		return "", errors.New("no agent note named")
	}
	if !strings.HasPrefix(p, env.Project+"/") {
		p = env.Project + "/" + p
	}
	nd, err := env.Engine.host.ReadNote(env.Project, p)
	if err != nil {
		return "", fmt.Errorf("the agent note %s: %w", p, err)
	}
	return untitled(nd.Body), nil
}

// readNote reads a note of the run's project (ReadNoteFunc).
func (env *Env) readNote(p string) (NoteData, error) {
	return env.Engine.host.ReadNote(env.Project, p)
}

// readRoleNote reads with read a note role names, with a title; what says
// which one in an error, typ the type it must have, "" for any.
func readRoleNote(read ReadNoteFunc, role fleet.Role, what, p, typ string) (NoteData, error) {
	nd, err := read(p)
	switch {
	case errors.Is(err, ErrNoNote):
		return nd, fmt.Errorf("role %s: %s %s is no note of the project", role.Name, what, p)
	case err != nil:
		return nd, fmt.Errorf("role %s: %s %s: %w", role.Name, what, p, err)
	case typ != "" && !parser.HasType(parser.FrontmatterRawForPath(nd.Path, nd.Raw), typ):
		return nd, fmt.Errorf("role %s: %s %s is no note type: %s", role.Name, what, p, typ)
	}
	if nd.Title = strings.TrimSpace(nd.Title); nd.Title == "" {
		nd.Title = strings.TrimSuffix(path.Base(p), ".md")
	}
	return nd, nil
}

// guideOf is the guide at p as a prompt holds it: whole, under a heading of
// its own.
func guideOf(p string, nd NoteData) promptGuide {
	return promptGuide{title: nd.Title, path: p, text: strings.TrimSpace(fmt.Sprintf("# Guide: %s (%s)\n\n%s", nd.Title, p, untitled(nd.Body)))}
}

// withPromptNotes adds to system, the prompt of a role's agent, the guides
// and the skills of the role (IMP-233), each whole under a heading of its
// own, within [agents] max_prompt_notes: a role over it does not run. It
// gives the guides too, for the role's sub-agents.
func (env *Env) withPromptNotes(system string, team fleet.Team, role fleet.Role) (string, []promptGuide, error) {
	notes := team.PromptNotes(role)
	if len(notes) == 0 {
		return system, nil, nil
	}
	var parts []string
	var guides []promptGuide
	for _, n := range notes {
		what, typ := "guide", ""
		if n.Skill {
			what, typ = "skill", fleet.SkillType
		}
		nd, err := readRoleNote(env.readNote, role, what, n.Path, typ)
		if err != nil {
			return "", nil, err
		}
		if !n.Skill {
			g := guideOf(n.Path, nd)
			guides, parts = append(guides, g), append(parts, g.text)
			continue
		}
		skill := fmt.Sprintf("# Skill: %s (%s)\n\n", nd.Title, n.Path)
		if d, _ := nd.Frontmatter["description"].(string); strings.TrimSpace(d) != "" {
			skill += strings.TrimSpace(d) + "\n\n"
		}
		parts = append(parts, strings.TrimSpace(skill+untitled(nd.Body)))
	}
	added := strings.Join(parts, "\n\n")
	if most := env.Engine.cfg.Tasks.maxPromptNotes(); len(added) > most {
		return "", nil, fmt.Errorf("role %s: its guides and skills are %d bytes, over [agents] max_prompt_notes (%d): give the role fewer, or raise the setting", role.Name, len(added), most)
	}
	if system == "" {
		return added, guides, nil
	}
	return system + "\n\n" + added, guides, nil
}

// report is the report a task closed with last ("" before it closed), at
// most max bytes: one cut says so, and where the whole of it is.
func report(content []byte, path string, max int) string {
	r := fleet.LastSection(content, "Report")
	if len(r) <= max {
		return r
	}
	return clipHead(r, max) + fmt.Sprintf("\n\n(Cut at %d of %d bytes: the whole report is in the note %s, section Report.)", max, len(r), path)
}

// taskCtx is a task with what its agent needs: its team, its role, the
// agent's prompt, the reports it builds on.
type taskCtx struct {
	task fleet.Task
	team fleet.Team
	role fleet.Role
	// teams are the teams of the project, for the rooms a coordinator
	// gives objectives to.
	teams map[string]fleet.Team
	rolePrompt
	prompt        string
	text          string
	maxCost       float64
	paths, forbid []string
	deps, kids    []map[string]any
}

// loadTaskCtx reads the task a node names, with its team, role and agent,
// and writes its agent's prompt, extra at its end.
func loadTaskCtx(env *Env, with map[string]any, extra string) (*taskCtx, error) {
	fl, err := taskFleet(env)
	if err != nil {
		return nil, err
	}
	p, err := taskPath(env, with)
	if err != nil {
		return nil, err
	}
	t, content, err := fl.ReadTask(p)
	if err != nil {
		return nil, fmt.Errorf("the task %s: %w", p, err)
	}
	teams, err := fl.Teams(env.Project)
	if err != nil {
		return nil, err
	}
	c := &taskCtx{task: t, teams: teams}
	var ok bool
	if c.team, ok = teams[t.Team]; !ok {
		return nil, fmt.Errorf("the task's team %s is no team of the project, or its block does not read", t.Team)
	}
	if c.role, ok = c.team.Role(t.Assignee); !ok {
		return nil, fmt.Errorf("the task's role %s is no role of %s", t.Assignee, t.Team)
	}
	if c.rolePrompt, err = env.rolePrompt(c.team, c.role); err != nil {
		return nil, err
	}
	tasks, err := fl.Tasks(env.Project)
	if err != nil {
		return nil, err
	}
	byPath := map[string]fleet.Task{}
	for _, x := range tasks {
		byPath[x.Path] = x
	}
	reportOf := func(x fleet.Task) string {
		_, rc, err := fl.ReadTask(x.Path)
		if err != nil {
			return ""
		}
		return report(rc, x.Path, env.Engine.cfg.Tasks.maxPromptReport())
	}
	for _, d := range t.DependsOn {
		if x, ok := byPath[d]; ok {
			c.deps = append(c.deps, map[string]any{"path": x.Path, "title": x.Title, "status": x.Status, "assignee": x.Assignee, "report": reportOf(x)})
		}
	}
	for _, x := range tasks {
		if x.Parent == t.Path {
			c.kids = append(c.kids, map[string]any{"path": x.Path, "title": x.Title, "status": x.Status, "assignee": x.Assignee,
				"cost_usd": x.CostUSD, "report": reportOf(x)})
		}
	}
	c.paths = append(slices.Clone(c.role.Paths), t.Paths...)
	c.forbid = append(slices.Clone(c.role.Forbid), t.Forbid...)
	c.maxCost = t.BudgetUSD
	if c.maxCost == 0 {
		c.maxCost = c.team.Budget.TaskUSD
	}
	c.text = body(content)
	c.prompt = c.writePrompt(extra)
	return c, nil
}

// reportsNote tells an agent how to read the reports of other tasks: the
// pipeline's facts first, then the agent's own words (IMP-195, the pilot).
const reportsNote = "Each report starts with what the pipeline itself found (the files, the notes written, the checks it ran, the preview, a person's answer, the merge): those are facts. The rest is the agent's own account: a check an agent says it ran is not the pipeline's. A report's headings are two levels below the agent's (its # is ###): the task's note keeps them inside its section."

func (c *taskCtx) writePrompt(extra string) string {
	t, team, role := c.task, c.team, c.role
	var b strings.Builder
	fmt.Fprintf(&b, "You are the role %q of the team %s. Your task: %s\n\n", role.Name, strings.TrimSuffix(team.Path, ".md"), t.Title)
	if c.text != "" {
		b.WriteString(c.text + "\n\n")
	}
	if role.Repo != "" && !role.Commits() {
		// Its executor clones the base: what a task merged is there, an
		// open pull request is not.
		b.WriteString("The repository " + role.Repo + " is there for you to read, as its base branch has it: the work of the tasks merged so far, not that of a pull request still open. You change none of its files.\n")
		if len(c.paths) > 0 {
			b.WriteString("The paths of the repository this task is about: " + strings.Join(c.paths, ", ") + ".\n")
		}
	} else {
		if len(c.paths) > 0 {
			b.WriteString("Change only these paths of the repository: " + strings.Join(c.paths, ", ") + ".\n")
		}
		if len(c.forbid) > 0 {
			b.WriteString("Never change: " + strings.Join(c.forbid, ", ") + ".\n")
		}
	}
	if role.Checks != "" {
		if role.Access == fleet.AccessExec {
			// The commit takes every file left in the work tree that the
			// repository does not ignore: a build of the checks (dist/)
			// would come with it, outside the paths (the lab, 2026-10-27).
			b.WriteString("Run the role's checks in repo/ before you finish: `" + role.Checks + "`. Then delete the files they made that `git status` lists as untracked: the commit takes every file you leave in repo/. The pipeline runs the checks again on your branch, and its run is the one that counts.\n")
		} else {
			b.WriteString("The pipeline runs the role's checks on your branch after you: `" + role.Checks + "`. You cannot run them.\n")
		}
	}
	if len(role.Writes) > 0 {
		b.WriteString("You may write notes of the vault only in: " + strings.Join(role.Writes, ", ") + ".\n")
	}
	if role.Review {
		b.WriteString("\n" + fleet.ReviewInstructions + "\n")
	}
	if len(c.deps) > 0 {
		b.WriteString("\nThe tasks this one builds on, and what they reported. " + reportsNote + "\n")
		for _, d := range c.deps {
			fmt.Fprintf(&b, "\n### %s (%s, %s)\n\n%s\n", d["title"], d["assignee"], d["status"], orNone(d["report"].(string)))
		}
	}
	reviews, readers := false, false
	if len(role.DelegatesTo) > 0 {
		b.WriteString("\nYou coordinate. The roles you give tasks to:\n")
		for _, name := range role.DelegatesTo {
			if room, ok := team.Room(name); ok {
				c.writeRoom(&b, room)
				continue
			}
			r, _ := team.Role(name)
			fmt.Fprintf(&b, "- %s (%s", r.Name, r.Run)
			if r.Commits() {
				fmt.Fprintf(&b, ", repository %s", r.Repo)
			} else if r.Repo != "" {
				fmt.Fprintf(&b, ", reads the repository %s", r.Repo)
				readers = true
			}
			if r.Host != "" {
				fmt.Fprintf(&b, ", host %s", r.Host)
			}
			if r.Repo == "" && r.Host == "" {
				b.WriteString(", no repository nor host: it sees only the vault")
			}
			if len(r.Writes) > 0 {
				fmt.Fprintf(&b, ", writes %s", strings.Join(r.Writes, " "))
			} else if !r.Commits() && r.Host == "" {
				b.WriteString(" and writes nothing")
			}
			if r.Access == fleet.AccessExec {
				b.WriteString(", runs commands")
			}
			if r.Checks != "" {
				fmt.Fprintf(&b, ", checks `%s` run by the pipeline", r.Checks)
			}
			if r.Approve == fleet.ApproveMerge {
				b.WriteString(", merged after a person approves")
			}
			if r.Review {
				b.WriteString(", reviews: its report ends with a verdict and its problems, serious or minor, which the pipeline counts")
				reviews = true
			}
			switch {
			case r.Tools == nil:
			case len(r.Tools) == 0:
				b.WriteString(", no plugin's tools")
			default:
				fmt.Fprintf(&b, ", tools %s", strings.Join(r.Tools, ", "))
			}
			if len(r.Skills) > 0 {
				names := make([]string, len(r.Skills))
				for i, s := range r.Skills {
					names[i] = strings.TrimSuffix(path.Base(s), ".md")
				}
				fmt.Fprintf(&b, ", skills %s", strings.Join(names, ", "))
			}
			b.WriteString(")\n")
		}
		b.WriteString("The pipeline runs a role's checks on the agent's branch and merges after the approval: ask an agent for neither. An agent with a repository edits its files; only one that runs commands can run anything itself.\n")
		b.WriteString("Give the work on a repository only to a role that has it: a role without one cannot open its files, only the reports about them.\n")
		if readers {
			b.WriteString("A role that reads a repository sees its base branch, with the work merged so far: make its task depend on the tasks whose work it reads.\n")
		}
		if team.Split == fleet.SplitCraft {
			b.WriteString("Split the work along a chain of crafts, each task passing its result to the next.\n")
		} else {
			b.WriteString("Split the work by context: give each task a whole piece of it, with what it needs to know, rather than a step of a chain.\n")
		}
		if reviews && team.ReopenOn == fleet.ReopenSerious {
			b.WriteString("A review's report says, among the pipeline's facts, its verdict and how many serious and minor problems it leaves open. Only the serious ones reopen the work: for a review with minor problems only give no task; the work is accepted, and your summary lists those problems as left open. Bring what is made from the reviewed work in line with it (an app's data built from a note) once, after the review that leaves no serious problem, not after each correction.\n")
		} else if reviews {
			b.WriteString("A review's report says, among the pipeline's facts, its verdict and how many serious and minor problems it leaves open: every problem reopens the work (the team's reopen_on: any).\n")
		}
	}
	if len(c.kids) > 0 {
		b.WriteString("\nThe sub-tasks of this objective, and what they reported. " + reportsNote + "\n")
		for _, k := range c.kids {
			fmt.Fprintf(&b, "\n### %s (%s, %s)\n\n%s\n", k["title"], k["assignee"], k["status"], orNone(k["report"].(string)))
		}
	}
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("\n" + extra + "\n")
	}
	return strings.TrimSpace(b.String())
}

// writeRoom tells a coordinator of a room it gives objectives to
// (IMP-233): its team, its coordinator and roles.
func (c *taskCtx) writeRoom(b *strings.Builder, room fleet.Room) {
	rt, ok := c.teams[room.Path]
	if !ok || rt.Coordinator == "" || len(rt.Rooms) > 0 {
		fmt.Fprintf(b, "- %s (a room whose team %s cannot take an objective: give it nothing)\n", room.Name, strings.TrimSuffix(room.Path, ".md"))
		return
	}
	var roles []string
	for _, r := range rt.Roles {
		if r.Name != rt.Coordinator {
			roles = append(roles, r.Name)
		}
	}
	fmt.Fprintf(b, "- %s (a room, the team %s: give it a whole objective, which its coordinator splits among its roles %s; its summary comes back as the report)\n",
		room.Name, strings.TrimSuffix(room.Path, ".md"), strings.Join(roles, ", "))
}

// checksScript is what exec.run runs for the role's checks: in the
// repository's folder, and, with a preview, the build zipped for
// preview.publish. The checks run in a subshell of their own: under sh -e
// a failure on the left of && (npm test && npm run build) does not stop
// the script, the subshell's exit status does.
func (c *taskCtx) checksScript() string {
	if c.role.Checks == "" {
		return ""
	}
	s := "cd repo\n(\n" + c.role.Checks + "\n)\n"
	if c.role.Preview != "" {
		s += "python3 -m zipfile -c ../out/site.zip " + c.role.Preview + "/.\n"
	}
	return s
}

func (c *taskCtx) output() map[string]any {
	team, role := c.team, c.role
	return map[string]any{"task": taskOutput(c.task), "body": c.text, "team": map[string]any{"path": team.Path, "coordinator": team.Coordinator,
		"split": team.Split, "budget": map[string]any{"day_usd": team.Budget.DayUSD, "task_usd": team.Budget.TaskUSD},
		"max_agents": team.MaxAgents, "max_rounds": team.MaxRounds, "alert": nonNil(team.Alert), "approvers": nonNil(team.Approvers)},
		"role": roleOutput(role), "system": c.system, "agents": c.agents, "prompt": c.prompt, "max_cost": c.maxCost,
		"paths": nonNil(c.paths), "forbid": nonNil(c.forbid), "depends_on": orEmpty(c.deps), "children": orEmpty(c.kids),
		"checks_script": c.checksScript(),
		// What a pipeline's when reads: expressions have no operators.
		"flags": map[string]any{"repo": role.Repo != "", "commits": role.Commits(), "checks": role.Checks != "", "preview": role.Preview != "",
			"writes": len(role.Writes) > 0, "coordinator": role.Name == team.Coordinator, "delegates": len(role.DelegatesTo) > 0,
			"approve_merge": role.Approve == fleet.ApproveMerge, "approve_ops": role.Approve == fleet.ApproveOps,
			"approve_none": role.Approve == fleet.ApproveNone}}
}

func taskContext(_ context.Context, env *Env, with map[string]any) (any, error) {
	extra, _ := with["prompt"].(string)
	c, err := loadTaskCtx(env, with, extra)
	if err != nil {
		return nil, err
	}
	out := c.output()
	env.tellLeftOut(out, c.leftOut)
	return out, nil
}

func orNone(s string) string {
	if s == "" {
		return "(no report)"
	}
	return s
}

func orEmpty(xs []map[string]any) []map[string]any {
	if xs == nil {
		return []map[string]any{}
	}
	return xs
}

func taskUpdate(_ context.Context, env *Env, with map[string]any) (any, error) {
	fl, err := taskFleet(env)
	if err != nil {
		return nil, err
	}
	p, err := taskPath(env, with)
	if err != nil {
		return nil, err
	}
	status, _ := with["status"].(string)
	message, _ := with["message"].(string)
	// branch: the branch the next attempt continues ("" none), when the
	// node says one.
	branch, setBranch := with["branch"].(string)
	at := env.Engine.now().In(clock.Location())
	t, err := fl.UpdateTask(p, func(cur fleet.Task, content []byte) ([]byte, error) {
		out, err := fleet.Update(cur, content, "run-"+env.Run.ID, status, message, at)
		if err != nil || !setBranch {
			return out, err
		}
		if b := strings.TrimSpace(branch); b != "" {
			return fleet.Set(out, map[string]any{fleet.KeyBranch: b})
		}
		return fleet.Set(out, nil, fleet.KeyBranch)
	}, Actor(env.Run.Ref))
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": taskOutput(t)}, nil
}

func taskComplete(_ context.Context, env *Env, with map[string]any) (any, error) {
	fl, err := taskFleet(env)
	if err != nil {
		return nil, err
	}
	p, err := taskPath(env, with)
	if err != nil {
		return nil, err
	}
	status, _ := with["status"].(string)
	if status == "" {
		status = fleet.Completed
	}
	text, _ := with["report"].(string)
	at := env.Engine.now().In(clock.Location())
	// A card a person closes (its done_by, or its board's done) goes to
	// review with the report, after its team's own gate: the run lets it go.
	bs, _ := env.Engine.host.(Boards)
	t, err := fl.UpdateTask(p, func(cur fleet.Task, content []byte) ([]byte, error) {
		if status == fleet.Completed && bs != nil && bs.DoneByPerson(cur) {
			return fleet.ToReview(cur, content, "run-"+env.Run.ID, text, at)
		}
		cost, tokens := env.Engine.runSpend(env.Run.ID)
		return fleet.CompleteAttempt(cur, content, "run-"+env.Run.ID, status, text, at, cost, tokens)
	}, Actor(env.Run.Ref))
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": taskOutput(t)}, nil
}

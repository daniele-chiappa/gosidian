package pipeline

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/initprompt"
)

// The sub-agents of a role (IMP-244): the notes type: agent it names, which
// its executor gives its agent to hand work to. They go in the setting
// agents of the agent-run contract, beside system.

// agentsSetting is the setting of an executor that takes sub-agents.
const agentsSetting = "agents"

// subAgentName is what an executor takes as the name of a sub-agent.
var subAgentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// ReadNoteFunc reads a note of a role's project, ErrNoNote when it is none.
type ReadNoteFunc func(path string) (NoteData, error)

// SubAgentProblem is something wrong with the sub-agents of a role.
type SubAgentProblem struct {
	// Path is the sub-agent's note, "" for a problem of all of them.
	Path string
	Msg  string
	// Stops: the role's run stops before its agent. Else it goes on, without
	// what Msg says.
	Stops bool
}

// subAgent is a sub-agent as its note makes it.
type subAgent struct {
	path                      string
	name, description, prompt string
	tools                     []string
}

// setting is a as the executor's setting agents takes it.
func (a subAgent) setting() map[string]any {
	m := map[string]any{"name": a.name, "description": a.description, "prompt": a.prompt}
	if len(a.tools) > 0 {
		m["tools"] = a.tools
	}
	return m
}

// promptGuide is a guide of a role, as its agent and each of its sub-agents
// receive it.
type promptGuide struct{ title, path, text string }

// rolePrompt is what the agent of a role receives before its task.
type rolePrompt struct {
	system string
	// agents are its sub-agents, for the setting agents of its executor.
	agents []any
	// leftOut says which guide did not fit in which sub-agent.
	leftOut []string
}

// rolePrompt reads the prompt of role's agent: its agent note, the guides
// and the skills, and its sub-agents.
func (env *Env) rolePrompt(team fleet.Team, role fleet.Role) (rolePrompt, error) {
	var out rolePrompt
	var err error
	if role.Agent != "" {
		if out.system, err = env.AgentPrompt(role.Agent); err != nil {
			return out, fmt.Errorf("the agent of role %s: %w", role.Name, err)
		}
	}
	var guides []promptGuide
	if out.system, guides, err = env.withPromptNotes(out.system, team, role); err != nil {
		return out, err
	}
	agents, problems := subAgentsOf(role, guides, env.Engine.cfg.Tasks.maxPromptNotes(), env.readNote)
	for _, p := range problems {
		if p.Stops {
			return out, errors.New(p.Msg)
		}
		out.leftOut = append(out.leftOut, p.Msg)
	}
	out.agents = make([]any, len(agents))
	for i, a := range agents {
		out.agents[i] = a.setting()
	}
	return out, nil
}

// subAgentsOf reads the notes role names as sub-agents, and says all that is
// wrong with them. A note says its name, when to use it and its tools as for
// its anchor (its harness block, else its slug and description); never a
// model: the role's is everybody's. Each gets the role's guides after its own
// text. All together are within most bytes ([agents] max_prompt_notes),
// counted apart from the role's guides and skills: over it by their own
// texts, they stop the run; a guide that would take them over it is left out
// of that sub-agent, whose prompt says so.
func subAgentsOf(role fleet.Role, guides []promptGuide, most int, read ReadNoteFunc) ([]subAgent, []SubAgentProblem) {
	var out []subAgent
	var problems []SubAgentProblem
	names, size := map[string]string{}, 0
	for _, p := range role.Agents {
		stop := func(format string, args ...any) {
			problems = append(problems, SubAgentProblem{Path: p, Msg: fmt.Sprintf("role %s: "+format, append([]any{role.Name}, args...)...), Stops: true})
		}
		nd, err := readRoleNote(read, role, "sub-agent", p, fleet.AgentType)
		if err != nil {
			problems = append(problems, SubAgentProblem{Path: p, Msg: err.Error(), Stops: true})
			continue
		}
		in := initprompt.AnchorInputOf(p, nd.Raw)
		if !subAgentName.MatchString(in.Name) {
			stop("sub-agent %s: the name %q is not letters, digits, - and _, at most 64: give it one with name in its harness block", p, in.Name)
			continue
		}
		if other := names[in.Name]; other != "" {
			stop("the sub-agents %s and %s are both named %s: give one another name in its harness block", other, p, in.Name)
			continue
		}
		names[in.Name] = p
		a := subAgent{path: p, name: in.Name, description: in.Description, prompt: untitled(nd.Body), tools: in.Tools}
		if a.description == "" {
			a.description = nd.Title
		}
		if a.prompt == "" {
			stop("sub-agent %s has no text: its body is its prompt", p)
			continue
		}
		size += len(a.description) + len(a.prompt)
		out = append(out, a)
	}
	if size > most {
		return out, append(problems, SubAgentProblem{Stops: true,
			Msg: fmt.Sprintf("role %s: its sub-agents are %d bytes, over [agents] max_prompt_notes (%d): give the role fewer, or raise the setting", role.Name, size, most)})
	}
	for i := range out {
		a := &out[i]
		for _, g := range guides {
			if with := size + len(g.text); with > most {
				problems = append(problems, SubAgentProblem{Path: a.path,
					Msg: fmt.Sprintf("role %s: sub-agent %s goes without the guide %s: with it the role's sub-agents would be %d bytes, over [agents] max_prompt_notes (%d): shorten the guide, give the role fewer sub-agents, or raise the setting", role.Name, a.path, g.path, with, most)})
				a.prompt += fmt.Sprintf("\n\nThe guide %s (%s) holds for you too, and is too long to be here: if you have a tool that reads the vault, read it before you start.", g.title, g.path)
				continue
			}
			size += len(g.text)
			a.prompt += "\n\n" + g.text
		}
	}
	return out, problems
}

// SubAgentProblems says what is wrong with the sub-agents role names, as its
// runs would say it, for the office's map: what subAgentsOf finds, an
// executor that takes none, tools its accepted manifest does not list. read
// reads the notes of the team's project.
func (e *Engine) SubAgentProblems(team fleet.Team, role fleet.Role, read ReadNoteFunc) []SubAgentProblem {
	if len(role.Agents) == 0 {
		return nil
	}
	var guides []promptGuide
	for _, n := range team.PromptNotes(role) {
		if n.Skill {
			continue
		}
		// A guide that does not read is the role's problem, not theirs.
		if nd, err := readRoleNote(read, role, "guide", n.Path, ""); err == nil {
			guides = append(guides, guideOf(n.Path, nd))
		}
	}
	agents, problems := subAgentsOf(role, guides, e.cfg.Tasks.maxPromptNotes(), read)
	t, ok := e.types.get(role.Run)
	if !ok {
		return problems
	}
	if !declares(t, agentsSetting) {
		return append(problems, SubAgentProblem{Msg: noSubAgents(role).Error(), Stops: true})
	}
	allowed := settingValues(t, "tools")
	if allowed == nil {
		return problems
	}
	for _, a := range agents {
		out := slices.DeleteFunc(slices.Clone(a.tools), func(tool string) bool {
			// gosidian's come with the step's MCP token, not from the manifest.
			return strings.HasPrefix(tool, "mcp__") || slices.Contains(allowed, tool)
		})
		if len(out) == 0 {
			continue
		}
		none := len(out) == len(a.tools)
		then := "it goes without them"
		if none {
			then = "none is left, and the run stops"
		}
		problems = append(problems, SubAgentProblem{Path: a.path, Stops: none,
			Msg: fmt.Sprintf("role %s: sub-agent %s names tools its executor %s does not give (%s): %s", role.Name, a.path, role.Run, strings.Join(out, ", "), then)})
	}
	return problems
}

// noSubAgents is why a role with sub-agents does not run on its executor.
func noSubAgents(role fleet.Role) error {
	return fmt.Errorf("role %s names sub-agents (agents), which its executor %s does not take: a version of its plugin that has them, with its manifest accepted, or a role without them", role.Name, role.Run)
}

// withSubAgents adds a role's sub-agents to what its executor t gets: one
// whose manifest has no such setting stops the run before its agent, which
// would work without them and not say so.
func withSubAgents(args map[string]any, role fleet.Role, t Type, agents []any) error {
	if len(agents) == 0 {
		return nil
	}
	if !declares(t, agentsSetting) {
		return noSubAgents(role)
	}
	args[agentsSetting] = agents
	return nil
}

// tellLeftOut says in a step's output, for the gate and whoever reads it, and
// in the log which guides did not fit in which sub-agents.
func (env *Env) tellLeftOut(out any, leftOut []string) {
	for _, why := range leftOut {
		env.Log.Warn("pipeline: a guide left out of a sub-agent", "why", why)
	}
	if m, ok := out.(map[string]any); ok && len(leftOut) > 0 {
		m["guides_left_out"] = leftOut
	}
}

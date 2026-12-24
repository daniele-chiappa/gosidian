package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gosidian/gosidian/internal/jobs"
)

// TypeChoice is the node that takes one of its exits (IMP-187): the first
// whose case is true, or its default. A node after it says from which exit
// it starts, after: [kind.icons]; one whose exit was not taken finds it
// as it would find a skipped node.
const TypeChoice = "choice"

// choice is the settings of a choice node.
type choice struct {
	cases []choiceCase
	// def is the exit taken when no case is true; "" for none.
	def string
	// end are the exits after which nothing runs, on purpose.
	end []string
}

type choiceCase struct {
	exit string
	// when is the case's expression in a spec, its value while it runs.
	when any
}

// exits are the names a node after the choice may start from.
func (c choice) exits() []string {
	var out []string
	for _, k := range c.cases {
		out = append(out, k.exit)
	}
	if c.def != "" {
		out = append(out, c.def)
	}
	return out
}

// readChoice reads the settings of a choice node, as written or with their
// expressions resolved.
func readChoice(with map[string]any) (choice, error) {
	var c choice
	for k := range with {
		if k != "cases" && k != "default" && k != "end" {
			return c, fmt.Errorf("with.%s: a choice has cases, default and end", k)
		}
	}
	cases, _ := with["cases"].([]any)
	if len(cases) == 0 {
		return c, errors.New("with.cases is a list of {exit, when}, at least one")
	}
	exit := func(v any) (string, error) {
		s, _ := v.(string)
		if !idRe.MatchString(s) {
			return "", fmt.Errorf("exit %q: its name is a text of lowercase letters, digits and _, starting with a letter", render(v))
		}
		if slices.Contains(c.exits(), s) {
			return "", fmt.Errorf("exit %q is there twice: give each case its exit, and a node may start from both (after takes a list)", s)
		}
		return s, nil
	}
	for i, v := range cases {
		m, _ := v.(map[string]any)
		for k := range m {
			if k != "exit" && k != "when" {
				return c, fmt.Errorf("case %d: %s: a case has exit and when", i+1, k)
			}
		}
		name, err := exit(m["exit"])
		if err != nil {
			return c, fmt.Errorf("case %d: %w", i+1, err)
		}
		c.cases = append(c.cases, choiceCase{exit: name, when: m["when"]})
	}
	if v := with["default"]; v != nil {
		name, err := exit(v)
		if err != nil {
			return c, fmt.Errorf("default: %w", err)
		}
		c.def = name
	}
	if v := with["end"]; v != nil {
		list, ok := v.([]any)
		if !ok {
			return c, errors.New("with.end is a list of exits")
		}
		for _, e := range list {
			s, _ := e.(string)
			if !slices.Contains(c.exits(), s) {
				return c, fmt.Errorf("end names %q, which is not one of its exits (%s)", render(e), strings.Join(c.exits(), ", "))
			}
			c.end = append(c.end, s)
		}
	}
	return c, nil
}

// checkChoice says what is wrong with a choice node by itself.
func checkChoice(n *Node) error {
	c, err := readChoice(n.With)
	if err != nil {
		return fmt.Errorf("node %q: %w", n.ID, err)
	}
	for _, k := range c.cases {
		if s, _ := k.when.(string); !oneExpr(s) {
			return fmt.Errorf("node %q: exit %q: when is one {{ }} expression", n.ID, k.exit)
		}
	}
	// With each it would take an exit per element, going on after an error none.
	if n.Each != "" {
		return fmt.Errorf("node %q: a choice takes one exit: it has no each", n.ID)
	}
	if n.OnError == "continue" {
		return fmt.Errorf("node %q: a choice that fails takes no exit: give it a default instead of on_error: continue", n.ID)
	}
	return nil
}

// splitAfter cuts an entry of after: the node, and the exit of a choice it
// starts from, "" for none. No id holds a dot.
func splitAfter(entry string) (node, exit string) {
	node, exit, _ = strings.Cut(entry, ".")
	return node, exit
}

// checkExits verifies the entries of after that name an exit, and that
// every exit of a choice leads somewhere or says it does not.
func (s *Spec) checkExits() error {
	choices := map[string]choice{}
	for _, n := range s.Nodes {
		if n.Use == TypeChoice {
			// buildNode read it: no error is left.
			choices[n.ID], _ = readChoice(n.With)
		}
	}
	from := map[string]string{} // an entry of after to a node that starts from it
	for _, n := range s.Nodes {
		for _, entry := range n.After {
			id, exit := splitAfter(entry)
			c, isChoice := choices[id]
			names := strings.Join(c.exits(), ", ")
			switch {
			case !isChoice && exit != "":
				return fmt.Errorf("node %q: after names %q, but %q has no exits: only a choice has them", n.ID, entry, id)
			case !isChoice:
			case exit == "":
				return fmt.Errorf("node %q: it comes after the choice %q without its exit: after: [%s.<exit>], one or more of %s", n.ID, id, id, names)
			case !slices.Contains(c.exits(), exit):
				return fmt.Errorf("node %q: after names %q, but the choice %q has no exit %q (%s)", n.ID, entry, id, exit, names)
			}
			from[entry] = n.ID
		}
	}
	for _, n := range s.Nodes {
		c := choices[n.ID]
		for _, exit := range c.exits() {
			next, ends := from[n.ID+"."+exit], slices.Contains(c.end, exit)
			switch {
			case next == "" && !ends:
				return fmt.Errorf("node %q: no node starts from its exit %q: write after: [%s.%s] in one, or list it in end when nothing runs after it", n.ID, exit, n.ID, exit)
			case next != "" && ends:
				return fmt.Errorf("node %q: its exit %q is in end, but node %q starts from it", n.ID, exit, next)
			}
		}
	}
	return nil
}

// cycleExit is the first entry with an exit in the cycle that the last
// entry of path closes, "" when the cycle goes through none.
func cycleExit(path []string) string {
	last, _ := splitAfter(path[len(path)-1])
	for i := len(path) - 1; i >= 0; i-- {
		id, exit := splitAfter(path[i])
		if id == last && i < len(path)-1 {
			break
		}
		if exit != "" {
			return path[i]
		}
	}
	return ""
}

// runChoice takes the exit: the first whose case is true, else the default.
func runChoice(_ context.Context, _ *Env, with map[string]any) (any, error) {
	c, err := readChoice(with)
	if err != nil {
		return nil, err
	}
	for _, k := range c.cases {
		if truthy(k.when) {
			return choiceOutput{Exit: k.exit}, nil
		}
	}
	if c.def == "" {
		return nil, fmt.Errorf("no exit to take: none of its cases is true (%s) and it has no default", strings.Join(c.exits(), ", "))
	}
	return choiceOutput{Exit: c.def}, nil
}

type choiceOutput struct {
	Exit string `json:"exit"`
}

// missed says whether st, done, is a choice that did not take exit; exit
// is "" for a node waited for without one.
func missed(st jobs.Step, exit string) bool {
	return exit != "" && takenExit(st) != exit
}

func takenExit(st jobs.Step) string {
	var out choiceOutput
	_ = json.Unmarshal(st.Output, &out)
	return out.Exit
}

// StepSkip is why a step was skipped.
type StepSkip struct {
	// Reason is exit (the choice Choice took the exit Taken, not one the
	// step starts from), after (all it waits for was skipped) or condition
	// (its own when or unless).
	Reason string   `json:"reason"`
	Choice string   `json:"choice,omitempty"`
	Taken  string   `json:"taken,omitempty"`
	After  []string `json:"after,omitempty"`
}

// skipOf is why the node n, skipped, was: read from what it waits for, as
// Engine.decide does.
func skipOf(n *Node, byName map[string]jobs.Step) *StepSkip {
	condition := &StepSkip{Reason: "condition"}
	if len(n.After) == 0 {
		return condition
	}
	out := &StepSkip{Reason: "after", After: n.After}
	for _, entry := range n.After {
		id, exit := splitAfter(entry)
		switch st := byName[id]; {
		case st.Status == jobs.Done && missed(st, exit):
			out.Reason, out.Choice, out.Taken = "exit", id, takenExit(st)
		case st.Status != jobs.Skipped:
			return condition
		}
	}
	return out
}

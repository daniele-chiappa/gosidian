package lint

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/fleet"
)

// maxCircleNames is how many tasks of a circle its issue names: a circle by
// mistake has a few, one made by a script may have thousands.
const maxCircleNames = 20

// checkTaskCycles reports the open tasks that wait for themselves through
// their depends_on, one issue a circle, on its first task by path: the tools
// refuse such a dependency, a note written by hand does not, and the tasks
// then never start, without a word when no objective is over them.
func checkTaskCycles(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	var tasks []fleet.Task
	for _, n := range notes {
		// Only a task that depends on another is on a way round.
		if n.is(fleet.TaskType) && strings.Contains(n.raw, "depends_on") && l.knows(n.Path) {
			tasks = append(tasks, fleet.TaskOf(n.Path, n.fm.Fields()))
		}
	}
	var issues []Issue
	for _, c := range fleet.Circles(tasks) {
		msg := "the task depends on itself"
		if len(c.Loop) > 1 {
			msg = "the tasks depend on each other in a circle: " + firstNames(c.Loop, " → ")
			if len(c.Loop) <= maxCircleNames {
				msg += " → " + c.Loop[0]
			}
		}
		if len(c.Rest) > 0 {
			msg += "; others go round with them: " + firstNames(c.Rest, ", ")
		}
		issues = append(issues, Issue{Severity: SeverityWarning, File: c.Loop[0], Rule: "task-cycle", Message: msg,
			FixHint: "take away one depends_on of the circle: a task starts when those it depends on are completed"})
	}
	return issues, nil
}

// firstNames joins the first maxCircleNames of names, and counts the others.
func firstNames(names []string, sep string) string {
	if len(names) <= maxCircleNames {
		return strings.Join(names, sep)
	}
	return strings.Join(names[:maxCircleNames], sep) + fmt.Sprintf(" and %d more", len(names)-maxCircleNames)
}

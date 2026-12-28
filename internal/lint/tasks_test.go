package lint

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func lintTask(status string, deps ...string) string {
	s := "---\ntitle: T\ntype: task\nstatus: " + status + "\n"
	if len(deps) > 0 {
		s += "depends_on:\n"
	}
	for _, d := range deps {
		s += "  - \"[[" + d + "]]\"\n"
	}
	return s + "---\n\n# T\n"
}

func TestLint_TaskCycle(t *testing.T) {
	l, v, idx := newTestLinter(t)
	// a, c and b in a circle, linked with and without the extension.
	seed(t, v, idx, "p/tasks/a.md", lintTask("submitted", "p/tasks/c"))
	seed(t, v, idx, "p/tasks/b.md", lintTask("submitted", "p/tasks/a.md"))
	seed(t, v, idx, "p/tasks/c.md", lintTask("backlog", "p/tasks/b.md"))
	seed(t, v, idx, "p/tasks/behind.md", lintTask("submitted", "p/tasks/a"))
	seed(t, v, idx, "p/tasks/self.md", lintTask("submitted", "p/tasks/self"))
	// No circle: one of the two is closed, one is of another project, one
	// is no task.
	seed(t, v, idx, "p/tasks/old1.md", lintTask("completed", "p/tasks/old2"))
	seed(t, v, idx, "p/tasks/old2.md", lintTask("submitted", "p/tasks/old1"))
	seed(t, v, idx, "p/tasks/far.md", lintTask("submitted", "q/tasks/far"))
	seed(t, v, idx, "q/tasks/far.md", lintTask("submitted", "p/tasks/far"))
	seed(t, v, idx, "p/tasks/plain.md", lintTask("submitted", "p/plain"))
	seed(t, v, idx, "p/plain.md", strings.Replace(lintTask("submitted", "p/tasks/plain"), "type: task", "type: note", 1))
	run := func(l *Linter, min Severity) string {
		t.Helper()
		issues, err := l.Run(context.Background(), "p", []string{"task-cycle"}, min)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, is := range issues {
			if is.Severity != SeverityWarning || is.Rule != "task-cycle" || is.FixHint == "" {
				t.Errorf("%+v", is)
			}
			got = append(got, is.File+": "+is.Message)
		}
		return strings.Join(got, "\n")
	}
	circle := "p/tasks/a.md: the tasks depend on each other in a circle: p/tasks/a.md → p/tasks/c.md → p/tasks/b.md → p/tasks/a.md"
	itself := "p/tasks/self.md: the task depends on itself"
	if got := run(l, ""); got != circle+"\n"+itself {
		t.Fatalf("issues:\n%s", got)
	}
	if got := run(l, SeverityError); got != "" {
		t.Fatalf("errors only:\n%s", got)
	}
	// Whoever may not learn of a task is not told of it by its circle.
	hidden := New(v, idx).WithKnownNotes(func(p string) bool { return p != "p/tasks/b.md" })
	if got := run(hidden, ""); got != itself {
		t.Fatalf("with a task not known:\n%s", got)
	}
	seed(t, v, idx, "p/tasks/a.md", strings.Replace(lintTask("submitted", "p/tasks/c"), "type: task", "type: task\nlint_disable: [task-cycle]", 1))
	if got := run(l, ""); got != itself {
		t.Fatalf("turned off:\n%s", got)
	}
}

// A circle of many tasks names the first ones and counts the others.
func TestLint_TaskCycle_NamesAFew(t *testing.T) {
	l, v, idx := newTestLinter(t)
	for i := range 30 {
		seed(t, v, idx, fmt.Sprintf("p/tasks/t%02d.md", i), lintTask("submitted", fmt.Sprintf("p/tasks/t%02d", (i+1)%30)))
	}
	issues, err := l.Run(context.Background(), "p", []string{"task-cycle"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || !strings.HasSuffix(issues[0].Message, "p/tasks/t19.md and 10 more") {
		t.Fatalf("issues: %+v", issues)
	}
}

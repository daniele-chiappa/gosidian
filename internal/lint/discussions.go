package lint

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/fleet"
)

// checkDiscussions reports the ```discussion blocks (IMP-265) that do not
// read, on the line of their problem, the notes type: discussion without
// exactly one block, and a discussion whose team is no team of the project
// or has no role it names.
func checkDiscussions(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	const hint = "the format: docs/discussions.md; the problem's line is in the note"
	content := map[string][]byte{}
	for _, n := range notes {
		content[n.Path] = n.Content
	}
	profiles := fleet.ProfilesFrom(func(p string) ([]byte, error) {
		c, ok := content[p]
		if !ok {
			return nil, fmt.Errorf("no note %s", p)
		}
		return c, nil
	})
	var issues []Issue
	add := func(path string, line int, format string, args ...any) {
		issues = append(issues, Issue{Severity: SeverityWarning, File: path, Line: line, Rule: "discussion-invalid",
			Message: fmt.Sprintf(format, args...), FixHint: hint})
	}
	for _, n := range notes {
		if !strings.HasSuffix(strings.ToLower(n.Path), ".md") {
			continue
		}
		blocks := discussion.Find(n.Content)
		if n.is(discussion.NoteType) && len(blocks) != 1 {
			add(n.Path, 0, "a note type: discussion holds one ```discussion block, this one %d", len(blocks))
		}
		for _, b := range blocks {
			spec, problems := discussion.Parse(b.Src, n.Path)
			for _, p := range problems {
				line := b.Line
				if p.Line > 0 {
					line += p.Line
				}
				add(n.Path, line, "the discussion at line %d: %s", b.Line, p.Msg)
			}
			if len(problems) > 0 || spec.Team == "" {
				continue
			}
			src, ok := content[spec.Team]
			teams := fleet.Find(src)
			if !ok || len(teams) != 1 {
				add(n.Path, b.Line, "the discussion at line %d: team %s is no team of the project", b.Line, spec.Team)
				continue
			}
			team, tp := fleet.ParseWith(teams[0].Src, spec.Team, profiles)
			if len(tp) > 0 {
				add(n.Path, b.Line, "the discussion at line %d: its team %s does not read (team-invalid says why)", b.Line, spec.Team)
				continue
			}
			_, cp := discussion.Check(spec, team)
			for _, p := range cp {
				add(n.Path, b.Line, "the discussion at line %d: %s", b.Line, p.Msg)
			}
		}
	}
	return issues, nil
}

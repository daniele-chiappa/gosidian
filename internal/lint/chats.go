package lint

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/chatbot"
)

// checkChats reports the ```chat blocks (IMP-191) that do not read as a
// bot, on the line of their problem, the notes type: chat without exactly
// one block, a block whose pipeline is no note of the project, and one that
// names a secret the project does not have.
func checkChats(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	const hint = "the format: docs/chat.md; the problem's line is in the note"
	paths := map[string]bool{}
	for _, n := range notes {
		paths[n.Path] = true
	}
	var issues []Issue
	for _, n := range notes {
		if !strings.HasSuffix(strings.ToLower(n.Path), ".md") {
			continue
		}
		blocks := chatbot.Find(n.Content)
		if n.is(chatbot.NoteType) && len(blocks) != 1 {
			issues = append(issues, Issue{
				Severity: SeverityWarning, File: n.Path, Rule: "chat-invalid",
				Message: fmt.Sprintf("a note type: chat holds one ```chat block, this one %d", len(blocks)),
				FixHint: hint,
			})
		}
		for _, b := range blocks {
			spec, problems := chatbot.Parse(b.Src, n.Path)
			for _, p := range problems {
				line := b.Line
				if p.Line > 0 {
					line += p.Line
				}
				issues = append(issues, Issue{
					Severity: SeverityWarning, File: n.Path, Line: line, Rule: "chat-invalid",
					Message: fmt.Sprintf("the bot at line %d: %s", b.Line, p.Msg),
					FixHint: hint,
				})
			}
			if len(problems) == 0 && !paths[project+"/"+spec.Pipeline] {
				issues = append(issues, Issue{
					Severity: SeverityWarning, File: n.Path, Line: b.Line, Rule: "chat-invalid",
					Message: fmt.Sprintf("the bot at line %d: pipeline %s is no note of the project", b.Line, spec.Pipeline),
					FixHint: hint,
				})
			}
			if len(problems) == 0 && l.checkSecret != nil {
				for _, p := range spec.SecretProblems(func(name string) error { return l.checkSecret(project, name) }) {
					issues = append(issues, Issue{
						Severity: SeverityWarning, File: n.Path, Line: b.Line, Rule: "chat-invalid",
						Message: fmt.Sprintf("the bot at line %d: %s", b.Line, p.Msg),
						FixHint: "name a secret of this project, or ask the owner of the server to assign it (docs/chat.md)",
					})
				}
			}
		}
	}
	return issues, nil
}

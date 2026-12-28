package lint

import (
	"context"

	"github.com/gosidian/gosidian/internal/pipeline"
)

// WithPipelineTypes sets the node types a pipeline may use (the engine's,
// with its plugins); without it the base node types.
func (l *Linter) WithPipelineTypes(types pipeline.Types) *Linter {
	l.pipelineTypes = types
	return l
}

// WithSecrets tells pipeline-invalid and chat-invalid which secrets a note
// of a project may use: check's error is the reason one may not. Without
// it, on a server without pipelines, the rules say nothing of them.
func (l *Linter) WithSecrets(check func(project, name string) error) *Linter {
	l.checkSecret = check
	return l
}

// checkPipelines reports the pipeline notes (type: pipeline, IMP-167) the
// server would refuse to run: no ```pipeline block, a block that does not
// parse, a node type that does not exist, a reference to a node that does
// not run before. Then the ones that would start and fail, at a node that
// names a secret the project does not have. It checks whether the server
// runs pipelines at all.
func checkPipelines(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	types := l.pipelineTypes
	if types == nil {
		types = pipeline.NewRegistry()
	}
	var issues []Issue
	for _, n := range notes {
		if !n.is(pipeline.NoteType) {
			continue
		}
		p := pipeline.FromNote(n.Path, project, n.Title, n.Content, types)
		if p.Err == nil {
			if l.checkSecret == nil {
				continue
			}
			if err := p.Spec.CheckSecrets(func(name string) error { return l.checkSecret(project, name) }); err != nil {
				issues = append(issues, Issue{
					Severity: SeverityWarning,
					File:     n.Path,
					Rule:     "pipeline-invalid",
					Message:  "a node of the pipeline would fail: " + err.Error(),
					FixHint:  "name a secret of this project, or ask the owner of the server to assign it (docs/pipelines.md, Secrets)",
				})
			}
			continue
		}
		issues = append(issues, Issue{
			Severity: SeverityWarning,
			File:     n.Path,
			Rule:     "pipeline-invalid",
			Message:  "the pipeline cannot run: " + p.Err.Error(),
			FixHint:  "fix the ```pipeline block (format and node types: docs/pipelines.md); memory_pipelines shows the same problem",
		})
	}
	return issues, nil
}

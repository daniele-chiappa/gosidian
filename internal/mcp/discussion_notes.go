package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/discussion"
)

// noteDiscussionProblems leaves a note on the current tool call for a
// ```discussion block of the note just written that does not read, or does
// not fit its team (IMP-265), as noteChatProblems does: it warns and does
// not refuse, and the lint rule discussion-invalid lists it until fixed.
func (s *Server) noteDiscussionProblems(ctx context.Context, rel string, content []byte) {
	if !strings.HasSuffix(strings.ToLower(rel), ".md") {
		return
	}
	spec, problems, ok := discussion.FromNote(rel, content)
	if !ok {
		return
	}
	var msgs []string
	for _, p := range problems {
		msgs = append(msgs, p.String())
	}
	if len(problems) == 0 && spec.Team != "" {
		team, err := s.discussionTeam(spec.Team)
		if err != nil {
			msgs = append(msgs, err.Error())
		} else {
			_, cp := discussion.Check(spec, team)
			for _, p := range cp {
				msgs = append(msgs, p.String())
			}
		}
	}
	if len(msgs) == 0 {
		return
	}
	addCallNote(ctx, fmt.Sprintf(
		"%s: the ```discussion block does not read (%s). The note is saved as written; fix the block with memory_edit (fields: team, topic, participants, observers, chair, wake, limits, messages; docs/discussions.md).",
		rel, strings.Join(msgs, "; ")))
}

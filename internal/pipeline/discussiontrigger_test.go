package pipeline

import (
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/discussion"
	"github.com/gosidian/gosidian/internal/fleet"
)

// Two messages call a role, and its answer to the second comes first: the
// run of the first is given that message all the same.
func TestDiscussionPrompt_HasTheMessageThatCalls(t *testing.T) {
	dc := DiscussionContext{Spec: discussion.Spec{Path: "p/rag.md", Team: "p/squadra.md"}, Status: discussion.StatusOpen,
		Messages: []discussion.Message{
			{ID: "1", Author: "bob", Person: true, To: []string{"dev"}, Text: "La prima domanda."},
			{ID: "2", Author: "bob", Person: true, To: []string{"dev"}, Text: "La seconda domanda."},
			{ID: "3", Author: "dev", By: "run:b", Re: "2", Text: "La seconda risposta."},
		}}
	got := discussionPrompt(dc, fleet.Team{Path: "p/squadra.md"}, "dev", "1", "")
	if strings.Count(got, "La prima domanda.") != 1 || !strings.Contains(got, "The message that calls you, from earlier:") {
		t.Errorf("the prompt:\n%s", got)
	}
	if got = discussionPrompt(dc, fleet.Team{Path: "p/squadra.md"}, "capo", "1", ""); strings.Count(got, "La prima domanda.") != 1 {
		t.Errorf("a role that saw none is given it twice:\n%s", got)
	}
}

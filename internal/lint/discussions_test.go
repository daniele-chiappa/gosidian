package lint

import (
	"context"
	"strings"
	"testing"
)

func TestLint_DiscussionInvalid(t *testing.T) {
	l, v, idx := newTestLinter(t)
	seed(t, v, idx, "p/squadra.md", "---\ntitle: squadra\ntype: team\n---\n\n```team\ncoordinator: capo\nroles:\n  capo:\n    run: claude.run\n    delegates_to: [dev]\n  dev:\n    run: claude.run\n```\n")
	seed(t, v, idx, "p/good.md", "---\ntitle: Good\ntype: discussion\n---\n\n```discussion\nteam: squadra\n```\n")
	// The unknown field on line 2 of the block, which starts on line 3.
	seed(t, v, idx, "p/bad.md", "# Bad\n\n```discussion\nteam: squadra\ncolour: red\n```\n")
	seed(t, v, idx, "p/noteam.md", "# No team\n\n```discussion\nteam: nobody\n```\n")
	seed(t, v, idx, "p/ghost.md", "# Ghost\n\n```discussion\nteam: squadra\nparticipants: [dev, ghost]\n```\n")
	seed(t, v, idx, "p/empty-type.md", "---\ntitle: D\ntype: discussion\n---\n\nNo block.\n")
	issues, err := l.Run(context.Background(), "p", []string{"discussion-invalid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Issue{}
	for _, is := range issues {
		got[is.File] = is
	}
	if is := got["p/bad.md"]; !strings.Contains(is.Message, "colour is no field of a discussion") || is.Line != 5 {
		t.Errorf("bad: %+v", is)
	}
	if is := got["p/noteam.md"]; !strings.Contains(is.Message, "team p/nobody.md is no team of the project") {
		t.Errorf("no team: %+v", is)
	}
	if is := got["p/ghost.md"]; !strings.Contains(is.Message, "ghost is no role of p/squadra.md") {
		t.Errorf("ghost: %+v", is)
	}
	if is := got["p/empty-type.md"]; !strings.Contains(is.Message, "one ```discussion block, this one 0") {
		t.Errorf("empty type: %+v", is)
	}
	if len(got) != 4 {
		t.Errorf("issues: %+v", issues)
	}
}

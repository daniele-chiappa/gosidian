package pipeline

import (
	"testing"

	"github.com/gosidian/gosidian/internal/parser"
)

// An image note of an article is of type image by the index's rule
// (IMP-247): the field whatever its case, the tag only without a field.
func TestIsMediaOf_TypeByTheIndexRule(t *testing.T) {
	for _, c := range []struct {
		meta string
		want bool
	}{
		{"type: image", true}, {"type: Image", true}, {"tags: [p, type:image]", true},
		{"type: doc\ntags: [type:image]", false},
	} {
		raw := "---\ntitle: x\n" + c.meta + "\narticle: \"[[p/a]]\"\n---\n\nbody\n"
		n := NoteData{Path: "p/media/x.md", Raw: []byte(raw),
			Frontmatter: parser.ParseFrontmatterFields(parser.ExtractFrontmatterRaw([]byte(raw)))}
		if got := isMediaOf(n, "p/a.md"); got != c.want {
			t.Errorf("%q: %v, want %v", c.meta, got, c.want)
		}
	}
}

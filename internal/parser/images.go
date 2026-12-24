package parser

import "regexp"

// ImageRef is an image a note shows: the target as written, and whether it
// is an embed, ![[target]], or a markdown image, ![alt](target).
type ImageRef struct {
	Target string
	Embed  bool
}

// noteImageRe matches both forms of an image: the inside of ![[…]] in group
// 1, the target of ![…](…) in group 2 when in angle brackets, else in 3.
var noteImageRe = regexp.MustCompile(`!\[\[([^\]]+)\]\]|!\[[^\]\n]*\]\(\s*(?:<([^>\n]*)>|([^)\s<]+))(?:\s+(?:"[^"\n]*"|'[^'\n]*'))?\s*\)`)

// Images lists the images of a note's body in order, outside code, as often
// as they are there. An embed may as well name a note or another file: the
// caller tells them apart.
func Images(content []byte) []ImageRef {
	var out []ImageRef
	processOutsideCode(afterFrontmatter(string(content)), func(segment string) string {
		for _, m := range noteImageRe.FindAllStringSubmatch(segment, -1) {
			ref := ImageRef{Target: m[2] + m[3]}
			if m[1] != "" {
				ref.Target, _ = SplitWikiLink(m[1])
				ref.Embed = true
			}
			if ref.Target != "" {
				out = append(out, ref)
			}
		}
		return segment
	})
	return out
}

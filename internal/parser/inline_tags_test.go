package parser

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"testing"
)

// tagOracle is the pattern inline #tags were found with before
// eachInlineTag: the scanner must find exactly what it finds.
var tagOracle = regexp.MustCompile(`(^|[\s>(])#([\p{L}_][\p{L}\p{N}_\-/]*)`)

// oracleTags lists what tagOracle finds in s, as "offset of the #:tag".
func oracleTags(s string) []string {
	var out []string
	for _, m := range tagOracle.FindAllStringSubmatchIndex(s, -1) {
		out = append(out, fmt.Sprintf("%d:%s", m[4]-1, s[m[4]:m[5]]))
	}
	return out
}

// scannedTags lists what eachInlineTag finds in s, the same way.
func scannedTags(s string) []string {
	var out []string
	eachInlineTag(s, func(at int, tag string) {
		out = append(out, fmt.Sprintf("%d:%s", at, tag))
	})
	return out
}

var inlineTagSeeds = []string{
	"", "#", "#a", " #a #b", "(#a)", ">#a", "x#a", "##a", "#1a", "#_a",
	"#a-b/c d", "#é", "\v#a", "\f#a", "\r#a", "\xff#a", "#a\xff#b", "#\xffa",
	"#日本 語", "#a#b", "# a", "\t#a\n#b", "#AC1F24", "a #b/ #c", "#a #b",
	"(#(#a", ">>#a>#b", "#-a", "#a_1-2/3/", "x (#tag) [#no] {#no}", "#٣a #a٣",
	"#̀a", "#à", "line\n#start", "#ǅx", "#ⅷ #aⅷ",
}

// oracleLinkTags is linkInlineTags as the renderer did it with the pattern.
func oracleLinkTags(s string) string {
	return tagOracle.ReplaceAllStringFunc(s, func(match string) string {
		m := tagOracle.FindStringSubmatch(match)
		if IsColorTag(m[2]) {
			return match
		}
		return m[1] + `<a class="tag" href="/tags/` + url.PathEscape(m[2]) + `">#` + html.EscapeString(m[2]) + `</a>`
	})
}

func checkInlineTags(t *testing.T, s string) {
	t.Helper()
	if got, want := scannedTags(s), oracleTags(s); !slices.Equal(got, want) {
		t.Errorf("%q: scanner %q, pattern %q", s, got, want)
	}
	if got, want := linkInlineTags(s), oracleLinkTags(s); got != want {
		t.Errorf("%q: links %q, pattern %q", s, got, want)
	}
}

func TestEachInlineTagMatchesThePattern(t *testing.T) {
	for _, s := range inlineTagSeeds {
		checkInlineTags(t, s)
	}
}

func FuzzEachInlineTag(f *testing.F) {
	for _, s := range inlineTagSeeds {
		f.Add(s)
	}
	f.Fuzz(checkInlineTags)
}

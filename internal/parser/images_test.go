package parser

import (
	"slices"
	"testing"
)

func TestImages(t *testing.T) {
	note := "---\ncover: \"![[front.png]]\"\n---\n# T\n" +
		"![[a.png]] and ![x](b.png) then ![[c.png|300]]\n" +
		"| ![[d.png\\|200]] | ![](</vault-files/p/attachments/e f.png> \"title\") |\n" +
		"`![[code.png]]` [link](g.png) [[note]]\n" +
		"```\n![](fenced.png)\n```\n" +
		"> ![](https://example.com/h.png 'q')\n![[a.png]] ![]()\n"
	want := []ImageRef{
		{"a.png", true}, {"b.png", false}, {"c.png", true}, {"d.png", true},
		{"/vault-files/p/attachments/e f.png", false}, {"https://example.com/h.png", false}, {"a.png", true},
	}
	if got := Images([]byte(note)); !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

package parser

import (
	"slices"
	"strings"
)

// HasType says a note whose raw frontmatter is meta is of type t as the
// index reads a field, and so memory_query and the tools that find notes
// by type (IMP-246): by its type when the frontmatter has the key, a
// scalar or a list's items; without the key, by a tag type:<t>. The
// value's case does not count, as for the index's COLLATE NOCASE; types are
// ASCII words.
func HasType(meta, t string) bool { return ReadFrontmatter(meta).HasType(t) }

// HasType is the package's HasType.
func (fm Frontmatter) HasType(t string) bool {
	is := func(v string) bool { return v != "" && strings.EqualFold(v, t) }
	// Each reader keeps a key once.
	if e, ok := entry(fm.Entries(), "type"); ok {
		switch e.Kind {
		case FMScalar:
			return is(e.Text)
		case FMList:
			return slices.ContainsFunc(fm.List("type"), is)
		}
		return false
	}
	return slices.ContainsFunc(fm.Tags(), func(tag string) bool {
		ns, v, _ := strings.Cut(tag, ":")
		return ns == "type" && is(v)
	})
}

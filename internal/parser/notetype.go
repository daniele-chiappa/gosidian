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
func HasType(meta, t string) bool {
	is := func(v string) bool { return v != "" && strings.EqualFold(v, t) }
	es, ok := yamlEntries(meta)
	if !ok {
		es = lineEntries(meta)
	}
	keyed, has := false, false
	for _, e := range es {
		if e.Key != "type" {
			continue
		}
		keyed = true
		switch e.Kind {
		case FMScalar:
			has = has || is(e.Text)
		case FMList:
			has = has || slices.ContainsFunc(FrontmatterList(meta, "type"), is)
		}
	}
	if keyed {
		return has
	}
	var tags []string
	if !ok {
		tags = extractFrontmatterTags(meta)
	} else if e, found := entry(es, "tags"); found {
		tags = listOf(e)
	}
	return slices.ContainsFunc(tags, func(tag string) bool {
		ns, v, _ := strings.Cut(tag, ":")
		return ns == "type" && is(v)
	})
}

package parser

// The calls the tests make that production makes through ExtractNote and
// Frontmatter.

// Extract is ExtractNote's links, tags and title.
func Extract(body []byte) (links []WikiLinkRef, tags []string, title string) {
	x := ExtractNote(body)
	return x.Links, x.Tags, x.Title
}

// ExtractHTML is ExtractHTMLNote's links, tags, title and text.
func ExtractHTML(body []byte) (links []WikiLinkRef, tags []string, title, text string) {
	x := ExtractHTMLNote(body)
	return x.Links, x.Tags, x.Title, x.Body
}

// FrontmatterLinks is the links of raw frontmatter.
func FrontmatterLinks(raw string) []WikiLinkRef { return ReadFrontmatter(raw).Links() }

// Importance is the importance of raw frontmatter.
func Importance(raw string) int { return ReadFrontmatter(raw).Importance() }

// frontmatterTitle is the title of raw frontmatter.
func frontmatterTitle(raw string) string { return ReadFrontmatter(raw).Title() }

// ResolverFunc resolves with a function.
type ResolverFunc func(string) string

func (f ResolverFunc) Resolve(t string) string { return f(t) }

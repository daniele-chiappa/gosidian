package initprompt

import (
	"strings"

	"github.com/gosidian/gosidian/internal/parser"
)

// AnchorInputOf builds the anchor metadata from a type:agent note,
// applying defaults (name/description) and the optional `harness:` frontmatter
// overrides (name, description, model, tools, materialize).
func AnchorInputOf(path string, content []byte) AnchorInput {
	raw := parser.FrontmatterRawForPath(path, content)
	fields := parser.ParseFrontmatterFields(raw)
	slug := anchorSlug(path)
	in := AnchorInput{CanonicalPath: path, Slug: slug, Name: slug, Materialize: true}
	if d, ok := fields["description"].(string); ok {
		in.Description = d
	}
	if h := parser.ExtractFrontmatterBlock(raw, "harness"); h != nil {
		if v, ok := h["name"].(string); ok && strings.TrimSpace(v) != "" {
			in.Name = v
		}
		if v, ok := h["description"].(string); ok && strings.TrimSpace(v) != "" {
			in.Description = v
		}
		if v, ok := h["model"].(string); ok && strings.TrimSpace(v) != "" {
			in.Model = v
		}
		switch v := h["tools"].(type) {
		case []string:
			if len(v) > 0 {
				in.Tools = v
			}
		case string:
			// Scalar form: `tools: all` inherits the CLI's full toolset.
			if strings.EqualFold(strings.TrimSpace(v), "all") {
				in.ToolsAll = true
			}
		}
		// The block parser is untyped: booleans arrive as strings.
		if v, ok := h["materialize"].(string); ok && isFrontmatterFalse(v) {
			in.Materialize = false
		}
	}
	return in
}

// isFrontmatterFalse reports whether an untyped harness scalar spells a
// negative boolean.
func isFrontmatterFalse(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "false", "no", "off":
		return true
	}
	return false
}

// anchorSlug derives the anchor file basename (without extension) from the
// vault note path: "plancia/agents/frontend-engineer.md" → "frontend-engineer".
func anchorSlug(path string) string {
	base := path
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	low := strings.ToLower(base)
	for _, ext := range []string{".md", ".html"} {
		if strings.HasSuffix(low, ext) {
			return base[:len(base)-len(ext)]
		}
	}
	return base
}

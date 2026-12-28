package mcp

import (
	"slices"
	"sync"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/projects"
)

// projectHidden reports whether the named project has HiddenFromMCP=true in
// the projects flag store. Returns false when the store is unwired (legacy
// behaviour) or the project has no entry (default zero-Flags).
func (s *Server) projectHidden(name string) bool {
	if s == nil || s.projects == nil || name == "" {
		return false
	}
	return s.projects.Get(name).HiddenFromMCP
}

// rejectIfHidden returns an MCP error tool-result when name refers to a
// project explicitly named by the caller and that project is marked
// HiddenFromMCP. Used by tools that accept a project= argument so the agent
// gets a clear signal ("hidden by config") instead of an empty result. nil
// return means the call may proceed.
func (s *Server) rejectIfHidden(name string) *mcp.CallToolResult {
	if !s.projectHidden(name) {
		return nil
	}
	return mcp.NewToolResultErrorf("project %q is hidden from MCP by config", name)
}

// hiddenProjects lists the projects marked HiddenFromMCP, for filters that
// run inside a query (memory_search) rather than on its output.
func (s *Server) hiddenProjects() []string {
	if s == nil || s.projects == nil {
		return nil
	}
	var out []string
	for _, e := range s.projects.All() {
		if e.HiddenFromMCP {
			out = append(out, e.Name)
		}
	}
	return out
}

// pathInHiddenProject returns true when the path belongs to a project marked
// HiddenFromMCP. Used to filter list-style tool outputs without a project
// argument. Reuses the package-level topLevelProject helper.
func (s *Server) pathInHiddenProject(path string) bool {
	return s.projectHidden(topLevelProject(path))
}

// readable says whether tok may read the file at a clean path: in its
// project scope, in no project hidden from MCP.
func (s *Server) readable(tok *auth.Token) func(path string) bool {
	return func(p string) bool { return tok.AllowsPath(p) && !s.pathInHiddenProject(p) }
}

// knownNotes says of which notes tok may learn that they are there, from a
// link that reaches them (BUG-179): those of the projects it reads, and those
// that are no secret, of a public project and of the global project, whose
// skills and agents the bootstrap gives every token. Any other note is, to
// tok, as one that is not there, and so is, to every token, one of a project
// hidden from MCP. nil, every note, for a token of the whole vault with no
// project hidden. For one call: each project is worked out once.
func (s *Server) knownNotes(tok *auth.Token) func(path string) bool {
	hidden := s.hiddenProjects()
	if len(hidden) == 0 && tok.IsAdmin() {
		return nil
	}
	// An account held to its grants does not read the public projects.
	restricted := sync.OnceValue(func() bool {
		if tok.OwnerUserID == "" || s.principalResolver == nil {
			return false
		}
		p, ok := s.principalResolver(tok.OwnerUserID)
		return !ok || p.Restricted
	})
	open := map[string]bool{}
	return func(p string) bool {
		if inProjects(hidden, p) {
			return false
		}
		if tok.AllowsPath(p) {
			return true
		}
		project := auth.ProjectOf(p)
		known, done := open[project]
		if !done {
			known = s.globalEnabled && project == s.globalPublic ||
				s.projectVisibility(project) == projects.VisibilityPublic && !restricted()
			open[project] = known
		}
		return known
	}
}

// readerView is the vault as tok sees it, for the answers that follow links
// (BUG-183): nil for a token of the whole vault with no project hidden from
// MCP. For one call.
func (s *Server) readerView(tok *auth.Token) *index.View {
	known := s.knownNotes(tok)
	if known == nil {
		return nil
	}
	hidden := s.hiddenPaths()
	return &index.View{
		Reads: func(p string) bool { return tok.AllowsPath(p) && !hidden(p) },
		Knows: known,
	}
}

// hiddenPaths is pathInHiddenProject for the many paths of one call: the
// projects hidden from MCP are read once, at the first path.
func (s *Server) hiddenPaths() func(path string) bool {
	hidden := sync.OnceValue(s.hiddenProjects)
	return func(p string) bool { return inProjects(hidden(), p) }
}

// inProjects tells whether path lies in one of the projects named; a note
// at the vault's root lies in none, as for projectHidden.
func inProjects(names []string, path string) bool {
	p := topLevelProject(path)
	return p != "" && slices.Contains(names, p)
}

// projectArg is the project argument of a listing: within the token's
// scope, refused when hidden from MCP; "" for every project.
func (s *Server) projectArg(tok *auth.Token, req mcp.CallToolRequest) (string, *mcp.CallToolResult) {
	project, err := scopedProject(tok, req.GetString("project", ""))
	if err != nil {
		return "", mcp.NewToolResultError(err.Error())
	}
	return project, s.rejectIfHidden(project)
}

// projectVisibility returns who may read the project (public | internal |
// private), or "" when no projects store is wired.
func (s *Server) projectVisibility(name string) string {
	if s == nil || s.projects == nil || name == "" {
		return ""
	}
	return s.projects.Visibility(name)
}

package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/gosidian/gosidian/internal/attach"
)

// bridgePath resolves a bridge_filename to its path in the bridge dir. Only
// the last element of the name counts, as before, so an agent passing the
// whole path of the staged file still works; "." and ".." are refused
// (BUG-102): filepath.Base keeps them, and a package import of "." read the
// whole bridge dir and then removed it, ".." its parent.
func (s *Server) bridgePath(name string) (string, error) {
	if s.bridgeDir == "" {
		return "", errors.New("bridge_filename given but no bridge dir is configured (set GOSIDIAN_MCP_BRIDGE_DIR)")
	}
	base := filepath.Base(name)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return "", fmt.Errorf("bridge_filename %q does not name a file or folder in the bridge dir", name)
	}
	return filepath.Join(s.bridgeDir, base), nil
}

// checkSource checks a source_path: absolute, inside an allowed root once
// symbolic links are resolved, and, where it resolves inside the vault, a
// path the token may read (BUG-103). The allowed roots always hold the
// vault, so without that a token scoped to one project imported another,
// private or hidden from MCP, or the trash, into its own and read it there.
// A vault path must be one the vault addresses (no hidden folder, no state
// dir), in the token's scope, outside the projects hidden from MCP, and not
// hold the state dir; a source holding the whole vault is refused. A bridge
// dir or an upload root the operator put inside the vault is a staging
// place, not vault content: what is in it passes, but for the state dir.
// Returns the resolved path, the one to read: reading p again would follow
// a link swapped in the meantime.
func (s *Server) checkSource(ctx context.Context, p string) (string, error) {
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", errors.New("source_path must be absolute")
	}
	real, err := filepath.EvalSymlinks(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("source_path %q does not exist on the server. %s", p, attach.RemoteSetupHint)
		}
		return "", fmt.Errorf("source_path: %w", err)
	}
	vaultRoot := resolved(s.vault.Root)
	inRoot, staged := false, false
	for _, root := range s.effectiveUploadRoots() {
		r := resolved(root)
		if _, ok := relWithin(r, real); !ok {
			continue
		}
		inRoot = true
		if rel, in := relWithin(vaultRoot, r); in && rel != "." {
			staged = true
		}
	}
	if !inRoot {
		return "", fmt.Errorf("source_path %q is not inside the vault, the bridge dir or an allowed upload root (GOSIDIAN_MCP_ALLOWED_UPLOAD_ROOTS). %s", p, attach.RemoteSetupHint)
	}
	if _, ok := relWithin(real, vaultRoot); ok {
		return "", fmt.Errorf("source_path %q holds the whole vault", p)
	}
	rel, ok := relWithin(vaultRoot, real)
	if !ok {
		return real, nil
	}
	refused := fmt.Errorf("source_path %q is a vault path this token may not read", p)
	if s.vault.InStateDir(rel) || s.vault.HoldsStateDir(rel) {
		return "", refused
	}
	if staged {
		return real, nil
	}
	tok := s.tokenFromContext(ctx)
	vrel, err := s.vault.Rel(rel)
	if err != nil && stagedInHiddenFolder(rel) {
		// Since v2.71.2 a folder staging files in the vault, often a dot
		// folder, is a source only once the operator declares it (BUG-137).
		return "", fmt.Errorf("%w: it is in a hidden folder. A folder inside the vault that stages files for an import is a source only as the bridge dir (GOSIDIAN_MCP_BRIDGE_DIR) or an upload root (GOSIDIAN_MCP_ALLOWED_UPLOAD_ROOTS), which the operator sets", refused)
	}
	if err != nil || tok == nil || !tok.AllowsPath(vrel) || s.pathInHiddenProject(vrel) {
		return "", refused
	}
	return real, nil
}

// stagedInHiddenFolder reports whether the vault-relative path rel lies in
// a hidden folder that could be a staging place: one starting with a dot,
// but for git's and gosidian's own (.git, .gosidian with the trash), which
// are never one.
func stagedInHiddenFolder(rel string) bool {
	segs := strings.Split(rel, "/")
	if segs[0] == ".git" || segs[0] == ".gosidian" {
		return false
	}
	for _, seg := range segs[:len(segs)-1] {
		if len(seg) > 1 && seg[0] == '.' && seg != ".." {
			return true
		}
	}
	return false
}

// checkSourceFile is checkSource for a single file. It is the one check
// of a file's source_path: the ingestion of a note checked it first
// against the roots without resolving the links too (IMP-161).
func (s *Server) checkSourceFile(ctx context.Context, p string) (string, error) {
	real, err := s.checkSource(ctx, p)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(real); err == nil && fi.IsDir() {
		return "", errors.New("source_path is a directory, not a file")
	}
	return real, nil
}

// namesServerFile says whether a memory_ingest call names a file on the
// server, staged or at a source_path.
func namesServerFile(req mcp.CallToolRequest) bool {
	return strings.TrimSpace(req.GetString("bridge_filename", "")) != "" || strings.TrimSpace(req.GetString("source_path", "")) != ""
}

// ingestFile reads the file of a memory_ingest call: staged in the bridge
// dir, at a source_path, or the base64 data; none is the refusal of a call
// with none of them. tooBig refuses a file on the server by its size, as its
// content would be refused, before a file of any size is read in memory.
// staged is the copy in the bridge dir, for the caller to remove once its
// content is in the vault.
func (s *Server) ingestFile(ctx context.Context, req mcp.CallToolRequest, none string, tooBig func(size int64) *mcp.CallToolResult) (data []byte, staged string, errRes *mcp.CallToolResult) {
	bridgeFilename := strings.TrimSpace(req.GetString("bridge_filename", ""))
	sourcePath := strings.TrimSpace(req.GetString("source_path", ""))
	dataB64 := req.GetString("data", "")
	var err error
	switch {
	case bridgeFilename != "":
		if staged, err = s.bridgePath(bridgeFilename); err != nil {
			return nil, "", mcp.NewToolResultError(err.Error())
		}
		if errRes := refuseBig(staged, tooBig); errRes != nil {
			return nil, "", errRes
		}
		data, err = os.ReadFile(staged)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil, "", mcp.NewToolResultErrorf("bridge file %q not found in the bridge dir", filepath.Base(bridgeFilename))
		case err != nil:
			return nil, "", mcp.NewToolResultErrorFromErr("read bridge file", err)
		}
	case sourcePath != "":
		real, err := s.checkSourceFile(ctx, sourcePath)
		if err != nil {
			return nil, "", mcp.NewToolResultError(err.Error())
		}
		if errRes := refuseBig(real, tooBig); errRes != nil {
			return nil, "", errRes
		}
		if data, err = os.ReadFile(real); err != nil {
			return nil, "", mcp.NewToolResultErrorFromErr("read source file", err)
		}
	case dataB64 != "":
		if data, err = base64.StdEncoding.DecodeString(dataB64); err != nil {
			return nil, "", mcp.NewToolResultError("invalid base64: " + err.Error())
		}
	default:
		return nil, "", mcp.NewToolResultError(none)
	}
	return data, staged, nil
}

// refuseBig is tooBig of the file at path; one that cannot be looked at is
// left to its read.
func refuseBig(path string, tooBig func(size int64) *mcp.CallToolResult) *mcp.CallToolResult {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return tooBig(fi.Size())
}

// sourceRoots is effectiveUploadRoots with each root also resolved, for
// the checks that compare a path checkSource resolved with the roots.
func (s *Server) sourceRoots() []string {
	roots := s.effectiveUploadRoots()
	out := append([]string(nil), roots...)
	for _, r := range roots {
		if rr := resolved(r); rr != filepath.Clean(r) {
			out = append(out, rr)
		}
	}
	return out
}

// resolved returns p with its symbolic links resolved, or cleaned when it
// cannot be resolved.
func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// relWithin returns the slash path of p relative to root when p is root or
// lies under it ("." for root itself).
func relWithin(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// Package auth provides Bearer token authentication and project scoping for
// gosidian's HTTP API and MCP server. Tokens are stored as a JSON file,
// tokens.json in the state directory. The plaintext token is returned to
// the user only at creation time; only a SHA-256 hash is persisted.
//
// MCP needs a token: an empty store refuses every request, unless the
// operator opts in to running without tokens ([mcp] open), and then only
// until the first token is created (IMP-146).
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/statefile"
)

const (
	ScopeRead  = "read"
	ScopeWrite = "write"

	tokenPrefix = "gosidian_"
)

// Token is the persisted record of a provisioned token. The plaintext is never
// stored; only Hash.
//
// Project scope: Projects carries the full list a token may span (the
// orchestrator-bus case: one orchestrator token over N agent projects).
// Project remains the legacy single-project field — it is kept populated with
// the first entry so tokens.json written by this version stays readable by
// older binaries (which then see a MORE restrictive single-project token,
// never a wider one). Both empty = admin, sees everything. Always read the
// scope through ProjectList(), never the raw fields.
type Token struct {
	ID               string    `json:"id"`   // short display id (first 8 hex of hash)
	Name             string    `json:"name"` // human-readable label
	Hash             string    `json:"hash"` // hex-encoded sha256 of the full token
	CreatedAt        time.Time `json:"created_at"`
	ExpiresAt        time.Time `json:"expires_at,omitempty"`          // zero = no expiry
	Project          string    `json:"project,omitempty"`             // legacy single project; see ProjectList
	Projects         []string  `json:"projects,omitempty"`            // multi-project scope; see ProjectList
	Scopes           []string  `json:"scopes"`                        // read, write
	OwnerUserID      string    `json:"owner_user_id,omitempty"`       // webauth user id; empty = admin-owned (CLI)
	SelfImproveOptIn bool      `json:"self_improve_opt_in,omitempty"` // opt-in to the self-improve nudge loop (per-token)
	ToolProfile      string    `json:"tool_profile,omitempty"`        // MCP tool surface: "" | "full" (everything) or "core" (worker subset)
	// Kind distinguishes a static bearer ("" — the plaintext is the credential)
	// from an OAuth grant (KindOAuth — minted by the consent flow, IMP-092).
	// A grant is never presented directly: short-lived access tokens resolve
	// to it in memory and the refresh token below renews them. Revoking the
	// record (admin UI, CLI, user-disable cascade) kills both.
	Kind string `json:"kind,omitempty"`
	// ClientID is the OAuth client the grant was issued to (DCR id or CIMD
	// URL); empty for static bearers.
	ClientID string `json:"client_id,omitempty"`
	// RunID is the pipeline run a KindRun token was minted for (IMP-195).
	RunID string `json:"run_id,omitempty"`
	// WritePaths, when set, are the only folders the token writes in:
	// vault-relative, inside its project, each ending with "/". Reading is
	// unchanged. A run of a team's task gets its role's folders (IMP-195).
	// See AllowsWrite.
	WritePaths []string `json:"write_paths,omitempty"`
	// Tools, with LimitTools, are the only plugins' tools the token sees:
	// a plugin's name, for all its tools, or one tool's name
	// (vec-pg_search). A run of a team's task whose role names its tools
	// gets them (IMP-233); LimitTools without Tools sees none. A run token
	// lasts its call: an older binary that reads it sees every tool. See
	// AllowsTool.
	Tools      []string `json:"tools,omitempty"`
	LimitTools bool     `json:"limit_tools,omitempty"`
	// writeFilter, when set, narrows the write scope per project on top of
	// Scopes: the runtime derives it for a token whose owning account may
	// write some of the token's projects but only read others (per-project
	// membership levels). Runtime-only, never persisted; nil means Scopes and
	// the project list alone decide. See AllowsWrite and WithWriteFilter.
	writeFilter func(project string) bool
	// RefreshHash is the sha256 of the current refresh token; rotated on every
	// use. RefreshExpiresAt bounds it independently of ExpiresAt.
	RefreshHash      string    `json:"refresh_hash,omitempty"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at,omitempty"`
	// LastUsedAt is when the token last authenticated a request, kept to
	// lastUsedEvery (IMP-100): zero for a token never used since the field
	// exists.
	LastUsedAt time.Time `json:"last_used_at,omitempty"`
}

// KindOAuth marks a token record minted by the OAuth consent flow (a grant).
const KindOAuth = "oauth"

// KindRun marks a token minted for one call of a plugin's node that asked
// for gosidian's MCP (IMP-193): the run's project, the core profile, and an
// expiry; the call revokes it when it returns.
const KindRun = "run"

// IsOAuthGrant reports whether the record is an OAuth grant rather than a
// static bearer.
func (t *Token) IsOAuthGrant() bool { return t.Kind == KindOAuth }

// Tool profiles: which MCP tool surface a token sees. Empty means full —
// existing tokens keep the whole catalogue (backward compatible). "core"
// exposes only the worker subset (read/write/search/upload/handoff), cutting
// the per-session schema cost for sub-agents.
const (
	ToolProfileFull = "full"
	ToolProfileCore = "core"
)

// ValidToolProfile reports whether p is an accepted tool_profile value.
func ValidToolProfile(p string) bool {
	return p == "" || p == ToolProfileFull || p == ToolProfileCore
}

// IsCoreProfile reports whether the token is restricted to the core tool
// subset. Empty/"full" (and admin tokens, which have no profile) see all.
func (t *Token) IsCoreProfile() bool { return t.ToolProfile == ToolProfileCore }

// HasScope reports whether the token carries the given scope.
func (t *Token) HasScope(s string) bool { return slices.Contains(t.Scopes, s) }

// Expired reports whether the token has reached its expiration.
func (t *Token) Expired() bool {
	return !t.ExpiresAt.IsZero() && time.Now().After(t.ExpiresAt)
}

// ProjectList returns the token's normalized project scope: the multi-project
// list when set, the legacy single Project as a one-element list otherwise,
// nil for admin tokens. All scope decisions go through this accessor so
// records written before the multi-project era keep working unchanged.
func (t *Token) ProjectList() []string {
	if len(t.Projects) > 0 {
		return t.Projects
	}
	if t.Project != "" {
		return []string{t.Project}
	}
	return nil
}

// IsAdmin reports whether the token has no project scope (sees everything).
func (t *Token) IsAdmin() bool { return len(t.ProjectList()) == 0 }

// AllowsProject reports whether the token may operate on the given top-level
// project. Admin tokens allow all.
func (t *Token) AllowsProject(project string) bool {
	list := t.ProjectList()
	return len(list) == 0 || slices.Contains(list, project)
}

// AllowsPath reports whether the token's project scope allows access to the
// given vault-relative note path. Admin tokens allow all; scoped tokens match
// any of their projects as a path prefix.
func (t *Token) AllowsPath(path string) bool {
	list := t.ProjectList()
	if len(list) == 0 {
		return true
	}
	for _, p := range list {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// ProjectOf returns the top-level project folder of a vault-relative path
// ("gosidian/plans/x.md" -> "gosidian"); a bare name is returned as-is.
func ProjectOf(path string) string {
	if i := strings.IndexByte(path, '/'); i >= 0 {
		return path[:i]
	}
	return path
}

// AllowsTool says whether the token sees the tool name of plugin: any,
// unless LimitTools; then only one its Tools name, by the plugin or by
// the tool (IMP-233).
func (t *Token) AllowsTool(plugin, name string) bool {
	return !t.LimitTools || slices.Contains(t.Tools, plugin) || slices.Contains(t.Tools, name)
}

// AllowsWrite reports whether the token may mutate the given vault-relative
// path: it needs the write scope, the path inside its project scope and
// under one of its WritePaths when it has some (IMP-195), and — when the
// runtime narrowed the token to its owner's live access — a write-level
// membership on that project.
func (t *Token) AllowsWrite(path string) bool {
	if !t.HasScope(ScopeWrite) || !t.AllowsPath(path) || !t.InWritePaths(path) {
		return false
	}
	return t.writeFilter == nil || t.writeFilter(ProjectOf(path))
}

// InWritePaths reports whether p lies strictly under one of the token's
// WritePaths, cleaned first so "a/../b" cannot climb out of them; true for
// a token without any (IMP-195).
func (t *Token) InWritePaths(p string) bool {
	if len(t.WritePaths) == 0 {
		return true
	}
	p = path.Clean(p)
	if p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
		return false
	}
	for _, dir := range t.WritePaths {
		if strings.HasPrefix(p, dir) {
			return true
		}
	}
	return false
}

// WithWriteFilter returns a copy of the token whose writes are additionally
// gated by fn (see AllowsWrite). The receiver is left untouched so the stored
// record never carries runtime state.
func (t *Token) WithWriteFilter(fn func(project string) bool) *Token {
	cp := *t
	cp.writeFilter = fn
	return &cp
}

// ScopeLabel renders the project scope for error messages and displays:
// comma-joined projects, or "(admin)" for unscoped tokens.
func (t *Token) ScopeLabel() string {
	list := t.ProjectList()
	if len(list) == 0 {
		return "(admin)"
	}
	return strings.Join(list, ",")
}

// Store is a concurrent-safe token store backed by a JSON file. It
// transparently re-reads the file when its modification time changes, so
// tokens created through the CLI or written by an external process while the
// server is running become effective without a restart (IMP-006 / BUG-004).
type Store struct {
	path   string
	mu     sync.RWMutex
	tokens []Token
	stamp  statefile.Stamp // the file the tokens were read from or written to; zero when absent
}

// lastUsedEvery is how fresh LastUsedAt is kept: a token's use is recorded,
// and written to disk, at most this often (IMP-100).
const lastUsedEvery = 5 * time.Minute

type storeFile struct {
	Tokens []Token `json:"tokens"`
}

// Open loads the token store from the given file path. If the file does not
// exist, an empty store is returned (auth disabled until first token).
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// load reads tokens.json from disk and replaces the in-memory snapshot. A
// missing file is not an error — it resets the store to empty. Caller must
// hold s.mu (write) or be in an initialization context.
func (s *Store) load() error {
	data, stamp, err := statefile.Read(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.tokens = nil
			s.stamp = statefile.Stamp{}
			return nil
		}
		return err
	}
	var sf storeFile
	if len(data) > 0 {
		if err := json.Unmarshal(data, &sf); err != nil {
			// Not read again until it changes: the tokens read before
			// stay, and reloadIfStale says so once.
			s.stamp = stamp
			return fmt.Errorf("parse token file: %w", err)
		}
	}
	s.tokens = sf.Tokens
	s.stamp = stamp
	return nil
}

// reloadIfStale re-reads the file when it is no longer the one loaded:
// another file, another time, or none (statefile.Check). Every mutator calls
// it before touching s.tokens: save() rewrites the whole file, so mutating a
// stale snapshot would silently undo whatever the CLI (or another process)
// wrote in the meantime — a revoked token coming back to life is the worst
// case. Cheap: 1 os.Stat on the hot path, no I/O beyond that unless
// something actually changed. Caller must hold s.mu.Lock().
func (s *Store) reloadIfStale() {
	changed, gone := statefile.Check(s.path, s.stamp)
	if gone {
		if !s.stamp.IsZero() || len(s.tokens) > 0 {
			// File was deleted after being loaded — drop the in-memory copy.
			s.tokens = nil
			s.stamp = statefile.Stamp{}
		}
		return
	}
	if changed {
		before := s.stamp
		if err := s.load(); err != nil && s.stamp != before {
			log.Printf("auth: %s: %v; the tokens read before it stay, and the next change saved writes them over it", s.path, err)
		}
	}
}

// lock starts a change: the file's lock among processes, then s.mu, then the
// file read again when it is no longer the one held (BUG-176). save()
// rewrites the whole file, and a change the CLI made between the reload and
// the save was lost: a token it revoked came back. The file's lock comes
// first, so what only reads never waits for another process.
func (s *Store) lock() (unlock func(), err error) {
	release, err := statefile.Lock(s.path)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.reloadIfStale()
	return func() {
		s.mu.Unlock()
		release()
	}, nil
}

func (s *Store) save() error {
	data, err := json.MarshalIndent(storeFile{Tokens: s.tokens}, "", "  ")
	if err != nil {
		return err
	}
	// The stamp of our own write, so reloadIfStale doesn't re-read it.
	stamp, err := statefile.Write(s.path, data, 0o600)
	if err != nil {
		return err
	}
	s.stamp = stamp
	return nil
}

// Empty reports whether the store has no tokens. MCP still wants a token
// then, unless the operator opted in to token-less access (IMP-146). Also
// triggers a lazy reload, so a token created by the CLI counts at once.
func (s *Store) Empty() bool {
	s.mu.Lock()
	s.reloadIfStale()
	empty := len(s.tokens) == 0
	s.mu.Unlock()
	return empty
}

// List returns a copy of the current tokens (without plaintext).
func (s *Store) List() []Token {
	// Reload first: a token minted by the CLI must count in the scope
	// checks of project operations (projectops) as soon as it exists.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	out := make([]Token, len(s.tokens))
	copy(out, s.tokens)
	return out
}

// Touch records that the token id authenticated a request now, at most
// every lastUsedEvery: a write of the store every few minutes per token in
// use, not one per request. The store reloads the file first, so a token
// the CLI made meanwhile is kept; a failed write only loses the timestamp.
func (s *Store) Touch(id string) {
	now := time.Now().UTC()
	// Recent enough: no write lock and no stat of the file, which every
	// request of an OAuth grant paid (IMP-159).
	s.mu.RLock()
	recent := false
	for i := range s.tokens {
		if s.tokens[i].ID == id {
			recent = now.Sub(s.tokens[i].LastUsedAt) < lastUsedEvery
			break
		}
	}
	s.mu.RUnlock()
	if recent {
		return
	}
	unlock, err := s.lock()
	if err != nil {
		return
	}
	defer unlock()
	for i := range s.tokens {
		if s.tokens[i].ID != id {
			continue
		}
		if now.Sub(s.tokens[i].LastUsedAt) < lastUsedEvery {
			return
		}
		s.tokens[i].LastUsedAt = now
		_ = s.save()
		return
	}
}

// Create generates a new token, stores its hash, and returns the plaintext
// (shown only at creation time) together with the stored record. ownerUserID
// binds the token to a webauth user when the web UI mints it; CLI-created
// tokens pass "" and behave as admin-owned. projects is the scope list (nil
// or empty = admin); entries are trimmed and deduplicated, order preserved.
func (s *Store) Create(name string, projects []string, scopes []string, ttl time.Duration, ownerUserID string) (plaintext string, tok Token, err error) {
	if err := validateCreate(name, scopes); err != nil {
		return "", Token{}, err
	}
	cleanProjects, err := cleanProjectList(projects)
	if err != nil {
		return "", Token{}, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", Token{}, err
	}
	plaintext = tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	tok, err = s.mint(plaintext, name, cleanProjects, scopes, ttl, ownerUserID, nil)
	if err != nil {
		return "", Token{}, err
	}
	return plaintext, tok, nil
}

// CreateGrant persists an OAuth grant: a token record with no presentable
// plaintext (its hash is derived from random bytes that are discarded, so
// Validate can never match it). Access tokens resolve to it by ID and the
// refresh token set with SetRefresh renews them; see internal/oauth. Same
// validation and project normalization as Create.
func (s *Store) CreateGrant(name string, projects []string, scopes []string, ttl time.Duration, ownerUserID, clientID string) (Token, error) {
	if err := validateCreate(name, scopes); err != nil {
		return Token{}, err
	}
	cleanProjects, err := cleanProjectList(projects)
	if err != nil {
		return Token{}, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Token{}, err
	}
	// Not a presentable credential: the "plaintext" hashed here is never
	// returned to anyone.
	// Kind and client set before the one save: the grant was saved as a
	// static token and then saved again (IMP-159).
	return s.mint("grant:"+base64.RawURLEncoding.EncodeToString(raw), name, cleanProjects, scopes, ttl, ownerUserID, func(t *Token) {
		t.Kind = KindOAuth
		t.ClientID = clientID
	})
}

// CreateRun mints the token of one call of a plugin's node (KindRun): the
// project, read or read and write, the core profile, expiring after ttl,
// tagged with runID. writePaths, only with write, narrow its writes to
// those folders of the project; none: the whole project (IMP-195). The run
// tokens a crash left behind, expired, go in the same save. An empty store
// refuses: its first token would turn MCP's tokens on for every client of
// a server that runs without them.
func (s *Store) CreateRun(name, project string, write bool, ttl time.Duration, runID string, writePaths []string) (plaintext string, tok Token, err error) {
	return s.CreateRunLimited(name, project, write, ttl, runID, RunLimits{WritePaths: writePaths})
}

// RunLimits narrow a run token: WritePaths are the only folders a write
// token writes in (IMP-195); Tools, with LimitTools, the only plugins'
// tools it sees (IMP-233).
type RunLimits struct {
	WritePaths []string
	Tools      []string
	LimitTools bool
}

// maxRunTools is the most tools a run token names.
const maxRunTools = 50

// CreateRunLimited is CreateRun with the limits of a run of a team's task.
func (s *Store) CreateRunLimited(name, project string, write bool, ttl time.Duration, runID string, lim RunLimits) (plaintext string, tok Token, err error) {
	writePaths := lim.WritePaths
	if ttl <= 0 {
		return "", Token{}, errors.New("a run token needs an expiry")
	}
	if len(writePaths) > 0 && !write {
		return "", Token{}, errors.New("a read run token has no write paths")
	}
	scopes := []string{ScopeRead}
	if write {
		scopes = append(scopes, ScopeWrite)
	}
	if err := validateCreate(name, scopes); err != nil {
		return "", Token{}, err
	}
	cleanProjects, err := cleanProjectList([]string{project})
	if err != nil {
		return "", Token{}, err
	}
	if len(cleanProjects) != 1 {
		return "", Token{}, errors.New("a run token needs its project")
	}
	cleanPaths, err := cleanWritePaths(cleanProjects[0], writePaths)
	if err != nil {
		return "", Token{}, err
	}
	var tools []string
	if lim.LimitTools {
		if len(lim.Tools) > maxRunTools {
			return "", Token{}, fmt.Errorf("a run token names at most %d tools", maxRunTools)
		}
		for _, t := range lim.Tools {
			if t == "" || strings.ContainsAny(t, " \t\n/") {
				return "", Token{}, fmt.Errorf("%q is no plugin nor tool", t)
			}
			if !slices.Contains(tools, t) {
				tools = append(tools, t)
			}
		}
	} else if len(lim.Tools) > 0 {
		return "", Token{}, errors.New("a run token's tools limit it: LimitTools")
	}
	if s.Empty() {
		return "", Token{}, errors.New("the server has no MCP tokens: a run token would turn them on for every client")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", Token{}, err
	}
	plaintext = tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	s.mu.Lock()
	s.reloadIfStale()
	kept := s.tokens[:0]
	for _, t := range s.tokens {
		if t.Kind != KindRun || !t.Expired() {
			kept = append(kept, t)
		}
	}
	s.tokens = kept
	s.mu.Unlock()
	tok, err = s.mint(plaintext, name, cleanProjects, scopes, ttl, "", func(t *Token) {
		t.Kind = KindRun
		t.ToolProfile = ToolProfileCore
		t.RunID = runID
		t.WritePaths = cleanPaths
		t.Tools, t.LimitTools = tools, lim.LimitTools
	})
	if err != nil {
		return "", Token{}, err
	}
	return plaintext, tok, nil
}

// validateCreate holds the argument checks shared by Create, CreateGrant and
// CreateRunLimited.
func validateCreate(name string, scopes []string) error {
	if name == "" {
		return errors.New("token name required")
	}
	if len(scopes) == 0 {
		return errors.New("at least one scope required")
	}
	for _, sc := range scopes {
		if sc != ScopeRead && sc != ScopeWrite {
			return fmt.Errorf("unknown scope %q", sc)
		}
	}
	return nil
}

// cleanProjectList normalizes and validates a project scope list.
func cleanProjectList(projects []string) ([]string, error) {
	cleanProjects := normalizeProjects(projects)
	for _, p := range cleanProjects {
		if strings.ContainsAny(p, "/\\:") || p == "." || p == ".." || strings.HasPrefix(p, ".") {
			return nil, fmt.Errorf("invalid project name %q", p)
		}
	}
	return cleanProjects, nil
}

// cleanWritePaths normalizes the folders a run token writes in (IMP-195):
// each ends with "/" and lies inside project; an empty, "." or ".."
// segment (a leading "/" included) or a backslash is refused. Duplicates
// go, order stays.
func cleanWritePaths(project string, paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		dir := strings.TrimSuffix(p, "/")
		bad := strings.Contains(dir, "\\")
		for _, seg := range strings.Split(dir, "/") {
			bad = bad || seg == "" || seg == "." || seg == ".."
		}
		if bad {
			return nil, fmt.Errorf("invalid write path %q", p)
		}
		dir += "/"
		if !strings.HasPrefix(dir, project+"/") {
			return nil, fmt.Errorf("write path %q is outside project %q", p, project)
		}
		if !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out, nil
}

// mint builds the record for plaintext, appends it and saves; with is
// applied to it before the save. cleanProjects must already be normalized.
func (s *Store) mint(plaintext, name string, cleanProjects, scopes []string, ttl time.Duration, ownerUserID string, with func(*Token)) (Token, error) {
	hashHex := tokenHash(plaintext)
	tok := Token{
		ID:          hashHex[:8],
		Name:        name,
		Hash:        hashHex,
		CreatedAt:   time.Now().UTC(),
		Scopes:      append([]string(nil), scopes...),
		OwnerUserID: ownerUserID,
	}
	// Legacy field carries the first project so older binaries reading this
	// tokens.json see a narrower (never wider) scope; the full list is only
	// persisted when it actually is a list.
	if len(cleanProjects) > 0 {
		tok.Project = cleanProjects[0]
	}
	if len(cleanProjects) > 1 {
		tok.Projects = cleanProjects
	}
	if ttl != 0 {
		tok.ExpiresAt = tok.CreatedAt.Add(ttl)
	}
	if with != nil {
		with(&tok)
	}

	unlock, err := s.lock()
	if err != nil {
		return Token{}, err
	}
	s.tokens = append(s.tokens, tok)
	if err := s.save(); err != nil {
		s.tokens = s.tokens[:len(s.tokens)-1]
		unlock()
		return Token{}, err
	}
	unlock()
	return tok, nil
}

// ByID returns a copy of the token with the given ID, reloading the file
// first so a revocation made by the CLI is honoured. Used by the OAuth
// access-token resolver on every request.
func (s *Store) ByID(id string) (*Token, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	for i := range s.tokens {
		if s.tokens[i].ID == id {
			out := s.tokens[i]
			return &out, true
		}
	}
	return nil, false
}

// ByRefreshHash returns a copy of the OAuth grant whose current refresh token
// hashes to hash (hex sha256). Constant-time compare per record.
func (s *Store) ByRefreshHash(hash string) (*Token, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	for i := range s.tokens {
		t := &s.tokens[i]
		if t.RefreshHash != "" && subtle.ConstantTimeCompare([]byte(t.RefreshHash), []byte(hash)) == 1 {
			out := *t
			return &out, true
		}
	}
	return nil, false
}

// SetRefresh stores the hash of a grant's current refresh token and its
// expiry, replacing the previous one (rotation). An empty hash clears it.
func (s *Store) SetRefresh(id, refreshHash string, expiresAt time.Time) error {
	return s.update(id, func(t *Token) {
		t.RefreshHash = refreshHash
		t.RefreshExpiresAt = expiresAt
	})
}

// ErrRefreshRotated is returned by RotateRefresh when the grant's refresh
// token is no longer the one presented: another request rotated it first.
var ErrRefreshRotated = errors.New("refresh token already rotated")

// RotateRefresh replaces the grant's refresh token hash oldHash with newHash,
// only while oldHash is still the current one (BUG-111, S1-8: two refreshes
// with one token both passed), and puts the previous values back when the
// save fails, so the token presented stays good for a retry (S1-6).
func (s *Store) RotateRefresh(id, oldHash, newHash string, expiresAt time.Time) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	for i := range s.tokens {
		t := &s.tokens[i]
		if t.ID != id {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(t.RefreshHash), []byte(oldHash)) != 1 {
			return ErrRefreshRotated
		}
		prevHash, prevExp := t.RefreshHash, t.RefreshExpiresAt
		t.RefreshHash, t.RefreshExpiresAt = newHash, expiresAt
		if err := s.save(); err != nil {
			t.RefreshHash, t.RefreshExpiresAt = prevHash, prevExp
			return err
		}
		return nil
	}
	return fmt.Errorf("token %q not found", id)
}

// Revoke deletes a token identified by its ID prefix (first 8 hex of hash).
func (s *Store) Revoke(id string) error {
	// The first token with the id, as before: two tokens may share the
	// 8 hex of an id.
	found := false
	n, err := s.remove(func(t Token) bool {
		if found || t.ID != id {
			return false
		}
		found = true
		return true
	})
	if err == nil && n == 0 {
		return fmt.Errorf("token %q not found", id)
	}
	return err
}

// remove drops the tokens drop picks and saves when it dropped any: how
// many, and the save's error.
func (s *Store) remove(drop func(Token) bool) (int, error) {
	unlock, err := s.lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	n := len(s.tokens)
	s.tokens = slices.DeleteFunc(s.tokens, drop)
	if removed := n - len(s.tokens); removed > 0 {
		return removed, s.save()
	}
	return 0, nil
}

// update applies fn to the token id and saves.
func (s *Store) update(id string, fn func(*Token)) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	for i := range s.tokens {
		if s.tokens[i].ID == id {
			fn(&s.tokens[i])
			return s.save()
		}
	}
	return fmt.Errorf("token %q not found", id)
}

// RenameProject rewrites project from to to in every token's scope, so a
// scoped token follows its project through a rename instead of losing it,
// or reaching a later project that takes the old name (IMP-123). Returns how
// many tokens changed.
func (s *Store) RenameProject(from, to string) (int, error) {
	if from == "" || to == "" || from == to {
		return 0, nil
	}
	unlock, err := s.lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	n := 0
	for i := range s.tokens {
		t := &s.tokens[i]
		changed := t.Project == from
		if changed {
			t.Project = to
		}
		if slices.Contains(t.Projects, from) {
			renamed := make([]string, len(t.Projects))
			for j, p := range t.Projects {
				if p == from {
					p = to
				}
				renamed[j] = p
			}
			t.Projects = normalizeProjects(renamed)
			changed = true
		}
		// Its write folders follow (IMP-195), in a new slice: the copies
		// handed out share the old one.
		if slices.ContainsFunc(t.WritePaths, func(p string) bool { return strings.HasPrefix(p, from+"/") }) {
			renamed := make([]string, len(t.WritePaths))
			for j, p := range t.WritePaths {
				if rest, ok := strings.CutPrefix(p, from+"/"); ok {
					p = to + "/" + rest
				}
				renamed[j] = p
			}
			t.WritePaths = renamed
			changed = true
		}
		if changed {
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.save()
}

// RemoveProject takes a deleted project out of every token's scope, so no
// token reaches a later project that takes the name (IMP-124). A token
// scoped to that project alone is revoked, not emptied: an empty scope
// means admin. A token scoped to several loses that one. Expired tokens are
// cleaned up the same way. Returns how many tokens were revoked and how
// many narrowed; if the save fails nothing changes.
func (s *Store) RemoveProject(name string) (revoked, narrowed int, err error) {
	if name == "" {
		return 0, 0, nil
	}
	unlock, err := s.lock()
	if err != nil {
		return 0, 0, err
	}
	defer unlock()
	kept := make([]Token, 0, len(s.tokens))
	for _, t := range s.tokens {
		list := t.ProjectList()
		if !slices.Contains(list, name) {
			kept = append(kept, t)
			continue
		}
		rest := slices.DeleteFunc(slices.Clone(list), func(p string) bool { return p == name })
		if len(rest) == 0 {
			revoked++
			continue
		}
		// Same shape as mint: Project holds the first project, so a binary
		// that reads only the legacy field sees a narrower scope, never an
		// empty (admin) one; Projects only when there are several.
		t.Project = rest[0]
		t.Projects = nil
		if len(rest) > 1 {
			t.Projects = rest
		}
		narrowed++
		kept = append(kept, t)
	}
	if revoked == 0 && narrowed == 0 {
		return 0, 0, nil
	}
	old := s.tokens
	s.tokens = kept
	if err := s.save(); err != nil {
		s.tokens = old
		return 0, 0, err
	}
	return revoked, narrowed, nil
}

// RevokeByOwner deletes all tokens whose OwnerUserID matches userID. Returns
// the number of tokens revoked. Used by the webauth DisableUser cascade to
// invalidate every MCP credential of a disabled collaborator in one shot.
func (s *Store) RevokeByOwner(userID string) int {
	if userID == "" {
		return 0
	}
	removed, err := s.remove(func(t Token) bool { return t.OwnerUserID == userID })
	if err != nil {
		log.Printf("auth: revoking the tokens of user %s: %v", userID, err)
	}
	return removed
}

// RevokeOAuthByOwner deletes the OAuth grants (Kind == KindOAuth) owned by
// userID and returns how many. Static bearers are left alone: resetting a
// password must end what a browser consent created, not the integrations
// minted on purpose.
func (s *Store) RevokeOAuthByOwner(userID string) int {
	if userID == "" {
		return 0
	}
	removed, err := s.remove(func(t Token) bool { return t.OwnerUserID == userID && t.Kind == KindOAuth })
	if err != nil {
		log.Printf("auth: revoking the OAuth grants of user %s: %v", userID, err)
	}
	return removed
}

// AssignOwnerToOrphans fills the OwnerUserID field of every token that
// doesn't have one with the provided userID. Used on startup after v1.4
// migration to retro-assign legacy tokens to the owner. Returns the number
// of tokens updated.
func (s *Store) AssignOwnerToOrphans(userID string) int {
	if userID == "" {
		return 0
	}
	unlock, err := s.lock()
	if err != nil {
		return 0
	}
	defer unlock()
	updated := 0
	for i := range s.tokens {
		if s.tokens[i].OwnerUserID == "" {
			s.tokens[i].OwnerUserID = userID
			updated++
		}
	}
	if updated == 0 {
		return 0
	}
	_ = s.save()
	return updated
}

// SetSelfImproveOptIn toggles the self-improve opt-in flag on the token
// identified by its ID prefix and persists the change. Used by the admin UI
// and CLI to enrol/withdraw a token from the self-improvement nudge loop
// (plan 20260608-self-improve-feedback-loop). No migration is needed for
// existing tokens.json files: the field is additive and absent records
// deserialize to false.
func (s *Store) SetSelfImproveOptIn(id string, optIn bool) error {
	return s.update(id, func(t *Token) { t.SelfImproveOptIn = optIn })
}

// SetToolProfile assigns the MCP tool profile ("", "full" or "core") to an
// existing token and persists the store.
func (s *Store) SetToolProfile(id, profile string) error {
	if !ValidToolProfile(profile) {
		return fmt.Errorf("invalid tool profile %q (expected core or full)", profile)
	}
	return s.update(id, func(t *Token) { t.ToolProfile = profile })
}

// tokenHash is the sha256 hex a token, or a web session, is stored by.
func tokenHash(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

// Validate takes a plaintext Bearer token and returns the matching stored
// Token. Returns an error if the token is missing, unknown, or expired. A
// lazy mtime-check picks up tokens.json edits made by the CLI after Open()
// (IMP-006).
func (s *Store) Validate(plaintext string) (*Token, error) {
	if plaintext == "" {
		return nil, errors.New("missing token")
	}
	hashHex := tokenHash(plaintext)

	s.mu.Lock()
	s.reloadIfStale()
	s.mu.Unlock()

	s.mu.RLock()
	var found *Token
	for i := range s.tokens {
		t := &s.tokens[i]
		// Constant-time comparison to avoid timing oracles on the hash.
		if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(hashHex)) == 1 {
			out := *t
			found = &out
			break
		}
	}
	s.mu.RUnlock()
	switch {
	case found == nil:
		return nil, errors.New("invalid token")
	case found.Expired():
		return nil, errors.New("token expired")
	}
	if time.Since(found.LastUsedAt) >= lastUsedEvery { // cheap check: no write lock per request
		s.Touch(found.ID)
	}
	return found, nil
}

// AdminToken returns a synthetic admin token for MCP's open mode: no token
// store, or an empty one with [mcp] open. This token has all scopes and no
// project filter; it is never persisted.
func AdminToken() *Token {
	return &Token{
		ID:     "admin",
		Name:   "implicit-admin",
		Scopes: []string{ScopeRead, ScopeWrite},
	}
}

// normalizeProjects trims, drops empties and deduplicates while preserving
// order.
func normalizeProjects(projects []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(projects))
	for _, p := range projects {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// ExtractBearer returns the token from an Authorization: Bearer <token>
// header value. Empty string if not present.
func ExtractBearer(header string) string {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

// Package projects persists per-project settings — visibility, the per-user
// access grants, skip git sync, hidden from MCP, opt-in features — in
// <state-dir>/projects.json. The store is concurrent-safe and reloads
// transparently when the underlying file's mtime changes, so edits from the
// CLI or another process become effective without a restart (mirrors the
// pattern of internal/auth.Store).
//
// Access model (v2.30, IMP-101 / ADR-026): a project's visibility says who
// may READ it — public (every signed-in account, guests included), internal
// (every non-guest account) or private (only accounts holding a grant). WRITE
// and ADMIN always come from a grant, never from visibility; the account's
// role is the ceiling (guests never write, the owner is always admin). A
// project without an entry takes the store's default visibility.
package projects

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/statefile"
)

// Visibility values. See the package doc for what each one grants.
const (
	VisibilityPublic   = "public"
	VisibilityInternal = "internal"
	VisibilityPrivate  = "private"
)

// ValidVisibility reports whether s is an accepted visibility value.
func ValidVisibility(s string) bool {
	return s == VisibilityPublic || s == VisibilityInternal || s == VisibilityPrivate
}

// Flags are the configurable per-project knobs. JSON keys use snake_case
// for human-edited file ergonomics.
type Flags struct {
	SkipGitSync   bool `json:"skip_git_sync,omitempty"`
	HiddenFromMCP bool `json:"hidden_from_mcp,omitempty"`
	// Visibility is who may read the project: public | internal | private.
	// Empty means "not set": Store.Visibility resolves it from the legacy
	// Public flag, then from the store default.
	Visibility string `json:"visibility,omitempty"`
	// Public is the pre-v2.30 visibility flag (true = readable by guests).
	// Read by the one-time migration and by Store.Visibility as a fallback,
	// never written any more; the API still accepts it as an alias.
	Public bool `json:"public,omitempty"`
	// UseGlobals opts the project into the shared "global" projects: when set,
	// the project's session bootstrap merges in the global skills/agents
	// (local entries override global ones with the same title). Default false.
	UseGlobals bool `json:"use_globals,omitempty"`
	// UseAnchors opts the project into local agent-anchor materialisation: when
	// set (and the master switch is on), the session bootstrap returns the set
	// of agent anchors to write/reconcile in the agent's cwd for the active CLI
	// profile. Default false. See plan 20260630-agent-anchors.
	UseAnchors bool `json:"use_anchors,omitempty"`
	// UseTagVocabulary opts the project into the per-project lint tag
	// vocabulary declared in <project>/memory/conventions.md frontmatter
	// (`tag_vocabulary:`, exact tags or "ns:*" wildcards). When unset the
	// declaration is inert and memory_lint checks the built-in closed
	// vocabulary only. Default false. See IMP-075.
	UseTagVocabulary bool `json:"use_tag_vocabulary,omitempty"`
	// LeanReadBootstrap trims memory_bootstrap for tokens that cannot write
	// to the project: directives_block keeps only the sections about
	// reading and the attachments block only the download path. It trades
	// context about how the memory is organized for tokens, so it is off by
	// default (IMP-096 benchmark).
	LeanReadBootstrap bool `json:"lean_read_bootstrap,omitempty"`
	// AllowLocalMirror lets tokens that can read the project list its notes
	// through GET /mcp/manifest, so an agent's machine can keep a read-only
	// copy (IMP-102). It moves the project's notes onto other machines, so
	// a project admin opts in; off by default.
	AllowLocalMirror bool `json:"allow_local_mirror,omitempty"`
	// UsePipelines lets the project's pipeline notes run (IMP-167,
	// ADR-035), when the server's [pipelines] switch is on too. A pipeline
	// writes notes and calls services on the project's behalf, so a project
	// admin opts in; off by default.
	UsePipelines bool `json:"use_pipelines,omitempty"`
	// UseIN gives the project its IN folder (IMP-172, ADR-037): files to
	// work on, under their own names and outside the notes. Turning
	// use_pipelines on turns it on; turning them off leaves it.
	UseIN bool `json:"use_in,omitempty"`
	// TrackINInGit puts the project's IN folder in the vault's git
	// history, but its files over 50 MiB. Off, the managed .gitignore
	// leaves the folder out: the default, as it can hold gigabytes.
	TrackINInGit bool `json:"track_in_git,omitempty"`
	// PipelineTags lets the project's pipelines put git tags on the
	// vault's commits (vault.commit, IMP-201). The tags are the vault's,
	// shared by every project, and go to the remote with the push, so a
	// project admin opts in; off by default.
	PipelineTags bool `json:"pipeline_tags,omitempty"`
	// Since is when the project took its name, in unix nanoseconds: set by
	// projectops.Create, by a rename (Store.Rename) and, from the saved
	// access, by RestoreProject. A note trashed under the name before it
	// came from an earlier project, so only the owner sees or restores it
	// (IMP-124). Zero for projects named before it was recorded.
	Since int64 `json:"since_ns,omitempty"`
}

// Entry is a (name, flags) pair returned by All().
type Entry struct {
	Name string
	Flags
}

// Grant levels, in increasing order. Stored verbatim in projects.json; the
// authz layer maps them onto its ordered Level type.
//   - read:  may read the project even when its visibility would not allow it
//   - write: may also create, edit and delete notes and attachments
//   - admin: may also change the project's settings (visibility, flags,
//     rename, delete) and, from phase 2, manage its grants
const (
	LevelRead  = "read"
	LevelWrite = "write"
	LevelAdmin = "admin"
)

// ValidLevel reports whether s is an accepted grant level.
func ValidLevel(s string) bool { return s == LevelRead || s == LevelWrite || s == LevelAdmin }

// ProjectMember is a per-user grant on a project. The account's role stays
// the ceiling: a guest with a write grant is still read-only. Persisted in a
// separate map from Flags so Flags stays a comparable struct (Set relies on
// `f == Flags{}`). The JSON key is still "members" for file compatibility.
type ProjectMember struct {
	UserID string `json:"user_id"`
	Level  string `json:"level"` // read | write | admin
}

// MemberScopeMembers is the pre-v2.30 global switch value that gated private
// projects behind memberships. Only read by MigrateAccessModel.
const MemberScopeMembers = "members"

// accessModelVersion marks a projects.json already migrated to the
// visibility + grants model. Bump it only with a new migration.
const accessModelVersion = 2

// Store is a concurrent-safe per-project settings store backed by a JSON
// file. Like auth.Store, it re-reads the file when its mtime changes so
// out-of-band edits become effective without a restart.
type Store struct {
	path              string
	mu                sync.RWMutex
	data              map[string]Flags
	members           map[string][]ProjectMember // project -> grants
	teams             map[string]Team            // team id -> team (IMP-101 phase 2)
	memberScope       string                     // legacy switch, consumed by the migration
	defaultVisibility string                     // visibility of projects without an entry; "" = private
	personalOff       bool                       // personal projects for new accounts switched off (IMP-101 phase 3)
	accessModel       int                        // 0 = pre-v2.30 file, accessModelVersion = migrated
	stamp             statefile.Stamp            // the file loaded or written; zero when absent
	reserved          []string                   // names the configuration keeps for its own projects, not persisted
	checkedAt         time.Time                  // last stat of the hot read path (reloadForRead)
}

// staleCheckEvery spaces the file checks of the access lookups: visibility
// and grants run once per project and note of a request, and each stat'ed
// the file (IMP-159). A change made by another process shows within it;
// every write still checks first. A variable for the tests.
var staleCheckEvery = time.Second

type storeFile struct {
	Projects          map[string]Flags           `json:"projects"`
	Members           map[string][]ProjectMember `json:"members,omitempty"`
	Teams             map[string]Team            `json:"teams,omitempty"`
	MemberScope       string                     `json:"member_scope,omitempty"`
	DefaultVisibility string                     `json:"default_visibility,omitempty"`
	PersonalOff       bool                       `json:"personal_projects_off,omitempty"`
	AccessModel       int                        `json:"access_model,omitempty"`
}

// Open loads the store from the given file path. A missing file is not an
// error — it returns an empty store, and the file is created lazily on the
// first write.
func Open(path string) (*Store, error) {
	s := &Store{path: path, data: map[string]Flags{}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Path returns the on-disk path the store reads/writes.
func (s *Store) Path() string { return s.path }

// reset returns the in-memory snapshot to the empty state. Caller holds s.mu.
func (s *Store) reset() {
	s.data = map[string]Flags{}
	s.members = map[string][]ProjectMember{}
	s.teams = map[string]Team{}
	s.memberScope = ""
	s.defaultVisibility = ""
	s.personalOff = false
	s.accessModel = 0
	s.stamp = statefile.Stamp{}
}

// load replaces the in-memory snapshot with what's on disk. Caller must hold
// s.mu in write mode or be in an initialization context.
func (s *Store) load() error {
	data, stamp, err := statefile.Read(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.reset()
			return nil
		}
		return err
	}
	var sf storeFile
	if len(data) > 0 {
		if err := json.Unmarshal(data, &sf); err != nil {
			// Not read again until it changes: what was read before
			// stays, and reloadIfStale says so once.
			s.stamp = stamp
			return fmt.Errorf("parse projects file: %w", err)
		}
	}
	if sf.Projects == nil {
		sf.Projects = map[string]Flags{}
	}
	if sf.Members == nil {
		sf.Members = map[string][]ProjectMember{}
	}
	if sf.Teams == nil {
		sf.Teams = map[string]Team{}
	}
	s.data = sf.Projects
	s.members = sf.Members
	s.teams = sf.Teams
	s.memberScope = sf.MemberScope
	s.defaultVisibility = sf.DefaultVisibility
	s.personalOff = sf.PersonalOff
	s.accessModel = sf.AccessModel
	s.stamp = stamp
	return nil
}

// reloadForRead is reloadIfStale for the access lookups, at most once per
// staleCheckEvery. Caller holds s.mu in write mode.
func (s *Store) reloadForRead() {
	now := time.Now()
	if now.Sub(s.checkedAt) < staleCheckEvery {
		return
	}
	s.checkedAt = now
	s.reloadIfStale()
}

// reloadIfStale re-reads the file when it is no longer the one loaded:
// another file, another time, or none (statefile.Check). Caller must hold
// s.mu in write mode.
func (s *Store) reloadIfStale() {
	changed, gone := statefile.Check(s.path, s.stamp)
	if gone {
		if !s.stamp.IsZero() || len(s.data) > 0 || len(s.members) > 0 || len(s.teams) > 0 || s.memberScope != "" || s.defaultVisibility != "" || s.accessModel != 0 {
			s.reset()
		}
		return
	}
	if changed {
		before := s.stamp
		if err := s.load(); err != nil && s.stamp != before {
			log.Printf("projects: %s: %v; the settings read before it stay, and the next change saved writes them over it", s.path, err)
		}
	}
}

// lock starts a change: the file's lock among processes, then s.mu, then the
// file read again when it is no longer the one held (BUG-176). A change
// the CLI made between the reload and the save was lost. The file's lock comes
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

// save writes the current in-memory snapshot atomically (write+rename, 0o600).
// Caller must hold s.mu in write mode.
func (s *Store) save() error {
	data, err := json.MarshalIndent(storeFile{
		Projects:          s.data,
		Members:           s.members,
		Teams:             s.teams,
		MemberScope:       s.memberScope,
		DefaultVisibility: s.defaultVisibility,
		PersonalOff:       s.personalOff,
		AccessModel:       s.accessModel,
	}, "", "  ")
	if err != nil {
		return err
	}
	stamp, err := statefile.Write(s.path, data, 0o600)
	if err != nil {
		return err
	}
	s.stamp = stamp
	return nil
}

// Get returns the flags for a project. Unknown projects yield zero-value
// flags (backward-compatible default).
func (s *Store) Get(name string) Flags {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	return s.data[name]
}

// Set persists the flags for a project. If every field is zero the entry is
// removed instead, keeping projects.json minimal.
func (s *Store) Set(name string, f Flags) error {
	if name == "" || strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("invalid project name")
	}
	if f.Visibility != "" && !ValidVisibility(f.Visibility) {
		return fmt.Errorf("invalid visibility %q", f.Visibility)
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if f == (Flags{}) {
		delete(s.data, name)
	} else {
		s.data[name] = f
	}
	return s.save()
}

// Delete removes any entry for the project. No-op if absent.
func (s *Store) Delete(name string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	_, hadFlags := s.data[name]
	_, hadMembers := s.members[name]
	changed := hadFlags || hadMembers
	delete(s.data, name)
	delete(s.members, name)
	for id, t := range s.teams {
		if _, ok := t.Grants[name]; ok {
			delete(t.Grants, name)
			s.teams[id] = t
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.save()
}

// Rename moves oldName's entry (flags, member grants, team grants) to
// newName, replacing whatever newName had: an entry left behind by a project
// that is gone from the vault must not graft its grants onto the renamed
// one. newName's Since becomes now: notes trashed under that name before
// came from another project. If the save fails the maps are put back, so
// memory never runs ahead of the file (BUG-078).
func (s *Store) Rename(oldName, newName string) error {
	if newName == "" || strings.ContainsAny(newName, "/\\") {
		return fmt.Errorf("invalid project name")
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	restore := s.snapshotLocked(oldName, newName)
	f, hadFlags := s.data[oldName]
	m, hadMembers := s.members[oldName]
	delete(s.data, newName)
	delete(s.members, newName)
	if hadFlags {
		delete(s.data, oldName)
		s.data[newName] = f
	}
	if hadMembers {
		delete(s.members, oldName)
		if s.members == nil {
			s.members = map[string][]ProjectMember{}
		}
		s.members[newName] = m
	}
	for id, t := range s.teams {
		lvl, hadOld := t.Grants[oldName]
		_, hadNew := t.Grants[newName]
		if !hadOld && !hadNew {
			continue
		}
		delete(t.Grants, newName)
		if hadOld {
			delete(t.Grants, oldName)
			t.Grants[newName] = lvl
		}
		s.teams[id] = t
	}
	f = s.data[newName]
	f.Since = time.Now().UnixNano()
	s.data[newName] = f
	if err := s.save(); err != nil {
		restore()
		return err
	}
	return nil
}

// snapshotLocked records the entries of the named projects and every team's
// grants, and returns a func that puts them back. Caller holds s.mu.
func (s *Store) snapshotLocked(names ...string) func() {
	type entry struct {
		flags      Flags
		hasFlags   bool
		members    []ProjectMember
		hasMembers bool
	}
	entries := make(map[string]entry, len(names))
	for _, n := range names {
		f, hf := s.data[n]
		m, hm := s.members[n]
		entries[n] = entry{f, hf, append([]ProjectMember(nil), m...), hm}
	}
	grants := make(map[string]map[string]string, len(s.teams))
	for id, t := range s.teams {
		grants[id] = maps.Clone(t.Grants)
	}
	return func() {
		for n, e := range entries {
			if e.hasFlags {
				s.data[n] = e.flags
			} else {
				delete(s.data, n)
			}
			if e.hasMembers {
				s.members[n] = e.members
			} else {
				delete(s.members, n)
			}
		}
		for id, g := range grants {
			if t, ok := s.teams[id]; ok {
				t.Grants = g
				s.teams[id] = t
			}
		}
	}
}

// All returns every entry, sorted by Name. Stable ordering is convenient for
// UI rendering and deterministic tests.
func (s *Store) All() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	out := make([]Entry, 0, len(s.data))
	for n, f := range s.data {
		out = append(out, Entry{Name: n, Flags: f})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// SkipNamesForGit returns the set of project names with SkipGitSync=true,
// sorted. Used by gitsync to render the managed block of .gitignore.
func (s *Store) SkipNamesForGit() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	out := make([]string, 0)
	for n, f := range s.data {
		if f.SkipGitSync {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Visibility resolves who may read the project: the explicit value, else
// the legacy Public flag, else the store default. Never empty.
func (s *Store) Visibility(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadForRead()
	return s.visibilityLocked(name)
}

// visibilityLocked is Visibility for callers already holding s.mu.
func (s *Store) visibilityLocked(name string) string {
	f := s.data[name]
	switch {
	case f.Visibility != "":
		return f.Visibility
	case f.Public:
		return VisibilityPublic
	}
	return s.defaultVisibilityLocked()
}

// DefaultVisibility is the visibility applied to projects without an entry
// (folders that appeared on disk, projects created before this store knew
// them). Private unless the migration or the owner chose otherwise.
func (s *Store) DefaultVisibility() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	return s.defaultVisibilityLocked()
}

func (s *Store) defaultVisibilityLocked() string {
	if ValidVisibility(s.defaultVisibility) {
		return s.defaultVisibility
	}
	return VisibilityPrivate
}

// SetDefaultVisibility changes the default for projects without an entry.
func (s *Store) SetDefaultVisibility(v string) error {
	if !ValidVisibility(v) {
		return fmt.Errorf("invalid visibility %q", v)
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	// Private is the zero value: keep the file minimal.
	if v == VisibilityPrivate {
		s.defaultVisibility = ""
	} else {
		s.defaultVisibility = v
	}
	return s.save()
}

// SetReservedNames records the project names the configuration keeps for
// its own projects (the self-improve target, the global projects), set at
// startup and not persisted.
func (s *Store) SetReservedNames(names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reserved = nil
	for _, n := range names {
		if n != "" {
			s.reserved = append(s.reserved, n)
		}
	}
}

// Reserved reports whether name is one of SetReservedNames, ignoring case:
// on a case-insensitive file system it is the same folder.
func (s *Store) Reserved(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, n := range s.reserved {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// PersonalProjectsEnabled reports whether a new account gets a private
// project named after it (default on).
func (s *Store) PersonalProjectsEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	return !s.personalOff
}

// SetPersonalProjects switches the provisioning of personal projects for new
// accounts on or off.
func (s *Store) SetPersonalProjects(on bool) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if s.personalOff == !on {
		return nil
	}
	s.personalOff = !on
	return s.save()
}

// UsesGlobals reports whether the project opted into the shared global skills/
// agents. Unknown projects default to false.
func (s *Store) UsesGlobals(name string) bool {
	return s.Get(name).UseGlobals
}

// UsesAnchors reports whether the project opted into local agent-anchor
// materialisation. Unknown projects default to false.
func (s *Store) UsesAnchors(name string) bool {
	return s.Get(name).UseAnchors
}

// UsesTagVocabulary reports whether the project opted into the per-project
// lint tag vocabulary declared in memory/conventions.md (IMP-075). Unknown
// projects default to false.
func (s *Store) UsesTagVocabulary(name string) bool {
	return s.Get(name).UseTagVocabulary
}

// UsesLeanReadBootstrap reports whether the project opted into the trimmed
// bootstrap for read-only tokens. Unknown projects default to false.
func (s *Store) UsesLeanReadBootstrap(name string) bool {
	return s.Get(name).LeanReadBootstrap
}

// AllowsLocalMirror reports whether the project opted into local read-only
// mirrors (IMP-102). Unknown projects default to false.
func (s *Store) AllowsLocalMirror(name string) bool {
	return s.Get(name).AllowLocalMirror
}

// UsesPipelines reports whether the project runs its pipelines (IMP-167).
// Unknown projects default to false.
func (s *Store) UsesPipelines(name string) bool {
	return s.Get(name).UsePipelines
}

// PipelineTags reports whether the project's pipelines may tag the
// vault's commits (IMP-201). Unknown projects default to false.
func (s *Store) PipelineTags(name string) bool {
	return s.Get(name).PipelineTags
}

// UsesIN reports whether the project has its IN folder (IMP-172). Unknown
// projects default to false.
func (s *Store) UsesIN(name string) bool {
	return s.Get(name).UseIN
}

// INNames returns the projects with an IN folder, sorted.
func (s *Store) INNames() []string {
	ignored, tracked := s.INFoldersForGit()
	out := append(ignored, tracked...)
	sort.Strings(out)
	return out
}

// INFoldersForGit returns, sorted, the projects with an IN folder that git
// leaves out (the default) and those whose IN folder it tracks
// (track_in_git). Used by gitsync for the managed block of .gitignore.
func (s *Store) INFoldersForGit() (ignored, tracked []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	ignored, tracked = []string{}, []string{}
	for n, f := range s.data {
		switch {
		case !f.UseIN:
		case f.TrackINInGit:
			tracked = append(tracked, n)
		default:
			ignored = append(ignored, n)
		}
	}
	sort.Strings(ignored)
	sort.Strings(tracked)
	return ignored, tracked
}

// MemberLevel returns the grant level a user holds on a project, and whether
// such a grant exists. Used by the authz layer.
func (s *Store) MemberLevel(project, userID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadForRead()
	return s.memberLevelLocked(project, userID)
}

// MembersOf returns a copy of the grants on a project, sorted by user id.
func (s *Store) MembersOf(project string) []ProjectMember {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	src := s.members[project]
	out := make([]ProjectMember, len(src))
	copy(out, src)
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out
}

// MembersCount returns how many accounts hold a grant on the project.
func (s *Store) MembersCount(project string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadIfStale()
	return len(s.members[project])
}

// SetMember adds or updates a user's grant on a project. level must be read,
// write or admin.
func (s *Store) SetMember(project, userID, level string) error {
	if project == "" || strings.ContainsAny(project, "/\\") {
		return fmt.Errorf("invalid project name")
	}
	if userID == "" {
		return fmt.Errorf("user id required")
	}
	if !ValidLevel(level) {
		return fmt.Errorf("invalid level %q", level)
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	s.setMemberLocked(project, userID, level)
	return s.save()
}

// setMemberLocked upserts a grant in memory. Caller holds s.mu and saves.
func (s *Store) setMemberLocked(project, userID, level string) {
	if s.members == nil {
		s.members = map[string][]ProjectMember{}
	}
	list := s.members[project]
	for i := range list {
		if list[i].UserID == userID {
			list[i].Level = level
			s.members[project] = list
			return
		}
	}
	s.members[project] = append(list, ProjectMember{UserID: userID, Level: level})
}

// RemoveMember drops a user's grant on a project. No-op if absent.
func (s *Store) RemoveMember(project, userID string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	list := s.members[project]
	out := list[:0:0]
	for _, m := range list {
		if m.UserID != userID {
			out = append(out, m)
		}
	}
	if len(out) == len(list) {
		return nil // nothing removed
	}
	if len(out) == 0 {
		delete(s.members, project)
	} else {
		s.members[project] = out
	}
	return s.save()
}

// RemoveUserEverywhere strips a user from every project's grants and from
// every team. Called when a user is disabled/removed so stale grants don't
// linger.
func (s *Store) RemoveUserEverywhere(userID string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	changed := false
	for id, t := range s.teams {
		kept := t.Users[:0:0]
		for _, u := range t.Users {
			if u != userID {
				kept = append(kept, u)
			}
		}
		if len(kept) != len(t.Users) {
			t.Users = kept
			s.teams[id] = t
			changed = true
		}
	}
	for proj, list := range s.members {
		out := list[:0:0]
		for _, m := range list {
			if m.UserID != userID {
				out = append(out, m)
			} else {
				changed = true
			}
		}
		if len(out) == 0 {
			delete(s.members, proj)
		} else {
			s.members[proj] = out
		}
	}
	if !changed {
		return nil
	}
	return s.save()
}

// MigrationReport says what MigrateAccessModel did, for the boot log.
type MigrationReport struct {
	// Applied is false when the file was already on the current model.
	Applied bool
	// LegacyMembersMode is true when the file carried member_scope=members.
	LegacyMembersMode bool
	// Projects is the number of entries given an explicit visibility.
	Projects int
	// GrantsSeeded is the number of write grants created so accounts that
	// could write everywhere keep that access on the existing projects.
	GrantsSeeded int
	// DefaultVisibility is the default chosen for projects created later.
	DefaultVisibility string
	// OwnerOnly lists the projects the configuration reserves to the owner
	// that the migration made private without seeding member grants.
	OwnerOnly []string
}

// MigrateAccessModel converts a pre-v2.30 file (Public flag + global
// member_scope + memberships) to the visibility + grants model, once. It is
// idempotent: a file already on the current model is left untouched.
//
// vaultProjects are the project folders on disk (they may have no entry
// yet); seedUsers are the enabled accounts that were neither owner nor guest
// — under the legacy default (member_scope=all) they could read and write
// every project, so each of them receives a write grant on every existing
// project, which preserves their access exactly. A membership already there
// keeps its level when it gives write or more; a read one is raised to
// write, because under the legacy default it was inert (the member wrote
// anyway), and kept as it was it took write away (IMP-159, S1-15). Under
// member_scope=members memberships were binding and stay as they are.
//
// Visibility: Public → public; otherwise private under member_scope=members
// (memberships already gated access) and internal under the legacy default
// (every member could read). A fresh installation (no file yet, no account
// besides the owner) gets private everywhere; the default for projects
// created afterwards is private there and internal on an upgraded one, so
// upgrading changes nothing for existing accounts except that writing a NEW
// project now takes a grant.
//
// ownerOnly are the projects the configuration reserves to the owner (the
// private global project, the self-improve target). Unless the owner had
// published one, they become private and get no seeded grants: under the
// legacy default members could reach them, but that contradicted their
// declared purpose (BUG-061).
func (s *Store) MigrateAccessModel(vaultProjects, seedUsers, ownerOnly []string) (MigrationReport, error) {
	unlock, err := s.lock()
	if err != nil {
		return MigrationReport{}, err
	}
	defer unlock()
	if s.accessModel >= accessModelVersion {
		return MigrationReport{Applied: false, DefaultVisibility: s.defaultVisibilityLocked()}, nil
	}
	rep := MigrationReport{Applied: true, LegacyMembersMode: s.memberScope == MemberScopeMembers}
	// A file that never existed and no account besides the owner: nothing to
	// preserve, so the default-deny model applies from the start.
	fresh := s.stamp.IsZero() && len(seedUsers) == 0

	names := map[string]bool{}
	for _, n := range vaultProjects {
		if n != "" {
			names[n] = true
		}
	}
	for n := range s.data {
		names[n] = true
	}
	for n := range s.members {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	reserved := map[string]bool{}
	for _, n := range ownerOnly {
		reserved[n] = true
	}
	noSeed := map[string]bool{}

	for _, n := range sorted {
		f := s.data[n]
		if f.Visibility == "" {
			switch {
			case f.Public:
				f.Visibility = VisibilityPublic
			case reserved[n]:
				f.Visibility = VisibilityPrivate
				noSeed[n] = true
				rep.OwnerOnly = append(rep.OwnerOnly, n)
			case rep.LegacyMembersMode, fresh:
				f.Visibility = VisibilityPrivate
			default:
				f.Visibility = VisibilityInternal
			}
		}
		f.Public = false
		s.data[n] = f
		rep.Projects++
	}
	if !rep.LegacyMembersMode {
		for _, u := range seedUsers {
			if u == "" {
				continue
			}
			for _, n := range sorted {
				if noSeed[n] {
					continue
				}
				if lvl, ok := s.memberLevelLocked(n, u); ok && lvl != LevelRead {
					continue
				}
				s.setMemberLocked(n, u, LevelWrite)
				rep.GrantsSeeded++
			}
		}
	}
	if rep.LegacyMembersMode || fresh {
		s.defaultVisibility = "" // private: memberships already gated access, or nothing to preserve
	} else {
		s.defaultVisibility = VisibilityInternal // upgraded installation: members keep reading new projects
	}
	rep.DefaultVisibility = s.defaultVisibilityLocked()
	s.memberScope = ""
	s.accessModel = accessModelVersion
	if err := s.save(); err != nil {
		return rep, err
	}
	return rep, nil
}

// memberLevelLocked is MemberLevel for callers already holding s.mu.
func (s *Store) memberLevelLocked(project, userID string) (string, bool) {
	for _, m := range s.members[project] {
		if m.UserID == userID {
			return m.Level, true
		}
	}
	return "", false
}

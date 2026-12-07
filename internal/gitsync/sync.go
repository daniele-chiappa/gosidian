// Package gitsync debounces vault changes and commits them to a local git
// repository inside the vault directory, optionally pushing to a remote.
//
// The sync model is deliberately simple: no pull, no merge resolution. The
// assumption is that this gosidian instance is the only writer to the remote.
// If the remote has diverged (push fails non-fast-forward), the error is
// logged loudly and the retry is left to the user — we never attempt to
// resolve conflicts automatically.
package gitsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/config"
	"github.com/gosidian/gosidian/internal/metrics"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/vault"
)

// Sync owns the debounce timer and git state for a single vault.
type Sync struct {
	vaultDir string
	cfg      config.GitConfig

	// projects (optional) drives the per-project skip_git_sync flag: when set,
	// refreshGitignore renders the managed block of .gitignore with one
	// `/<name>/` line per skipped project. nil = no per-project filtering.
	projects *projects.Store

	// stateRel is the state dir's vault-relative path when it sits inside
	// the vault ("" otherwise): one more managed line keeps the credentials
	// off the remote (BUG-098).
	stateRel string
	// stagingRels are the folders inside the vault where files wait for an
	// import, the bridge dir and the upload roots (BUG-138): managed lines
	// keep them off the remote too.
	stagingRels []string
	// untracked holds the ignored folders a commit has taken out of git's
	// index in this process: the state dir, the projects with git sync off.
	// The ignore lines keep them out afterwards. Under workMu, as the
	// commits.
	untracked map[string]bool
	// bigIN holds the files over INMaxTrackedBytes of the IN folders git
	// tracks (track_in_git), taken out of a commit in this process: the
	// managed .gitignore names them afterwards. Under workMu.
	bigIN map[string]bool
	// ignoreChanged says refreshGitignore changed the file since the last
	// commit, and retracked holds the folders git tracks again since then
	// (a project's git sync back on, an IN folder tracked): git sync's own
	// changes, which the commit tells as such (BUG-148). Under workMu.
	ignoreChanged bool
	retracked     map[string]bool

	// workMu runs one commit at a time: a timer's flush and Flush at
	// shutdown ran together, the second met the first's index.lock, and the
	// last changes were left out (BUG-115, S5-6).
	workMu sync.Mutex

	// tokens (optional) is the token file authToken falls back to when the
	// env var is unset: the operator changes it without a restart.
	tokens *TokenStore

	// onCommit are told of each commit git sync makes (OnCommit).
	onCommit []func(CommitChanges)

	// writes are the writes noted since the last commit, writeSeq the
	// number of the last one (RecordWrite, IMP-222). Under mu.
	writes   []write
	writeSeq uint64
	// busy (optional) says whether a writer holds the lock of a vault path
	// now, or of a folder above it (SetBusy). Under mu.
	busy func(rel string) bool

	mu      sync.Mutex
	timer   *time.Timer
	pending bool
	// burstAt is when the timer on its way was started: TriggerCommit
	// pushes the commit back up to the max wait after it, not further
	// (BUG-151). Under mu.
	burstAt time.Time
	stopped bool
	// initFailed is set when Start's ensureRepo returned an error. Once true,
	// all TriggerCommit/Flush become no-ops: the repo is unusable for the
	// lifetime of this process (restart required to recover). Distinct from
	// runtime commit failures, which are retriable at the next TriggerCommit.
	initFailed bool

	// Runtime health, updated from Start and from each flush. Read by /healthz
	// and by Prometheus scraping. Zero-value = never started yet.
	status Status
}

// Status is a point-in-time snapshot of the gitsync subsystem health. Intended
// for /healthz and metrics. Safe to copy.
type Status struct {
	// Enabled mirrors cfg.Enabled. When false, Healthy is true and the
	// other fields are zero.
	Enabled bool `json:"enabled"`
	// Healthy is true when the last relevant operation (Start or commit)
	// succeeded. A disabled Sync is considered healthy (nothing to break).
	Healthy bool `json:"healthy"`
	// LastError carries the most recent error string, empty while healthy.
	LastError string `json:"last_error,omitempty"`
	// LastErrorAt is the time LastError was recorded. Zero when no error yet.
	LastErrorAt time.Time `json:"last_error_at,omitempty"`
	// LastCommitAt is the time of the last round that went well: a commit,
	// or a flush that found nothing to commit. Zero if none since the
	// process started.
	LastCommitAt time.Time `json:"last_commit_at,omitempty"`
}

// metric code mirrors the tri-state gauge values consumed by Prometheus.
const (
	statusCodeDisabled = 0
	statusCodeHealthy  = 1
	statusCodeDegraded = 2
)

// New builds a Sync bound to the given vault and config. Call Start before
// using TriggerCommit; on first call Start ensures the repo is initialized.
func New(vaultDir string, cfg config.GitConfig) *Sync {
	return &Sync{vaultDir: vaultDir, cfg: cfg}
}

// CommitChanges is a commit git sync made: its SHA, its date, and the
// files it changed, as vault paths (the commit trigger of the pipelines,
// IMP-170).
type CommitChanges struct {
	SHA   string
	Date  time.Time
	Files []Change
}

// Change is a file a commit changed: Status is added, modified, deleted or
// renamed; From is the path a renamed file had.
type Change struct {
	Path   string
	From   string
	Status string
}

// OnCommit registers fn, told of each commit git sync makes, after it is
// made and before any push. fn runs on the commit's goroutine, in the
// order of the commits, and must be quick. Safe to call at any time.
func (s *Sync) OnCommit(fn func(CommitChanges)) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	s.onCommit = append(s.onCommit, fn)
	s.mu.Unlock()
}

// SetProjects wires the per-project flag store. When non-nil, refreshGitignore
// renders one `/<name>/` line, escaped, per project marked SkipGitSync in the
// managed block of .gitignore. Safe to call before Start; ignored if the
// store is nil (current behaviour preserved).
func (s *Sync) SetProjects(p *projects.Store) {
	s.mu.Lock()
	s.projects = p
	s.mu.Unlock()
}

// SetStateDir names the state dir's vault-relative path (vault.Vault's
// StateDirInside) so the managed .gitignore leaves it out; "" when the state
// dir is outside the vault. The default, .gosidian, has its line already,
// and untrackIgnored takes it out of the index in any case.
// Safe to call before Start.
func (s *Sync) SetStateDir(rel string) {
	if rel == ".gosidian" {
		rel = ""
	}
	s.mu.Lock()
	s.stateRel = rel
	s.mu.Unlock()
}

// SetStagingDirs names the vault-relative folders where files are staged
// for an import: the bridge dir and the upload roots set inside the vault
// (BUG-138). The managed .gitignore leaves them out, as it does the state
// dir: what passes through them is no vault content, and a commit in the
// debounce window pushed it to the remote, along with files meant for a
// project whose git sync is off. Safe to call before Start.
func (s *Sync) SetStagingDirs(rels []string) {
	s.mu.Lock()
	s.stagingRels = append([]string(nil), rels...)
	s.mu.Unlock()
}

// SetBusy wires busy, which says whether a writer holds the lock of a
// vault path now (vault.PathBusy, BUG-147). Safe to call before Start.
func (s *Sync) SetBusy(busy func(rel string) bool) {
	s.mu.Lock()
	s.busy = busy
	s.mu.Unlock()
}

// SetTokenStore wires the on-disk token fallback. authToken consults the
// env var first (cfg.TokenEnv), then the store. nil keeps the legacy
// env-only behaviour.
func (s *Sync) SetTokenStore(t *TokenStore) {
	s.mu.Lock()
	s.tokens = t
	s.mu.Unlock()
}

// Start initializes the repository if needed and launches a background
// goroutine that stops the timer when ctx is cancelled. Call it once: each
// call starts the maintenance of its own.
//
// Returns an error only when gitsync is enabled AND the repo init failed. The
// caller is expected to treat that error as non-fatal and log it — the Sync's
// Status() will report Healthy=false so /healthz and metrics reflect the
// degradation without abating the rest of the process.
func (s *Sync) Start(ctx context.Context) error {
	if !s.cfg.Enabled {
		s.mu.Lock()
		s.status = Status{Enabled: false, Healthy: true}
		s.mu.Unlock()
		metrics.GitSyncStatus.Set(statusCodeDisabled)
		return nil
	}
	err := CheckBranch(s.cfg.Branch)
	var maint maintenance
	if err == nil {
		maint, err = parseMaintenance(s.cfg.Maintenance)
	}
	if err == nil {
		err = s.ensureRepo()
	}
	if err != nil {
		wrapped := fmt.Errorf("git init: %w", err)
		s.mu.Lock()
		s.initFailed = true
		s.mu.Unlock()
		s.recordError(wrapped)
		return wrapped
	}
	s.mu.Lock()
	s.status.Enabled = true
	s.status.Healthy = true
	s.status.LastError = ""
	s.status.LastErrorAt = time.Time{}
	s.mu.Unlock()
	metrics.GitSyncStatus.Set(statusCodeHealthy)
	// How git packs the images, and when (IMP-209): what fails here costs
	// time, not commits, so it is logged and the sync goes on.
	if err := s.refreshAttributes(); err != nil {
		log.Printf("gitsync: info/attributes: %v", err)
	}
	if err := s.ensureMaintenance(maint); err != nil {
		log.Printf("gitsync: maintenance settings: %v", err)
	}
	switch {
	case maint.scheduled():
		log.Printf("gitsync: maintenance every day at %02d:%02d (%s)", maint.hour, maint.minute, clock.Location())
		go s.maintain(ctx, maint)
	case maint.off:
		log.Printf("gitsync: maintenance off")
	}
	go func() {
		<-ctx.Done()
		s.mu.Lock()
		s.stopped = true
		if s.timer != nil {
			s.timer.Stop()
		}
		s.mu.Unlock()
	}()
	return nil
}

// Status returns a snapshot of the current sync health. Thread-safe.
func (s *Sync) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Commits says whether the sync makes commits: on, and its repository set
// up. A failed commit or push does not stop it: the next commit may work.
func (s *Sync) Commits() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Enabled && !s.initFailed
}

// recordError marks the sync as degraded, setting LastError/LastErrorAt and
// updating the Prometheus gauge. Safe for concurrent callers.
func (s *Sync) recordError(err error) {
	s.mu.Lock()
	s.status.Enabled = s.cfg.Enabled
	s.status.Healthy = false
	s.status.LastError = err.Error()
	s.status.LastErrorAt = time.Now().UTC()
	s.mu.Unlock()
	metrics.GitSyncStatus.Set(statusCodeDegraded)
}

// recordCommitSuccess marks the sync as healthy again after a successful
// commit. Recovery from a prior degraded state is automatic.
func (s *Sync) recordCommitSuccess() {
	s.mu.Lock()
	s.status.Enabled = s.cfg.Enabled
	s.status.Healthy = true
	s.status.LastError = ""
	s.status.LastErrorAt = time.Time{}
	s.status.LastCommitAt = time.Now().UTC()
	s.mu.Unlock()
	metrics.GitSyncStatus.Set(statusCodeHealthy)
}

// repoCorruptionSignatures are substrings git emits when a repository is
// structurally broken — an empty/corrupt loose object or an unreadable HEAD:
// the vault's own (the BUG-015 class) or, on a "remote:" line, the remote's
// (IMP-056). They leave out "non-fast-forward"/"rejected", which signal a
// benign remote divergence handled fail-loud per ADR-002, not corruption.
var repoCorruptionSignatures = []string{
	"bad object",   // "fatal: bad object HEAD"
	"object file",  // "error: object file .git/objects/.. is empty"
	"loose object", // "error: loose object .. is corrupt"
	"corrupt",
}

// quotedRe matches a part of a git message in quotes, on one line.
var quotedRe = regexp.MustCompile(`'[^'\n]*'|"[^"\n]*"`)

// gitFailure classifies a failed commit or push for the hint /healthz shows.
type gitFailure int

const (
	// failureOther is any other failure: network, credentials, a rejected
	// non-fast-forward push, a hook that declines it.
	failureOther gitFailure = iota
	// failureLocalCorruption is the vault's own .git broken (BUG-015).
	failureLocalCorruption
	// failureRemoteCorruption is the remote repository broken (IMP-056):
	// the vault here is fine.
	failureRemoteCorruption
)

// remoteCorruptionReasons are the reasons git prints after a
// "[remote rejected]" ref when the remote could not store the objects:
// "! [remote rejected] main -> main (missing necessary objects)".
var remoteCorruptionReasons = []string{"missing necessary objects", "unpacker error", "unpack failed"}

// classifyGitFailure tells a corrupt remote from a corrupt vault and from
// everything else. Case-insensitive.
//   - Remote: a "[remote rejected]" ref with a reason of
//     remoteCorruptionReasons, or a "remote:" line carrying a corruption
//     signature ("remote: error: object file … is empty"). A ref the remote
//     rejects for another reason (a hook declining it) is no corruption.
//   - Local: a corruption signature in a message that does not mention a
//     rejected push: divergence (remote ahead) stays fail-loud as it is,
//     per ADR-002.
func classifyGitFailure(err error) gitFailure {
	if err == nil {
		return failureOther
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "[remote rejected]") {
		for _, r := range remoteCorruptionReasons {
			if strings.Contains(msg, r) {
				return failureRemoteCorruption
			}
		}
	}
	for _, line := range strings.Split(msg, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "git push: ")
		if strings.HasPrefix(line, "remote:") && hasCorruptionSignature(line) {
			return failureRemoteCorruption
		}
	}
	if strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "rejected") {
		return failureOther
	}
	if hasCorruptionSignature(msg) {
		return failureLocalCorruption
	}
	return failureOther
}

func hasCorruptionSignature(s string) bool {
	// What git quotes, paths above all, is no signature: a note named
	// corrupted.md that git could not add is no broken repository.
	s = quotedRe.ReplaceAllString(s, "''")
	for _, sig := range repoCorruptionSignatures {
		if strings.Contains(s, sig) {
			return true
		}
	}
	return false
}

// TriggerCommit resets the debounce timer. When it fires, a commit (and
// optional push) is executed. Changes that keep coming push it back up to
// the max wait after the first of them, not further: they would hold the
// commit back as long as they come (BUG-151). Safe to call from multiple
// goroutines. After the stop it starts no timer, but what it asks for is
// pending, for the Flush of the shutdown (IMP-253).
func (s *Sync) TriggerCommit() {
	if !s.cfg.Enabled {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initFailed {
		return
	}
	s.pending = true
	if s.stopped {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	s.schedule()
}

// TriggerCommitFor is the watcher's word that rel changed on disk. A
// change a write recorded and not yet committed accounts for is that
// write's echo: it asks for the commit as the write did (RequestCommit),
// without pushing it back. The echo came a few milliseconds after the
// write and started the debounce again, a whole debounce more for every
// write made through gosidian (IMP-253). Any other change pushes the
// commit back, as TriggerCommit does.
func (s *Sync) TriggerCommitFor(rel string) {
	if !s.cfg.Enabled {
		return
	}
	s.mu.Lock()
	echo := slices.ContainsFunc(s.writes, func(w write) bool { return w.covers(rel) })
	s.mu.Unlock()
	if echo {
		s.RequestCommit()
		return
	}
	s.TriggerCommit()
}

// RequestCommit asks for the debounced commit as TriggerCommit does, but
// leaves alone one already on its way: a write recorded must not push back
// the commit the watcher asked for, or writes that keep coming would hold
// it back (BUG-148). Safe to call from multiple goroutines. After the stop,
// as TriggerCommit, it starts no timer and leaves the commit pending.
func (s *Sync) RequestCommit() {
	if !s.cfg.Enabled {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initFailed {
		return
	}
	s.pending = true
	if s.timer == nil && !s.stopped {
		s.schedule()
	}
}

// schedule starts the debounce timer, cut short at the max wait after the
// first timer of the burst; once it fires, s.timer is nil again until the
// next one. The caller holds mu.
func (s *Sync) schedule() {
	if s.timer == nil {
		s.burstAt = time.Now()
	}
	d := min(s.cfg.Debounce, time.Until(s.burstAt.Add(s.cfg.CommitMaxWait())))
	var t *time.Timer
	t = time.AfterFunc(max(d, 0), func() {
		s.mu.Lock()
		if s.timer == t {
			s.timer = nil
		}
		s.mu.Unlock()
		s.flush()
	})
	s.timer = t
}

// Flush commits at once, without the debounce, what is pending: nothing
// when no change asked for a commit. Used at shutdown, and by tests.
func (s *Sync) Flush() {
	if !s.cfg.Enabled {
		return
	}
	s.mu.Lock()
	if s.initFailed {
		s.mu.Unlock()
		return
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
	s.flush()
}

// flush is the timer callback — does the actual git work. A flush that
// finds a commit running waits for it, then commits what came after.
func (s *Sync) flush() {
	s.workMu.Lock()
	defer s.workMu.Unlock()
	s.mu.Lock()
	if !s.pending {
		s.mu.Unlock()
		return
	}
	s.pending = false
	s.mu.Unlock()

	committed, err := s.commit("")
	if err != nil {
		s.failed(err)
		return
	}
	if committed && s.cfg.Push {
		_ = s.pushed(context.Background())
		return
	}
	s.succeeded()
}

// failed records a failed commit or push: the metric, the status, with
// the hint of a corrupt repository, and the log. It returns the error as
// recorded.
func (s *Sync) failed(err error) error {
	metrics.GitSyncCommits.WithLabelValues("failure").Inc()
	switch classifyGitFailure(err) {
	case failureLocalCorruption:
		err = fmt.Errorf("repository corruption detected — manual repair "+
			"required (run `git fsck --full` in the vault; see BUG-015): %w", err)
	case failureRemoteCorruption:
		err = fmt.Errorf("the remote repository is corrupt — the vault here "+
			"is fine: repair the remote (`git fsck --full` in its bare "+
			"repository), or recreate it empty and the next push fills it "+
			"(IMP-056): %w", err)
	}
	s.recordError(err)
	log.Printf("gitsync: %v", err)
	return err
}

// succeeded records a commit, or a flush with nothing to commit.
func (s *Sync) succeeded() {
	metrics.GitSyncCommits.WithLabelValues("success").Inc()
	s.recordCommitSuccess()
}

// ensureRepo makes sure the vault directory is a git repository. If not, it
// runs `git init`, sets the default branch, writes a sane .gitignore, and
// configures the author identity in the local repo only (never touches
// global config). It also aligns the `origin` remote with cfg.Remote when
// one is configured.
func (s *Sync) ensureRepo() error {
	// A .git file is a repository too: a worktree or a submodule, whose
	// gitdir it names. Taken for none, it had git init run over it and an
	// init commit added to its branch (IMP-163).
	gitDir := filepath.Join(s.vaultDir, ".git")
	fresh := false
	if _, err := os.Lstat(gitDir); errors.Is(err, fs.ErrNotExist) {
		if err := s.run("init", "-q", "--initial-branch="+s.cfg.Branch); err != nil {
			return err
		}
		fresh = true
	}
	if err := s.refreshGitignore(); err != nil {
		return err
	}
	if err := s.ensureConfig(); err != nil {
		return err
	}
	if err := s.ensureRemote(); err != nil {
		return err
	}
	if fresh {
		// Absorb the fresh .gitignore into an initial commit so a subsequent
		// no-op TriggerCommit doesn't accidentally commit it.
		if err := s.run("add", ".gitignore"); err != nil {
			return err
		}
		author := fmt.Sprintf("%s <%s>", s.cfg.AuthorName, s.cfg.AuthorEmail)
		if err := s.run("commit", "-q", "--author", author, "-m", "chore: init gosidian vault"); err != nil {
			return err
		}
	}
	return nil
}

// ensureRemote aligns the `origin` remote to cfg.Remote. Missing remote is
// added; mismatched URL is updated; unset cfg.Remote leaves things alone.
func (s *Sync) ensureRemote() error {
	if strings.TrimSpace(s.cfg.Remote) == "" {
		return nil
	}
	current, err := s.capture("remote", "get-url", "origin")
	if err != nil {
		// No origin yet — add it.
		return s.run("remote", "add", "origin", s.cfg.Remote)
	}
	if strings.TrimSpace(current) == s.cfg.Remote {
		return nil
	}
	return s.run("remote", "set-url", "origin", s.cfg.Remote)
}

// CheckBranch refuses a branch name git would not take as one, or would
// take for an option: the owner sets it from Settings, and a name starting
// with "-" reached `git push` as an option, --receive-pack=<command> among
// them (BUG-115, S5-8).
func CheckBranch(name string) error {
	bad := name == "" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, ".lock") ||
		strings.Contains(name, "..") || strings.Contains(name, "//") || strings.Contains(name, "@{") || name == "@"
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) {
			bad = true
		}
	}
	if bad {
		return fmt.Errorf("git branch %q is not a valid branch name", name)
	}
	return nil
}

// gitignoreManagedBegin and gitignoreManagedEnd bracket the lines this package
// owns inside the vault's .gitignore. Anything outside the markers is
// preserved verbatim so the user can hand-edit additional patterns.
const (
	gitignoreManagedBegin = "# gosidian-managed-begin"
	gitignoreManagedEnd   = "# gosidian-managed-end"
)

// refreshGitignore rewrites the managed block of <vault>/.gitignore so it
// always reflects (a) gosidian's runtime state exclusions and (b) any
// project flagged SkipGitSync via the projects.Store. Idempotent — safe to
// call on every sync. User-added lines outside the markers survive.
func (s *Sync) refreshGitignore() error {
	managedLines := []string{".gosidian/", "*.tmp", "*.swp", ".DS_Store"}
	if s.stateRel != "" {
		managedLines = append(managedLines, gitignoreDir(s.stateRel))
	}
	for _, rel := range s.stagingRels {
		managedLines = append(managedLines, gitignoreDir(rel))
	}
	if s.projects != nil {
		for _, name := range s.projects.SkipNamesForGit() {
			managedLines = append(managedLines, gitignoreDir(name))
		}
		// The IN folders (ADR-037): left out, unless the project tracks
		// its own; then only its files over the cap.
		ignored, tracked := s.projects.INFoldersForGit()
		for _, name := range ignored {
			managedLines = append(managedLines, gitignoreDir(name+"/"+vault.INFolder))
		}
		// The uploads on their way stay out of a tracked IN folder too.
		for _, name := range tracked {
			managedLines = append(managedLines, gitignoreDir(name+"/"+vault.INFolder+"/"+vault.INUploads))
		}
		for _, p := range s.bigINUnder(tracked) {
			managedLines = append(managedLines, gitignoreFile(p))
		}
	}
	changed, err := writeManaged(filepath.Join(s.vaultDir, ".gitignore"), managedLines)
	if changed {
		s.ignoreChanged = true
	}
	return err
}

// writeManaged puts lines in the file at path as its gosidian-managed
// block, between the markers and first in the file, and keeps the lines
// outside the markers after it. It says whether the file was to change:
// unchanged, it is not written.
func writeManaged(path string, lines []string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	content := gitignoreManagedBegin + "\n# Managed by gosidian — do not edit between these markers.\n" +
		strings.Join(lines, "\n") + "\n" + gitignoreManagedEnd + "\n"
	if user := strings.TrimSpace(stripManagedBlock(string(old))); user != "" {
		content += "\n" + user + "\n"
	}
	if content == string(old) {
		return false, nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return true, err
	}
	return true, os.Rename(tmp, path)
}

// gitignoreDir is the .gitignore line for the vault folder rel and nothing
// else (BUG-107): anchored at the vault root, so `docs` does not match the
// docs/ of every project, and with the pattern characters escaped, so a
// name with `*` or `[` matches only itself. The leading slash also keeps a
// name starting with `#` or `!` from reading as a comment or a negation.
func gitignoreDir(rel string) string {
	var b strings.Builder
	b.WriteByte('/')
	for _, r := range rel {
		switch r {
		case '\\', '*', '?', '[':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('/')
	return b.String()
}

// gitignoreFile is the .gitignore line for the file at the vault-relative
// path rel, anchored and escaped as gitignoreDir does; trailing spaces,
// which git drops from a line, are escaped too.
func gitignoreFile(rel string) string {
	line := strings.TrimSuffix(gitignoreDir(rel), "/")
	trimmed := strings.TrimRight(line, " ")
	return trimmed + strings.Repeat(`\ `, len(line)-len(trimmed))
}

// INMaxTrackedBytes is the largest file of an IN folder git tracks, for a
// project with track_in_git (IMP-172): a bigger one stays out of the
// history, and of a push that could not carry it.
const INMaxTrackedBytes = 50 << 20

// bigINUnder returns, sorted, the files of bigIN in the IN folders of the
// projects listed.
func (s *Sync) bigINUnder(projects []string) []string {
	var out []string
	for p := range s.bigIN {
		for _, name := range projects {
			if strings.HasPrefix(p, name+"/"+vault.INFolder+"/") {
				out = append(out, p)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// stagedChanges reads what the index holds over HEAD, renames found.
func (s *Sync) stagedChanges() ([]Change, error) {
	out, err := s.capture("diff", "--cached", "--name-status", "-z", "-M")
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	return parseNameStatus(out), nil
}

// unstageBigIN takes out of the commit being made the files over
// INMaxTrackedBytes that `git add -A` staged in the IN folders git tracks,
// added, modified or renamed there, and names them in the managed
// .gitignore from then on. It says whether it left any out: the index has
// changed.
func (s *Sync) unstageBigIN(staged []Change) (bool, error) {
	if s.projects == nil {
		return false, nil
	}
	_, tracked := s.projects.INFoldersForGit()
	if len(tracked) == 0 {
		return false, nil
	}
	var big []string
	for _, c := range staged {
		if c.Status == "deleted" || !slices.ContainsFunc(tracked, func(name string) bool {
			return strings.HasPrefix(c.Path, name+"/"+vault.INFolder+"/")
		}) {
			continue
		}
		if st, err := os.Lstat(filepath.Join(s.vaultDir, filepath.FromSlash(c.Path))); err == nil && st.Size() > INMaxTrackedBytes {
			big = append(big, c.Path)
		}
	}
	if len(big) == 0 {
		return false, nil
	}
	rm := []string{"rm", "-q", "--cached", "--ignore-unmatch", "--"}
	for _, p := range big {
		rm = append(rm, ":(literal)"+p)
		if s.bigIN == nil {
			s.bigIN = map[string]bool{}
		}
		s.bigIN[p] = true
		log.Printf("gitsync: %s is over %d MiB: left out of git", p, INMaxTrackedBytes>>20)
	}
	if err := s.run(rm...); err != nil {
		return true, fmt.Errorf("untrack big IN files: %w", err)
	}
	if err := s.refreshGitignore(); err != nil {
		return true, fmt.Errorf("refresh gitignore: %w", err)
	}
	return true, s.run("add", "--", ".gitignore")
}

// stripManagedBlock removes the gosidian-managed marker block (and everything
// between the markers) from a .gitignore body. Returns the user-managed
// remainder, possibly empty. Tolerant of mismatched markers: a stray begin
// without end (or vice versa) returns the input unchanged.
func stripManagedBlock(s string) string {
	lines := strings.Split(s, "\n")
	begin := -1
	end := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == gitignoreManagedBegin && begin == -1 {
			begin = i
		} else if t == gitignoreManagedEnd && begin != -1 && end == -1 {
			end = i
		}
	}
	if begin == -1 || end == -1 || end < begin {
		return s
	}
	out := append([]string{}, lines[:begin]...)
	out = append(out, lines[end+1:]...)
	return strings.Join(out, "\n")
}

func (s *Sync) ensureConfig() error {
	if err := s.run("config", "--local", "user.name", s.cfg.AuthorName); err != nil {
		return err
	}
	if err := s.run("config", "--local", "user.email", s.cfg.AuthorEmail); err != nil {
		return err
	}
	return nil
}

// commit stages what changed in the vault and commits it, then tells the
// listeners. With msg, one commit in the configured author's name; without,
// one for what git sync changed itself, saying what, one per writer the
// audit log named (RecordWrite), with what each did, and one with the auto
// message for the rest. A file a write on its way may
// still change waits for the next commit, which this one asks for
// (leaveOut). false: there was nothing to commit. The caller holds workMu.
func (s *Sync) commit(msg string) (bool, error) {
	// The writes recorded before the commit reads the files: theirs are on
	// disk.
	writes, from := s.pendingWrites()
	// Refresh the managed block of .gitignore from the current projects state
	// before staging, so newly skipped projects are excluded from the next
	// commit (and ones unchecked become trackable again).
	if err := s.refreshGitignore(); err != nil {
		return false, fmt.Errorf("refresh gitignore: %w", err)
	}
	if err := s.untrackIgnored(); err != nil {
		return false, err
	}

	// What there is to commit is what add stages: no status before it, a
	// scan of the vault more for every round.
	if err := s.run("add", "-A"); err != nil {
		return false, fmt.Errorf("git add: %w", err)
	}
	staged, err := s.stagedChanges()
	if err != nil {
		return false, err
	}
	if left, err := s.unstageBigIN(staged); err != nil {
		return false, err
	} else if left {
		if staged, err = s.stagedChanges(); err != nil {
			return false, err
		}
	}
	if len(staged) == 0 {
		s.forgetWrites(from, nil)
		s.ownCommitted()
		return false, nil // nothing changed, or all it staged was left out
	}

	ours, theirs := s.splitOutOfGit(staged)
	changes, left := s.leaveOut(theirs, from)
	if len(changes) == 0 && len(ours) == 0 {
		if err := s.run("reset", "-q"); err != nil {
			return false, fmt.Errorf("git reset: %w", err)
		}
		s.forgetWrites(from, left)
		s.TriggerCommit()
		return false, nil
	}
	groups := []group{{files: append(changes, ours...)}}
	if msg == "" {
		own, rest := s.ownChanges(changes, writes)
		groups = groupByWriter(rest, writes)
		if own = append(own, ours...); len(own) > 0 {
			groups = append([]group{{files: own, sync: s.syncLines(own)}}, groups...)
		}
	}
	restage := len(groups) > 1 || len(left) > 0
	var tree string
	if restage {
		// A commit per group, and none for what is left out: the index is
		// staged again a group at a time, from the tree of what git read. The
		// disk may hold a write that came since, whose writer is not known yet.
		out, err := s.capture("write-tree")
		if err != nil {
			return false, fmt.Errorf("git write-tree: %w", err)
		}
		tree = strings.TrimSpace(out)
		if err := s.run("reset", "-q"); err != nil {
			return false, fmt.Errorf("git reset: %w", err)
		}
	}
	for _, g := range groups {
		if restage {
			if err := s.stage(tree, g.paths()); err != nil {
				return false, fmt.Errorf("git reset: %w", err)
			}
		}
		name, m := s.cfg.AuthorName, msg
		if msg == "" {
			if g.by != "" {
				name = g.by
			}
			if m = g.message(); m == "" {
				m = "auto: " + time.Now().UTC().Format(time.RFC3339)
			}
		}
		if err := s.commitStaged(name, m); err != nil {
			return false, err
		}
	}
	s.ownCommitted()
	s.forgetWrites(from, left)
	if len(left) > 0 {
		s.TriggerCommit()
	}
	return true, nil
}

// commitStaged commits the index in name's name, with the configured
// email, and tells the listeners.
func (s *Sync) commitStaged(name, msg string) error {
	author := fmt.Sprintf("%s <%s>", name, s.cfg.AuthorEmail)
	if err := s.run("commit", "-q", "--author", author, "-m", msg); err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	log.Printf("gitsync: committed %q", firstLine(msg))
	s.mu.Lock()
	listeners := s.onCommit
	s.mu.Unlock()
	if len(listeners) > 0 {
		if c, err := s.lastCommit(); err != nil {
			log.Printf("gitsync: reading the commit for its listeners: %v", err)
		} else {
			for _, fn := range listeners {
				fn(c)
			}
		}
	}
	return nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// untrackIgnored takes out of git's index, once per folder and process,
// what the managed .gitignore names but a commit already holds: ignoring
// does not untrack, so a state dir committed before the vault hid it, or a
// project committed before its git sync went off, kept going to the remote
// with every change (BUG-098, BUG-115 S5-5). The files stay on disk; the
// history keeps what was pushed.
func (s *Sync) untrackIgnored() error {
	// .gosidian, the default state dir, whatever the state dir is: the
	// managed .gitignore always names it, and SetStateDir leaves it out of
	// stateRel only for that line. Without it here, a vault that had
	// committed it kept pushing the push token and the accounts (IMP-251).
	want := map[string]bool{".gosidian": true}
	if s.stateRel != "" {
		want[s.stateRel] = true
	}
	for _, rel := range s.stagingRels {
		want[rel] = true
	}
	if s.projects != nil {
		for _, name := range s.projects.SkipNamesForGit() {
			want[name] = true
		}
		ignored, _ := s.projects.INFoldersForGit()
		for _, name := range ignored {
			want[name+"/"+vault.INFolder] = true
		}
	}
	for dir := range s.untracked {
		if !want[dir] {
			delete(s.untracked, dir) // tracked again: a later skip untracks again
			if s.retracked == nil {
				s.retracked = map[string]bool{}
			}
			s.retracked[dir] = true
		}
	}
	// One git rm for all the folders: each call rewrites the index.
	var dirs []string
	args := []string{"rm", "-r", "-q", "--cached", "--ignore-unmatch", "--"}
	for dir := range want {
		if !s.untracked[dir] {
			dirs = append(dirs, dir)
			args = append(args, ":(literal)"+dir)
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	if err := s.run(args...); err != nil {
		// Quoted: a folder named "corrupt…" is no sign of corruption
		// (hasCorruptionSignature).
		sort.Strings(dirs)
		return fmt.Errorf("untrack %q: %w", dirs, err)
	}
	if s.untracked == nil {
		s.untracked = map[string]bool{}
	}
	for _, dir := range dirs {
		s.untracked[dir] = true
	}
	return nil
}

// push pushes the branch and refs besides it (a tag of CommitNow). With
// --follow-tags it takes along the annotated tags of the branch that the
// remote lacks: a tag whose push failed goes with the next one.
func (s *Sync) push(ctx context.Context, refs ...string) error {
	var env []string
	if tok := s.authToken(); tok != "" {
		// A per-invocation header, so the token never lands in git config,
		// passed in the environment: on the command line any process of the
		// host read it in ps and /proc/<pid>/cmdline (BUG-115, S5-7).
		var err error
		if env, err = pushAuthEnv(tok); err != nil {
			return fmt.Errorf("git push: %w", err)
		}
	}
	// At most git.push_timeout: a remote that stopped answering held the
	// push, and the commits' lock with it, for good (IMP-251). Over HTTP
	// git's own limit comes first: a remote that sends nothing for half
	// that time ends the push with git's message, and git ends and reaps
	// its helper itself. The timeout is for the rest, ssh or a push still
	// going at the limit, where gitIn kills the whole process group; the
	// helpers it kills, orphans of the server, wait for an init to reap
	// them.
	d := s.cfg.PushWait()
	stall := max(1, int(d.Seconds()/2))
	args := append([]string{"-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=" + strconv.Itoa(stall),
		"push", "-q", "--follow-tags", "origin", s.cfg.Branch}, refs...)
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	if err := s.runEnv(ctx, env, args...); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("git push: stopped after %s (git.push_timeout)", d)
		}
		return fmt.Errorf("git push: %w", err)
	}
	return nil
}

// pushed pushes as push does and records the outcome in the status: nil,
// or the error as recorded.
func (s *Sync) pushed(ctx context.Context, refs ...string) error {
	if err := s.push(ctx, refs...); err != nil {
		return s.failed(err)
	}
	s.succeeded()
	return nil
}

// pushAuthEnv is the environment that hands git the push token as an
// http.extraheader. The header takes the next free index of the
// GIT_CONFIG_* pairs the operator may already set (BUG-139): at index 0
// with a count of 1 it replaced the operator's first pair and hid the
// others, and a safe.directory set that way made every push fail while the
// commits went on. A count git cannot read is refused, as git would.
func pushAuthEnv(tok string) ([]string, error) {
	n := 0
	if v, ok := os.LookupEnv("GIT_CONFIG_COUNT"); ok && strings.TrimSpace(v) != "" {
		c, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || c < 0 {
			return nil, fmt.Errorf("GIT_CONFIG_COUNT %q in the environment is not a count", v)
		}
		n = c
	}
	return []string{
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", n+1),
		fmt.Sprintf("GIT_CONFIG_KEY_%d=http.extraheader", n),
		fmt.Sprintf("GIT_CONFIG_VALUE_%d=Authorization: token %s", n, tok),
	}, nil
}

// authToken resolves the PAT for `git push`. Precedence aligns with the
// gosidian convention `CLI > env > file > default`:
//  1. The env var named by cfg.TokenEnv, when non-empty. This preserves the
//     original behaviour and gives operators a one-shot override for
//     debugging or CI without touching the on-disk file.
//  2. The TokenStore's file (gitsync.json in the state dir), when wired:
//     the operator changes it without a restart.
//
// Empty result = unauthenticated push (let git fail naturally so the user
// sees a clear "credentials required" rather than a silent skip).
func (s *Sync) authToken() string {
	if s.cfg.TokenEnv != "" {
		if v := strings.TrimSpace(os.Getenv(s.cfg.TokenEnv)); v != "" {
			return v
		}
	}
	if s.tokens != nil {
		return strings.TrimSpace(s.tokens.Get())
	}
	return ""
}

// run runs git with args in the vault; a failure is git's own message.
func (s *Sync) run(args ...string) error {
	_, err := gitIn(context.Background(), s.vaultDir, nil, "", args...)
	return err
}

// capture is run, with what git wrote.
func (s *Sync) capture(args ...string) (string, error) {
	return gitIn(context.Background(), s.vaultDir, nil, "", args...)
}

// runEnv is run with env added to the process environment, killed when
// ctx ends: only for a push, which leaves no lock behind.
func (s *Sync) runEnv(ctx context.Context, env []string, args ...string) error {
	_, err := gitIn(ctx, s.vaultDir, env, "", args...)
	return err
}

// gitIn runs git with args in dir, env added to the process environment and
// stdin on its input, killed when ctx ends, and gives what it wrote. A
// failure is git's own message (its stderr), which unwraps to the error of
// the process, or that error alone when git said nothing.
func gitIn(ctx context.Context, dir string, env []string, stdin string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", args...)
	c.Dir = dir
	if _, ok := ctx.Deadline(); ok {
		// A command with a time limit, the push: at the limit the whole
		// process group goes, git and the helper it started for the
		// remote (git-remote-http, ssh), which held the pipes and kept Wait
		// waiting; and Wait lets go of the pipes 5 s after in any case
		// (IMP-251).
		stopGroup(c)
		c.WaitDelay = 5 * time.Second
	}
	if len(env) > 0 {
		c.Env = append(os.Environ(), env...)
	}
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.String(), &gitError{msg: msg, err: err}
		}
		return stdout.String(), err
	}
	return stdout.String(), nil
}

// gitError is git's message for a failure, over the process's error.
type gitError struct {
	msg string
	err error
}

func (e *gitError) Error() string { return e.msg }
func (e *gitError) Unwrap() error { return e.err }

// lastCommit reads HEAD: its SHA, date and changed files, in one call. -z
// keeps the paths as they are (no quoting of accents) and ends the header
// with a NUL, -M finds the renames, --root lists the files of a first
// commit.
func (s *Sync) lastCommit() (CommitChanges, error) {
	out, err := s.capture("diff-tree", "-r", "-z", "-M", "--root", "--always", "--name-status", "--format=%H %ct", "HEAD")
	if err != nil {
		return CommitChanges{}, err
	}
	head, files, _ := strings.Cut(out, "\x00")
	sha, secs, ok := strings.Cut(strings.TrimSpace(head), " ")
	n, err := strconv.ParseInt(secs, 10, 64)
	if !ok || err != nil {
		return CommitChanges{}, fmt.Errorf("git diff-tree: %q", head)
	}
	return CommitChanges{SHA: sha, Date: time.Unix(n, 0).UTC(), Files: parseNameStatus(strings.TrimPrefix(files, "\n"))}, nil
}

// parseNameStatus reads `git diff-tree --name-status -z`: a status, then
// the path, or the two paths of a rename or a copy.
func parseNameStatus(out string) []Change {
	f := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	var changes []Change
	for i := 0; i+1 < len(f); {
		st := f[i]
		if st == "" {
			i++
			continue
		}
		switch st[0] {
		case 'R', 'C':
			if i+2 >= len(f) {
				return changes
			}
			status := "renamed"
			if st[0] == 'C' {
				status = "added"
			}
			changes = append(changes, Change{Path: f[i+2], From: f[i+1], Status: status})
			i += 3
			continue
		case 'A':
			changes = append(changes, Change{Path: f[i+1], Status: "added"})
		case 'D':
			changes = append(changes, Change{Path: f[i+1], Status: "deleted"})
		default: // M, T: the content or the kind of the file
			changes = append(changes, Change{Path: f[i+1], Status: "modified"})
		}
		i += 2
	}
	return changes
}

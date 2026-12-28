// Package audit provides an append-only JSONL log for mutating operations
// on the vault. Each mutating handler in HTTP and MCP writes one record.
//
// Format: one JSON object per line, fields:
//   - ts:        RFC3339 timestamp
//   - source:    "http", "mcp", "automation", "pipeline" or "cli"
//   - token:     token id (8 hex), empty for HTTP requests without auth
//   - actor:     e.g. http remote IP or token name (best-effort)
//   - user_id:   the web account's id, for a web request
//   - action:    one of Actions (create, update, delete, rename, the
//     project, session, token and OAuth operations…)
//   - path:      vault-relative path (or project name for project ops)
//   - to:        target path/name for rename (omitted otherwise)
//   - size:      the content's size in bytes, or a count, by action
//     (omitted when zero)
//
// File: audit.jsonl in the state dir. Always opened with O_APPEND so multiple
// writers (HTTP + MCP) interleave safely; an additional Mutex serializes our
// own writes for atomicity at the line level.
package audit

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Source string

const (
	SourceHTTP Source = "http"
	SourceMCP  Source = "mcp"
	// SourceAutomation is a write of the automations of a database note
	// (IMP-127 iteration 3), made by the server itself.
	SourceAutomation Source = "automation"
	// SourcePipeline is a write of a pipeline run (IMP-167, ADR-035), made
	// by the server as the pipeline: Actor is pipeline:<note path>.
	SourcePipeline Source = "pipeline"
	// SourceCLI is a command of the owner, on the server's machine.
	SourceCLI Source = "cli"
)

type Action string

const (
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
	ActionAppend Action = "append"
	ActionDelete Action = "delete"
	ActionRename Action = "rename"
	// ActionRestore: a note written back as a version of its history held
	// it (IMP-222). Path is the note, To the version's commit.
	ActionRestore Action = "restore"
	// ActionNoteTag: a version of a note named (IMP-201). Path is the note,
	// To the tag's label. ActionNoteValid: the valid version of a note set,
	// To its label, or removed, To empty. ActionNoteMCPVersion: the same for
	// the version who calls over MCP reads (IMP-228).
	ActionNoteTag          Action = "note_tag"
	ActionNoteValid        Action = "note_valid"
	ActionNoteMCPVersion   Action = "note_mcp_version"
	ActionCreateProject    Action = "create_project"
	ActionDeleteProject    Action = "delete_project"
	ActionRenameProject    Action = "rename_project"
	ActionUploadAttachment Action = "upload_attachment"
	// ActionIngestPackage summarises a memory_ingest package (IMP-116):
	// Path is the destination folder, Size the notes written. Each note
	// has its own create or update entry too.
	ActionIngestPackage Action = "ingest_package"
	// ActionPipelineRun, ActionPipelineResume, ActionPipelineCancel: a
	// pipeline run started, resumed from outside, canceled (IMP-167). Path
	// is the pipeline note, To the run's id.
	ActionPipelineRun    Action = "pipeline_run"
	ActionPipelineResume Action = "pipeline_resume"
	ActionPipelineCancel Action = "pipeline_cancel"
	// ActionPluginCall: an agent called a plugin's tool through gosidian
	// (IMP-182). Path is the project, To the tool (<plugin>_<tool>), Size
	// the bytes of its arguments.
	ActionPluginCall Action = "plugin_call"
	// ActionPluginSettings: the owner saved a plugin's own settings
	// (IMP-257). Path is the plugin, To the fields saved, never a value.
	ActionPluginSettings Action = "plugin_settings"
	// ActionSecretAssign, ActionSecretUnassign: a secret given to a project
	// or taken from it, with the command line. Path is the project, "*" for
	// all of them, so that who reads the entries of one learns nothing of
	// the others'; To the secret's name, never its value.
	ActionSecretAssign     Action = "secret_assign"
	ActionSecretUnassign   Action = "secret_unassign"
	ActionDeleteAttachment Action = "delete_attachment"
	// The catalog of fonts of the page-layout editor (IMP-226). Path is the
	// font's id, To its family and style.
	ActionFontAdd     Action = "font_add"
	ActionFontDelete  Action = "font_delete"
	ActionTokenCreate Action = "token_create"
	ActionTokenRevoke Action = "token_revoke"
	// IMP-051: partial update of an MCP token (today: self-improve opt-in
	// toggle) via PATCH /api/v1/admin/tokens/{id}. Path = token id.
	ActionTokenUpdate Action = "token_update"
	// v1.13: per-project flags update via /projects/<name>/settings.
	// Path = project name; To = compact diff "skip_git_sync:false→true ...".
	ActionProjectFlagsUpdate Action = "project_flags_update"
	// v1.13: git-sync runtime token rotated/cleared from /settings. Path is
	// always the masked token value ("••••XXXX" or "(non impostato)"); the
	// plaintext is never written to the audit log. Nothing writes them
	// since v2.0; they stay so that the lines from before keep their names.
	ActionGitTokenSet   Action = "git_token_set"
	ActionGitTokenUnset Action = "git_token_unset"
	// v2.0: SPA browser-session token lifecycle from /api/v1/login,
	// /refresh, /logout. Path = SpaToken.ID (8 hex of hash); plaintext
	// never logged. Actor = username from webauth store.
	ActionSpaTokenCreate  Action = "spa_token_create"
	ActionSpaTokenRefresh Action = "spa_token_refresh"
	ActionSpaTokenRevoke  Action = "spa_token_revoke"
	ActionSpaLoginFailed  Action = "spa_login_failed"

	// Web-UI account administration (admin_users handlers).
	ActionUserCreate  Action = "user_create"
	ActionUserDisable Action = "user_disable"
	ActionUserUpdate  Action = "user_update"
	// ActionUserArchive: a disabled account renamed so its username could be
	// reused (Path = its id, To = its new name).
	ActionUserArchive Action = "user_archive"

	// Two-factor lifecycle (totp handlers, admin reset, IMP-062). Path = id of
	// the account whose second factor changed; Actor = who did it, which for
	// totp_reset is the owner rather than the account itself.
	ActionTOTPEnroll        Action = "totp_enroll"
	ActionTOTPDisenroll     Action = "totp_disenroll"
	ActionTOTPRecoveryUsed  Action = "totp_recovery_used"
	ActionTOTPRecoveryRegen Action = "totp_recovery_regen"
	ActionTOTPReset         Action = "totp_reset"
	// ActionPasswordChange is an account changing its own password;
	// ActionPasswordReset the owner setting another's, temporary (IMP-063).
	ActionPasswordChange Action = "password_change"
	ActionPasswordReset  Action = "password_reset"

	// OAuth 2.1 authorization server (IMP-092): a client registered itself,
	// a user consented (a grant token was minted), a grant renewed its
	// access token, a grant was revoked (client request or refresh reuse).
	ActionOAuthClientRegister Action = "oauth_client_register"
	ActionOAuthGrant          Action = "oauth_grant"
	ActionOAuthRefresh        Action = "oauth_refresh"
	ActionOAuthRevoke         Action = "oauth_revoke"

	// A local read-only mirror listed a project (IMP-102): Path = project,
	// Size = bytes of the notes listed, the most the caller can then fetch.
	// Individual reads are not audited; a bulk listing is.
	ActionMirrorSync Action = "mirror_sync"

	// An upload into an IN folder ended (IMP-172): Path is its folder, To
	// the upload's id, Size the bytes it placed. Each file it placed has
	// its create or update entry too, a zip's folder one.
	ActionINUpload Action = "in_upload"
	// An agent opened an upload into an IN folder through memory_in_upload
	// (IMP-172 phase 5b): Path is its folder, To its id, Size its bytes.
	ActionINUploadOpen Action = "in_upload_open"

	// A zip export was downloaded (IMP-099): Path = the project, "" for the
	// whole vault; Size = bytes sent.
	ActionExport Action = "export"

	// The server's settings changed from /settings: Path is the config file.
	ActionSettingsUpdate Action = "settings_update"
	// An invite link was made or revoked: Path is the invite.
	ActionInviteCreate Action = "invite_create"
	ActionInviteRevoke Action = "invite_revoke"
	// An account's personal project was provisioned (IMP-101): Path is it.
	ActionPersonalProjectCreate Action = "personal_project_create"

	// Grants on a project, from its access window: Path is
	// <project>/<account or team id>, To the level set.
	ActionProjectMemberSet    Action = "project_member_set"
	ActionProjectMemberRemove Action = "project_member_remove"
	ActionProjectTeamSet      Action = "project_team_set"
	ActionProjectTeamRemove   Action = "project_team_remove"

	// Teams, from their admin page: Path is the team's id (with
	// /<account id> or /<project> for a member or a grant), To the name
	// or the level.
	ActionTeamCreate      Action = "team_create"
	ActionTeamUpdate      Action = "team_update"
	ActionTeamDelete      Action = "team_delete"
	ActionTeamUserAdd     Action = "team_user_add"
	ActionTeamUserRemove  Action = "team_user_remove"
	ActionTeamGrantSet    Action = "team_grant_set"
	ActionTeamGrantRemove Action = "team_grant_remove"

	// The calendar links of a note (IMP-240): Path is the note, To the
	// link's id. A link made or revoked; read by a calendar, Size the bytes
	// it got; refused because its account may no longer read the note.
	ActionCalendarFeedCreate Action = "calendar_feed_create"
	ActionCalendarFeedRevoke Action = "calendar_feed_revoke"
	ActionCalendarFeedRead   Action = "calendar_feed_read"
	ActionCalendarFeedDenied Action = "calendar_feed_denied"
)

// Actions are all the actions the server writes, which the web UI names
// in words (IMP-220): a new one goes here and in its catalogues.
var Actions = []Action{
	ActionCreate, ActionUpdate, ActionAppend, ActionDelete, ActionRename, ActionRestore,
	ActionCreateProject, ActionDeleteProject, ActionRenameProject,
	ActionUploadAttachment, ActionIngestPackage,
	ActionPipelineRun, ActionPipelineResume, ActionPipelineCancel, ActionPluginCall, ActionPluginSettings,
	ActionSecretAssign, ActionSecretUnassign,
	ActionDeleteAttachment,
	ActionNoteTag,
	ActionNoteValid,
	ActionNoteMCPVersion,
	ActionFontAdd,
	ActionFontDelete, ActionTokenCreate, ActionTokenRevoke, ActionTokenUpdate,
	ActionProjectFlagsUpdate, ActionGitTokenSet, ActionGitTokenUnset,
	ActionSpaTokenCreate, ActionSpaTokenRefresh, ActionSpaTokenRevoke, ActionSpaLoginFailed,
	ActionUserCreate, ActionUserDisable, ActionUserUpdate, ActionUserArchive,
	ActionTOTPEnroll, ActionTOTPDisenroll, ActionTOTPRecoveryUsed, ActionTOTPRecoveryRegen, ActionTOTPReset,
	ActionPasswordChange, ActionPasswordReset,
	ActionOAuthClientRegister, ActionOAuthGrant, ActionOAuthRefresh, ActionOAuthRevoke,
	ActionMirrorSync, ActionINUpload, ActionINUploadOpen, ActionExport,
	ActionSettingsUpdate, ActionInviteCreate, ActionInviteRevoke, ActionPersonalProjectCreate,
	ActionProjectMemberSet, ActionProjectMemberRemove, ActionProjectTeamSet, ActionProjectTeamRemove,
	ActionTeamCreate, ActionTeamUpdate, ActionTeamDelete, ActionTeamUserAdd, ActionTeamUserRemove,
	ActionTeamGrantSet, ActionTeamGrantRemove,
	ActionCalendarFeedCreate, ActionCalendarFeedRevoke, ActionCalendarFeedRead, ActionCalendarFeedDenied,
}

// Entry is the on-disk shape. Keep field names short; this file may grow.
type Entry struct {
	TS     time.Time `json:"ts"`
	Source Source    `json:"source"`
	Token  string    `json:"token,omitempty"`
	Actor  string    `json:"actor,omitempty"`
	UserID string    `json:"user_id,omitempty"` // webauth user id (v1.4+); empty for MCP
	Action Action    `json:"action"`
	Path   string    `json:"path"`
	To     string    `json:"to,omitempty"`
	Size   int64     `json:"size,omitempty"`
}

// Log is a thread-safe append-only writer.
type Log struct {
	path string
	mu   sync.Mutex
	// hooks run after each entry is written (OnWrite).
	hooksMu sync.RWMutex
	hooks   []func(Entry)
}

// OnWrite registers fn to run after every entry written to the log, with
// the entry as written: the index keeps the authors of the notes with it
// (IMP-127 iteration 3). Hooks run on the writer's goroutine, after the
// line is on disk, and must be quick.
func (l *Log) OnWrite(fn func(Entry)) {
	if l == nil || fn == nil {
		return
	}
	l.hooksMu.Lock()
	l.hooks = append(l.hooks, fn)
	l.hooksMu.Unlock()
}

// Each reads the whole log, oldest first, and calls fn with every entry it
// can parse; a malformed line is skipped. A missing log is empty.
func (l *Log) Each(fn func(Entry)) error {
	_, _, err := l.EachAfter(Mark{}, fn)
	return err
}

// Mark stands for the first Size bytes of a log, whole lines: Sum is their
// SHA-256, in hex. The zero Mark is the log's beginning.
type Mark struct {
	Size int64  `json:"size"`
	Sum  string `json:"sum"`
}

// EachAfter is Each from where m ends. ok is false, and fn not called, when
// the log does not begin with the bytes m stands for: rotated, cut, edited
// or restored since. next is where this read ended, for the next one: the
// zero Mark after an error, or when the last line has no newline, as the
// next entry written would continue it.
func (l *Log) EachAfter(m Mark, fn func(Entry)) (next Mark, ok bool, err error) {
	if l == nil {
		return Mark{}, m.Size == 0, nil
	}
	f, err := os.Open(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return Mark{}, m.Size == 0, nil
	}
	if err != nil {
		return Mark{}, m.Size == 0, err
	}
	defer f.Close()
	h := sha256.New()
	if m.Size > 0 {
		if _, err := io.CopyN(h, f, m.Size); err != nil || hex.EncodeToString(h.Sum(nil)) != m.Sum {
			return Mark{}, false, nil
		}
	}
	size, whole := m.Size, true
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		n, line, err := bufio.ScanLines(data, atEOF)
		if n > 0 {
			h.Write(data[:n])
			size += int64(n)
			whole = data[n-1] == '\n'
		}
		return n, line, err
	})
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			fn(e)
		}
	}
	if err := sc.Err(); err != nil || !whole || size == 0 {
		return Mark{}, true, err
	}
	return Mark{Size: size, Sum: hex.EncodeToString(h.Sum(nil))}, true, nil
}

// Open prepares the audit log file. The directory is created if missing. A
// nil *Log is allowed and behaves as a no-op (used when audit is disabled).
func Open(path string) (*Log, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return &Log{path: path}, nil
}

// Write appends an entry, then runs the OnWrite hooks. Best-effort: errors
// are returned but callers are free to ignore them — failing to audit must
// never block the user request.
func (l *Log) Write(e Entry) error {
	if l == nil {
		return nil
	}
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	if err := l.write(e); err != nil {
		return err
	}
	// After the lock and the close: a hook may take other locks (the index).
	l.hooksMu.RLock()
	hooks := l.hooks
	l.hooksMu.RUnlock()
	for _, h := range hooks {
		h(e)
	}
	return nil
}

// write appends one line under the lock. Named return so the deferred
// close can promote a flush error to the caller when the write itself
// succeeded (CodeQL go/unhandled-writable-file-close).
func (l *Log) write(e Entry) (err error) {
	data, err := json.Marshal(&e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	if _, werr := f.Write(append(data, '\n')); werr != nil {
		return werr
	}
	return nil
}

// read returns the whole log, nil when there is none. The read holds the
// lock every write takes, so no line is half written in it; the callers
// decode it after, without the lock: decoding every line of a log that
// never rotates held each audited write behind the admin's audit page
// (and memory_audit_tail) for as long as it took.
func (l *Log) read() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	data, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// TailOpts defines the filters for TailFiltered. All fields are optional. An
// empty TailOpts equals "give me the newest Limit entries".
type TailOpts struct {
	Since      time.Time // lower bound on entry.TS (exclusive). Zero = no lower bound.
	Until      time.Time // upper bound on entry.TS (exclusive). Zero = no upper bound.
	Actor      string    // exact match on entry.Actor (token name, possibly suffixed with @<cid>).
	UserID     string    // exact match on entry.UserID (webauth user id).
	Action     Action    // exact match on entry.Action.
	PathPrefix string    // entry.Path must start with this string (vault-relative); "<p>/" also matches the bare project row "<p>".
	Source     Source    // exact match on entry.Source ("http", "mcp", "automation", "pipeline", "cli").
	Limit      int       // max entries to return: 50 when <=0, at most 500.
}

// TailFiltered reads the log and returns entries matching the filters. The
// scan walks forward but only keeps the tail (most recent Limit matches), so
// result order is oldest→newest; a line that does not parse is skipped. Designed to be called from
// the memory_audit_tail MCP tool so agents can introspect their own activity.
func (l *Log) TailFiltered(opts TailOpts) ([]Entry, error) {
	if l == nil {
		return nil, nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	data, err := l.read()
	if err != nil {
		return nil, err
	}
	// Linear scan forward, decode each JSON line, apply filters, keep the
	// newest-limit in a ring-style slice. Audit volume is modest for a single
	// user (seconds of scan even at 100k entries) and this keeps the code
	// straightforward; reverse-scan optimizations are unnecessary at this scale.
	var matches []Entry
	start := 0
	for i := 0; i <= len(data); i++ {
		if i == len(data) || data[i] == '\n' {
			if i > start {
				line := data[start:i]
				var e Entry
				if err := json.Unmarshal(line, &e); err == nil && matchesOpts(e, opts) {
					matches = append(matches, e)
					if len(matches) > limit {
						matches = matches[1:]
					}
				}
			}
			start = i + 1
		}
	}
	return matches, nil
}

// Page returns a page of the entries matching the filters, and how many
// match in all: the admin's audit shows the newest first, in pages
// (IMP-224, F-30). With newestFirst the offset counts from the newest match
// and the page goes newest first; else from the oldest, oldest first.
// opts.Limit is the page's size: 50 when <=0, at most 500. One read of the
// log, as TailFiltered: it keeps where each match is, not the match, and
// decodes the page's lines again.
func (l *Log) Page(opts TailOpts, offset int, newestFirst bool) ([]Entry, int, error) {
	if l == nil {
		return nil, 0, nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 500)
	offset = max(offset, 0)
	data, err := l.read()
	if err != nil {
		return nil, 0, err
	}
	type span struct{ start, end int }
	var matches []span
	start := 0
	for i := 0; i <= len(data); i++ {
		if i == len(data) || data[i] == '\n' {
			if i > start {
				var e Entry
				if err := json.Unmarshal(data[start:i], &e); err == nil && matchesOpts(e, opts) {
					matches = append(matches, span{start, i})
				}
			}
			start = i + 1
		}
	}
	total := len(matches)
	lo := min(offset, total)
	hi := min(lo+limit, total)
	if newestFirst {
		lo, hi = total-hi, total-lo
	}
	out := make([]Entry, 0, hi-lo)
	for _, s := range matches[lo:hi] {
		var e Entry
		if err := json.Unmarshal(data[s.start:s.end], &e); err == nil {
			out = append(out, e)
		}
	}
	if newestFirst {
		slices.Reverse(out)
	}
	return out, total, nil
}

// matchesOpts returns true if the entry passes all non-zero filters.
func matchesOpts(e Entry, opts TailOpts) bool {
	if !opts.Since.IsZero() && !e.TS.After(opts.Since) {
		return false
	}
	if !opts.Until.IsZero() && !e.TS.Before(opts.Until) {
		return false
	}
	if opts.Actor != "" && e.Actor != opts.Actor {
		return false
	}
	if opts.UserID != "" && e.UserID != opts.UserID {
		return false
	}
	if opts.Action != "" && e.Action != opts.Action {
		return false
	}
	if opts.Source != "" && e.Source != opts.Source {
		return false
	}
	if opts.PathPrefix != "" {
		// A "<project>/" prefix also covers the project-level rows (create,
		// rename, delete project, flags, git token) whose Path is the bare
		// project name.
		if e.Path == "" {
			return false
		}
		if !strings.HasPrefix(e.Path, opts.PathPrefix) && e.Path != strings.TrimSuffix(opts.PathPrefix, "/") {
			return false
		}
	}
	return true
}

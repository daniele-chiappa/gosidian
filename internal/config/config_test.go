package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoad_Missing(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Git.Enabled {
		t.Error("default should have git disabled")
	}
	if cfg.Git.Branch != "main" {
		t.Errorf("default branch = %q", cfg.Git.Branch)
	}
	if cfg.Git.Debounce != 30*time.Second {
		t.Errorf("default debounce = %v", cfg.Git.Debounce)
	}
}

func TestSaveAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := Default()
	cfg.Git.Enabled = true
	cfg.Git.Remote = "https://git.example/vault.git"
	cfg.Git.Branch = "main"
	cfg.Git.Push = true
	cfg.Git.TokenEnv = "TOKEN"
	cfg.Git.Debounce = 45 * time.Second

	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Git.Enabled || loaded.Git.Remote != cfg.Git.Remote || loaded.Git.Debounce != cfg.Git.Debounce {
		t.Errorf("round-trip lost data: %+v", loaded.Git)
	}
}

func TestApplyEnv(t *testing.T) {
	cfg := Default()

	t.Setenv("GOSIDIAN_GIT_ENABLED", "true")
	t.Setenv("GOSIDIAN_GIT_REMOTE", "https://g.example/v.git")
	t.Setenv("GOSIDIAN_GIT_BRANCH", "dev")
	t.Setenv("GOSIDIAN_GIT_AUTHOR_NAME", "Bot")
	t.Setenv("GOSIDIAN_GIT_AUTHOR_EMAIL", "bot@ex")
	t.Setenv("GOSIDIAN_GIT_DEBOUNCE", "12s")
	t.Setenv("GOSIDIAN_GIT_MAX_WAIT", "3m")
	t.Setenv("GOSIDIAN_GIT_PUSH", "1")
	t.Setenv("GOSIDIAN_GIT_TOKEN_ENV", "MYTOK")

	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Git.Enabled || cfg.Git.Remote != "https://g.example/v.git" ||
		cfg.Git.Branch != "dev" || cfg.Git.AuthorName != "Bot" ||
		cfg.Git.AuthorEmail != "bot@ex" || cfg.Git.Debounce != 12*time.Second ||
		cfg.Git.MaxWait != 3*time.Minute || !cfg.Git.Push || cfg.Git.TokenEnv != "MYTOK" {
		t.Errorf("env not applied: %+v", cfg.Git)
	}
}

func TestApplyEnv_MediaNotes(t *testing.T) {
	cfg := Default()
	if cfg.Vault.MediaNotes {
		t.Error("media_notes must default to false (ADR-013, opt-in)")
	}
	t.Setenv("GOSIDIAN_VAULT_MEDIA_NOTES", "true")
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Vault.MediaNotes {
		t.Error("GOSIDIAN_VAULT_MEDIA_NOTES=true should enable media notes")
	}
}

func TestApplyEnv_EmptyDoesNotReset(t *testing.T) {
	cfg := Default()
	cfg.Git.Remote = "kept"
	// No env vars set — empty strings should not wipe existing values.
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if cfg.Git.Remote != "kept" {
		t.Errorf("empty env overwrote existing: %q", cfg.Git.Remote)
	}
}

func TestApplyEnv_InvalidDuration(t *testing.T) {
	for _, env := range []string{"GOSIDIAN_GIT_DEBOUNCE", "GOSIDIAN_GIT_MAX_WAIT"} {
		t.Run(env, func(t *testing.T) {
			cfg := Default()
			t.Setenv(env, "not-a-duration")
			if err := cfg.ApplyEnv(); err == nil {
				t.Errorf("invalid duration should error")
			}
		})
	}
}

// The commit waits at most commit_max_wait after the first change of a
// burst, 4 debounces when unset, never less than the debounce (BUG-151).
func TestGitConfig_CommitMaxWait(t *testing.T) {
	for _, tc := range []struct {
		debounce, maxWait, want time.Duration
	}{
		{30 * time.Second, 0, 2 * time.Minute},
		{time.Minute, 0, 4 * time.Minute},
		{30 * time.Second, 5 * time.Minute, 5 * time.Minute},
		{30 * time.Second, 10 * time.Second, 30 * time.Second},
	} {
		g := GitConfig{Debounce: tc.debounce, MaxWait: tc.maxWait}
		if got := g.CommitMaxWait(); got != tc.want {
			t.Errorf("debounce %s, max wait %s: %s, want %s", tc.debounce, tc.maxWait, got, tc.want)
		}
	}
}

// The push's timeout (IMP-251): 5 minutes unset, which a save keeps unset;
// from the file or the environment between 10s and 1h, anything else
// refused with the setting's names.
func TestGitConfig_PushTimeout(t *testing.T) {
	if got := Default().Git.PushWait(); got != 5*time.Minute {
		t.Errorf("default %s, want 5m", got)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	if loaded, err := Load(path); err != nil || loaded.Git.PushTimeout != 0 {
		t.Errorf("saved and loaded: %s %v, want it unset", loaded.Git.PushTimeout, err)
	}
	t.Setenv("GOSIDIAN_GIT_PUSH_TIMEOUT", "30s")
	c := Default()
	if err := c.ApplyEnv(); err != nil || c.Git.PushWait() != 30*time.Second {
		t.Errorf("from the environment: %s %v", c.Git.PushWait(), err)
	}
	for _, bad := range []string{"5s", "2h", "-1m", "soon"} {
		t.Setenv("GOSIDIAN_GIT_PUSH_TIMEOUT", bad)
		if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), "GOSIDIAN_GIT_PUSH_TIMEOUT") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	t.Setenv("GOSIDIAN_GIT_PUSH_TIMEOUT", "")
	if err := os.WriteFile(path, []byte("[git]\npush_timeout = \"2s\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyEnv(); err == nil || !strings.Contains(err.Error(), "push_timeout") {
		t.Errorf("2s from the file: %v", err)
	}
}

// An unset max wait stays unset through a save: 4 debounces of the debounce
// in force, not of the one when the file was saved.
func TestSave_MaxWaitUnsetStaysUnset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Git.MaxWait != 0 {
		t.Errorf("max wait = %s after a save, want unset", loaded.Git.MaxWait)
	}
}

// A config.toml written before the server-side themes went away (IMP-054)
// still loads: the [theme] section is ignored, the rest is read.
func TestLoad_OldThemeSection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := "[theme]\npreset = \"midnight-luxury\"\ndeep_space = \"#0B0C10\"\n\n[mcp]\nwrite_per_minute = 120\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("a config with [theme] does not load: %v", err)
	}
	if cfg.MCP.WritePerMinute != 120 {
		t.Errorf("write_per_minute = %d, want 120", cfg.MCP.WritePerMinute)
	}
	// Saved again, the section is gone.
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "theme") {
		t.Errorf("the saved config still has a theme section:\n%s", b)
	}
}

func TestLoad_File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := `
[git]
enabled = true
remote = "https://example.com/x.git"
branch = "trunk"
author_name = "Bot"
author_email = "bot@example.com"
commit_debounce = "5s"
push = true
token_env = "GITEA_TOKEN"
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Git.Enabled {
		t.Error("expected enabled")
	}
	if cfg.Git.Branch != "trunk" {
		t.Errorf("branch = %q", cfg.Git.Branch)
	}
	if cfg.Git.Debounce != 5*time.Second {
		t.Errorf("debounce = %v", cfg.Git.Debounce)
	}
	if cfg.Git.TokenEnv != "GITEA_TOKEN" {
		t.Errorf("token_env = %q", cfg.Git.TokenEnv)
	}
}

func TestSelfImprove_Defaults(t *testing.T) {
	cfg := Default()
	if cfg.SelfImprove.Enabled {
		t.Error("self-improve should default disabled")
	}
	if cfg.SelfImprove.TargetProject != "insights" {
		t.Errorf("default target_project = %q", cfg.SelfImprove.TargetProject)
	}
	if cfg.SelfImprove.EveryNCalls != 25 {
		t.Errorf("default every_n_calls = %d", cfg.SelfImprove.EveryNCalls)
	}
	if cfg.SelfImprove.CooldownMinutes != 120 {
		t.Errorf("default cooldown_minutes = %d", cfg.SelfImprove.CooldownMinutes)
	}
	if cfg.SelfImprove.MaxNudgesPerSession != 1 {
		t.Errorf("default max_nudges_per_session = %d", cfg.SelfImprove.MaxNudgesPerSession)
	}
}

func TestSelfImprove_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := Default()
	cfg.SelfImprove.Enabled = true
	cfg.SelfImprove.TargetProject = "dogfood"
	cfg.SelfImprove.EveryNCalls = 50
	cfg.SelfImprove.NotifyEmail = "me@example.com"
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	si := loaded.SelfImprove
	if !si.Enabled || si.TargetProject != "dogfood" || si.EveryNCalls != 50 || si.NotifyEmail != "me@example.com" {
		t.Errorf("round-trip lost data: %+v", si)
	}
	// Untouched fields keep their defaults.
	if si.CooldownMinutes != 120 || si.MaxNudgesPerSession != 1 {
		t.Errorf("defaults not preserved: %+v", si)
	}
}

func TestSelfImprove_ApplyEnv(t *testing.T) {
	cfg := Default()
	t.Setenv("GOSIDIAN_SELF_IMPROVE_ENABLED", "true")
	t.Setenv("GOSIDIAN_SELF_IMPROVE_TARGET_PROJECT", "insights-dev")
	t.Setenv("GOSIDIAN_SELF_IMPROVE_EVERY_N_CALLS", "10")
	t.Setenv("GOSIDIAN_SELF_IMPROVE_COOLDOWN_MINUTES", "30")
	t.Setenv("GOSIDIAN_SELF_IMPROVE_MAX_NUDGES_PER_SESSION", "2")
	t.Setenv("GOSIDIAN_SELF_IMPROVE_NOTIFY_EMAIL", "ops@example.com")
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	si := cfg.SelfImprove
	if !si.Enabled || si.TargetProject != "insights-dev" || si.EveryNCalls != 10 ||
		si.CooldownMinutes != 30 || si.MaxNudgesPerSession != 2 || si.NotifyEmail != "ops@example.com" {
		t.Errorf("env not applied: %+v", si)
	}
}

func TestSelfImprove_ApplyEnv_Invalid(t *testing.T) {
	cfg := Default()
	t.Setenv("GOSIDIAN_SELF_IMPROVE_EVERY_N_CALLS", "not-a-number")
	if err := cfg.ApplyEnv(); err == nil {
		t.Error("invalid every_n_calls should error")
	}
}

func TestGlobal_Defaults(t *testing.T) {
	cfg := Default()
	if cfg.Global.Enabled {
		t.Error("global should default disabled")
	}
	if cfg.Global.PublicProject != "global" {
		t.Errorf("default public_project = %q", cfg.Global.PublicProject)
	}
	if cfg.Global.PrivateProject != "global-private" {
		t.Errorf("default private_project = %q", cfg.Global.PrivateProject)
	}
}

func TestGlobal_ApplyEnv(t *testing.T) {
	cfg := Default()
	t.Setenv("GOSIDIAN_GLOBAL_ENABLED", "true")
	t.Setenv("GOSIDIAN_GLOBAL_PUBLIC_PROJECT", "shared")
	t.Setenv("GOSIDIAN_GLOBAL_PRIVATE_PROJECT", "shared-priv")
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Global.Enabled || cfg.Global.PublicProject != "shared" || cfg.Global.PrivateProject != "shared-priv" {
		t.Errorf("env not applied: %+v", cfg.Global)
	}
}

// Automations are on unless the file or the environment turns them off.
func TestAutomations(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "nope.toml"))
	if err != nil || !cfg.Automations.Enabled || cfg.Automations.Interval != 5*time.Minute || cfg.Automations.Timezone != "" {
		t.Fatalf("defaults = %+v, %v", cfg.Automations, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[automations]\nenabled = false\ninterval = \"1m\"\ntimezone = \"Europe/Rome\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.Automations.Enabled || cfg.Automations.Interval != time.Minute || cfg.Automations.Timezone != "Europe/Rome" {
		t.Fatalf("file = %+v, %v", cfg.Automations, err)
	}
	t.Setenv("GOSIDIAN_AUTOMATIONS_ENABLED", "true")
	t.Setenv("GOSIDIAN_AUTOMATIONS_INTERVAL", "30s")
	if err := cfg.ApplyEnv(); err != nil || !cfg.Automations.Enabled || cfg.Automations.Interval != 30*time.Second {
		t.Errorf("env = %+v, %v", cfg.Automations, err)
	}
}

// The owner of the first start is created unless the file or the
// environment turns it off (IMP-044).
func TestAutoOwner(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "nope.toml"))
	if err != nil || !cfg.Webauth.AutoOwner {
		t.Fatalf("default = %v, %v", cfg.Webauth.AutoOwner, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[webauth]\nauto_owner = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.Webauth.AutoOwner {
		t.Fatalf("file = %v, %v", cfg.Webauth.AutoOwner, err)
	}
	t.Setenv("GOSIDIAN_AUTO_OWNER", "true")
	if err := cfg.ApplyEnv(); err != nil || !cfg.Webauth.AutoOwner {
		t.Errorf("env on = %v, %v", cfg.Webauth.AutoOwner, err)
	}
	t.Setenv("GOSIDIAN_AUTO_OWNER", "false")
	if err := cfg.ApplyEnv(); err != nil || cfg.Webauth.AutoOwner {
		t.Errorf("env off = %v, %v", cfg.Webauth.AutoOwner, err)
	}
}

// MCP wants a token unless the operator opts in to token-less access
// (IMP-146).
func TestMCPOpen(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil || cfg.MCP.Open {
		t.Fatalf("default = %v, %v", cfg.MCP.Open, err)
	}
	t.Setenv("GOSIDIAN_MCP_OPEN", "true")
	if err := cfg.ApplyEnv(); err != nil || !cfg.MCP.Open {
		t.Errorf("env = %v, %v", cfg.MCP.Open, err)
	}
}

// The upload quota is off unless set, in the file or the environment
// (IMP-034).
func TestUploadsQuota(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "nope.toml"))
	if err != nil || cfg.Uploads.QuotaBytes != 0 {
		t.Fatalf("default = %+v, %v", cfg.Uploads, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[uploads]\nquota_bytes = 1048576\nquota_window = \"6h\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.Uploads.QuotaBytes != 1<<20 || cfg.Uploads.QuotaWindow != 6*time.Hour {
		t.Fatalf("file = %+v, %v", cfg.Uploads, err)
	}
	t.Setenv("GOSIDIAN_UPLOAD_QUOTA_BYTES", "500")
	t.Setenv("GOSIDIAN_UPLOAD_QUOTA_WINDOW", "30m")
	if err := cfg.ApplyEnv(); err != nil || cfg.Uploads.QuotaBytes != 500 || cfg.Uploads.QuotaWindow != 30*time.Minute {
		t.Errorf("env = %+v, %v", cfg.Uploads, err)
	}
	t.Setenv("GOSIDIAN_UPLOAD_QUOTA_BYTES", "lots")
	if err := cfg.ApplyEnv(); err == nil {
		t.Error("a quota that is not a number was accepted")
	}
}

// The largest attachment is 10 MiB unless the file or the environment
// says otherwise (IMP-226).
func TestUploadsMaxAttachment(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "nope.toml"))
	if err != nil || cfg.Uploads.MaxAttachmentBytes != 10<<20 {
		t.Fatalf("default = %+v, %v", cfg.Uploads, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[uploads]\nmax_attachment_bytes = 52428800\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.Uploads.MaxAttachmentBytes != 50<<20 {
		t.Fatalf("file = %+v, %v", cfg.Uploads, err)
	}
	t.Setenv("GOSIDIAN_UPLOAD_MAX_ATTACHMENT_BYTES", "104857600")
	if err := cfg.ApplyEnv(); err != nil || cfg.Uploads.MaxAttachmentBytes != 100<<20 {
		t.Errorf("env = %+v, %v", cfg.Uploads, err)
	}
	for _, bad := range []string{"lots", "0", "-1"} {
		t.Setenv("GOSIDIAN_UPLOAD_MAX_ATTACHMENT_BYTES", bad)
		if err := cfg.ApplyEnv(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// The shrink guard is on by default; an explicit 0 in the file turns it
// off, and the environment overrides both (IMP-147).
func TestShrinkGuard(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "nope.toml"))
	if err != nil || cfg.MCP.ShrinkGuardPercent != 10 || cfg.MCP.ShrinkGuardMinBytes != 1024 {
		t.Fatalf("default = %d %d, %v", cfg.MCP.ShrinkGuardPercent, cfg.MCP.ShrinkGuardMinBytes, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[mcp]\nwrite_per_minute = 100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.MCP.ShrinkGuardPercent != 10 || cfg.MCP.ShrinkGuardMinBytes != 1024 {
		t.Fatalf("a file without the keys = %d %d, %v", cfg.MCP.ShrinkGuardPercent, cfg.MCP.ShrinkGuardMinBytes, err)
	}
	if err := os.WriteFile(path, []byte("[mcp]\nshrink_guard_percent = 0\nshrink_guard_min_bytes = 4096\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.MCP.ShrinkGuardPercent != 0 || cfg.MCP.ShrinkGuardMinBytes != 4096 {
		t.Fatalf("file = %d %d, %v", cfg.MCP.ShrinkGuardPercent, cfg.MCP.ShrinkGuardMinBytes, err)
	}
	t.Setenv("GOSIDIAN_MCP_SHRINK_GUARD_PERCENT", "25")
	t.Setenv("GOSIDIAN_MCP_SHRINK_GUARD_MIN_BYTES", "512")
	if err := cfg.ApplyEnv(); err != nil || cfg.MCP.ShrinkGuardPercent != 25 || cfg.MCP.ShrinkGuardMinBytes != 512 {
		t.Errorf("env = %d %d, %v", cfg.MCP.ShrinkGuardPercent, cfg.MCP.ShrinkGuardMinBytes, err)
	}
	t.Setenv("GOSIDIAN_MCP_SHRINK_GUARD_PERCENT", "ten")
	if err := cfg.ApplyEnv(); err == nil {
		t.Error("a percent that is not a number was accepted")
	}
}

// A retention of 0 keeps the trash for ever: saved, it stays 0 at the next
// start instead of becoming the 30-day default (BUG-105).
func TestTrashRetention(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(filepath.Join(dir, "nope.toml"))
	if err != nil || cfg.Trash.Retention != 30*24*time.Hour {
		t.Fatalf("default = %v, %v", cfg.Trash.Retention, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[trash]\nenabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.Trash.Retention != 30*24*time.Hour {
		t.Fatalf("a file without the key = %v, %v", cfg.Trash.Retention, err)
	}
	cfg.Trash.Retention = 0
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil || cfg.Trash.Retention != 0 {
		t.Errorf("a saved 0 reloads as %v, %v", cfg.Trash.Retention, err)
	}
}

// A TOTP mode is read whatever its case, "require" included; a value still
// unknown closes, as required, and says so: it opened, as off (BUG-115,
// S5-11).
func TestTOTPModeOf(t *testing.T) {
	for raw, want := range map[string]string{"": "off", "off": "off", "Optional": "optional", " required ": "required", "Require": "required", "requird": "required", "yes": "required"} {
		got, warn := TOTPModeOf(raw)
		if got != want {
			t.Errorf("TOTPModeOf(%q) = %q, want %q", raw, got, want)
		}
		if unknown := raw == "requird" || raw == "yes"; unknown != (warn != "") {
			t.Errorf("TOTPModeOf(%q) warning = %q", raw, warn)
		}
	}
	t.Setenv("GOSIDIAN_TOTP_MODE", "Required")
	cfg := Default()
	if err := cfg.ApplyEnv(); err != nil || cfg.Webauth.TOTPMode != "required" || cfg.TOTPModeWarning() != "" {
		t.Errorf("env Required = %q (%q), %v", cfg.Webauth.TOTPMode, cfg.TOTPModeWarning(), err)
	}
}

// A save keeps the file's permissions, a new file is 0600, and no
// temporary file is left (BUG-115, S5-14).
func TestSave_Permissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("a new config.toml is %v, want 0600", st.Mode().Perm())
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o640 {
		t.Errorf("after a save the file is %v, want the 0640 it had", st.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".config-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// cache_size = 0 turns the vault cache off, from the file and from the
// environment; unset, it is 128 (IMP-163).
func TestCacheSize_ZeroDisables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[vault]\ncache_size = 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil || cfg.Vault.CacheSize != 0 {
		t.Errorf("cache_size = 0 in the file: %d, %v", cfg.Vault.CacheSize, err)
	}
	if err := os.WriteFile(path, []byte("[vault]\nhtml_notes = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := Load(path); cfg.Vault.CacheSize != 128 {
		t.Errorf("cache_size unset: %d, want 128", cfg.Vault.CacheSize)
	}
	t.Setenv("GOSIDIAN_VAULT_CACHE_SIZE", "0")
	cfg = Default()
	if err := cfg.ApplyEnv(); err != nil || cfg.Vault.CacheSize != 0 {
		t.Errorf("GOSIDIAN_VAULT_CACHE_SIZE=0: %d, %v", cfg.Vault.CacheSize, err)
	}
}

// The plugins come from [[pipelines.plugins]] and GOSIDIAN_PIPELINES_PLUGINS:
// an env entry replaces the URL of the file's plugin of the same name and
// keeps its token (IMP-168).
func TestPipelinesPlugins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := `
[[pipelines.plugins]]
name = "docling"
url = "http://old:8000/mcp"
token_secret = "docling-token"
timeout = "20m"
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOSIDIAN_PIPELINES_PLUGINS", " docling=http://new:8000/mcp , echo=http://echo:9000/mcp")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	want := []PluginConfig{
		{Name: "docling", URL: "http://new:8000/mcp", TokenSecret: "docling-token", Timeout: 20 * time.Minute},
		{Name: "echo", URL: "http://echo:9000/mcp"},
	}
	if len(cfg.Pipelines.Plugins) != len(want) {
		t.Fatalf("plugins = %+v", cfg.Pipelines.Plugins)
	}
	for i := range want {
		if !reflect.DeepEqual(cfg.Pipelines.Plugins[i], want[i]) {
			t.Errorf("plugin %d = %+v, want %+v", i, cfg.Pipelines.Plugins[i], want[i])
		}
	}
	t.Setenv("GOSIDIAN_PIPELINES_PLUGINS", "docling")
	if err := Default().ApplyEnv(); err == nil {
		t.Error("an entry without =url is accepted")
	}
}

// A plugin's token and expected manifest come from the environment, named
// after the plugin (IMP-199): the token replaces a token_secret; a bad sha
// or two token sources are refused.
func TestPipelinesPluginsTokenAndAcceptEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := "[[pipelines.plugins]]\nname = \"docling\"\nurl = \"http://d:8000/mcp\"\ntoken_secret = \"docling-token\"\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOSIDIAN_PIPELINES_PLUGINS", "vec-qdrant=http://v:8000/mcp")
	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_TOKEN", "t1")
	t.Setenv("GOSIDIAN_PLUGIN_VEC_QDRANT_TOKEN", "t2")
	t.Setenv("GOSIDIAN_PLUGIN_VEC_QDRANT_ACCEPT", "ABCDEF0123")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	want := []PluginConfig{
		{Name: "docling", URL: "http://d:8000/mcp", TokenEnv: "GOSIDIAN_PLUGIN_DOCLING_TOKEN"},
		{Name: "vec-qdrant", URL: "http://v:8000/mcp", TokenEnv: "GOSIDIAN_PLUGIN_VEC_QDRANT_TOKEN", AcceptSHA: "abcdef0123"},
	}
	for i := range want {
		if !reflect.DeepEqual(cfg.Pipelines.Plugins[i], want[i]) {
			t.Errorf("plugin %d = %+v, want %+v", i, cfg.Pipelines.Plugins[i], want[i])
		}
	}
	t.Setenv("GOSIDIAN_PLUGIN_VEC_QDRANT_ACCEPT", "xyz")
	if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), "accept_sha") {
		t.Errorf("a bad accept_sha: %v", err)
	}
	t.Setenv("GOSIDIAN_PLUGIN_VEC_QDRANT_ACCEPT", "")
	t.Setenv("GOSIDIAN_PIPELINES_LLM_URL", "http://llm:8000/v1")
	t.Setenv("GOSIDIAN_PIPELINES_LLM_KEY_ENV", "LLM_KEY")
	cfg = Default()
	if err := cfg.ApplyEnv(); err != nil || cfg.Pipelines.LLM[0].APIKeyEnv != "LLM_KEY" {
		t.Errorf("llm key env: %+v %v", cfg.Pipelines.LLM, err)
	}
	// One variable per plugin registers it, so compose files add theirs.
	t.Setenv("GOSIDIAN_PLUGIN_STORAGE_URL", "http://storage:8000/mcp")
	t.Setenv("GOSIDIAN_PLUGIN_VEC_QDRANT_URL", "http://v2:8000/mcp")
	t.Setenv("GOSIDIAN_PLUGIN_EMPTY_URL", "")
	cfg = Default()
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	got := map[string]PluginConfig{}
	for _, p := range cfg.Pipelines.Plugins {
		got[p.Name] = p
	}
	if len(got) != 2 || got["storage"].URL != "http://storage:8000/mcp" || got["vec-qdrant"].URL != "http://v2:8000/mcp" ||
		got["vec-qdrant"].TokenEnv != "GOSIDIAN_PLUGIN_VEC_QDRANT_TOKEN" {
		t.Errorf("plugins from their variables: %+v", cfg.Pipelines.Plugins)
	}
	both := []PluginConfig{{Name: "x", URL: "http://x", TokenEnv: "A", TokenSecret: "b"}}
	if err := applyPluginEnv(both); err == nil {
		t.Error("two token sources are accepted")
	}
}

// The caps of a run's input and of a step's output come from the
// environment too, for an installer without a config.toml.
func TestPipelinesLimitsEnv(t *testing.T) {
	t.Setenv("GOSIDIAN_PIPELINES_MAX_OUTPUT_BYTES", "8388608")
	t.Setenv("GOSIDIAN_PIPELINES_MAX_INPUT_BYTES", "524288")
	cfg := Default()
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if cfg.Pipelines.MaxOutputBytes != 8<<20 || cfg.Pipelines.MaxInputBytes != 512<<10 {
		t.Errorf("output %d, input %d", cfg.Pipelines.MaxOutputBytes, cfg.Pipelines.MaxInputBytes)
	}
	for _, bad := range []string{"8M", "0", "-1"} {
		t.Setenv("GOSIDIAN_PIPELINES_MAX_OUTPUT_BYTES", bad)
		if err := Default().ApplyEnv(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The cap of a plugin tool's result comes from the environment too.
func TestMCPMaxPluginResultEnv(t *testing.T) {
	if Default().MCP.MaxPluginResult != 1<<20 {
		t.Errorf("default %d, want 1 MiB", Default().MCP.MaxPluginResult)
	}
	t.Setenv("GOSIDIAN_MCP_MAX_PLUGIN_RESULT", "8388608")
	cfg := Default()
	if err := cfg.ApplyEnv(); err != nil || cfg.MCP.MaxPluginResult != 8<<20 {
		t.Errorf("max_plugin_result %d, %v", cfg.MCP.MaxPluginResult, err)
	}
	t.Setenv("GOSIDIAN_MCP_MAX_PLUGIN_RESULT", "lots")
	if err := Default().ApplyEnv(); err == nil {
		t.Error("lots accepted")
	}
}

// The caps decided in the code until v2.89 are settings (IMP-190): their
// defaults are the old values, and the environment raises them.
func TestLimitsAreSettings(t *testing.T) {
	c := Default()
	p, w := c.Pipelines, c.Web
	if p.MaxRunDepth != 4 || p.MaxRunChildren != 1000 || p.MaxListItems != 5000 || p.MaxChunkMeta != 16<<10 ||
		p.MaxMarkSets != 20 || p.MaxMarks != 500 || p.MaxMarkLabel != 60 || p.MaxMarkText != 500 ||
		p.MaxPluginFiles != 100 || p.MaxPluginFilesOut != 200 || p.MaxPluginFilesBytes != 100<<20 || p.MaxPluginGraphBytes != 8<<20 || p.StarlarkSteps != 10_000_000 {
		t.Errorf("pipelines defaults %+v", p)
	}
	if w.GraphDefaultNodes != 2000 || w.GraphMaxNodes != 5000 || w.GraphMaxEdges != 50000 || w.CutMaxChunks != 5000 || w.PluginTimeout != 2*time.Minute {
		t.Errorf("web defaults %+v", w)
	}
	if c.MCP.PluginToolTimeout != 2*time.Minute || c.MCP.MaxStepOutputShown != 4096 {
		t.Errorf("mcp defaults %v %d", c.MCP.PluginToolTimeout, c.MCP.MaxStepOutputShown)
	}
	if m := c.MCP; m.ImagesMax != 10 || m.ImagesMaxBytes != 4<<20 || m.ImagesMaxSide != 1280 || m.ImagesMaxPixels != 50_000_000 {
		t.Errorf("mcp image defaults %+v", m)
	}
	for k, v := range map[string]string{
		"GOSIDIAN_PIPELINES_MAX_RUN_DEPTH": "6", "GOSIDIAN_PIPELINES_MAX_RUN_CHILDREN": "20000",
		"GOSIDIAN_PIPELINES_MAX_LIST_ITEMS": "20000", "GOSIDIAN_PIPELINES_MAX_CHUNK_META": "65536",
		"GOSIDIAN_PIPELINES_MAX_MARK_SETS": "40", "GOSIDIAN_PIPELINES_MAX_MARKS": "2000",
		"GOSIDIAN_PIPELINES_MAX_MARK_LABEL": "80", "GOSIDIAN_PIPELINES_MAX_MARK_TEXT": "2000",
		"GOSIDIAN_PIPELINES_MAX_PLUGIN_FILES": "400", "GOSIDIAN_PIPELINES_MAX_PLUGIN_FILES_OUT": "800",
		"GOSIDIAN_PIPELINES_MAX_PLUGIN_FILES_BYTES": "1073741824",
		"GOSIDIAN_PIPELINES_MAX_PLUGIN_GRAPH_BYTES": "33554432", "GOSIDIAN_PIPELINES_STARLARK_STEPS": "50000000",
		"GOSIDIAN_MCP_PLUGIN_TOOL_TIMEOUT": "10m", "GOSIDIAN_MCP_MAX_STEP_OUTPUT_SHOWN": "65536",
		"GOSIDIAN_MCP_IMAGES_MAX": "20", "GOSIDIAN_MCP_IMAGES_MAX_BYTES": "8388608",
		"GOSIDIAN_MCP_IMAGES_MAX_SIDE": "1500", "GOSIDIAN_MCP_IMAGES_MAX_PIXELS": "100000000",
		"GOSIDIAN_WEB_GRAPH_DEFAULT_NODES": "3000", "GOSIDIAN_WEB_GRAPH_MAX_NODES": "20000",
		"GOSIDIAN_WEB_CUT_MAX_CHUNKS": "20000", "GOSIDIAN_WEB_PLUGIN_TIMEOUT": "5m",
	} {
		t.Setenv(k, v)
	}
	c = Default()
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	p, w = c.Pipelines, c.Web
	if p.MaxRunDepth != 6 || p.MaxRunChildren != 20000 || p.MaxListItems != 20000 || p.MaxChunkMeta != 65536 ||
		p.MaxMarkSets != 40 || p.MaxMarks != 2000 || p.MaxMarkLabel != 80 || p.MaxMarkText != 2000 ||
		p.MaxPluginFiles != 400 || p.MaxPluginFilesOut != 800 || p.MaxPluginFilesBytes != 1<<30 || p.MaxPluginGraphBytes != 32<<20 || p.StarlarkSteps != 50_000_000 {
		t.Errorf("pipelines from the environment %+v", p)
	}
	if w.GraphDefaultNodes != 3000 || w.GraphMaxNodes != 20000 || w.CutMaxChunks != 20000 || w.PluginTimeout != 5*time.Minute ||
		c.MCP.PluginToolTimeout != 10*time.Minute || c.MCP.MaxStepOutputShown != 65536 {
		t.Errorf("web %+v, mcp %v %d", w, c.MCP.PluginToolTimeout, c.MCP.MaxStepOutputShown)
	}
	if m := c.MCP; m.ImagesMax != 20 || m.ImagesMaxBytes != 8<<20 || m.ImagesMaxSide != 1500 || m.ImagesMaxPixels != 100_000_000 {
		t.Errorf("mcp images from the environment %+v", m)
	}
	for k, bad := range map[string]string{"GOSIDIAN_PIPELINES_MAX_RUN_DEPTH": "0", "GOSIDIAN_WEB_CUT_MAX_CHUNKS": "-1",
		"GOSIDIAN_PIPELINES_STARLARK_STEPS": "0", "GOSIDIAN_WEB_PLUGIN_TIMEOUT": "soon", "GOSIDIAN_MCP_MAX_STEP_OUTPUT_SHOWN": "4K",
		"GOSIDIAN_MCP_IMAGES_MAX": "0"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, bad)
			if err := Default().ApplyEnv(); err == nil {
				t.Errorf("%s=%q accepted", k, bad)
			}
		})
	}
}

// The longest Retry-After of a service the steps honour: an hour, from the
// file, from the environment.
func TestPipelinesMaxRetryAfter(t *testing.T) {
	if d := Default().Pipelines.MaxRetryAfter; d != time.Hour {
		t.Errorf("default %s", d)
	}
	path := filepath.Join(t.TempDir(), "cfg.toml")
	if err := os.WriteFile(path, []byte("[pipelines]\nmax_retry_after = \"26h\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if d := c.Pipelines.MaxRetryAfter; d != 26*time.Hour {
		t.Errorf("from the file: %s", d)
	}
	t.Setenv("GOSIDIAN_PIPELINES_MAX_RETRY_AFTER", "10m")
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if d := c.Pipelines.MaxRetryAfter; d != 10*time.Minute {
		t.Errorf("from the environment: %s", d)
	}
	t.Setenv("GOSIDIAN_PIPELINES_MAX_RETRY_AFTER", "1hour")
	if err := c.ApplyEnv(); err == nil {
		t.Error("1hour accepted")
	}
}

// The settings of the chat's runs (IMP-191): the interactive lane, the
// longest a start waits, the starts of a run token.
func TestPipelinesInteractiveSettings(t *testing.T) {
	p := Default().Pipelines
	if p.InteractiveWorkers != 1 || p.MaxSyncWait != time.Minute || p.RunTokenRate != 60 {
		t.Errorf("defaults: %d %s %d", p.InteractiveWorkers, p.MaxSyncWait, p.RunTokenRate)
	}
	path := filepath.Join(t.TempDir(), "cfg.toml")
	if err := os.WriteFile(path, []byte("[pipelines]\ninteractive_workers = 0\nmax_sync_wait = \"2m\"\nrun_token_rate = 600\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if p := c.Pipelines; p.InteractiveWorkers != 0 || p.MaxSyncWait != 2*time.Minute || p.RunTokenRate != 600 {
		t.Errorf("from the file: %d %s %d", p.InteractiveWorkers, p.MaxSyncWait, p.RunTokenRate)
	}
	t.Setenv("GOSIDIAN_PIPELINES_INTERACTIVE_WORKERS", "3")
	t.Setenv("GOSIDIAN_PIPELINES_MAX_SYNC_WAIT", "90s")
	t.Setenv("GOSIDIAN_PIPELINES_RUN_TOKEN_RATE", "1200")
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if p := c.Pipelines; p.InteractiveWorkers != 3 || p.MaxSyncWait != 90*time.Second || p.RunTokenRate != 1200 {
		t.Errorf("from the environment: %d %s %d", p.InteractiveWorkers, p.MaxSyncWait, p.RunTokenRate)
	}
	for k, bad := range map[string]string{"GOSIDIAN_PIPELINES_INTERACTIVE_WORKERS": "-1", "GOSIDIAN_PIPELINES_RUN_TOKEN_RATE": "0", "GOSIDIAN_PIPELINES_MAX_SYNC_WAIT": "1min"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, bad)
			if err := Default().ApplyEnv(); err == nil {
				t.Errorf("%s=%q accepted", k, bad)
			}
		})
	}
}

// The caps of the uploads into IN (IMP-172): a reserve of 5 GiB and the
// zips' caps by default, no other; 0 turns one off, in the file and in the
// environment.
func TestINDefaultsAndEnv(t *testing.T) {
	c := Default()
	if c.IN.ReserveBytes != 5<<30 || c.IN.ZipMaxEntries != 100000 || c.IN.ZipMaxRatio != 200 || c.IN.SessionTTL != 24*time.Hour ||
		c.IN.MaxINBytes != 0 || c.IN.Web.MaxFileBytes != 0 || c.IN.Web.MaxUploadBytes != 0 || len(c.IN.Web.Extensions) != 0 {
		t.Fatalf("defaults: %+v", c.IN)
	}
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte("[in]\nreserve_bytes = 0\nzip_max_ratio = 0\n[in.web]\nextensions = [\".PDF\", \"xml\", \"pdf\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.IN.ReserveBytes != 0 || c.IN.ZipMaxRatio != 0 || c.IN.ZipMaxEntries != 100000 || !slices.Equal(c.IN.Web.Extensions, []string{"pdf", "xml"}) {
		t.Fatalf("from the file: %+v", c.IN)
	}
	t.Setenv("GOSIDIAN_IN_RESERVE_BYTES", "1073741824")
	t.Setenv("GOSIDIAN_IN_WEB_MAX_FILE_BYTES", "0")
	t.Setenv("GOSIDIAN_IN_WEB_MAX_UPLOAD_BYTES", "100")
	t.Setenv("GOSIDIAN_IN_SESSION_TTL", "2h")
	t.Setenv("GOSIDIAN_IN_WEB_EXTENSIONS", "zip, Csv")
	t.Setenv("GOSIDIAN_IN_MCP_MAX_FILE_BYTES", "7")
	t.Setenv("GOSIDIAN_IN_MCP_EXTENSIONS", "PDF")
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if c.IN.ReserveBytes != 1<<30 || c.IN.Web.MaxUploadBytes != 100 || c.IN.SessionTTL != 2*time.Hour || !slices.Equal(c.IN.Web.Extensions, []string{"zip", "csv"}) ||
		c.IN.MCP.MaxFileBytes != 7 || !slices.Equal(c.IN.MCP.Extensions, []string{"pdf"}) {
		t.Fatalf("from the environment: %+v", c.IN)
	}
	t.Setenv("GOSIDIAN_IN_MAX_IN_BYTES", "-1")
	if err := c.ApplyEnv(); err == nil {
		t.Fatal("a cap below 0 is taken")
	}
}

// The limits of IMP-196: max_concurrent and resources of the plugins and
// providers, the shared resources, from the file and the environment; a
// resource no [[pipelines.resources]] names, or named twice, is refused.
func TestPipelinesResourceLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := `[[pipelines.resources]]
name = "gpu"
max = 1

[[pipelines.llm]]
name = "ollama"
base_url = "http://o:11434/v1"
max_concurrent = 2
resources = ["gpu"]

[[pipelines.plugins]]
name = "ocr"
url = "http://ocr:8000/mcp"
resources = ["gpu"]
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOSIDIAN_PLUGIN_OCR_MAX_CONCURRENT", "1")
	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_URL", "http://d:8000/mcp")
	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_RESOURCES", "gpu, cpu")
	t.Setenv("GOSIDIAN_PIPELINES_RESOURCES", "gpu=1, cpu=4")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	pc := cfg.Pipelines
	if !reflect.DeepEqual(pc.Resources, []ResourceConfig{{"gpu", 1}, {"cpu", 4}}) {
		t.Errorf("resources %+v", pc.Resources)
	}
	if p := pc.LLM[0]; p.MaxConcurrent != 2 || !slices.Equal(p.Resources, []string{"gpu"}) {
		t.Errorf("provider %+v", p)
	}
	byName := map[string]PluginConfig{}
	for _, p := range pc.Plugins {
		byName[p.Name] = p
	}
	if p := byName["ocr"]; p.MaxConcurrent != 1 || !slices.Equal(p.Resources, []string{"gpu"}) {
		t.Errorf("ocr %+v", p)
	}
	if p := byName["docling"]; !slices.Equal(p.Resources, []string{"gpu", "cpu"}) {
		t.Errorf("docling %+v", p)
	}

	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_RESOURCES", "disk")
	if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), `resource "disk"`) {
		t.Errorf("an unknown resource: %v", err)
	}
	t.Setenv("GOSIDIAN_PLUGIN_DOCLING_RESOURCES", "")
	for _, v := range []string{"gpu=1,gpu=2", "gpu", "gpu=-1", "g p u=1"} {
		t.Setenv("GOSIDIAN_PIPELINES_RESOURCES", v)
		if err := Default().ApplyEnv(); err == nil {
			t.Errorf("GOSIDIAN_PIPELINES_RESOURCES=%q accepted", v)
		}
	}
	t.Setenv("GOSIDIAN_PIPELINES_RESOURCES", "")
	t.Setenv("GOSIDIAN_PLUGIN_OCR_MAX_CONCURRENT", "some")
	t.Setenv("GOSIDIAN_PLUGIN_OCR_URL", "http://ocr:8000/mcp")
	if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), "MAX_CONCURRENT") {
		t.Errorf("a max_concurrent not a number: %v", err)
	}
}

// The categories of IMP-196 from the file, checked; fair is on unless the
// file turns it off.
func TestPipelinesCategories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := `[pipelines]
fair = false

[[pipelines.categories]]
name = "taglio"
max_running = 1
max_runs = 500
replace = true
priority = "low"
wait = "30s"
projects = ["rag"]
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	want := CategoryConfig{Name: "taglio", MaxRunning: 1, MaxRuns: 500, Replace: true, Priority: "low", Wait: 30 * time.Second, Projects: []string{"rag"}}
	if len(cfg.Pipelines.Categories) != 1 || !reflect.DeepEqual(cfg.Pipelines.Categories[0], want) || cfg.Pipelines.FairOn() {
		t.Fatalf("categories %+v, fair %v", cfg.Pipelines.Categories, cfg.Pipelines.FairOn())
	}
	if !Default().Pipelines.FairOn() {
		t.Error("fair is off by default")
	}
	for _, bad := range []CategoryConfig{{Name: "a b"}, {Name: "x", Priority: "urgent"}, {Name: "x", MaxRuns: -1}, {Name: "x", Wait: -time.Second}} {
		pc := PipelinesConfig{Categories: []CategoryConfig{bad}}
		if err := checkResources(pc); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if err := checkResources(PipelinesConfig{Categories: []CategoryConfig{{Name: "x"}, {Name: "x"}}}); err == nil {
		t.Error("a category named twice")
	}
}

// The lengths of a web session (BUG-143): the defaults, the file, the
// environment over it, and the lengths refused, from either.
func TestWebauthSessionTTL(t *testing.T) {
	if w := Default().Webauth; w.SessionTTL != 24*time.Hour || w.SessionMaxTTL != 7*24*time.Hour {
		t.Fatalf("defaults %s %s", w.SessionTTL, w.SessionMaxTTL)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[webauth]\nsession_ttl = \"8h\"\nsession_max_ttl = \"720h\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if c.Webauth.SessionTTL != 8*time.Hour || c.Webauth.SessionMaxTTL != 720*time.Hour {
		t.Errorf("from the file: %s %s", c.Webauth.SessionTTL, c.Webauth.SessionMaxTTL)
	}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	if again, err := Load(path); err != nil || again.Webauth.SessionMaxTTL != 720*time.Hour {
		t.Errorf("saved and loaded: %s %v", again.Webauth.SessionMaxTTL, err)
	}

	t.Setenv("GOSIDIAN_LOGIN_SESSION_TTL", "30m")
	t.Setenv("GOSIDIAN_LOGIN_SESSION_MAX_TTL", "12h")
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if c.Webauth.SessionTTL != 30*time.Minute || c.Webauth.SessionMaxTTL != 12*time.Hour {
		t.Errorf("from the environment: %s %s", c.Webauth.SessionTTL, c.Webauth.SessionMaxTTL)
	}

	// The defaults are 24h and 168h: a maximum under 24h is shorter.
	for k, bads := range map[string][]string{
		"GOSIDIAN_LOGIN_SESSION_TTL":     {"0", "90s", "-1h", "soon", "200h"},
		"GOSIDIAN_LOGIN_SESSION_MAX_TTL": {"0", "1h", "-5m", "soon"},
	} {
		for _, bad := range bads {
			t.Run(k+"="+bad, func(t *testing.T) {
				t.Setenv("GOSIDIAN_LOGIN_SESSION_TTL", "")
				t.Setenv("GOSIDIAN_LOGIN_SESSION_MAX_TTL", "")
				t.Setenv(k, bad)
				if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), k) {
					t.Errorf("%s=%q: %v", k, bad, err)
				}
			})
		}
	}

	for _, body := range []string{"session_ttl = \"30s\"", "session_max_ttl = \"1h\"", "session_ttl = \"8h\"\nsession_max_ttl = \"4h\""} {
		t.Run(body, func(t *testing.T) {
			t.Setenv("GOSIDIAN_LOGIN_SESSION_TTL", "")
			t.Setenv("GOSIDIAN_LOGIN_SESSION_MAX_TTL", "")
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte("[webauth]\n"+body+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ApplyEnv(); err == nil || !strings.Contains(err.Error(), "[webauth]") {
				t.Errorf("%s in the file: %v", body, err)
			}
		})
	}
}

// The limits of the failed logins (BUG-145): the defaults, the
// environment over them, and the limits refused, from either.
func TestWebauthLoginLimits(t *testing.T) {
	if w := Default().Webauth; w.LoginWindow != 15*time.Minute || w.LoginMaxFailures != 5 {
		t.Fatalf("defaults %s %d", w.LoginWindow, w.LoginMaxFailures)
	}
	t.Setenv("GOSIDIAN_LOGIN_WINDOW", "1h")
	t.Setenv("GOSIDIAN_LOGIN_MAX_FAILURES", "10")
	c := Default()
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if c.Webauth.LoginWindow != time.Hour || c.Webauth.LoginMaxFailures != 10 {
		t.Errorf("from the environment: %s %d", c.Webauth.LoginWindow, c.Webauth.LoginMaxFailures)
	}

	for k, bads := range map[string][]string{
		"GOSIDIAN_LOGIN_WINDOW":       {"0", "-1m", "soon"},
		"GOSIDIAN_LOGIN_MAX_FAILURES": {"0", "-2", "x"},
	} {
		for _, bad := range bads {
			t.Run(k+"="+bad, func(t *testing.T) {
				t.Setenv("GOSIDIAN_LOGIN_WINDOW", "")
				t.Setenv("GOSIDIAN_LOGIN_MAX_FAILURES", "")
				t.Setenv(k, bad)
				if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), k) {
					t.Errorf("%s=%q: %v", k, bad, err)
				}
			})
		}
	}

	for _, body := range []string{"login_window = \"-5m\"", "login_max_failures = -1"} {
		t.Run(body, func(t *testing.T) {
			t.Setenv("GOSIDIAN_LOGIN_WINDOW", "")
			t.Setenv("GOSIDIAN_LOGIN_MAX_FAILURES", "")
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte("[webauth]\n"+body+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ApplyEnv(); err == nil || !strings.Contains(err.Error(), "[webauth]") {
				t.Errorf("%s in the file: %v", body, err)
			}
		})
	}
}

// A max_report under 16384 with no max_prompt_report, from the file or the
// environment, is no error: the prompt's share follows it (IMP-251). The
// default was set before either was read, and 16384 over a max_report of
// 8192 stopped the server at its start. Saved, it stays unset.
func TestAgents_PromptReportFollowsMaxReport(t *testing.T) {
	if got := Default().Agents.PromptReport(); got != 16<<10 {
		t.Errorf("default %d, want 16384", got)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[agents]\nmax_report = 8192\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyEnv(); err != nil {
		t.Fatalf("max_report 8192 from the file: %v", err)
	}
	if got := c.Agents.PromptReport(); got != 8192 {
		t.Errorf("from the file: %d, want 8192", got)
	}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	if again, err := Load(path); err != nil || again.Agents.MaxPromptReport != 0 {
		t.Errorf("saved and loaded: %d %v, want it unset", again.Agents.MaxPromptReport, err)
	}

	t.Setenv("GOSIDIAN_AGENTS_MAX_REPORT", "4096")
	env := Default()
	if err := env.ApplyEnv(); err != nil {
		t.Fatalf("max_report 4096 from the environment: %v", err)
	}
	if got := env.Agents.PromptReport(); got != 4096 {
		t.Errorf("from the environment: %d, want 4096", got)
	}

	// One set by hand over max_report is still refused.
	if err := os.WriteFile(path, []byte("[agents]\nmax_report = 8192\nmax_prompt_report = 16384\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOSIDIAN_AGENTS_MAX_REPORT", "")
	if c, err = Load(path); err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyEnv(); err == nil || !strings.Contains(err.Error(), "max_prompt_report") {
		t.Errorf("max_prompt_report over max_report: %v", err)
	}
}

// The settings of the agent teams (IMP-195): their defaults, the file, the
// environment over it, and the values refused, from either.
func TestAgents(t *testing.T) {
	if a := Default().Agents; a != (AgentsConfig{MaxRunning: 0, Lease: 15 * time.Minute, MaxAttempts: 3, MaxTasks: 50, HoldMax: time.Hour, MaxReport: 64 << 10, MaxPromptNotes: 64 << 10}) {
		t.Fatalf("defaults %+v", a)
	}
	if err := Default().ApplyEnv(); err != nil {
		t.Fatalf("the defaults are refused: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[agents]\nmax_running = 4\nlease = \"30m\"\nmax_attempts = 5\nmax_tasks = 200\nhold_max = \"20m\"\nmax_report = 8192\nmax_prompt_report = 2048\nmax_prompt_notes = 4096\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	want := AgentsConfig{MaxRunning: 4, Lease: 30 * time.Minute, MaxAttempts: 5, MaxTasks: 200, HoldMax: 20 * time.Minute, MaxReport: 8192, MaxPromptReport: 2048, MaxPromptNotes: 4096}
	if c.Agents != want {
		t.Errorf("from the file: %+v", c.Agents)
	}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	if again, err := Load(path); err != nil || again.Agents != want {
		t.Errorf("saved and loaded: %+v %v", again.Agents, err)
	}

	t.Setenv("GOSIDIAN_AGENTS_MAX_RUNNING", "8")
	t.Setenv("GOSIDIAN_AGENTS_LEASE", "1h")
	t.Setenv("GOSIDIAN_AGENTS_MAX_ATTEMPTS", "1")
	t.Setenv("GOSIDIAN_AGENTS_MAX_TASKS", "1000")
	t.Setenv("GOSIDIAN_AGENTS_HOLD_MAX", "2h")
	t.Setenv("GOSIDIAN_AGENTS_MAX_REPORT", "100000")
	t.Setenv("GOSIDIAN_AGENTS_MAX_PROMPT_REPORT", "50000")
	t.Setenv("GOSIDIAN_AGENTS_MAX_PROMPT_NOTES", "200000")
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if want := (AgentsConfig{MaxRunning: 8, Lease: time.Hour, MaxAttempts: 1, MaxTasks: 1000, HoldMax: 2 * time.Hour, MaxReport: 100000, MaxPromptReport: 50000, MaxPromptNotes: 200000}); c.Agents != want {
		t.Errorf("from the environment: %+v", c.Agents)
	}

	for k, bads := range map[string][]string{
		"GOSIDIAN_AGENTS_MAX_RUNNING":       {"-1", "lots"},
		"GOSIDIAN_AGENTS_LEASE":             {"0", "30s", "25h", "soon", "-5m"},
		"GOSIDIAN_AGENTS_MAX_ATTEMPTS":      {"0", "21", "-3"},
		"GOSIDIAN_AGENTS_MAX_TASKS":         {"0", "1001", "x"},
		"GOSIDIAN_AGENTS_HOLD_MAX":          {"0", "30s", "25h", "later"},
		"GOSIDIAN_AGENTS_MAX_REPORT":        {"100", "2000000", "big"},
		"GOSIDIAN_AGENTS_MAX_PROMPT_REPORT": {"10", "200000"},
		"GOSIDIAN_AGENTS_MAX_PROMPT_NOTES":  {"10", "2000000", "lots"},
	} {
		for _, bad := range bads {
			t.Run(k+"="+bad, func(t *testing.T) {
				t.Setenv(k, bad)
				if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), k) {
					t.Errorf("%s=%q: %v", k, bad, err)
				}
			})
		}
	}

	for _, body := range []string{"lease = \"10s\"", "max_running = -2", "max_attempts = -1", "max_tasks = 5000"} {
		t.Run(body, func(t *testing.T) {
			for _, k := range []string{"GOSIDIAN_AGENTS_MAX_RUNNING", "GOSIDIAN_AGENTS_LEASE", "GOSIDIAN_AGENTS_MAX_ATTEMPTS", "GOSIDIAN_AGENTS_MAX_TASKS"} {
				t.Setenv(k, "")
			}
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte("[agents]\n"+body+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ApplyEnv(); err == nil || !strings.Contains(err.Error(), "[agents]") {
				t.Errorf("%s in the file: %v", body, err)
			}
		})
	}
}

// The calendar links (IMP-240): off by default, a reader's cap a setting.
func TestCalendarFeeds(t *testing.T) {
	c := Default()
	c.applyDefaults()
	if c.Calendar.Feeds || c.Calendar.FeedRequestsPerHour != 60 {
		t.Errorf("defaults %+v", c.Calendar)
	}
	t.Setenv("GOSIDIAN_CALENDAR_FEEDS", "true")
	t.Setenv("GOSIDIAN_CALENDAR_FEED_REQUESTS_PER_HOUR", "240")
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if !c.Calendar.Feeds || c.Calendar.FeedRequestsPerHour != 240 {
		t.Errorf("from the environment %+v", c.Calendar)
	}
	t.Setenv("GOSIDIAN_CALENDAR_FEED_REQUESTS_PER_HOUR", "0")
	if err := Default().ApplyEnv(); err == nil {
		t.Error("0 accepted")
	}
}

// The automations' interval from the environment: 0 or less is no
// interval, as in the file, where it becomes 5m; it reached
// time.NewTicker, which panics on it, and the server did not start.
func TestApplyEnvAutomationsInterval(t *testing.T) {
	t.Setenv("GOSIDIAN_AUTOMATIONS_INTERVAL", "90s")
	c := Default()
	if err := c.ApplyEnv(); err != nil || c.Automations.Interval != 90*time.Second {
		t.Fatalf("90s: %v, %v", c.Automations.Interval, err)
	}
	for _, bad := range []string{"0", "0s", "-1m", "soon"} {
		t.Setenv("GOSIDIAN_AUTOMATIONS_INTERVAL", bad)
		err := Default().ApplyEnv()
		if err == nil || !strings.Contains(err.Error(), "GOSIDIAN_AUTOMATIONS_INTERVAL") {
			t.Errorf("%q: %v, want an error naming the variable", bad, err)
		}
	}
}

// ApplyEnv on a copy of the config leaves the original as it was: the web
// UI's settings check the languages on a copy with the environment applied,
// then save the original. The copy shared the plugins and LLM providers
// with it, and the environment written into them went into config.toml:
// the env's URL, token_env in place of token_secret, accept_sha, and the
// env's default provider.
func TestApplyEnvLeavesTheOriginal(t *testing.T) {
	c := Default()
	c.Pipelines.Plugins = []PluginConfig{{Name: "conv", URL: "http://file:8000/mcp", TokenSecret: "conv-token"}}
	c.Pipelines.LLM = []LLMProvider{{Name: "default", BaseURL: "http://file-llm/v1", Model: "file-model"}}
	t.Setenv("GOSIDIAN_PIPELINES_PLUGINS", "conv=http://env:8000/mcp")
	t.Setenv("GOSIDIAN_PLUGIN_CONV_TOKEN", "from-env")
	t.Setenv("GOSIDIAN_PLUGIN_CONV_ACCEPT", "0123abcd")
	t.Setenv("GOSIDIAN_PLUGIN_CONV_MAX_CONCURRENT", "3")
	t.Setenv("GOSIDIAN_PIPELINES_LLM_URL", "http://env-llm/v1")
	t.Setenv("GOSIDIAN_PIPELINES_LLM_MODEL", "env-model")

	eff := *c
	if err := eff.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if p := eff.Pipelines.Plugins[0]; p.URL != "http://env:8000/mcp" || p.TokenEnv != "GOSIDIAN_PLUGIN_CONV_TOKEN" ||
		p.TokenSecret != "" || p.AcceptSHA != "0123abcd" || p.MaxConcurrent != 3 {
		t.Errorf("the copy: %+v, want the environment's", p)
	}
	if l := eff.Pipelines.LLM[0]; l.BaseURL != "http://env-llm/v1" {
		t.Errorf("the copy's LLM: %+v, want the environment's", l)
	}
	want := PluginConfig{Name: "conv", URL: "http://file:8000/mcp", TokenSecret: "conv-token"}
	if p := c.Pipelines.Plugins[0]; p.URL != want.URL || p.TokenSecret != want.TokenSecret || p.TokenEnv != "" ||
		p.AcceptSHA != "" || p.MaxConcurrent != 0 {
		t.Errorf("the original: %+v, want the file's", p)
	}
	if l := c.Pipelines.LLM[0]; l.BaseURL != "http://file-llm/v1" || l.Model != "file-model" {
		t.Errorf("the original's LLM: %+v, want the file's", l)
	}
}

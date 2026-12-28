package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	apiv1 "github.com/gosidian/gosidian/internal/api/v1"
	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/authz"
	"github.com/gosidian/gosidian/internal/automation"
	"github.com/gosidian/gosidian/internal/calfeed"
	"github.com/gosidian/gosidian/internal/clock"
	"github.com/gosidian/gosidian/internal/config"
	"github.com/gosidian/gosidian/internal/fonts"
	"github.com/gosidian/gosidian/internal/gitsync"
	"github.com/gosidian/gosidian/internal/graphspec"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/insights"
	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/layout"
	"github.com/gosidian/gosidian/internal/ldap"
	"github.com/gosidian/gosidian/internal/marks"
	mcpsrv "github.com/gosidian/gosidian/internal/mcp"
	"github.com/gosidian/gosidian/internal/metrics"
	"github.com/gosidian/gosidian/internal/oauth"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/plugins"
	"github.com/gosidian/gosidian/internal/projectops"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/scaffold"
	"github.com/gosidian/gosidian/internal/secrets"
	"github.com/gosidian/gosidian/internal/server"
	"github.com/gosidian/gosidian/internal/server/events"
	"github.com/gosidian/gosidian/internal/statedir"
	"github.com/gosidian/gosidian/internal/trash"
	"github.com/gosidian/gosidian/internal/uploadquota"
	"github.com/gosidian/gosidian/internal/vault"
	"github.com/gosidian/gosidian/internal/webauth"
)

// initLogger sets up slog as the default logger and bridges the stdlib
// `log` package output through it. Format and level come from env:
//
//	GOSIDIAN_LOG_FORMAT  text (default) | json
//	GOSIDIAN_LOG_LEVEL   debug | info (default) | warn | error
func initLogger() {
	level := slog.LevelInfo
	switch strings.ToLower(config.Env("GOSIDIAN_LOG_LEVEL")) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}

	var h slog.Handler
	if strings.EqualFold(config.Env("GOSIDIAN_LOG_FORMAT"), "json") {
		h = slog.NewJSONHandler(os.Stderr, opts)
	} else {
		h = slog.NewTextHandler(os.Stderr, opts)
	}
	slog.SetDefault(slog.New(h))

	// Bridge: the legacy log.Printf calls in internal/* keep working but
	// route their lines through the same slog handler at INFO level.
	log.SetFlags(0)
	log.SetOutput(slog.NewLogLogger(h, slog.LevelInfo).Writer())
}

// version is injected at build time via -ldflags "-X main.version=...".
var version = "dev"

// runVersionCmd implements `gosidian version`.
func runVersionCmd(args []string) {
	parseArgs(flag.NewFlagSet("version", flag.ExitOnError), args, 0)
	fmt.Println(version)
}

func main() {
	// Before anything else reads local time: the zone of the times
	// written into notes (IMP-208).
	tzErr := clock.FromTZ()
	initLogger()
	if tzErr != nil {
		log.Printf("TZ=%q: %v; note times stay in %s", os.Getenv("TZ"), tzErr, time.Local)
	}

	commands := map[string]func(args []string){
		"token":        runTokenCmd,
		"healthcheck":  runHealthcheckCmd,
		"user":         runUserCmd,
		"import-vault": runImportCmd,
		"mirror":       runMirrorCmd,
		"secret":       runSecretCmd,
		"pipeline":     runPipelineCmd,
		"plugin":       runPluginCmd,
		"version":      runVersionCmd,
	}
	names := slices.Sorted(maps.Keys(commands))
	if len(os.Args) > 1 {
		name := os.Args[1]
		switch name {
		case "--version", "-version":
			name = "version"
		case "help":
			os.Args[1] = "--help"
		}
		if run, ok := commands[name]; ok {
			run(os.Args[2:])
			return
		}
		// A misspelt command started a server.
		if !strings.HasPrefix(os.Args[1], "-") {
			usageError("unknown command %q%s: the commands are %s; without one, and with options alone, gosidian starts the server",
				name, meant(name, names), strings.Join(names, ", "))
		}
	}

	vaultDir := flag.String("vault", "", "path to vault directory (required)")
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dbPath := flag.String("db", "", "path to SQLite index file (default: <state-dir>/index.db)")
	stateDir := flag.String("state-dir", "", "directory for machine-owned state — credentials, config, project flags, audit log, index (default: <vault>/.gosidian; env GOSIDIAN_STATE_DIR). Setting it moves those files out of the vault root, migrating them once at boot.")
	mcpAddr := flag.String("mcp-addr", "", "Optional standalone MCP (HTTP+SSE) listen address (e.g. 127.0.0.1:8765). Deprecated: MCP is always served on the web port at /mcp (Streamable HTTP) and /mcp/sse (HTTP+SSE). Set this only when a separate listener is required for backward compatibility.")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gosidian [options]              start the server\n"+
			"       gosidian <command> [arguments]  one of %s\n\nOptions of the server:\n", strings.Join(names, ", "))
		flag.PrintDefaults()
	}
	flag.Parse()
	if arg := flag.Arg(0); flag.NArg() > 0 {
		if _, ok := commands[arg]; ok {
			usageError("%q after an option: a command goes first, gosidian %s [arguments]", arg, arg)
		}
		usageError("unexpected argument %q: the server takes options alone", arg)
	}

	// Env var overrides: CLI > env > default.
	// Apply only when the flag is still at its default (user didn't pass it).
	envOverride(vaultDir, "GOSIDIAN_VAULT", "")
	envOverride(addr, "GOSIDIAN_ADDR", ":8080")
	envOverride(dbPath, "GOSIDIAN_DB", "")
	envOverride(stateDir, statedir.EnvVar, "")
	envOverride(mcpAddr, "GOSIDIAN_MCP_ADDR", "")

	if *vaultDir == "" {
		log.Fatal("--vault is required")
	}
	// First, so the boot scan can be profiled too.
	servePprof()
	absVault, err := filepath.Abs(*vaultDir)
	if err != nil {
		log.Fatalf("vault path: %v", err)
	}
	if st, err := os.Stat(absVault); err != nil || !st.IsDir() {
		log.Fatalf("vault dir not accessible: %v", err)
	}

	// State dir (ADR-023): credentials, config, project flags, audit log and
	// the index live here. Default <vault>/.gosidian (unchanged); an explicit
	// --state-dir / GOSIDIAN_STATE_DIR moves them out of the vault root with a
	// one-time migration of the known files. templates/ and trash/ are vault
	// content and always stay under <vault>/.gosidian.
	sdir, sdirDefault, err := statedir.Resolve(absVault, *stateDir, "")
	if err != nil {
		log.Fatalf("state dir: %v", err)
	}
	legacyDir := filepath.Join(absVault, statedir.DefaultSubdir)
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		log.Fatalf("mkdir .gosidian: %v", err)
	}
	if sdirDefault {
		log.Printf("state dir: %s (default, inside the vault)", sdir)
	} else {
		if err := os.MkdirAll(sdir, 0o700); err != nil {
			log.Fatalf("mkdir state dir: %v", err)
		}
		moved, err := statedir.Migrate(legacyDir, sdir, log.Printf)
		if err != nil {
			log.Fatalf("state dir migration: %v", err)
		}
		if len(moved) > 0 {
			log.Printf("state dir: moved %v from %s to %s", moved, legacyDir, sdir)
		}
		log.Printf("state dir: %s (custom)", sdir)
	}
	if *dbPath == "" {
		*dbPath = filepath.Join(sdir, "index.db")
	}

	metrics.Register()

	idx, err := index.Open(*dbPath)
	if err != nil {
		log.Fatalf("open index: %v", err)
	}
	defer idx.Close()

	// Every machine-owned file follows the state dir, not the index path:
	// --db relocates the index alone.
	hiddenDir := sdir
	// The config comes before the stores: auto_owner decides, right after
	// the accounts store opens, whether a fresh install gets its owner.
	cfgPath := filepath.Join(hiddenDir, "config.toml")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if err := cfg.ApplyEnv(); err != nil {
		log.Fatalf("apply env: %v", err)
	}
	tokensPath := filepath.Join(hiddenDir, "tokens.json")
	tokenStore, err := auth.Open(tokensPath)
	if err != nil {
		log.Fatalf("open token store: %v", err)
	}

	authPath := filepath.Join(hiddenDir, "auth.json")
	webauthStore, err := webauth.Open(authPath)
	if err != nil {
		log.Fatalf("open web auth: %v", err)
	}
	provisionFirstOwner(webauthStore, cfg.Webauth.AutoOwner)

	auditPath := filepath.Join(hiddenDir, "audit.jsonl")
	auditLog, err := audit.Open(auditPath)
	if err != nil {
		log.Fatalf("open audit log: %v", err)
	}
	log.Printf("audit log: %s", auditPath)
	// The zone of the times written into notes (IMP-208): TZ, else the
	// system's, UTC in a container.
	log.Printf("note times: %s (TZ=%q)", clock.Now().Format("MST -07:00"), os.Getenv("TZ"))

	projectsPath := filepath.Join(hiddenDir, "projects.json")
	projectsStore, err := projects.Open(projectsPath)
	if err != nil {
		log.Fatalf("open projects flag store: %v", err)
	}

	gitTokenPath := filepath.Join(hiddenDir, "gitsync.json")
	gitTokenStore, err := gitsync.OpenTokenStore(gitTokenPath)
	if err != nil {
		log.Fatalf("open gitsync token store: %v", err)
	}

	// v2.0: SPA browser-session token store, separate from MCP tokens.
	// Wired unconditionally so the /api/v1/login endpoint always works;
	// the SPA shell itself is opt-in via GOSIDIAN_SPA_MODE.
	spaTokensPath := filepath.Join(hiddenDir, "spa_tokens.json")
	spaTokenStore, err := auth.OpenSpaTokens(spaTokensPath)
	if err != nil {
		log.Fatalf("open spa token store: %v", err)
	}
	spaTokenStore.SetTTL(cfg.Webauth.SessionTTL, cfg.Webauth.SessionMaxTTL)
	spaTokenStore.StartCleanup(1 * time.Hour)
	defer spaTokenStore.Close()

	// v2.0: SSE events hub. Subscribers connect via /api/v1/events; the
	// vault watcher and MCP write handlers publish here in subsequent
	// phases. Always allocated (cheap) even when SPA mode is off.
	eventsHub := events.New(events.HubOptions{Logger: slog.Default()})
	if webauthStore.Enabled() {
		users := webauthStore.ListUsers()
		log.Printf("web auth: enabled (%d account(s), owner=%q, TOTP=%v)", len(users), webauthStore.Username(), webauthStore.TOTPEnabled())
	} else {
		log.Printf("web auth: disabled (run `gosidian user setup` to provision)")
	}

	// v1.4 migration: wire the disable-user cascade so disabling a member
	// in /admin/users immediately revokes their MCP tokens. Also retro-assign
	// any ownerless tokens (created pre-v1.4 or via CLI) to the first owner,
	// so the web UI /admin/tokens page is never stuck with orphan tokens
	// that a member cannot see.
	webauthStore.SetOnUserDisabled(func(userID string) {
		revoked := tokenStore.RevokeByOwner(userID)
		if revoked > 0 {
			log.Printf("webauth: user %s disabled, revoked %d MCP token(s)", userID, revoked)
		}
	})
	if owner := webauthStore.FirstOwner(); owner != nil {
		if updated := tokenStore.AssignOwnerToOrphans(owner.ID); updated > 0 {
			log.Printf("auth: migrated %d ownerless token(s) to owner %s", updated, owner.Username)
		}
	}
	warnDanglingTokenOwners(tokenStore, webauthStore)
	// Who created and last modified each note, from the audit log, as the
	// fields created_by and modified_by of queries (IMP-127 iteration 3).
	// The same names are the authors of the git commits (IMP-222).
	authors := &authorNames{tokens: tokenStore, accounts: webauthStore}
	wireAuthors(idx, auditLog, authors)
	// The calendar links (IMP-240, F3), off unless [calendar] feeds.
	var calFeeds *calfeed.Store
	if cfg.Calendar.Feeds {
		if calFeeds, err = calfeed.Open(filepath.Join(sdir, "calendar-feeds.json")); err != nil {
			log.Fatalf("calendar links: %v", err)
		}
		followNotes("calendar links", calFeeds, auditLog)
		log.Printf("calendar links: on (%s<secret>.ics, %d reads an hour per link)", apiv1.FeedPath, cfg.Calendar.FeedRequestsPerHour)
	}
	// The marks the pipelines put on notes (IMP-188).
	marksStore, err := marks.Open(filepath.Join(sdir, "marks.db"))
	if err != nil {
		log.Fatalf("marks: %v", err)
	}
	defer marksStore.Close()
	marksStore.SetLimits(marks.Limits{Sets: cfg.Pipelines.MaxMarkSets, Marks: cfg.Pipelines.MaxMarks, Label: cfg.Pipelines.MaxMarkLabel, Text: cfg.Pipelines.MaxMarkText})
	followNotes("marks", marksStore, auditLog)

	// v2.2: global TOTP policy from config. Backward-compat: if the mode
	// resolves to "off" (the default) but an account already has a secret
	// (e.g. an owner provisioned via `user setup --totp`), bump to "optional"
	// so their two-factor stays enforced after the upgrade rather than going
	// silently dormant.
	totpMode := cfg.Webauth.TOTPMode
	if w := cfg.TOTPModeWarning(); w != "" {
		log.Printf("web auth: %s", w)
	}
	if (totpMode == "" || totpMode == "off") && webauthStore.AnyTOTPEnrolled() {
		totpMode = "optional"
		log.Printf("web auth: TOTP mode bumped off→optional (enrolled account present)")
	}
	webauthStore.SetTOTPMode(totpMode)
	log.Printf("web auth: TOTP mode = %s", webauthStore.TOTPMode())
	if cfg.Webauth.OpenMode == "readonly" {
		log.Printf("web auth: OPEN MODE (read-only) — token-less requests run as anonymous guest, public projects only. Anyone who can reach this server can read public projects.")
	}

	// v2.2: optional LDAP auth. When enabled, unknown users that authenticate
	// against the directory are auto-provisioned as guests (webauth.Authenticate).
	var ldapAuth webauth.LDAPAuthenticator
	if cfg.LDAP.Enabled {
		lc, lerr := ldap.New(ldap.Config{
			URL:          cfg.LDAP.URL,
			StartTLS:     cfg.LDAP.StartTLS,
			SkipVerify:   cfg.LDAP.SkipVerify,
			BindDN:       cfg.LDAP.BindDN,
			BindPassword: cfg.LDAP.BindPassword,
			UserBaseDN:   cfg.LDAP.UserBaseDN,
			UserFilter:   cfg.LDAP.UserFilter,
		})
		if lerr != nil {
			log.Fatalf("ldap config: %v", lerr)
		}
		ldapAuth = lc
		log.Printf("ldap: enabled (url=%q base=%q filter=%q)", cfg.LDAP.URL, cfg.LDAP.UserBaseDN, cfg.LDAP.UserFilter)
	}

	switch {
	case tokenStore.Empty() && cfg.MCP.Open:
		slog.Warn("auth: MCP OPEN MODE — no token exists and [mcp] open is on (GOSIDIAN_MCP_OPEN): MCP requests without a token run as admin, for whoever can reach this port, until the first token is created")
	case tokenStore.Empty():
		log.Printf("auth: no MCP token yet — every MCP request needs one: create it from Settings → My MCP tokens or with `gosidian token create` (GOSIDIAN_MCP_OPEN=true allows token-less access for local use)")
	default:
		log.Printf("auth: %d token(s) loaded from %s", len(tokenStore.List()), tokensPath)
	}

	// v1.8: seed bootstrap templates at first boot. Idempotent —
	// existing template folders are never overwritten, absent ones are
	// populated from the binary-embedded copies.
	if seeded, err := scaffold.SeedTemplates(absVault, mcpsrv.EmbeddedTemplatesFS(), mcpsrv.EmbeddedTemplatesRoot); err != nil {
		log.Printf("templates seed failed: %v (scaffold tool may return stale data)", err)
	} else if len(seeded) > 0 {
		log.Printf("templates: seeded %v under %s/.gosidian/templates/", seeded, absVault)
	}

	v := vault.New(absVault)
	// A state dir inside the vault under a visible name would be a project
	// with the credentials in it: the vault hides it (BUG-098).
	v.SetStateDir(sdir)
	if rel := v.StateDirInside(); rel != "" && !sdirDefault {
		log.Printf("state dir: %s is inside the vault: hidden from notes, exports and git sync, but better moved outside it", sdir)
	}
	// The IN folders of the projects with use_in (IMP-172, ADR-037): files
	// to work on, never notes. One removed by hand comes back empty.
	v.SetINProjects(projectsStore.UsesIN)
	for _, name := range projectsStore.INNames() {
		if err := v.EnsureIN(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("the IN folder of %s: %v", name, err)
		}
	}
	// One-time conversion of projects.json to the visibility + grants model
	// (v2.30, ADR-026). Accounts that could read and write everywhere keep
	// that access on the existing projects through explicit write grants.
	{
		var names []string
		if projs, err := v.Projects(); err == nil {
			for _, p := range projs {
				names = append(names, p.Name)
			}
		}
		var seed []string
		for _, u := range webauthStore.ListUsers() {
			if u.Enabled() && u.Role == webauth.RoleMember {
				seed = append(seed, u.ID)
			}
		}
		rep, err := projectsStore.MigrateAccessModel(names, seed, ownerOnlyProjects(cfg))
		if err != nil {
			log.Fatalf("projects: access model migration: %v", err)
		}
		if rep.Applied {
			log.Printf("projects: access model migrated (%d projects, %d write grants seeded, legacy members mode=%v, default visibility for new projects=%s)",
				rep.Projects, rep.GrantsSeeded, rep.LegacyMembersMode, rep.DefaultVisibility)
			if len(rep.OwnerOnly) > 0 {
				log.Printf("projects: %v kept private with no member grants (reserved to the owner by configuration)", rep.OwnerOnly)
			}
		}
	}
	// A new account starts with its personal project (IMP-101 phase 3): a
	// private project named after it where it is admin. Off via Settings.
	projectsStore.SetReservedNames(reservedProjectNames(cfg)...)
	webauthStore.SetOnUserCreated(apiv1.PersonalProjectHook(v, projectsStore, tokenStore, auditLog))
	if cfg.Vault.CacheSize != 128 {
		v.SetCacheSize(cfg.Vault.CacheSize)
		if cfg.Vault.CacheSize <= 0 {
			log.Printf("vault cache off (cache_size = %d)", cfg.Vault.CacheSize)
		} else {
			log.Printf("vault cache size set to %d", cfg.Vault.CacheSize)
		}
	}
	v.SetHTMLNotes(cfg.Vault.HTMLNotes)
	if cfg.Vault.HTMLNotes {
		log.Printf("html notes enabled: single-file .html treated as first-class notes (ADR-011)")
	}
	v.SetMediaNotes(cfg.Vault.MediaNotes)
	if cfg.Vault.MediaNotes {
		log.Printf("media notes enabled: markdown notes with type:image + media: resolved as image notes (ADR-013)")
	}
	v.SetTableNotes(cfg.Vault.TableNotes)
	if cfg.Vault.TableNotes {
		log.Printf("table notes enabled: markdown notes with type:table + media: resolved as CSV table notes (ADR-016)")
	}
	// When writes reach the disk (IMP-185).
	durability, err := vault.ParseDurability(cfg.Vault.Durability)
	if err != nil {
		log.Fatalf("vault.durability (GOSIDIAN_VAULT_DURABILITY): %v", err)
	}
	v.SetDurability(durability)
	log.Printf("vault durability: %s", durability)
	// Web-side login rate-limit + session TTL configuration moved
	// to internal/api/v1 — the legacy server.ConfigureLogin retired
	// at the v2.0 cutover alongside the cookie-session middleware.

	// Seed the shared global projects (public + private) when the feature is
	// enabled, so they exist + are flagged before the initial scan picks them
	// up. Idempotent: existing folders, flags and READMEs are preserved.
	if cfg.Global.Enabled {
		seedGlobalProjects(v, projectsStore, cfg.Global)
		// Seed the bootstrap templates into the global public project so they
		// are editable as notes; the scaffold tools read from there when the
		// global feature is on. Idempotent.
		gtdir := filepath.Join(absVault, cfg.Global.PublicProject, "templates")
		if seeded, err := scaffold.SeedTemplatesInto(gtdir, mcpsrv.EmbeddedTemplatesFS(), mcpsrv.EmbeddedTemplatesRoot); err != nil {
			log.Printf("global templates seed failed: %v", err)
		} else if len(seeded) > 0 {
			log.Printf("global: seeded templates %v under %s/templates/", seeded, cfg.Global.PublicProject)
		}
		// The skills gosidian ships (IMP-210), into the same project; an
		// edited copy is kept.
		gsdir := filepath.Join(absVault, cfg.Global.PublicProject, "skills")
		if seeded, err := scaffold.SeedSkillsInto(gsdir, mcpsrv.EmbeddedSkillsFS(), mcpsrv.EmbeddedSkillsRoot, cfg.Global.PublicProject); err != nil {
			log.Printf("global skills seed failed: %v", err)
		} else if len(seeded) > 0 {
			log.Printf("global: seeded skills %v under %s/skills/", seeded, cfg.Global.PublicProject)
		}
	}
	// Raw insights are for the owner's triage. The project is created lazily
	// by the first insight, so on an upgraded installation (default internal)
	// it would otherwise be readable by every member.
	if cfg.SelfImprove.Enabled {
		ensureVisibility(projectsStore, cfg.SelfImprove.TargetProject, projects.VisibilityPrivate)
	}

	// The listeners open before the boot scan (IMP-104) and answer 503
	// "starting" until the handlers are mounted (server.Switch), so the
	// proxy and the clients get a retryable answer instead of a refused
	// connection while the index is brought up to date; event streams wait
	// for the handlers instead (BUG-066).
	webSwitch := server.NewSwitch()
	// inflight lets a shutdown that runs out of time say what it waited on.
	inflight := server.NewInflight()
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           inflight.Wrap(webSwitch),
		ReadHeaderTimeout: 5 * time.Second,
	}
	serveHTTP(httpSrv, "http")
	log.Printf("%s open, answering 503 (event streams wait) until the vault scan completes", *addr)
	var legacyMCPSrv *http.Server
	var legacySwitch *server.Switch
	if *mcpAddr != "" {
		legacySwitch = server.NewSwitch()
		legacyMCPSrv = &http.Server{
			Addr:              *mcpAddr,
			Handler:           inflight.Wrap(legacySwitch),
			ReadHeaderTimeout: 5 * time.Second,
		}
		serveHTTP(legacyMCPSrv, "mcp legacy")
	}

	// A note with a valid version is searched by that version (IMP-201),
	// read from git from the first scan on: the sync starts after it.
	syncer := gitsync.New(absVault, cfg.Git)
	idx.SetSearchText(syncer.ValidText)

	log.Printf("scanning vault %s", absVault)
	scanStart := time.Now()
	scan, err := v.Scan(idx)
	if err != nil {
		log.Fatalf("scan: %v", err)
	}
	metrics.NotesGauge.Set(float64(scan.Notes))
	log.Printf("scan complete in %s: %d notes, %d re-indexed, %d dropped",
		time.Since(scanStart).Round(time.Millisecond), scan.Notes, scan.Reindexed, scan.Dropped)
	logShut(scan.Shut)
	// What the scan read and parsed, on every core, is garbage now: back to
	// the system at once, where the scavenger would take minutes. On 5,087
	// notes it kept 1.5-5.6 MiB of a server at rest of about 21.
	debug.FreeOSMemory()

	// What a second signal would cut.
	var waiting atomic.Value
	waiting.Store("the start")
	ctx := stopOnSignals(func() string { return waiting.Load().(string) })

	syncer.SetProjects(projectsStore)
	syncer.SetStateDir(v.StateDirInside())
	syncer.SetStagingDirs(stagingInVault(v, cfg.MCP.BridgeDir, cfg.MCP.AllowedUploadRoots))
	syncer.SetTokenStore(gitTokenStore)
	wireGitWriters(syncer, auditLog, authors, v)
	if err := syncer.Start(ctx); err != nil {
		// IMP-002: gitsync init failure is non-fatal. Log loudly, mark the
		// subsystem as degraded (Sync.Status() + Prometheus gauge), and keep
		// serving HTTP + MCP. Operators see the error via /healthz and /metrics
		// and can restart once the underlying issue (missing git binary, bad
		// remote, credentials, ...) is addressed. A fatal exit at boot would
		// take down unrelated subsystems with it.
		log.Printf("gitsync: DEGRADED at startup: %v", err)
	}
	// fsnotify-driven onChange fans out to two consumers:
	//   - gitsync.TriggerCommitFor when git sync is enabled (debounced
	//     auto-commit of vault changes; the echo of a write gosidian
	//     recorded does not push it back, IMP-253).
	//   - eventsHub publish on the `tree` topic so SSE subscribers
	//     invalidate their sidebar cache. It carries the path that
	//     changed, so the stream delivers it to whoever may see it: it
	//     had none, and only the owner got it (IMP-160, S2-9). Per-path
	//     note events come from the MCP/api write hooks.
	onChange := func(rel string) {
		if cfg.Git.Enabled {
			syncer.TriggerCommitFor(rel)
		}
		eventsHub.Publish(events.TopicTree, map[string]any{
			"action": "fs_change",
			"source": "watcher",
			"path":   rel,
		})
	}
	if cfg.Git.Enabled {
		if syncer.Status().Healthy {
			log.Printf("gitsync: enabled (debounce=%s max_wait=%s push=%v)", cfg.Git.Debounce, cfg.Git.CommitMaxWait(), cfg.Git.Push)
		} else {
			log.Printf("gitsync: enabled in config but subsystem is DEGRADED — commits will be skipped")
		}
	}

	go func() {
		if err := v.Watch(ctx, idx, onChange); err != nil && ctx.Err() == nil {
			log.Printf("watcher: %v", err)
		}
	}()

	srv := server.New(v, idx)
	srv.SetBuildInfo(version, cfg.Git.Enabled)

	if cfg.Git.Enabled {
		srv.SetGitSync(syncer)
	}
	var trashBin *trash.Bin
	if cfg.Trash.Enabled {
		trashBin = trash.New(absVault, cfg.Trash.Retention)
		if removed, err := trashBin.PruneExpired(); err != nil {
			log.Printf("trash prune: %v", err)
		} else if removed > 0 {
			log.Printf("trash: pruned %d expired entries (retention %s)", removed, cfg.Trash.Retention)
		}
		if cfg.Trash.Retention > 0 {
			log.Printf("trash: enabled (retention %s)", cfg.Trash.Retention)
		} else {
			log.Printf("trash: enabled (retention 0: entries stay until purged)")
		}
	}
	// MCP is always wired and mounted on the web mux at /mcp (Streamable HTTP)
	// and /mcp/sse (legacy HTTP+SSE) — single-port
	// mode is the recommended deployment shape (one SSH tunnel forwards
	// :8080 and exposes both web UI and MCP). The legacy standalone listener
	// is opt-in via --mcp-addr / GOSIDIAN_MCP_ADDR for backward compatibility.
	mcpsrv.Version = version
	mcpServer := mcpsrv.New(v, idx, tokenStore)
	mcpServer.SetAuditLog(auditLog)
	mcpServer.SetMarks(marksStore)
	if calFeeds != nil {
		mcpServer.SetCalendarLinks(calFeeds.Has)
	}
	mcpServer.SetWriteLimits(cfg.MCP.WritePerMinute, cfg.MCP.MaxNoteBytes)
	mcpServer.SetPluginResultLimit(cfg.MCP.MaxPluginResult)
	mcpServer.SetPluginToolTimeout(cfg.MCP.PluginToolTimeout)
	mcpServer.SetStepOutputShown(cfg.MCP.MaxStepOutputShown)
	mcpServer.SetImageLimits(mcpsrv.ImageLimits{Max: cfg.MCP.ImagesMax, MaxBytes: cfg.MCP.ImagesMaxBytes,
		MaxSide: cfg.MCP.ImagesMaxSide, MaxPixels: cfg.MCP.ImagesMaxPixels})
	mcpServer.SetOpenWhenEmpty(cfg.MCP.Open)
	// One upload quota for an account's MCP tokens and web sessions
	// (IMP-034); off unless [uploads] quota_bytes is set.
	uploadQuota := uploadquota.New(cfg.Uploads.QuotaBytes, cfg.Uploads.QuotaWindow)
	mcpServer.SetUploadQuota(uploadQuota)
	if uploadQuota.Enabled() {
		log.Printf("uploads: quota of %d bytes per account every %s", uploadQuota.Max(), uploadQuota.Window())
	}
	mcpServer.SetPackageLimits(cfg.MCP.PackageMaxFiles, cfg.MCP.PackageMaxBytes)
	// A rewrite that empties a note is refused unless allowed (IMP-147).
	mcpServer.SetShrinkGuard(cfg.MCP.ShrinkGuardPercent, cfg.MCP.ShrinkGuardMinBytes)
	if cfg.MCP.ShrinkGuardPercent <= 0 {
		log.Printf("mcp: shrink guard off ([mcp] shrink_guard_percent = %d)", cfg.MCP.ShrinkGuardPercent)
	}
	mcpServer.SetAllowedUploadRoots(cfg.MCP.AllowedUploadRoots)
	mcpServer.SetBridgeDir(cfg.MCP.BridgeDir)
	if cfg.MCP.BridgeDir != "" {
		log.Printf("mcp bridge dir: %s (stage files here, reference by bridge_filename — IMP-059)", cfg.MCP.BridgeDir)
	}
	if err := mcpServer.SetIngestURLAllowlist(cfg.MCP.IngestURLAllowlist); err != nil {
		log.Fatalf("mcp: %v", err)
	}
	if len(cfg.MCP.IngestURLAllowlist) > 0 {
		log.Printf("mcp ingest url allowlist: %s (memory_ingest url source enabled)", strings.Join(cfg.MCP.IngestURLAllowlist, ", "))
	}
	fontStore := fonts.New(filepath.Join(sdir, "fonts"))
	mcpServer.SetLayout(layout.Limits{MaxBytes: int64(cfg.Web.LayoutMaxBytes), MaxDocument: int64(cfg.Web.LayoutMaxDocumentBytes),
		MaxEntries: cfg.Web.LayoutMaxEntries}, fontStore)
	mcpServer.SetProjects(projectsStore)
	mcpServer.SetGit(syncer)
	mcpServer.SetTrash(trashBin)
	// The job runner (IMP-166): the pipelines' runs and the automations'
	// actions, on with either of them; [pipelines] enabled governs only the
	// pipelines.
	var runner *jobs.Runner
	if cfg.Automations.Enabled || cfg.Pipelines.Enabled {
		runner = openRunner(cfg, sdir)
		// Deferred, so after the last git commit: the runs its commit
		// pipelines start are queued for the next start.
		defer runner.Store().Close()
	}
	// The work that goes on while the server runs. It starts together, once
	// every part is wired and the whole configuration accepted: a step, or a
	// batch of an IN folder, that came before would find a part missing, and
	// a start that ends refusing its configuration must do no work.
	var background []func()
	later := func(work func()) { background = append(background, work) }
	// The automations of database notes (IMP-127 iteration 3): after the
	// scan, so the first run sees every row.
	if cfg.Automations.Enabled {
		loc := timeZone("automations", cfg.Automations.Timezone)
		engine, err := automation.New(mcpServer.AutomationHost(), automation.NewStore(filepath.Join(sdir, "automations.json")), loc, slog.Default())
		if err != nil {
			log.Printf("automations: %v; off until it is fixed", err)
		} else {
			engine.SetRunner(runner)
			mcpServer.SetAutomations(engine)
			later(func() { engine.Start(ctx, cfg.Automations.Interval) })
			log.Printf("automations: enabled (every %s, time zone %s, state %s)", cfg.Automations.Interval, loc, filepath.Join(sdir, "automations.json"))
		}
	}
	// The state of the IN folders (IMP-172): in.db, a scan every 20 s,
	// with the pipelines on or off.
	inFolders, err := infolder.Open(filepath.Join(sdir, "in.db"), v, projectsStore.INNames, infolder.Options{Log: slog.Default()})
	if err != nil {
		log.Fatalf("IN folders: %v", err)
	}
	defer inFolders.Close()
	// The uploads into IN (IMP-172 phase 5): the caps of [in], the trash
	// for a file an upload replaces, the audit of each upload.
	inFolders.SetUploadLimits(infolder.UploadLimits{
		Reserve: cfg.IN.ReserveBytes, MaxIN: cfg.IN.MaxINBytes, TTL: cfg.IN.SessionTTL,
		ZipMaxEntries: cfg.IN.ZipMaxEntries, ZipMaxBytes: cfg.IN.ZipMaxBytes, ZipMaxRatio: cfg.IN.ZipMaxRatio,
		Channels: map[string]infolder.ChannelLimits{
			"web": {MaxFile: cfg.IN.Web.MaxFileBytes, MaxUpload: cfg.IN.Web.MaxUploadBytes, Extensions: cfg.IN.Web.Extensions},
			"mcp": {MaxFile: cfg.IN.MCP.MaxFileBytes, MaxUpload: cfg.IN.MCP.MaxUploadBytes, Extensions: cfg.IN.MCP.Extensions},
		},
	})
	if trashBin != nil {
		inFolders.SetDiscard(func(rel string) error {
			_, err := trashBin.DiscardNote(rel)
			return err
		})
	}
	inFolders.SetOnUpload(func(u infolder.Upload) { apiv1.AuditUpload(auditLog, u) })
	mcpServer.SetIN(inFolders)
	// The web UI hears of a change of an IN folder as of the tree's.
	inFolders.SetOnChange(func(project string) {
		eventsHub.Publish(events.TopicTree, map[string]any{"action": "in", "project": project, "path": vault.INRoot(project)})
	})
	// The plugins' registry, once the pipelines are on: its bindings of
	// the sources follow a project's rename too.
	var pluginReg *plugins.Registry
	secretsPath := filepath.Join(sdir, secrets.FileName)
	projectops.SetRenameHook(func(from, to string, since time.Time) {
		if err := inFolders.Store().ProjectRenamed(from, to); err != nil {
			log.Printf("IN folders: the rename of %s to %s: %v", from, to, err)
		}
		if pluginReg != nil {
			if err := pluginReg.ProjectRenamed(from, to); err != nil {
				log.Printf("plugins: the sources bound to %s, renamed %s: %v", from, to, err)
			}
		}
		// With the pipelines off, or no key, the secrets follow it too.
		if err := secrets.ProjectRenamed(secretsPath, from, to, since); err != nil {
			log.Printf("secrets: the ones of %s, renamed %s: %v", from, to, err)
		}
	})
	// A project deleted forgets the state of its IN folder and its bound
	// sources: a later project of the name starts afresh (BUG-119).
	projectops.SetDeleteHook(func(name string) {
		if err := inFolders.Store().ProjectRemoved(name); err != nil {
			log.Printf("IN folders: the state of %s, deleted: %v", name, err)
		}
		if pluginReg != nil {
			if err := pluginReg.ProjectRemoved(name); err != nil {
				log.Printf("plugins: the sources bound to %s, deleted: %v", name, err)
			}
		}
		switch names, err := secrets.ProjectRemoved(secretsPath, name); {
		case err != nil:
			log.Printf("secrets: the ones of %s, deleted: %v", name, err)
		case len(names) > 0:
			log.Printf("secrets: %s, deleted, no longer has %s; restored, it needs them assigned again", name, strings.Join(names, ", "))
		}
	})
	later(func() { inFolders.Run(ctx) })
	// The pipelines (IMP-166, ADR-035): after the scan, like the
	// automations; off unless [pipelines] enabled.
	if cfg.Pipelines.Enabled {
		pluginReg = startPipelines(ctx, later, cfg, sdir, runner, mcpServer, projectsStore, inFolders, syncer)
		chat := mcpServer.Chat()
		wireChat(chat, auditLog)
		// The SPA frames the bots' pages and the plugins' apps (IMP-226).
		apiv1.SetFrameSources(func() []string {
			return slices.Concat(chat.FrameOrigins(), pluginReg.AppOrigins())
		})
	}
	// The job runner takes back at once the steps the last process left
	// running, and fails one whose kind has no executor: the automations'
	// is registered above, the pipelines' in startPipelines.
	stepsEnded := make(chan struct{})
	if runner != nil {
		later(func() { runner.Start(ctx); close(stepsEnded) })
		log.Printf("job runner: on (%d workers, retention %s, state %s)", max(cfg.Pipelines.Workers, 1), cfg.Pipelines.Retention, filepath.Join(sdir, "jobs.db"))
	}
	// A token owned by a web account is narrowed on every request to what
	// that account may currently read and write (BUG-055): the resolver maps
	// the token's owner id to its live role; a disabled account fails closed.
	mcpServer.SetPrincipalResolver(func(userID string) (authz.Principal, bool) {
		u, ok := webauthStore.UserByID(userID)
		if !ok || !u.Enabled() {
			return authz.Principal{}, false
		}
		return authz.Principal{UserID: u.ID, Role: u.Role, Restricted: u.Restricted}, true
	})
	// The people a discussion may mention and tell: the enabled accounts
	// that read its project (IMP-265).
	mcpServer.SetAccounts(func() []mcpsrv.Account {
		var out []mcpsrv.Account
		for _, u := range webauthStore.ListUsers() {
			if u.Enabled() {
				out = append(out, mcpsrv.Account{Name: u.Username, Principal: authz.Principal{UserID: u.ID, Role: u.Role, Restricted: u.Restricted}})
			}
		}
		return out
	})
	// MCP write handlers publish on the SSE hub so SPA subscribers
	// see external-tab + agent edits in real time.
	mcpServer.SetEvents(eventsHub)
	mcpServer.SetLintExtraAllowedTags(cfg.Lint.FrontmatterTagVocabulary.ExtraAllowed)
	mcpServer.SetLintHotOversizeLimit(cfg.Lint.HotOversizeBytes)
	mcpServer.SetSelfImprove(cfg.SelfImprove.Enabled, cfg.SelfImprove.TargetProject)
	mcpServer.SetSelfImproveNudge(cfg.SelfImprove.EveryNCalls, cfg.SelfImprove.MaxNudgesPerSession, time.Duration(cfg.SelfImprove.CooldownMinutes)*time.Minute)
	mcpServer.SetGlobal(cfg.Global.Enabled, cfg.Global.PublicProject, cfg.Global.PrivateProject)
	mcpServer.SetAgentAnchors(cfg.AgentAnchors.Enabled)
	mcpServer.SetDNSRebindingProtection(!cfg.MCP.DisableDNSRebindingProtection)
	if cfg.MCP.DisableDNSRebindingProtection {
		log.Printf("mcp: DNS-rebinding protection disabled on /mcp and /mcp/sse (mcp.disable_dns_rebinding_protection)")
	}
	// IMP-092: embedded OAuth 2.1 authorization server. Off by default; when
	// on, MCP clients discover it from the 401 challenge, consent in the SPA
	// and receive short-lived access tokens that resolve to an auth.Token
	// grant (visible in /admin/tokens like any other credential).
	var oauthSrv *oauth.Server
	if cfg.OAuth.Enabled {
		oauthSrv, err = oauth.New(oauth.Config{
			Issuer:               cfg.OAuth.Issuer,
			AccessTTL:            cfg.OAuth.AccessTTL,
			RefreshTTL:           cfg.OAuth.RefreshTTL,
			ClientMax:            cfg.OAuth.ClientMax,
			ClientIdleTTL:        cfg.OAuth.ClientIdleTTL,
			ClientsPath:          filepath.Join(hiddenDir, "oauth_clients.json"),
			AllowedRedirectHosts: cfg.OAuth.AllowedRedirectHosts,
			ClientIP:             apiv1.ClientIP,
		}, tokenStore, auditLog)
		if err != nil {
			log.Fatalf("oauth: %v", err)
		}
		mcpServer.SetAccessTokenResolver(oauthSrv.Resolve)
		mcpServer.SetOAuthChallenge(oauthSrv.Challenge())
		log.Printf("oauth: authorization server enabled (issuer %s, resource %s)", oauthSrv.Issuer(), oauthSrv.ResourceURL())
	}

	// v2.0: REST API router under /api/v1/. Mounted always (purely
	// additive). The SPA shell on `/` is gated by env var below.
	apiv1.Version = version
	// The graph blocks the lint, the web UI and the agents read ask for at
	// most [web] graph_max_nodes.
	graphspec.SetMaxLimit(cfg.Web.GraphMaxNodes)
	// The largest attachment, by every way in ([uploads], IMP-226).
	attach.SetMaxBytes(cfg.Uploads.MaxAttachmentBytes)
	i18nCfg, i18nWarns := cfg.I18n.Effective()
	for _, w := range i18nWarns {
		log.Printf("config: %s", w)
	}
	apiv1.SetI18n(i18nCfg.DefaultLang, i18nCfg.EnabledLangs)
	// The iterations of the boards (IMP-216 phase 2): the server closes
	// each at its end, every 5 minutes, with the pipelines and the
	// automations on or off.
	later(func() { mcpServer.RunIterations(ctx, 5*time.Minute) })
	apiv1.OpenMode = cfg.Webauth.OpenMode == "readonly"
	apiv1.SelfImproveEnabled = cfg.SelfImprove.Enabled
	apiv1.SelfImproveProject = cfg.SelfImprove.TargetProject

	// Phase 5: optional scheduled digest of pending insights (+ email when
	// SMTP is set). Only runs when the loop is on and an interval is given.
	if cfg.SelfImprove.Enabled && cfg.SelfImprove.DigestInterval > 0 {
		digester := insights.New(v, idx, insights.DigestConfig{
			Project:     cfg.SelfImprove.TargetProject,
			NotifyEmail: cfg.SelfImprove.NotifyEmail,
			SMTP: insights.SMTPConfig{
				Host:     cfg.SelfImprove.SMTPHost,
				Port:     cfg.SelfImprove.SMTPPort,
				From:     cfg.SelfImprove.SMTPFrom,
				Username: cfg.SelfImprove.SMTPUsername,
				Password: cfg.SelfImprove.SMTPPassword,
			},
		}, slog.Default())
		later(func() { digester.Start(ctx, cfg.SelfImprove.DigestInterval) })
		log.Printf("self-improve: digest scheduler enabled (interval=%s)", cfg.SelfImprove.DigestInterval)
	}

	if err := apiv1.SetTrustedProxies(cfg.Webauth.TrustedProxies); err != nil {
		log.Fatalf("webauth.trusted_proxies: %v", err)
	}
	apiv1.SetLoginLimits(cfg.Webauth.LoginWindow, cfg.Webauth.LoginMaxFailures)
	if len(cfg.Webauth.TrustedProxies) > 0 {
		log.Printf("webauth: trusting X-Forwarded-For from %s", strings.Join(cfg.Webauth.TrustedProxies, ", "))
	}
	apiRouter := apiv1.NewRouter(&apiv1.Deps{
		UploadQuota: uploadQuota,
		Web: apiv1.WebLimits{GraphDefaultNodes: cfg.Web.GraphDefaultNodes, GraphMaxNodes: cfg.Web.GraphMaxNodes,
			GraphMaxEdges: cfg.Web.GraphMaxEdges, CutMaxChunks: cfg.Web.CutMaxChunks, PluginTimeout: cfg.Web.PluginTimeout,
			LayoutMaxBytes: int64(cfg.Web.LayoutMaxBytes), LayoutMaxDocumentBytes: int64(cfg.Web.LayoutMaxDocumentBytes),
			LayoutMaxEntries: cfg.Web.LayoutMaxEntries, LayoutMaxFontBytes: cfg.Web.LayoutMaxFontBytes,
			PluginMaxResult: int(cfg.MCP.MaxPluginResult)},
		Auth: &apiv1.AuthDeps{
			WebAuth:   webauthStore,
			SpaAuth:   spaTokenStore,
			MCPTokens: tokenStore,
			LDAP:      ldapAuth,
			Logger:    slog.Default(),
			OpenMode:  cfg.Webauth.OpenMode == "readonly",
		},
		Audit:      auditLog,
		Vault:      v,
		Fonts:      fontStore,
		Events:     eventsHub,
		Index:      idx,
		Renderer:   parser.NewRenderer(),
		Trash:      trashBin,
		Projects:   projectsStore,
		GitSync:    syncer, // nil-safe; History returns "git sync disabled" when cfg off
		ConfigPath: cfgPath,
		OAuth:      oauthSrv,              // nil when [oauth] is off: /api/v1/oauth/* answers 404
		Pipelines:  mcpServer.Pipelines(), // nil when [pipelines] is off: /pipelines, /runs answer 404
		Plugins:    mcpServer.Plugins(),   // nil when [pipelines] is off
		IN:         inFolders,
		Marks:      marksStore,
		// nil when [calendar] feeds is off: /cal/ answers 404.
		CalendarFeeds:    calFeeds,
		CalendarFeedRate: cfg.Calendar.FeedRequestsPerHour,
		Chat:             mcpServer.Chat(), // nil when [pipelines] is off: /chat answers 404
		Cards:            mcpServer,        // a person's move of a board's card, by the board's rules (IMP-216)
		Discussions:      mcpServer,        // a person's message in a discussion, by the agents' rules (IMP-265)
	})
	srv.MountAPIv1(apiRouter)
	srv.SetVaultFileAuthorizer(apiRouter.VaultFileAuthorizer()) // ADR-022: attachments share the API auth
	srv.SetHealthDetailsAuthorizer(apiRouter.HealthDetailsAuthorizer())
	srv.SetINOpener(inFolders.Open)
	srv.MountMCP(mcpServer.Handler("/mcp"))
	srv.Mount(apiv1.FeedPath, apiRouter.CalendarFeedHandler())
	srv.SetMCPToolCount(mcpServer.ToolCount)
	if oauthSrv != nil {
		srv.MountOAuth(oauthSrv.Paths(), oauthSrv.Handler())
	}
	// v2.0 cutover: the SPA is the only frontend. The legacy
	// GOSIDIAN_SPA_MODE flag was retired alongside the HTMX
	// templates and per-page handlers — see docs/migration-v2.md.

	for _, work := range background {
		go work()
	}
	if legacySwitch != nil {
		log.Printf("MCP legacy listener on %s (DEPRECATED — clients should use %s/mcp)", *mcpAddr, *addr)
		legacySwitch.Ready(mcpServer.Handler(""))
	}
	webSwitch.Ready(srv)
	log.Printf("listening on %s (web + MCP at /mcp, legacy SSE at /mcp/sse)", *addr)

	waiting.Store("the open requests and the running steps, which the next start takes back")
	<-ctx.Done()
	log.Printf("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	served := make(chan struct{})
	go func() {
		defer close(served)
		// Both listeners close first; the event streams and long polls end
		// only then, so their clients reconnect to the next process (BUG-069).
		server.Shutdown(shutdownCtx, func() {
			eventsHub.Close(shutdownCtx)
			mcpServer.CloseStreams()
			if e := mcpServer.Pipelines(); e != nil {
				e.CloseStreams()
			}
		}, inflight, httpSrv, legacyMCPSrv)
	}()
	if runner != nil {
		select {
		case <-stepsEnded:
		case <-time.After(3 * time.Second):
			log.Printf("job runner: steps still running at shutdown, the next start takes them back")
		}
	}
	<-served
	// The last commit comes when nothing writes any more: it has the notes
	// of the last requests and of the steps just put down. Its push can take
	// longer than all the rest.
	if cfg.Git.Enabled {
		waiting.Store("the last git commit and its push: the next commit takes along what they leave")
		syncer.Flush()
	}
}

// maxShutLines is how many folders and notes closed to the server the log
// names at the start: a vault copied with another owner has one per note.
const maxShutLines = 20

// logShut names in the log what the scan could not read for its permissions
// (vault.ScanStats.Shut).
func logShut(shut []vault.Shut) {
	for i, s := range shut {
		if i == maxShutLines {
			log.Printf("scan: and %d more that cannot be read", len(shut)-i)
			return
		}
		kept := "nothing of it was in the index"
		if s.Notes > 0 {
			kept = fmt.Sprintf("the index keeps the %d note(s) it had there, as they were", s.Notes)
		}
		log.Printf("scan: %s cannot be read, skipped (%v): %s; give it to the server's user and restart", s.Path, s.Err, kept)
	}
}

// timeZone is the zone tz of the section's timezone, the server's for "". One
// that does not exist is fatal.
func timeZone(section, tz string) *time.Location {
	if tz == "" {
		return time.Local
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		log.Fatalf("%s.timezone: %v", section, err)
	}
	return loc
}

// serveHTTP runs srv in the background; any error other than a clean
// Shutdown (a port already taken, say) is fatal.
func serveHTTP(srv *http.Server, name string) {
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("%s: %v", name, err)
		}
	}()
}

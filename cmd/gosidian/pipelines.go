package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/gosidian/gosidian/internal/chatbot"
	"github.com/gosidian/gosidian/internal/config"
	"github.com/gosidian/gosidian/internal/gitsync"
	"github.com/gosidian/gosidian/internal/infolder"
	"github.com/gosidian/gosidian/internal/jobs"
	mcpsrv "github.com/gosidian/gosidian/internal/mcp"
	"github.com/gosidian/gosidian/internal/metrics"
	"github.com/gosidian/gosidian/internal/pipeline"
	"github.com/gosidian/gosidian/internal/plugins"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/secrets"
)

// The pipelines (IMP-166, IMP-167, ADR-035): off unless [pipelines]
// enabled (GOSIDIAN_PIPELINES_ENABLED), and then only for the projects
// with use_pipelines.

// openSecrets opens <state>/secrets.json under GOSIDIAN_SECRETS_KEY; nil
// without a key.
func openSecrets(sdir string) (*secrets.Store, error) {
	raw := os.Getenv(secrets.EnvVar)
	if raw == "" {
		return nil, secrets.ErrNoKey
	}
	key, err := secrets.ParseKey(raw)
	if err != nil {
		return nil, err
	}
	return secrets.Open(filepath.Join(sdir, secrets.FileName), key)
}

// openRunner opens jobs.db and makes the job runner (IMP-166), for the
// pipelines' runs and the automations' actions.
func openRunner(cfg *config.Config, sdir string) *jobs.Runner {
	pc := cfg.Pipelines
	store, err := jobs.Open(filepath.Join(sdir, "jobs.db"))
	if err != nil {
		log.Fatalf("job runner: %v", err)
	}
	return jobs.NewRunner(store, jobs.Options{
		Workers:            pc.Workers,
		InteractiveWorkers: pc.InteractiveWorkers,
		Lease:              pc.StepTimeout,
		Retention:          pc.Retention,
		Logger:             slog.Default(),
		// The limits come with the plugins (startPipelines, IMP-196).
		Gate: jobs.NewGate(nil),
		Fair: pc.FairOn(),
	})
}

// startPipelines builds the engine on runner and the MCP server, and leaves
// to later the schedules, the tasks, the plugins' checks and the bots.
func startPipelines(ctx context.Context, later func(func()), cfg *config.Config, sdir string, runner *jobs.Runner, mcpServer *mcpsrv.Server, ps *projects.Store, in *infolder.Service, syncer *gitsync.Sync) *plugins.Registry {
	pc := cfg.Pipelines
	loc := timeZone("pipelines", cmp.Or(pc.Timezone, cfg.Automations.Timezone))
	store := runner.Store()
	// A nil *secrets.Store must not become a non-nil interface.
	var sec pipeline.Secrets
	switch s, err := openSecrets(sdir); {
	case err == nil:
		s.SetSince(projectSince(ps))
		later(func() { logUnassigned(s, pc) })
		sec = s
	case errors.Is(err, secrets.ErrNoKey):
		log.Printf("pipelines: no %s, the nodes that need a secret fail", secrets.EnvVar)
	default:
		log.Fatalf("secrets: %v", err)
	}
	providers := make([]pipeline.Provider, 0, len(pc.LLM))
	for _, p := range pc.LLM {
		providers = append(providers, pipeline.Provider{Name: p.Name, BaseURL: p.BaseURL, APIKeySecret: p.APIKeySecret, APIKeyEnv: p.APIKeyEnv, Model: p.Model, Resources: p.Resources})
	}
	publicURL := strings.TrimSuffix(cmp.Or(pc.PublicURL, cfg.OAuth.Issuer), "/")
	mcpServer.SetPipelinesSwitch(true)
	engine := pipeline.New(mcpServer.PipelineHost(), runner, pipeline.Config{
		MaxInputBytes:  pc.MaxInputBytes,
		MaxOutputBytes: pc.MaxOutputBytes,
		MaxLLMTokens:   pc.MaxLLMTokens,
		MaxWait:        pc.MaxWait,
		MaxRetryAfter:  pc.MaxRetryAfter,
		StarlarkSteps:  pc.StarlarkSteps,
		MaxRunDepth:    pc.MaxRunDepth,
		MaxRunChildren: pc.MaxRunChildren,
		MaxListItems:   pc.MaxListItems,
		MaxChunkMeta:   pc.MaxChunkMeta,
		HTTPAllowlist:  pc.HTTPAllowlist,
		PublicURL:      publicURL,
		Providers:      providers,
		Location:       loc,
		FileTicketTTL:  pc.StepTimeout,
		MaxSyncWait:    pc.MaxSyncWait,
		RunTokenRate:   pc.RunTokenRate,
		Categories:     categories(pc.Categories),
		Tasks: pipeline.TaskConfig{Lease: cfg.Agents.Lease, MaxAttempts: cfg.Agents.MaxAttempts, MaxTasks: cfg.Agents.MaxTasks, HoldMax: cfg.Agents.HoldMax,
			MaxReport: cfg.Agents.MaxReport, MaxPromptReport: cfg.Agents.PromptReport(),
			MaxPromptNotes: cfg.Agents.MaxPromptNotes},
	}, sec, slog.Default())
	reg, err := newPlugins(pc, sdir, sec, slog.Default())
	if err != nil {
		log.Fatalf("plugins: %v", err)
	}
	if ts := mcpServer.Tokens(); ts != nil {
		reg.SetRunTokens(runTokens{ts})
	}
	engine.Types().Extend(reg)
	// The calls at once of each plugin, provider and shared resource
	// (IMP-196), for the steps and the agents' calls of the plugins' tools.
	runner.Gate().SetLimit(resourceLimit(pc, reg, engine, cfg.Agents.MaxRunning))
	// A run of a team's task writes only in its role's folders (IMP-195).
	reg.SetRunScopes(engine)
	// The IN folders (IMP-172): their batches start the in pipelines, the
	// in.* nodes read and move through them.
	engine.SetIN(in)
	in.SetSink(engine)
	// The plugins' sources, bound to IN folders (IMP-172 phase 2).
	in.SetSources(reg)
	// The commits of git sync start the commit pipelines (IMP-170).
	engine.SetCommits(syncer.Commits)
	syncer.OnCommit(func(c gitsync.CommitChanges) {
		files := make([]pipeline.CommitFile, len(c.Files))
		for i, f := range c.Files {
			files[i] = pipeline.CommitFile{Path: f.Path, From: f.From, Change: f.Status}
		}
		engine.Committed(pipeline.Commit{SHA: c.SHA, Date: c.Date, Files: files})
	})
	// vault.commit commits through git sync (IMP-201); off, it says so.
	if cfg.Git.Enabled {
		engine.SetCommitter(gitCommitter{syncer})
	}
	mcpServer.SetPipelines(engine)
	mcpServer.SetPlugins(reg)
	// The gauges of the queue (IMP-196), read at each scrape.
	metrics.SetQueueSource(func() []metrics.QueueSample {
		q, err := engine.Queue(nil)
		if err != nil {
			return nil
		}
		out := []metrics.QueueSample{{Queued: q.Queued, Running: q.Running, OldestWait: q.OldestWait}}
		for _, r := range q.Resources {
			out = append(out, metrics.QueueSample{Resource: r.Resource, Queued: r.Queued, Running: r.Running, OldestWait: r.OldestWait})
		}
		return out
	})
	// The bots (IMP-191): the notes type: chat, handed to their chat
	// plugin with a run token of their pipeline.
	var chatSecrets chatbot.Secrets
	if cs, ok := sec.(chatbot.Secrets); ok {
		chatSecrets = cs
	}
	chat, err := chatbot.New(mcpServer.ChatHost(), reg, store, chatSecrets, sdir, chatbot.Options{GosidianURL: publicURL, Logger: slog.Default()})
	if err != nil {
		log.Fatalf("chat: %v", err)
	}
	mcpServer.SetChat(chat)
	later(func() { chat.Start(ctx) })
	if len(reg.Names()) > 0 {
		later(func() { reg.Start(ctx, pluginCheckEvery) })
	}
	// What the last process left undone as runs ended; beside the start, as
	// a run that ends now calls its callback.
	later(engine.Recover)
	later(func() { engine.StartSchedules(ctx) })
	// The tasks of the teams of agents (IMP-195).
	later(func() { engine.StartTasks(ctx) })
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		names = append(names, p.Name)
	}
	log.Printf("pipelines: enabled (%d interactive workers, step timeout %s, time zone %s, llm %v, plugins %v, http allowlist %d)",
		pc.InteractiveWorkers, pc.StepTimeout, loc, names, reg.Names(), len(pc.HTTPAllowlist))
	return reg
}

// resourceLimit is the limit of a resource of the steps (IMP-196): a
// plugin's max_concurrent (its config's, else its manifest's), a
// provider's, a shared resource's; 0 for none.
func resourceLimit(pc config.PipelinesConfig, reg *plugins.Registry, engine *pipeline.Engine, agents int) func(string) int {
	return func(res string) int {
		switch {
		case res == pipeline.ResourceAgents:
			return agents
		case strings.HasPrefix(res, pipeline.ResourceTeam):
			return engine.TeamLimit(strings.TrimPrefix(res, pipeline.ResourceTeam))
		case strings.HasPrefix(res, pipeline.ResourcePlugin):
			// plugin:<name>, or plugin:<name>/<tool> for a tool's own limit.
			if p, tool, ok := strings.Cut(strings.TrimPrefix(res, pipeline.ResourcePlugin), "/"); ok {
				return reg.ToolMaxConcurrent(p, tool)
			}
			return reg.MaxConcurrent(strings.TrimPrefix(res, pipeline.ResourcePlugin))
		case strings.HasPrefix(res, pipeline.ResourceLLM):
			name := strings.TrimPrefix(res, pipeline.ResourceLLM)
			for _, p := range pc.LLM {
				if p.Name == name {
					return p.MaxConcurrent
				}
			}
		case strings.HasPrefix(res, pipeline.ResourceShared):
			name := strings.TrimPrefix(res, pipeline.ResourceShared)
			for _, r := range pc.Resources {
				if r.Name == name {
					return r.Max
				}
			}
		case strings.HasPrefix(res, pipeline.ResourceCategory):
			name := strings.TrimPrefix(res, pipeline.ResourceCategory)
			for _, c := range pc.Categories {
				if c.Name == name {
					return c.MaxRunning
				}
			}
		}
		return 0
	}
}

// categories are the rules of [[pipelines.categories]] for the engine.
func categories(cs []config.CategoryConfig) []pipeline.Category {
	out := make([]pipeline.Category, 0, len(cs))
	for _, c := range cs {
		p := c.Priority
		if p == "normal" {
			p = ""
		}
		out = append(out, pipeline.Category{Name: c.Name, MaxRunning: c.MaxRunning, MaxRuns: c.MaxRuns, Replace: c.Replace,
			Priority: p, Wait: c.Wait, Projects: c.Projects})
	}
	return out
}

// gitCommitter is git sync as the committer of vault.commit.
type gitCommitter struct{ s *gitsync.Sync }

func (g gitCommitter) CommitNow(ctx context.Context, message, tag string) (pipeline.CommitDone, error) {
	r, err := g.s.CommitNow(ctx, message, tag)
	return pipeline.CommitDone{SHA: r.SHA, Short: r.Short, Committed: r.Committed, Tag: r.Tag, Pushed: r.Pushed, PushError: r.PushError}, err
}

// --- gosidian secret ---

func runSecretCmd(args []string) {
	action, rest := cliAction("secret", args, secretUsage, "set", "assign", "unassign", "list", "delete")
	fs := flag.NewFlagSet("secret "+action, flag.ExitOnError)
	vaultDir, stateDirFlag := stateFlags(fs)
	takes := 1
	switch action {
	case "list":
		takes = 0
	case "assign", "unassign":
		takes = anyArgs
	}
	all := fs.Bool("all-projects", false, "assign: to every project, those to come too")
	pos := parseArgs(fs, rest, takes)
	sdir := cliStateDir(*vaultDir, *stateDirFlag)
	store, err := openSecrets(sdir)
	if err != nil {
		log.Fatalf("secrets: %v", err)
	}
	ps, err := projects.Open(filepath.Join(sdir, "projects.json"))
	if err != nil {
		log.Fatalf("projects: %v", err)
	}
	store.SetSince(projectSince(ps))
	whose := secretProjects{store: store, sdir: sdir, vault: cliVaultDir(*vaultDir)}
	switch action {
	case "set":
		if len(pos) != 1 {
			log.Fatal("usage: gosidian secret set <name>   (the value on standard input)")
		}
		if secrets.Reserved(pos[0]) {
			log.Fatalf("set: the names chat.* are gosidian's own, no note could use %s: choose another name", pos[0])
		}
		value, err := readSecretValue(os.Stdin)
		if err != nil {
			log.Fatalf("secret value: %v", err)
		}
		if err := store.Set(pos[0], value); err != nil {
			log.Fatalf("set: %v", err)
		}
		fmt.Printf("Secret %s saved.\n", pos[0])
		if list, err := store.List(); err == nil && slices.ContainsFunc(list, func(e secrets.Entry) bool { return e.Name == pos[0] && e.Unassigned() }) {
			fmt.Printf("It is of no project yet. For the notes of one to use it: gosidian secret assign %s <project>\n", pos[0])
		}
	case "list":
		whose.list()
	case "assign":
		if len(pos) == 0 || *all == (len(pos) > 1) {
			log.Fatal("usage: gosidian secret assign <name> <project>...   (or --all-projects in place of the projects)")
		}
		whose.assign(pos[0], pos[1:], *all)
	case "unassign":
		if len(pos) == 0 || *all {
			log.Fatal("usage: gosidian secret unassign <name> [<project>...]   (without a project, from all it has)")
		}
		whose.unassign(pos[0], pos[1:])
	case "delete":
		if len(pos) != 1 {
			log.Fatal("usage: gosidian secret delete <name>")
		}
		whose.delete(pos[0])
	}
}

// readSecretValue reads a value from r: its first line, so a value never
// sits in the shell history or the process list.
func readSecretValue(r io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(r, 64<<10)).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", errors.New("empty: pipe the value on standard input")
	}
	return line, nil
}

func secretUsage() {
	fmt.Fprintln(os.Stderr, `Usage: gosidian secret <action> [options]

The secrets the pipelines use (API keys of the language models,
headers of http.request), sealed with AES-GCM under GOSIDIAN_SECRETS_KEY
(32 bytes in base64: openssl rand -base64 32) in <state-dir>/secrets.json.

Actions:
  set <name>      Save a secret; the value is read from standard input
                  (echo "$KEY" | gosidian secret set openrouter)
  assign <name> <project>...
                  Let the notes of these projects use a secret: a pipeline or
                  a bot uses only the ones of its project. --all-projects in
                  place of the projects: of every one, those to come too
  unassign <name> [<project>...]
                  Take a secret from these projects, or from all it has
  list            List the secrets and who uses them (never the values)
  delete <name>   Delete a secret

A secret the server's configuration names (api_key_secret, token_secret)
needs no project. The names chat.* are gosidian's own.

Options:
  --vault <dir>      Vault directory (default: $GOSIDIAN_VAULT)
  --state-dir <dir>  State dir (default: <vault>/.gosidian; env GOSIDIAN_STATE_DIR)`)
}

// --- gosidian pipeline token ---

func runPipelineCmd(args []string) {
	_, rest := cliAction("pipeline", args, pipelineUsage, "token")
	action, rest := cliAction("pipeline token", rest, pipelineUsage, "create", "list", "revoke")
	fs := flag.NewFlagSet("pipeline token "+action, flag.ExitOnError)
	vaultDir, stateDirFlag := stateFlags(fs)
	ref := fs.String("pipeline", "", "the pipeline note, vault-relative (gosidian/pipelines/arrivals.md)")
	name := fs.String("name", "", "who uses the token (the service)")
	takes := 0
	if action == "revoke" {
		takes = 1
	}
	pos := parseArgs(fs, rest, takes)
	vault := cliVaultDir(*vaultDir)
	store, err := jobs.Open(filepath.Join(cliStateDir(vault, *stateDirFlag), "jobs.db"))
	if err != nil {
		log.Fatalf("jobs: %v", err)
	}
	defer store.Close()
	switch action {
	case "create":
		p := strings.TrimPrefix(strings.TrimSpace(*ref), "/")
		if p == "" || strings.TrimSpace(*name) == "" {
			log.Fatal("usage: gosidian pipeline token create --pipeline <path.md> --name <service>")
		}
		if !strings.HasSuffix(p, ".md") {
			p += ".md"
		}
		if filepath.Clean(p) != p || strings.Contains(p, "..") {
			log.Fatalf("--pipeline %q: a plain vault-relative path", p)
		}
		if st, err := os.Stat(filepath.Join(vault, p)); err != nil || !st.Mode().IsRegular() {
			log.Fatalf("--pipeline %s: no such note in the vault", p)
		}
		tok, secret, err := store.CreateToken(p, strings.TrimSpace(*name), "cli")
		if err != nil {
			log.Fatalf("create: %v", err)
		}
		fmt.Printf("Run token created.\n\n")
		fmt.Printf("  id:       %s\n", tok.ID)
		fmt.Printf("  pipeline: %s\n", tok.Ref)
		fmt.Printf("  name:     %s\n", tok.Name)
		fmt.Printf("  token:    %s\n\n", secret)
		fmt.Println("It starts this pipeline and nothing else (POST /api/v1/pipelines/<path>/runs).")
		fmt.Println("Store it now: it is not shown again.")
	case "list":
		list, err := store.Tokens(strings.TrimSpace(*ref))
		if err != nil {
			log.Fatalf("list: %v", err)
		}
		if len(list) == 0 {
			fmt.Println("(no run tokens)")
			return
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tPIPELINE\tNAME\tCREATED\tLAST USED")
		for _, t := range list {
			used := "-"
			if !t.LastUsed.IsZero() {
				used = cliTime(t.LastUsed)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Ref, t.Name, cliDate(t.Created), used)
		}
		_ = w.Flush()
	case "revoke":
		if len(pos) != 1 {
			log.Fatal("usage: gosidian pipeline token revoke <id>")
		}
		if err := store.RevokeToken(pos[0]); err != nil {
			log.Fatalf("revoke: %v", err)
		}
		fmt.Printf("Run token %s revoked.\n", pos[0])
	}
}

func pipelineUsage() {
	fmt.Fprintln(os.Stderr, `Usage: gosidian pipeline token <action> [options]

Run tokens let a service without an account start one pipeline (trigger
on: external or manual) through POST /api/v1/pipelines/<path>/runs, and
do nothing else.

Actions:
  create --pipeline <path.md> --name <service>   Mint a token (shown once)
  list [--pipeline <path.md>]                    List the tokens (no secrets)
  revoke <id>                                    Revoke a token

Options:
  --vault <dir>      Vault directory (default: $GOSIDIAN_VAULT)
  --state-dir <dir>  State dir (default: <vault>/.gosidian; env GOSIDIAN_STATE_DIR)`)
}

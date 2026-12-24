// Package mcp — memory_bootstrap tool (v1.2, IMP-009).
//
// Single-call aggregate that collapses the Regola-Zero session-start sequence
// (hot, README, tag:status:in-progress, tag:type:skill, recent) into one JSON
// payload. Read-only, scoped by the caller's token project filter.
package mcp

import (
	"context"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/calendar"
	"github.com/gosidian/gosidian/internal/diagram"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/initprompt"
	"github.com/gosidian/gosidian/internal/lint"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/uploadquota"
	"github.com/mark3labs/mcp-go/mcp"
)

// registerBootstrapTool adds the memory_bootstrap tool. Called from
// registerTools() alongside the other v1.2 tools.
func (s *Server) registerBootstrapTool() {
	s.impl.AddTool(mcp.NewTool("memory_bootstrap",
		mcp.WithDescription("Aggregate session-start payload for a project, in one call: hot.md, README and instruction file (when present), active plans, skills (one with reference notes carries bundle {notes, bytes, oversize}, see memory_skills), agents, 5 recent notes, stats. Call this FIRST each session instead of separate gets. `directives_block` is the full operational directives rendered for this project (only their reading sections, with directives_scope \"read\", when the project's lean_read_bootstrap flag is on and the token cannot write): read and FOLLOW it. It is served fresh every session; regenerate your stub via memory_init_agent only when stub_version is ahead of your stub marker. `capabilities`: the content formats on (html/media/table notes), attachment limits and extensions, the HTTP /upload and /download endpoint hints. `maintenance`: cheap grooming signals (hot.md size/age, broken wikilinks, stale-note count); when its `attention` flag is true, propose the relevant grooming at end of task. `tag_vocabulary` (only on projects with the use_tag_vocabulary flag): the extra lint tag vocabulary declared in memory/conventions.md frontmatter. `access`: whether this token may write in the project (read | write). `missing`: absent vault scaffold; `agent_md.expected_external`: the instruction file lives in the agent's working dir, not the vault. Repeat calls: pass known_directives_version and known_etags (+ known_anchor_metas on anchor-enabled projects) and use mode lite, see the parameters."),
		mcp.WithString("project", mcp.Required(), mcp.Description("Project (top-level folder) to bootstrap. "+scopedProjectNote)),
		mcp.WithString("profile", mcp.Description("CLI/agent profile for agent-anchor materialisation (default \"claude\"). With the master switch and the project's use_anchors flag on, and a profile with native subagents, the response carries an `anchors` block: thin agent-anchor files to reconcile in the agent's cwd.")),
		mcp.WithNumber("known_directives_version", mcp.Description("The directives_version of a previous bootstrap of this project: on match, directives_block is omitted (directives_version is always present to detect it).")),
		mcp.WithObject("known_etags", mcp.Description("Map of vault-relative path → etag from a previous bootstrap: a file whose etag still matches comes back unchanged:true with no body (hot_md, readme, agent_md). For a file with ```view blocks pass its views_etag: its views are computed at every bootstrap, so its plain etag no longer proves it unchanged.")),
		mcp.WithObject("known_anchor_metas", mcp.Description("Map of canonical vault path → meta_version from a previous bootstrap's anchors.items: an anchor whose meta still matches comes back as {path, canonical, meta_version, unchanged:true} with no content. If an unchanged anchor file is missing from disk, bootstrap again without this parameter to get the content back.")),
		mcp.WithString("mode", mcp.Description("auto (default) | full | lite. lite serves hot.md as frontmatter + heading outline (fetch sections via memory_get_section; a heading with views:N holds ```view blocks: fetch it with render_views:true); auto goes lite only when hot.md crosses the oversize threshold (flagged auto_lite:true).")),
	), s.handleBootstrap)
}

type bootstrapFile struct {
	Present bool   `json:"present"`
	Path    string `json:"path,omitempty"`
	Content string `json:"content,omitempty"`
	ETag    string `json:"etag,omitempty"`
	// ViewsETag is set when the file has view blocks (IMP-127): the file's
	// etag plus a hash of the computed views. Pass it in known_etags; ETag
	// stays the file's own, the one if_match on a write needs.
	ViewsETag string `json:"views_etag,omitempty"`
	// ExpectedExternal marks an instruction file that is absent from the vault
	// but expected to live in the agent's working dir (the stub model, ADR-010).
	// Only ever set on the agent_md payload, never on hot.md/README.md.
	ExpectedExternal bool `json:"expected_external,omitempty"`
	// Unchanged marks a file whose etag matched the caller's known_etags —
	// the body was deliberately omitted (Content empty ≠ empty file).
	Unchanged bool `json:"unchanged,omitempty"`
	// Frontmatter+Headings replace Content in lite mode (hot.md only).
	Frontmatter string           `json:"frontmatter,omitempty"`
	Headings    []outlineHeading `json:"headings,omitempty"`
	// AutoLite marks a hot.md served in lite shape because it crossed the
	// oversize threshold while the caller left mode unset (auto). Pass
	// mode:"full" to force the body.
	AutoLite bool `json:"auto_lite,omitempty"`
	// Hint tells a lite reader that some sections hold view blocks.
	Hint string `json:"hint,omitempty"`
}

// autoLiteThreshold: with mode unset (auto), a hot.md larger than this is
// served in lite shape (frontmatter + outline). Twice the lint hot-oversize
// default on purpose: grooming is asked for at 8 KiB, but only a hot.md
// past 16 KiB loses its body in the payload (memory first, ADR-027).
const autoLiteThreshold = 16 * 1024

// bootstrapViewsBudget holds the computed views of a bootstrap file to about
// this many bytes (IMP-136): past it each view keeps its share of rows and
// says how to get the rest. The prose alone decides the lite shape.
const bootstrapViewsBudget = 8 * 1024

// hotComputedWarnBytes is where maintenance starts asking to narrow the
// views of hot.md, short of the auto-lite threshold.
const hotComputedWarnBytes = 12 * 1024

type bootstrapStats struct {
	NotesCount int                 `json:"notes_count"`
	TopTags    []bootstrapTagCount `json:"top_tags"`
}

// bootstrapMaintenance is the per-project grooming digest (ADR-019): numbers
// only, computed live from indexed queries and two stats — never a content
// scan (memory_lint stays on-demand; this block tells the agent WHEN to run
// it). Attention fires on the two failure modes observed in the wild (hot.md
// growing unbounded, broken wikilinks accumulating silently); stale_count is
// informational context, deliberately not a trigger. stale_count excludes
// notes tagged status:done / status:archived: the matching list is
// memory_stale with exclude_closed:true and older_than = stale_cutoff_days;
// without the flag the tool also lists closed plans, so the two numbers are
// not comparable.
type bootstrapMaintenance struct {
	HotSize     int64 `json:"hot_size"`
	HotOversize bool  `json:"hot_oversize"`
	// HotComputedSize is hot.md with its views computed, when it has some
	// (IMP-136); HotComputedOversize marks it past hotComputedWarnBytes, and
	// HotViewsCut a view the bootstrap cut to its budget: narrow the views
	// (filters, limit) rather than the prose.
	HotComputedSize     int64 `json:"hot_computed_size,omitempty"`
	HotComputedOversize bool  `json:"hot_computed_oversize,omitempty"`
	HotViewsCut         bool  `json:"hot_views_cut,omitempty"`
	HotAgeDays          int   `json:"hot_age_days"`
	LogSize             int64 `json:"log_size"`
	BrokenLinks         int   `json:"broken_links"`
	StaleCount          int   `json:"stale_count"`
	StaleCutoffDays     int   `json:"stale_cutoff_days"`
	Attention           bool  `json:"attention"`
}

// maintenanceStaleCutoffDays is the digest's stale threshold. Fixed until the
// soak says otherwise (ADR-019): notes untouched for longer, and not tagged
// status:done/status:archived, count as review candidates.
const maintenanceStaleCutoffDays = 90

type bootstrapTagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// bootstrapPendingHandoffs is memory_bootstrap's `pending_handoffs`: how
// many handoffs of the project wait to be claimed, and the newest of them.
type bootstrapPendingHandoffs struct {
	Count    int            `json:"count"`
	Handoffs []handoffEntry `json:"handoffs"`
}

// maxBootstrapHandoffs caps the handoffs the bootstrap lists.
const maxBootstrapHandoffs = 10

// bootstrapPendingInsights is the owner-facing surface for un-triaged
// self-improvement insights (status:pending). Count is the full total;
// Notes is capped to the first few for a quick preview.
type bootstrapPendingInsights struct {
	Project string    `json:"project"`
	Count   int       `json:"count"`
	Notes   []noteRef `json:"notes"`
}

// bootstrapCapabilities advertises this instance's content capabilities at
// session start, so agents learn what note formats and file channels exist
// without having to open individual tool schemas. Flags mirror the live vault
// config; static guidance on WHEN to use each format lives in the directives
// («Formati di nota e allegati»), which cross-reference this block.
type bootstrapCapabilities struct {
	HTMLNotes  bool `json:"html_notes"`
	MediaNotes bool `json:"media_notes"`
	TableNotes bool `json:"table_notes"`
	// Attachments is a bootstrapAttachCapability, or for a token that cannot
	// write to the project a bootstrapReadAttachCapability: upload and append
	// paths it could never use are left out.
	Attachments any `json:"attachments"`
	// Pipelines is true when the server runs this project's pipelines
	// (IMP-166): memory_pipelines and memory_pipeline_run work here.
	Pipelines bool `json:"pipelines,omitempty"`
	// Diagrams is the diagram format the server reads (ADR-036).
	Diagrams bootstrapDiagrams `json:"diagrams"`
	// Calendars is the calendar format the server reads (IMP-240).
	Calendars bootstrapCalendars `json:"calendars"`
}

// bootstrapCalendars tells an agent how a calendar is written: a
// ```calendar block of YAML in a note, or a note type: calendar holding
// one, and where its times come from.
type bootstrapCalendars struct {
	Format   int    `json:"format"`
	Block    string `json:"block"`
	NoteType string `json:"note_type"`
	Example  string `json:"example"`
	Times    string `json:"times"`
}

func calendarCapability() bootstrapCalendars {
	return bootstrapCalendars{
		Format: calendar.Version, Block: "```" + calendar.Lang, NoteType: calendar.NoteType,
		Example: "events: [{title: Course, id: course, date: 2026-11-23, time: 18:00-19:30, repeat: {every: 2 weeks, on: [mon, thu]}, skip: [2026-12-24], remind: 1d}]",
		Times:   "memory_calendar gives the repeats' days: never work them out",
	}
}

// bootstrapDiagrams tells an agent how a diagram is written: a ```diagram
// block of YAML in a note, or a note type: diagram holding one.
type bootstrapDiagrams struct {
	Format   int      `json:"format"`
	Block    string   `json:"block"`
	NoteType string   `json:"note_type"`
	Kinds    []string `json:"kinds"`
	Example  string   `json:"example"`
	// Twin says what a diagram's Mermaid twin is, so an agent leaves it be.
	Twin string `json:"twin"`
}

func diagramCapability() bootstrapDiagrams {
	kinds := make([]string, len(diagram.Kinds))
	for i, k := range diagram.Kinds {
		kinds[i] = string(k)
	}
	return bootstrapDiagrams{
		Format: diagram.Version, Block: "```" + diagram.Lang, NoteType: diagram.NoteType, Kinds: kinds,
		Example: "kind: flow\nnodes: [{id: a, label: Start, link: \"[[project/note]]\"}, {id: b, label: Done}]\nedges: [\"a -> b: label\"]",
		Twin:    "a ```mermaid block right after a diagram, first line " + diagram.TwinMark + " <hash>, is its Obsidian twin, written by the web editor: edit the diagram, not the twin",
	}
}

// bootstrapReadAttachCapability is the attachments block of a read-only
// bootstrap: only the way to fetch bytes.
type bootstrapReadAttachCapability struct {
	DownloadEndpointHint string `json:"download_endpoint_hint"`
}

type bootstrapAttachCapability struct {
	MaxMiB             int      `json:"max_mib"`
	Extensions         []string `json:"extensions"`
	UploadEndpointHint string   `json:"upload_endpoint_hint"`
	// DownloadEndpointHint is the read-side twin (IMP-081): how to get a
	// note's raw bytes onto the agent's disk without crossing the context.
	DownloadEndpointHint string `json:"download_endpoint_hint"`
	// AppendEndpointHint is the append-only write twin (IMP-094): how a
	// script with a bearer but no MCP session (a Claude Code hook) adds to a
	// note through the same pipeline as memory_append.
	AppendEndpointHint string   `json:"append_endpoint_hint"`
	Tools              []string `json:"tools"`
	// BridgeDir is the server-side staging directory for bridge_filename
	// sources, when configured. Surfacing it here closes the ADR-018
	// chicken-and-egg: a co-located agent learns the cheap path up front
	// instead of after a wasteful base64 upload.
	BridgeDir string `json:"bridge_dir,omitempty"`
	// AllowedUploadRoots are the extra server-side roots source_path may read
	// from (the vault root and the bridge dir are always implicitly allowed).
	AllowedUploadRoots []string `json:"allowed_upload_roots,omitempty"`
	// IngestURLEnabled reports whether the memory_ingest url source has a
	// non-empty allowlist on this instance.
	IngestURLEnabled bool `json:"ingest_url_enabled"`
	// QuotaBytes and QuotaWindow are the account's upload quota, when the
	// operator set one (IMP-034): attachment bytes per sliding window, the
	// account's tokens and web sessions together.
	QuotaBytes  int64  `json:"quota_bytes,omitempty"`
	QuotaWindow string `json:"quota_window,omitempty"`
}

// buildCapabilities assembles the capabilities block from live config and the
// attach allowlist. Extensions are sorted (dot-less) for stable output. A
// read-only caller gets the download hint only.
func (s *Server) buildCapabilities(readOnly bool) bootstrapCapabilities {
	c := bootstrapCapabilities{
		HTMLNotes:  s.vault.HTMLNotesEnabled(),
		MediaNotes: s.vault.MediaNotesEnabled(),
		TableNotes: s.vault.TableNotesEnabled(),
		Diagrams:   diagramCapability(),
		Calendars:  calendarCapability(),
	}
	if readOnly {
		c.Attachments = bootstrapReadAttachCapability{DownloadEndpointHint: downloadEndpointHint}
		return c
	}
	exts := make([]string, 0, len(attach.AllowedExt))
	for ext := range attach.AllowedExt {
		exts = append(exts, strings.TrimPrefix(ext, "."))
	}
	sort.Strings(exts)
	c.Attachments = bootstrapAttachCapability{
		MaxMiB:               int(attach.MaxBytes() >> 20),
		Extensions:           exts,
		UploadEndpointHint:   "save a file with memory_ingest (routed by extension; sources: bridge_filename, source_path, url, or transfer:\"http\" for a single-use upload ticket), or POST it multipart (field 'file', bearer) to your MCP URL + /upload (drop a trailing /sse): the bytes skip the context",
		DownloadEndpointHint: downloadEndpointHint,
		AppendEndpointHint:   "a script with a bearer but no MCP session (e.g. a Claude Code hook) appends to a note by POSTing the markdown to your MCP URL + /append?path=<vault path> (bearer, write scope; optional If-Match header with the ETag from /download), as memory_append: same locks, limits, audit, events; a missing note is created",
		Tools:                []string{"memory_ingest", "memory_upload_attachment", "memory_upload_resource"},
		BridgeDir:            s.bridgeDir,
		AllowedUploadRoots:   s.allowedUploadRoots,
		IngestURLEnabled:     len(s.ingestURLAllow) > 0,
		QuotaBytes:           s.uploadQuota.Max(),
		QuotaWindow:          quotaWindow(s.uploadQuota),
	}
	return c
}

// projectCapabilities is buildCapabilities with what depends on the
// project.
func (s *Server) projectCapabilities(project string, readOnly bool) bootstrapCapabilities {
	c := s.buildCapabilities(readOnly)
	c.Pipelines = s.pipelines != nil && pipelineHost{s}.Enabled(project)
	return c
}

// directiveFeatures is what the directives of the project speak of: the
// note formats of the instance, the IN folder and the tag vocabulary of the
// project, where they are on.
func (s *Server) directiveFeatures(project string) initprompt.Features {
	return initprompt.Features{
		HTMLNotes:     s.vault.HTMLNotesEnabled(),
		MediaNotes:    s.vault.MediaNotesEnabled(),
		TableNotes:    s.vault.TableNotesEnabled(),
		IN:            s.in != nil && s.projects != nil && s.projects.UsesIN(project),
		TagVocabulary: s.projects != nil && s.projects.UsesTagVocabulary(project),
	}
}

// quotaWindow is the quota's window for the capabilities, "" without one.
func quotaWindow(q *uploadquota.Quota) string {
	if !q.Enabled() {
		return ""
	}
	return q.Window().String()
}

// downloadEndpointHint is the read-side byte path (IMP-081), shared by the
// full and the read-only capabilities block.
const downloadEndpointHint = "a note's full bytes on your disk, no context tokens (to edit a big .html report locally and re-ingest it): GET your MCP URL + /download?path=<vault path> (drop a trailing /sse; bearer, read scope), the raw .md/.html body with an ETag good as if_match on the next write. No bearer at hand: memory_get with transfer:\"http\" gives a single-use URL to GET with no header. Attachments are served at /vault-files/<path> with the same bearer"

// conventionFiles maps the relative-to-project filename to the key we expose
// in the JSON payload. Order matters: the `missing` list is emitted in this
// order so repeated calls produce stable output.
var conventionFiles = []struct {
	rel string
	key string
}{
	{"hot.md", "hot_md"},
	{"README.md", "readme"},
}

// agentFileCandidates lists the agent-native instruction file names gosidian
// recognises, in priority order. AGENTS.md is the generic cross-agent default
// (ADR-010); CLAUDE.md / CONVENTIONS.md are detected for agent-specific
// harnesses. gosidian no longer assumes a single name. Cursor's
// .cursor/rules.mdc is not among them: it is no note, and it sits in a
// hidden folder, which the vault refuses (ADR-020), so it was never found
// (IMP-248); an agent's own file lives in its working directory anyway.
var agentFileCandidates = []string{"AGENTS.md", "CLAUDE.md", "CONVENTIONS.md"}

// anchorReconcileDirective tells the agent how to apply the desired anchor set
// against its cwd. The server is cwd-blind: it only computes the desired files
// + their meta_version; the agent (which has filesystem access) does the diff.
const anchorReconcileDirective = "Riconcilia gli agenti referenziati in `target_dir` (file gitignored). Per ogni item: se il file non esiste → scrivilo con `content`; se esiste con un marker `<!-- gosidian:anchor ... meta=X -->` e X≠`meta_version` → riscrivilo; se X=`meta_version` → lascialo. Item con `unchanged:true` (content omesso, meta già tuo): lascialo com'è; se il file manca dal disco, ripeti il bootstrap senza `known_anchor_metas` per riavere il content. Rimuovi i file con marker `gosidian:anchor` il cui `canonical` non è più fra gli items (orphan). NON toccare file SENZA il marker `gosidian:anchor` (foreign, scritti a mano): segnalali e proponi l'adozione con `memory_promote_agent` (con `adopt_into_existing:true` se la nota canonica type:agent esiste già)."

// anchorsEnabledFor reports whether the bootstrap should surface agent anchors
// for (project, profile): master switch on, the project opted into use_anchors,
// and the profile supports native subagents. Default-off on every axis keeps
// existing bootstrap behaviour unchanged.
func (s *Server) anchorsEnabledFor(project string, profile initprompt.Profile) bool {
	return s.anchorsEnabled && s.projects != nil && s.projects.UsesAnchors(project) && initprompt.SupportsAnchors(profile)
}

func (s *Server) handleBootstrap(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	tok, errRes := s.authorizeRead(ctx)
	if errRes != nil {
		return errRes, nil
	}
	project, err := s.resolveProject(tok, req)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	// mode: "" (default) = auto — full unless hot.md crosses the oversize
	// threshold, then lite with auto_lite:true. Explicit "full"/"lite" win.
	mode := strings.TrimSpace(req.GetString("mode", ""))
	switch mode {
	case "", "auto", "full", "lite":
		// ok
	default:
		return mcp.NewToolResultErrorf("unknown mode %q (expected auto, full or lite)", mode), nil
	}
	knownEtags := extractStringMap(req.GetArguments()["known_etags"])
	// Projects that opt into lean_read_bootstrap give a token that cannot
	// write the reading half of the directives and capabilities (benchmark
	// IMP-096: the bootstrap payload is most of a read session's cost). Off
	// by default: the omitted sections also explain how the memory is
	// organized. Write tokens always get the full payload.
	readOnly := tok != nil && !tok.AllowsWrite(project) &&
		s.projects != nil && s.projects.UsesLeanReadBootstrap(project)
	features := s.directiveFeatures(project)
	directivesID := initprompt.DirectivesID(features, readOnly)

	payload := map[string]any{
		"project": project,
		// Whether this token may write here, so an agent learns it before
		// planning writes rather than from the first refusal.
		"access": accessLevel(tok, project),
		// Directives are SERVED here (ADR-010): directives_block is the full
		// operational ruleset, rendered generic (parameterised on project).
		// The instruction file on disk is a thin stub that points here, so
		// projects never embed — and never drift from — the directives.
		// stub_version lets an agent know when its (rarely changing) stub
		// must be regenerated via memory_init_agent.
		"directives_version": directivesID,
		"stub_version":       initprompt.StubVersion,
		// capabilities: per-instance content-format discovery (plan
		// 20260706-capability-discovery-bootstrap). Always present — an agent
		// must see html_notes:false, not silence, to know .html is off here.
		"capabilities": s.projectCapabilities(project, readOnly),
	}
	if tok != nil && len(tok.WritePaths) > 0 {
		// The only folders it writes (a run of a team's task, IMP-195).
		payload["write_paths"] = tok.WritePaths
	}
	if readOnly {
		payload["directives_scope"] = "read"
	}
	// Version negotiation: a caller that already holds this variant of the
	// directives skips the whole block — directives_version above is the
	// match signal, one per variant.
	if req.GetInt("known_directives_version", 0) != directivesID {
		render := initprompt.RenderDirectives
		if readOnly {
			render = initprompt.RenderReadDirectives
		}
		if block, _, derr := render(project, features); derr == nil {
			payload["directives_block"] = block
		}
	}
	var missing []string
	var hotComputed int64
	var hotViewsCut bool

	for _, f := range conventionFiles {
		full := path.Join(project, f.rel)
		file := s.loadBootstrapFile(full)
		written := file.Content // the prose, before the views are computed
		file, cut := s.withRenderedViews(tok, file, bootstrapViewsBudget)
		if f.key == "hot_md" && file.ViewsETag != "" {
			hotComputed, hotViewsCut = int64(len(file.Content)), cut
		}
		file = applyKnownEtag(file, knownEtags)
		liteHot := mode == "lite"
		if (mode == "" || mode == "auto") && f.key == "hot_md" &&
			int64(len(written)) > autoLiteThreshold {
			liteHot = true
			file.AutoLite = true
		}
		if liteHot && f.key == "hot_md" && file.Present && !file.Unchanged {
			// Lite: the session cache tends to be the payload's heaviest part.
			// Serve its shape (frontmatter + outline), not its body; the agent
			// pulls the sections it needs via memory_get_section.
			// The outline of the text as written: an embed's included
			// headings are not the note's, and memory_get_section would not
			// find them (BUG-094).
			content := []byte(written)
			file.Frontmatter = parser.FrontmatterRawForPath(file.Path, content)
			file.Headings = outline(content)
			for _, h := range file.Headings {
				if h.Views > 0 || h.Embeds > 0 {
					// The computed views go with the body (BUG-087): say
					// which sections need render_views to show them again.
					file.Hint = "headings with views:N or embeds:N hold ```view blocks or embeds of other notes: fetch those sections with memory_get_section and render_views:true to see their rows and the included text"
					break
				}
			}
			file.Content = ""
		}
		payload[f.key] = file
		if !file.Present {
			missing = append(missing, f.rel)
		}
	}

	// agent_md: agent-agnostic detection of the project's instruction file
	// (ADR-010) — no longer assumes CLAUDE.md. Reports the first existing
	// candidate (as a vault note) and its name. In the stub model the
	// instruction file lives in the agent's working dir, OUTSIDE the vault, so
	// its absence from the vault is expected — not a missing scaffold (IMP-050).
	// Flag it expected_external instead of polluting `missing` with a perpetual
	// false positive; `missing` stays reserved for real vault files
	// (hot.md / README.md).
	agentFile, agentName := s.detectAgentFile(project)
	if agentFile.Present {
		payload["agent_md_name"] = agentName
		agentFile = applyKnownEtag(agentFile, knownEtags)
	} else {
		agentFile.ExpectedExternal = true
	}
	payload["agent_md"] = agentFile

	active, err := s.filterByTagAndProject("status:in-progress", project, tok)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("active_plans lookup failed", err), nil
	}
	// Intersect with the plans — only plans count as "active plans" here.
	active = s.intersectWithType(active, "plan", project)
	payload["active_plans"] = active

	// pending_handoffs: the project's handoffs waiting to be claimed, the
	// alerts of its automations among them (IMP-127 iteration 3), so an
	// agent sees them at session start. Best-effort, like pending_insights.
	if pend, err := s.listHandoffs(tok, project, "", "pending"); err == nil && len(pend) > 0 {
		sort.SliceStable(pend, func(i, j int) bool { return pend[i].Created > pend[j].Created })
		shown := pend
		if len(shown) > maxBootstrapHandoffs {
			shown = shown[:maxBootstrapHandoffs]
		}
		payload["pending_handoffs"] = bootstrapPendingHandoffs{Count: len(pend), Handoffs: shown}
	}

	skills, err := s.filterByTypeAndProject("skill", project, tok)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("skills lookup failed", err), nil
	}
	skillRefs := s.mergeGlobals(skills, "skill", project, tok)
	for i := range skillRefs {
		skillRefs[i].Bundle = s.skillBundleOf(skillRefs[i].Path)
	}
	payload["available_skills"] = skillRefs

	agents, err := s.filterByTypeAndProject("agent", project, tok)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("agents lookup failed", err), nil
	}
	payload["available_agents"] = s.mergeGlobals(agents, "agent", project, tok)

	// anchors: local agent-anchor materialisation set (plan 20260630). Gated by
	// the master switch + the project's use_anchors flag + profile capability.
	// Cwd-blind: the server returns the desired set + a reconcile directive; the
	// agent diffs against its cwd using each file's marker. Default-off → the key
	// is absent and bootstrap behaves exactly as before.
	if profile := initprompt.Profile(strings.TrimSpace(req.GetString("profile", "claude"))); s.anchorsEnabledFor(project, profile) {
		items, aerr := s.buildAgentAnchors(project, profile, tok)
		if aerr != nil {
			return mcp.NewToolResultErrorFromErr("anchors lookup failed", aerr), nil
		}
		// Delta on repeat bootstraps (IMP-068): anchors whose meta_version the
		// caller already holds ship without content, mirroring known_etags.
		if knownMetas := extractStringMap(req.GetArguments()["known_anchor_metas"]); len(knownMetas) > 0 {
			for i := range items {
				if knownMetas[items[i].Canonical] == items[i].MetaVersion {
					items[i].Content = ""
					items[i].Unchanged = true
				}
			}
		}
		anchors := map[string]any{
			"profile":    string(profile),
			"target_dir": initprompt.AnchorDir(profile),
			"items":      items,
		}
		// The reconcile directive is ~500 chars shipped on EVERY bootstrap of
		// an anchor-enabled project: with an empty desired set there is
		// nothing to write, so skip it (an agent holding stale anchor files
		// still sees target_dir + items:[] and the files self-describe via
		// their gosidian:anchor marker).
		if len(items) > 0 {
			anchors["reconcile"] = anchorReconcileDirective
		}
		payload["anchors"] = anchors
	}

	recent, err := s.index.RecentNotes(project, 0, 5)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("recent lookup failed", err), nil
	}
	recentOut := make([]recentNoteResponse, 0, len(recent))
	for _, n := range recent {
		if !tok.AllowsPath(n.Path) {
			continue
		}
		recentOut = append(recentOut, recentNoteResponse{Path: n.Path, Title: n.Title, Mtime: n.Mtime})
	}
	payload["recent_notes"] = recentOut

	projStats, err := s.index.FolderStats(project, 0)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("notes count failed", err), nil
	}
	tagCounts, err := s.index.TagsByProject(project)
	if err != nil {
		return mcp.NewToolResultErrorFromErr("tag counts failed", err), nil
	}
	top := make([]bootstrapTagCount, 0, 5)
	for i, t := range tagCounts {
		if i >= 5 {
			break
		}
		top = append(top, bootstrapTagCount{Tag: t.Tag, Count: t.Count})
	}
	payload["stats"] = bootstrapStats{
		NotesCount: projStats.Notes,
		TopTags:    top,
	}

	// maintenance digest (ADR-019): best-effort like pending_insights — a
	// lookup error degrades to an absent block, never a failed bootstrap.
	staleBefore := time.Now().AddDate(0, 0, -maintenanceStaleCutoffDays).Unix()
	attachExts := make([]string, 0, len(attach.AllowedExt))
	for ext := range attach.AllowedExt {
		attachExts = append(attachExts, ext)
	}
	if broken, stale, merr := s.index.MaintenanceCounts(project, staleBefore, attachExts, s.knownNotes(tok)); merr == nil {
		m := bootstrapMaintenance{
			BrokenLinks:     broken,
			StaleCount:      stale,
			StaleCutoffDays: maintenanceStaleCutoffDays,
		}
		hotThreshold := s.lintHotOversizeBytes
		if hotThreshold <= 0 {
			hotThreshold = lint.DefaultHotOversizeBytes
		}
		if abs, aerr := s.vault.Abs(project + "/hot.md"); aerr == nil {
			if fi, serr := os.Stat(abs); serr == nil {
				m.HotSize = fi.Size()
				m.HotOversize = fi.Size() > hotThreshold
				m.HotAgeDays = int(time.Since(fi.ModTime()).Hours() / 24)
			}
		}
		if abs, aerr := s.vault.Abs(project + "/log.md"); aerr == nil {
			if fi, serr := os.Stat(abs); serr == nil {
				m.LogSize = fi.Size()
			}
		}
		m.HotComputedSize, m.HotViewsCut = hotComputed, hotViewsCut
		m.HotComputedOversize = hotComputed > hotComputedWarnBytes
		m.Attention = m.HotOversize || m.HotComputedOversize || m.HotViewsCut || m.BrokenLinks > 0
		payload["maintenance"] = m
	}

	// tag_vocabulary (IMP-075): when the project opted in (use_tag_vocabulary
	// flag), surface the effective extra vocabulary declared in
	// memory/conventions.md frontmatter — the extension stays visible at
	// session start instead of acting silently. Best-effort: absent note or
	// empty declaration degrades to {enabled:true, extra:[]}.
	if s.projects != nil && s.projects.UsesTagVocabulary(project) {
		var extra []string
		if note, verr := s.vault.Load(lint.ProjectVocabularyNote(project)); verr == nil {
			raw := parser.FrontmatterRawForPath(note.Path, note.Content)
			extra = lint.ValidVocabularyEntries(parser.FrontmatterList(raw, "tag_vocabulary"))
		}
		if extra == nil {
			extra = []string{}
		}
		payload["tag_vocabulary"] = map[string]any{
			"enabled": true,
			"note":    lint.ProjectVocabularyNote(project),
			"extra":   extra,
		}
	}

	// databases (IMP-127): the project's database notes with their schema,
	// so an agent filing or closing an entry knows the declared fields
	// without opening the database note — in the lab benchmark, an agent
	// that did not read it invented `resolved:` for `closed:`. Present only
	// when the project has database notes; best-effort like the blocks above.
	if dbs := s.bootstrapDatabases(project); len(dbs) > 0 {
		payload["databases"] = dbs
	}

	// pending_insights surfaces the owner's un-triaged self-improvement
	// insights (status:pending) regardless of which project is being
	// bootstrapped, so they're seen at every session start. Only present
	// when the loop is enabled, and only populated for tokens that can read
	// the insights project. Best-effort: a lookup error degrades to absent
	// rather than failing the whole bootstrap.
	if s.selfImproveEnabled {
		insProject := s.selfImproveProject
		if pending, perr := s.filterByTagAndProject("status:pending", insProject, tok); perr == nil {
			pending = s.intersectWithType(pending, "insight", insProject)
			notes := pending
			if len(notes) > 10 {
				notes = notes[:10]
			}
			payload["pending_insights"] = bootstrapPendingInsights{
				Project: insProject,
				Count:   len(pending),
				Notes:   notes,
			}
		}
	}

	if missing == nil {
		missing = []string{}
	}
	payload["missing"] = missing

	return mcp.NewToolResultJSON(payload)
}

// loadBootstrapFile reads one convention file into a bootstrapFile, including
// its etag. A file that does not read, missing or for any other reason,
// surfaces as absent ({Present: false}): the tool never fails the whole
// call on a single file.
func (s *Server) loadBootstrapFile(rel string) bootstrapFile {
	note, err := s.vault.Load(rel)
	if err != nil {
		return bootstrapFile{}
	}
	return bootstrapFile{
		Present: true,
		Path:    rel,
		Content: string(note.Content),
		ETag:    note.ETag(),
	}
}

// applyKnownEtag omits the body of a file whose etag matches the caller's
// known_etags entry, flagging it Unchanged so the client can tell "omitted
// because you have it" from "empty file". Keys are vault-relative paths as
// returned by a previous bootstrap.
func applyKnownEtag(file bootstrapFile, known map[string]string) bootstrapFile {
	if !file.Present || file.Path == "" || len(known) == 0 {
		return file
	}
	want := file.ETag
	if file.ViewsETag != "" {
		want = file.ViewsETag
	}
	if et, ok := known[file.Path]; ok && et != "" && et == want {
		file.Content = ""
		file.Unchanged = true
	}
	return file
}

// detectAgentFile returns the first existing instruction file (as a vault note)
// among agentFileCandidates under the project, plus the name that matched.
// Returns {Present:false}, "" when none exists. Agent-agnostic (ADR-010).
func (s *Server) detectAgentFile(project string) (bootstrapFile, string) {
	for _, name := range agentFileCandidates {
		f := s.loadBootstrapFile(path.Join(project, name))
		if f.Present {
			return f, name
		}
	}
	return bootstrapFile{Present: false}, ""
}

// filterByTagAndProject returns note refs tagged with `tag`, restricted to
// paths under `<project>/` and allowed by the caller's token scope. The
// index's project filter folds ASCII case: the prefix test keeps the
// project's own notes.
func (s *Server) filterByTagAndProject(tag, project string, tok *auth.Token) ([]noteRef, error) {
	notes, err := s.index.NotesByTagInProject(tag, project)
	if err != nil {
		return nil, err
	}
	return refsOf(notes, project, tok), nil
}

// filterByTypeAndProject is filterByTagAndProject for the notes of type t,
// by the index's rule (parser.HasType): the type field, or without one a
// type:<t> tag (IMP-247).
func (s *Server) filterByTypeAndProject(t, project string, tok *auth.Token) ([]noteRef, error) {
	notes, err := s.index.NotesOfType(t, project)
	if err != nil {
		return nil, err
	}
	return refsOf(notes, project, tok), nil
}

// refsOf is the refs of the notes under `<project>/` the token may read.
func refsOf(notes []index.NoteRow, project string, tok *auth.Token) []noteRef {
	out := make([]noteRef, 0)
	prefix := project + "/"
	for _, n := range notes {
		if !strings.HasPrefix(n.Path, prefix) {
			continue
		}
		if !tok.AllowsPath(n.Path) {
			continue
		}
		out = append(out, noteRef{Path: n.Path, Title: n.Title})
	}
	return out
}

// intersectWithType returns the subset of `candidates`, notes of project,
// that are of type t by the index's rule. Used to intersect
// `status:in-progress` with the plans.
func (s *Server) intersectWithType(candidates []noteRef, t, project string) []noteRef {
	tagged, err := s.index.NotesOfType(t, project)
	if err != nil {
		return candidates
	}
	set := make(map[string]struct{}, len(tagged))
	for _, n := range tagged {
		set[n.Path] = struct{}{}
	}
	out := make([]noteRef, 0, len(candidates))
	for _, c := range candidates {
		if _, ok := set[c.Path]; ok {
			out = append(out, c)
		}
	}
	return out
}

// mergeGlobals augments a project's local skills/agents with those from the
// shared global projects, when the global feature is on and the project opted
// in (projects.Flags.UseGlobals). global-public entries are shared with every
// token; global-private entries only with tokens that can read that project
// (admin / scoped to it). Deduplication is local-overrides-global by title: a
// local entry shadows a global one with the same title. Each entry carries its
// source (local | global | global-private). The entries are the notes of
// type t, by the index's rule.
func (s *Server) mergeGlobals(local []noteRef, t, project string, tok *auth.Token) []noteRef {
	if !s.globalEnabled || s.projects == nil || !s.projects.UsesGlobals(project) {
		return local
	}
	seen := make(map[string]struct{}, len(local))
	out := make([]noteRef, 0, len(local))
	for _, r := range local {
		r.Source = "local"
		seen[r.Title] = struct{}{}
		out = append(out, r)
	}
	add := func(globalProject, source string, applyScope bool) {
		if globalProject == "" || globalProject == project {
			return
		}
		if applyScope && !tok.AllowsPath(globalProject+"/") {
			return
		}
		rows, err := s.index.NotesOfType(t, globalProject)
		if err != nil {
			return
		}
		tmplPrefix := globalProject + "/templates/"
		for _, n := range rows {
			// Template definition files live under <global>/templates/ and
			// are scaffold sources (often with {{PLACEHOLDER}} content), not
			// usable skills/agents — never surface them in the merge.
			if strings.HasPrefix(n.Path, tmplPrefix) {
				continue
			}
			if _, dup := seen[n.Title]; dup {
				continue
			}
			seen[n.Title] = struct{}{}
			out = append(out, noteRef{Path: n.Path, Title: n.Title, Source: source})
		}
	}
	add(s.globalPublic, "global", false)         // shared surface: bypass token scope
	add(s.globalPrivate, "global-private", true) // gated: admin / owner-scoped only
	return out
}

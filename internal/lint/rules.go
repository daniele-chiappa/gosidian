package lint

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/gosidian/gosidian/internal/attach"
	"github.com/gosidian/gosidian/internal/automation"
	"github.com/gosidian/gosidian/internal/dbschema"
	"github.com/gosidian/gosidian/internal/frontmatter"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/views"
)

// allRules is the registry of baseline rules run by default, in stable
// declaration order (so the output is deterministic).
var allRules = []ruleSpec{
	{name: "broken-wikilink", defaultSeverity: SeverityWarning, fn: checkBrokenWikilink},
	{name: "broken-anchor", defaultSeverity: SeverityWarning, fn: checkBrokenAnchor},
	{name: "orphan-note", defaultSeverity: SeverityInfo, fn: checkOrphanNote},
	{name: "frontmatter-missing", defaultSeverity: SeverityError, fn: checkFrontmatterMissing},
	{name: "frontmatter-invalid-yaml", defaultSeverity: SeverityWarning, fn: checkFrontmatterInvalidYAML},
	{name: "frontmatter-tag-unknown", defaultSeverity: SeverityWarning, fn: checkFrontmatterTagUnknown},
	{name: "status-incoherent", defaultSeverity: SeverityWarning, fn: checkStatusIncoherent},
	{name: "hot-oversize", defaultSeverity: SeverityWarning, fn: checkHotOversize},
	{name: "skill-oversize", defaultSeverity: SeverityWarning, fn: checkSkillOversize},
	{name: "database-field-invalid", defaultSeverity: SeverityWarning, fn: checkDatabaseFields},
	{name: "field-tag-mismatch", defaultSeverity: SeverityWarning, fn: checkFieldTagMismatch},
	{name: "pipeline-invalid", defaultSeverity: SeverityWarning, fn: checkPipelines},
	{name: "diagram-invalid", defaultSeverity: SeverityWarning, fn: checkDiagrams},
	{name: "diagram-twin-stale", defaultSeverity: SeverityWarning, fn: checkDiagramTwins},
	{name: "calendar-invalid", defaultSeverity: SeverityWarning, fn: checkCalendars},
	{name: "graph-invalid", defaultSeverity: SeverityWarning, fn: checkGraphs},
	{name: "chat-invalid", defaultSeverity: SeverityWarning, fn: checkChats},
	{name: "team-invalid", defaultSeverity: SeverityWarning, fn: checkTeams},
	{name: "board-invalid", defaultSeverity: SeverityWarning, fn: checkBoards},
	{name: "task-cycle", defaultSeverity: SeverityWarning, fn: checkTaskCycles},
	{name: "discussion-invalid", defaultSeverity: SeverityWarning, fn: checkDiscussions},
}

// checkDatabaseFields checks the rows of each database note of the project
// against its schema (IMP-127): without it agents drift, inventing field
// names (`resolved:` for `closed:`) that a query on the declared field then
// misses. A database note whose schema does not parse is reported too, since
// its rows would otherwise go unchecked silently.
func checkDatabaseFields(_ context.Context, l *Linter, project string) ([]Issue, error) {
	schemas, bad, err := dbschema.ForProject(l.index, l.vault, project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	badPaths := make([]string, 0, len(bad))
	for p := range bad {
		badPaths = append(badPaths, p)
	}
	sort.Strings(badPaths)
	for _, p := range badPaths {
		issues = append(issues, Issue{
			Severity: SeverityWarning,
			File:     p,
			Rule:     "database-field-invalid",
			Message:  "database schema does not parse: " + bad[p].Error(),
			FixHint:  "declare `fields` as a map of name to {type, options, required}; types: " + strings.Join(dbschema.Types, ", "),
		})
	}
	for _, s := range schemas {
		for _, name := range s.ReservedFields() {
			meaning, _ := dbschema.Reserved(name)
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     s.Path,
				Rule:     "database-field-invalid",
				Message:  fmt.Sprintf("field %q is a name gosidian already gives a meaning: %s", name, meaning),
				FixHint:  "rename the field in the schema and in its rows, e.g. path → folder",
			})
		}
		issues = append(issues, checkRowViews(l, s)...)
		issues = append(issues, checkAutomations(l, s)...)
	}
	if len(schemas) == 0 {
		return issues, nil
	}
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		for _, s := range schemas {
			if !s.IsRow(n.Path, rawFrontmatter(n)) {
				continue
			}
			for _, p := range s.Validate(n.Path, rawFrontmatter(n)) {
				issues = append(issues, Issue{
					Severity: SeverityWarning,
					File:     n.Path,
					Rule:     "database-field-invalid",
					Message:  p.Message,
					FixHint:  "write only the fields declared in " + s.Path + ", with values of their type; details go in the body",
				})
			}
		}
	}
	return issues, nil
}

// checkRowViews reports the row views of a database that would not compute
// (IMP-139): each spec is read as a ```view block, for a row that has every
// field of the schema, so a typo shows in lint rather than under every row.
func checkRowViews(l *Linter, s *dbschema.Schema) []Issue {
	if len(s.RowViews) == 0 {
		return nil
	}
	row := s.Source + "/_lint.md"
	fm := map[string]any{"title": "x", "tags": []string{"x"}}
	for _, name := range s.FieldNames() {
		fm[name] = "x"
	}
	c := views.Context{This: views.ThisFields(row, fm), Resolve: l.resolve}
	var issues []Issue
	for _, rv := range s.RowViews {
		if _, err := views.Parse(rv.Spec, c); err != nil {
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     s.Path,
				Rule:     "database-field-invalid",
				Message:  fmt.Sprintf("row view %q does not compute: %v", rv.Title, err),
				FixHint:  "write each row view as a ```view spec (from, where, sort, columns, as) plus its title; `this` is the row",
			})
		}
	}
	return issues
}

// checkAutomations reports the automations of a database note that would
// not run (IMP-127 iteration 3): a rule that does not parse, a due field
// that is not a date of the schema, a where that does not compute, a note
// to snapshot that does not exist. The engine skips such a rule; lint says
// why.
func checkAutomations(l *Linter, s *dbschema.Schema) []Issue {
	note, err := l.vault.Load(s.Path)
	if err != nil {
		return nil
	}
	rules, errs := automation.Parse(s.Path, parser.FrontmatterRawForPath(s.Path, note.Content))
	var issues []Issue
	add := func(msg string) {
		issues = append(issues, Issue{
			Severity: SeverityWarning,
			File:     s.Path,
			Rule:     "database-field-invalid",
			Message:  msg,
			FixHint:  "a rule has a name, due (a date field) with before and where, or every (\"monday 09:00\"), and handoff (an agent) or snapshot (a note of the project)",
		})
	}
	for _, err := range errs {
		if !errors.Is(err, automation.ErrNone) {
			add(err.Error())
		}
	}
	c := views.Context{This: views.ThisFields(s.Path, nil), Resolve: l.resolve}
	for _, r := range rules {
		if r.Due != "" {
			if f, ok := s.Field(r.Due); !ok || f.Type != "date" {
				add(fmt.Sprintf("automations: rule %q: due %q is not a date field of the database", r.Name, r.Due))
			}
			spec := "from: " + s.Source + "\nwhere:\n"
			for _, w := range r.Where {
				spec += "  - " + strconv.Quote(w) + "\n"
			}
			if _, err := views.Parse(spec, c); err != nil && len(r.Where) > 0 {
				add(fmt.Sprintf("automations: rule %q: where does not compute: %v", r.Name, err))
			}
		}
		if r.Snapshot != "" {
			if _, err := l.vault.Load(r.Snapshot); err != nil {
				add(fmt.Sprintf("automations: rule %q: the note to snapshot, %s, does not exist", r.Name, r.Snapshot))
			}
		}
	}
	return issues
}

// DefaultSkillOversizeBytes is the skill-oversize threshold when the caller
// passes none: memory_get's truncation cap (getBodySoftCap in internal/mcp,
// which passes its own value), above which a note comes back as its outline
// and first chunk.
const DefaultSkillOversizeBytes = 24 << 10

// checkSkillOversize warns about a type:skill note that memory_get would
// truncate: an agent following the procedure gets its outline and first
// chunk only, and can miss the steps that follow (IMP-115).
func checkSkillOversize(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	limit := l.skillOversizeBytes
	if limit <= 0 {
		limit = DefaultSkillOversizeBytes
	}
	var issues []Issue
	for _, n := range notes {
		if len(n.Content) <= limit {
			continue
		}
		if !n.is("skill") {
			continue
		}
		issues = append(issues, Issue{
			Severity: SeverityWarning,
			File:     n.Path,
			Rule:     "skill-oversize",
			Message: fmt.Sprintf(
				"skill is %d bytes and memory_get truncates notes above %d: an agent reading it gets the outline and the first chunk only",
				len(n.Content), limit),
			FixHint: "split it into an entry note plus reference notes (type:doc) under skills/<slug>/, each linked from the step that needs it",
		})
	}
	return issues, nil
}

// is reports whether the note is of type t, by the rule the index, the MCP
// tools and the server read a type with (parser.HasType, IMP-247): the type
// field when there is one, otherwise a type:<t> tag, whatever the case.
func (n projectNote) is(t string) bool {
	return n.fm.HasType(t)
}

// indexTagged says the frontmatter carries the tag type:index. A database
// note is type: database with that tag, by convention: the field says what
// the note is, the tag that it indexes others, as the notes of type index
// do (IMP-247).
func indexTagged(fm parser.Frontmatter) bool {
	return slices.ContainsFunc(fm.Tags(), func(tag string) bool {
		return strings.EqualFold(tag, "type:index")
	})
}

// DefaultHotOversizeBytes is the hot-oversize threshold when the vault does
// not configure one. hot.md is inlined into every memory_bootstrap payload
// and meant as a short cache of the current state; one past ~8 KiB has
// usually turned into a chronicle that belongs in log.md (in 2026-09, 6 of
// the 11 projects of a real vault were past it, the largest at 20 KiB).
// The bootstrap's switch to a lite hot.md stays at 16 KiB
// (autoLiteThreshold in internal/mcp): this threshold asks for grooming, it
// takes nothing out of the payload.
const DefaultHotOversizeBytes = 8 * 1024

// checkHotOversize warns when <project>/hot.md outgrows the threshold. The
// fix is grooming, not truncation: move history to log.md / plan Outcomes
// (memory_compact automates the log-shaped part).
func checkHotOversize(_ context.Context, l *Linter, project string) ([]Issue, error) {
	rel := project + "/hot.md"
	note, err := l.vault.Load(rel)
	if err != nil {
		return nil, nil // absent hot.md is scaffold territory, not an oversize issue
	}
	limit := l.hotOversizeBytes
	if limit <= 0 {
		limit = DefaultHotOversizeBytes
	}
	if int64(len(note.Content)) <= limit {
		return nil, nil
	}
	return []Issue{{
		Severity: SeverityWarning,
		File:     rel,
		Rule:     "hot-oversize",
		Message: fmt.Sprintf(
			"hot.md is %d bytes (threshold %d): it is inlined into every memory_bootstrap, so it now dominates session-start cost — groom it (move history to log.md / plan Outcomes, or memory_compact) instead of letting it grow",
			len(note.Content), limit),
	}}, nil
}

// optionalRules are known and selectable by name but excluded from the default
// run, because they are advisory and higher-noise on a dense vault. Name them
// explicitly in the `rules` argument to run them. See knownRules / selectRules.
var optionalRules = []ruleSpec{
	{name: "unlinked-mentions", defaultSeverity: SeverityInfo, fn: checkUnlinkedMentions},
}

// knownRules returns the full registry (default + optional) for name
// resolution and discovery. The default set alone is allRules.
func knownRules() []ruleSpec {
	out := make([]ruleSpec, 0, len(allRules)+len(optionalRules))
	out = append(out, allRules...)
	out = append(out, optionalRules...)
	return out
}

// rawFrontmatter returns a note's raw YAML frontmatter, read when the note
// was, by the shared, path-aware parser primitive
// (parser.FrontmatterRawForPath), so the linter and the indexer can never
// disagree on whether a note has frontmatter or what its tags are — the
// inconsistency that made well-formed .html notes falsely flag
// frontmatter-missing (BUG-012).
func rawFrontmatter(n projectNote) string {
	return n.raw
}

// notesInProject returns the notes under the given project prefix, read
// once a run.
func (l *Linter) notesInProject(project string) ([]projectNote, error) {
	if l.run != nil {
		if notes, ok := l.run.notes[project]; ok {
			return notes, nil
		}
	}
	rows, err := l.index.NotesByPrefix(project)
	if err != nil {
		return nil, err
	}
	out := make([]projectNote, 0, len(rows))
	for _, n := range rows {
		note, err := l.vault.Load(n.Path)
		if err != nil {
			// Skip un-loadable files (stale index vs disk) — the lint
			// run shouldn't abort on a single corrupt file.
			continue
		}
		raw := parser.FrontmatterRawForPath(n.Path, note.Content)
		out = append(out, projectNote{
			Path:    n.Path,
			Title:   n.Title,
			Content: note.Content,
			raw:     raw,
			fm:      parser.ReadFrontmatter(raw),
		})
	}
	if l.run != nil {
		l.run.notes[project] = out
	}
	return out, nil
}

// outlinks returns the outlinks of a note, as they resolve for whoever asks,
// asked of the index once a run.
func (l *Linter) outlinks(path string) ([]index.Outlink, error) {
	if l.run != nil {
		if outs, ok := l.run.outlinks[path]; ok {
			return outs, nil
		}
	}
	outs, err := l.index.OutlinksVisible(path, l.known)
	if err == nil && l.run != nil {
		l.run.outlinks[path] = outs
	}
	return outs, err
}

// projectNote is a note of the project as the rules read it. The rules
// share it: none changes it.
type projectNote struct {
	Path    string
	Title   string
	Content []byte
	raw     string             // the raw frontmatter (rawFrontmatter)
	fm      parser.Frontmatter // raw, read
}

// ---- broken-wikilink ----

func checkBrokenWikilink(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, n := range notes {
		outs, err := l.outlinks(n.Path)
		if err != nil {
			return nil, err
		}
		for _, o := range outs {
			if o.TargetPath != "" || index.IsSelfLink(o.Target) || index.IsPlaceholder(o.Target) {
				continue
			}
			// The index resolves note targets only; an attachment embed like
			// ![[<hash>.webp]] always lands here unresolved. Mirror the
			// renderer's resolution (ResolveAttachment) so a working embed is
			// not flagged — the false-positive mode that inflated a real
			// vault's lint report by ~138 entries.
			if ext := strings.ToLower(filepath.Ext(o.Target)); ext != "" {
				if _, isAttachExt := attach.AllowedExt[ext]; isAttachExt {
					if _, ok := l.vault.ResolveAttachment(o.Target, "", l.visible); ok {
						continue
					}
					issues = append(issues, Issue{
						Severity: SeverityWarning,
						File:     n.Path,
						Rule:     "broken-wikilink",
						Message:  fmt.Sprintf("embed target %q does not resolve to any attachment", o.Target),
						FixHint:  "restore the file under an attachments/ dir or remove the embed",
					})
					continue
				}
			}
			msg := fmt.Sprintf("wikilink target %q does not resolve to any note", o.Target)
			if o.Field != "" {
				msg = fmt.Sprintf("wikilink target %q in frontmatter field %q does not resolve to any note", o.Target, o.Field)
			}
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     n.Path,
				Rule:     "broken-wikilink",
				Message:  msg,
				FixHint:  "correct the target path or remove the wikilink",
			})
		}
	}
	return issues, nil
}

// ---- broken-anchor ----

// checkBrokenAnchor reports the [[note#Heading]] and [[#Heading]] links whose
// heading is not in the note they point to (IMP-137): the link resolves, so
// broken-wikilink is silent, but the section is gone. A heading matches as
// memory_get_section finds it (its text, case aside, or the start of only
// one heading, an ID such as ADR-010 for "ADR-010 — …"), or by its anchor
// id. A note that does not resolve is left to broken-wikilink, one of a
// project whoever asks may not read is not checked (WithVisible), and block
// references (#^id) are left out, since the index keeps no block ids.
func checkBrokenAnchor(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	type target struct {
		content  []byte
		headings []parser.Heading
	}
	targets := map[string]*target{} // by path; nil when unreadable
	load := func(path string) *target {
		if t, ok := targets[path]; ok {
			return t
		}
		var t *target
		if strings.HasSuffix(strings.ToLower(path), ".md") {
			if note, err := l.vault.Load(path); err == nil {
				t = &target{content: note.Content, headings: parser.ExtractHeadings(note.Content)}
			}
		}
		targets[path] = t
		return t
	}
	var issues []Issue
	for _, n := range notes {
		outs, err := l.outlinks(n.Path)
		if err != nil {
			return nil, err
		}
		for _, o := range outs {
			note, frag, ok := strings.Cut(o.Target, "#")
			if !ok || index.IsPlaceholder(o.Target) {
				continue
			}
			frag = strings.TrimSpace(strings.TrimSuffix(frag, `\`))
			if i := strings.LastIndexByte(frag, '#'); i >= 0 {
				frag = strings.TrimSpace(frag[i+1:]) // [[note#Heading#Subheading]]
			}
			if frag == "" || strings.HasPrefix(frag, "^") {
				continue
			}
			dest := o.TargetPath
			if strings.TrimSpace(note) == "" {
				dest = n.Path
			}
			if dest == "" || !l.sees(dest) {
				continue
			}
			t := load(dest)
			if t == nil || hasAnchor(t.content, t.headings, frag) {
				continue
			}
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     n.Path,
				Rule:     "broken-anchor",
				Message:  fmt.Sprintf("wikilink %q: %s has no heading %q", o.Target, dest, frag),
				FixHint:  "point the link at an existing heading (memory_get_outline lists them; an ID such as ADR-010 is enough) or drop the #part",
			})
		}
	}
	return issues, nil
}

// sees says whether whoever asks may read the project of the note at path.
func (l *Linter) sees(path string) bool {
	project, _, _ := strings.Cut(path, "/")
	return l.visible == nil || l.visible(project)
}

func hasAnchor(content []byte, hs []parser.Heading, frag string) bool {
	if resolved, _ := parser.ResolveHeading(content, frag); resolved != "" {
		return true
	}
	for _, h := range hs {
		if h.ID == frag || h.ID == strings.ToLower(frag) {
			return true
		}
	}
	return false
}

// ---- orphan-note ----

// orphanExcludedBase lists filenames that are index-like and legitimately
// have no incoming link. The exclusion is filename-based (not path-based) so
// it applies at any nesting level (e.g. `gosidian/skills/README.md`).
var orphanExcludedBase = map[string]struct{}{
	"README.md": {},
	"hot.md":    {},
	"log.md":    {},
	"CLAUDE.md": {},
}

// orphanExcludedDirs lists vault sub-paths whose notes are documentation
// index-like and never required to be linked. Matched as a prefix against
// the path segment after the project.
var orphanExcludedDirs = []string{
	"/docs/",
}

func isOrphanExempt(path string) bool {
	idx := strings.LastIndex(path, "/")
	base := path
	if idx >= 0 {
		base = path[idx+1:]
	}
	if _, ok := orphanExcludedBase[base]; ok {
		return true
	}
	for _, dir := range orphanExcludedDirs {
		if strings.Contains(path, dir) {
			return true
		}
	}
	return false
}

func checkOrphanNote(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, n := range notes {
		if isOrphanExempt(n.Path) {
			continue
		}
		bl, err := l.index.Backlinks(n.Path, l.view())
		if err != nil {
			return nil, err
		}
		outs, err := l.outlinks(n.Path)
		if err != nil {
			return nil, err
		}
		if len(bl) == 0 && len(outs) == 0 {
			issues = append(issues, Issue{
				Severity: SeverityInfo,
				File:     n.Path,
				Rule:     "orphan-note",
				Message:  "note has no backlinks and no outlinks — unreachable from the vault graph",
				FixHint:  "link from a relevant note (e.g. the project README) or archive if obsolete",
			})
		}
	}
	return issues, nil
}

// ---- frontmatter-missing ----

func checkFrontmatterMissing(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, n := range notes {
		raw := rawFrontmatter(n)
		if strings.TrimSpace(raw) != "" {
			continue
		}
		issues = append(issues, Issue{
			Severity: SeverityError,
			File:     n.Path,
			Rule:     "frontmatter-missing",
			Message:  "note has no YAML frontmatter block",
			FixHint:  "add a --- / --- block with at least title and tags",
		})
	}
	return issues, nil
}

// ---- frontmatter-invalid-yaml ----

// checkFrontmatterInvalidYAML reports a frontmatter that is not valid YAML
// (IMP-138), which the index then reads with the old line reader: usually a
// value holding ": ", a [[wikilink]] or a {{placeholder}} left unquoted. It
// also reports a value YAML cuts at a " #" comment, which the line reader
// used to keep whole.
func checkFrontmatterInvalidYAML(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, n := range notes {
		raw := rawFrontmatter(n)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if yerr := frontmatter.YAMLError(raw); yerr != nil {
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     n.Path,
				Rule:     "frontmatter-invalid-yaml",
				Message:  "frontmatter is not valid YAML: " + yerr.Error(),
				FixHint:  `quote the value that holds ": ", a [[wikilink]] or a {{placeholder}}, e.g. title: "Plan: one"`,
			})
			continue
		}
		for _, cut := range parser.CutByComment(raw) {
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     n.Path,
				Rule:     "frontmatter-invalid-yaml",
				Message:  "a value is cut at a ' #', which YAML reads as a comment: " + cut,
				FixHint:  `quote the value when the # belongs to it, e.g. title: "Alert #3"`,
			})
		}
	}
	return issues, nil
}

// ---- frontmatter-tag-unknown ----

// knownTagPrefixes are the tag namespaces allowed by the closed vocabulary.
// A tag either matches a prefix exactly (e.g. "pinned") or starts with
// "<prefix>:" and has a value from the corresponding set.
var knownBareTags = map[string]struct{}{
	"pinned": {},
}

var knownTagValues = map[string]map[string]struct{}{
	"type": {
		"memory":  {},
		"agent":   {},
		"plan":    {},
		"skill":   {},
		"doc":     {},
		"index":   {},
		"handoff": {},
		"insight": {},
		"image":   {},
		"table":   {},
		// The teams of agents and their tasks (IMP-195), the profiles of
		// their roles (IMP-233).
		"team":    {},
		"task":    {},
		"profile": {},
	},
	"status": {
		"draft":       {},
		"in-progress": {},
		"done":        {},
		"archived":    {},
		// The lifecycle of a handoff, written by the server itself on
		// create, claim and complete (BUG-093).
		"pending":  {},
		"claimed":  {},
		"rejected": {},
		"snapshot": {},
	},
}

// knownOpenNamespaces are namespaces whose value set is open by contract —
// the directives define `topic:<area>` as free-form, so any well-formed
// value is accepted. type: and status: stay closed: they are lifecycle
// vocabularies the tooling itself depends on.
var knownOpenNamespaces = map[string]struct{}{
	"topic": {},
}

// MaxProjectVocabEntries caps the per-project vocabulary declared in
// memory/conventions.md — entries beyond the cap are ignored, so a runaway
// declaration cannot void the closed vocabulary (IMP-075).
const MaxProjectVocabEntries = 64

// ProjectVocabularyNote returns the vault-relative path of the note whose
// frontmatter `tag_vocabulary:` field declares a project's extra tag
// vocabulary.
func ProjectVocabularyNote(project string) string {
	return project + "/memory/conventions.md"
}

// ValidVocabularyEntries filters raw tag_vocabulary entries down to the
// well-formed ones — bare tag, "ns:value", or "ns:*" namespace wildcard —
// trimmed and capped at MaxProjectVocabEntries. Shared by the lint rule
// and the bootstrap surfacing so both report the same effective vocabulary.
func ValidVocabularyEntries(entries []string) []string {
	if len(entries) == 0 {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		e = trimTag(e)
		if !validExtraTag(e) {
			continue
		}
		out = append(out, e)
		if len(out) == MaxProjectVocabEntries {
			break
		}
	}
	return out
}

// tagVocab is an extra vocabulary resolved for a single rule run: exact
// entries plus wildcard namespaces ("ns:*"). The zero value (nil maps) is
// a valid empty vocabulary.
type tagVocab struct {
	exact      map[string]struct{}
	namespaces map[string]struct{}
}

// newTagVocab indexes pre-validated entries into a tagVocab.
func newTagVocab(entries []string) tagVocab {
	v := tagVocab{
		exact:      make(map[string]struct{}, len(entries)),
		namespaces: make(map[string]struct{}),
	}
	for _, e := range entries {
		if ns, ok := wildcardNamespace(e); ok {
			v.namespaces[ns] = struct{}{}
			continue
		}
		v.exact[e] = struct{}{}
	}
	return v
}

// wildcardNamespace reports whether entry is a namespace wildcard
// ("ns:*") and returns the namespace.
func wildcardNamespace(entry string) (string, bool) {
	if strings.HasSuffix(entry, ":*") && len(entry) > 2 {
		return entry[:len(entry)-2], true
	}
	return "", false
}

// validTagValue reports whether a namespaced tag's value part is
// well-formed: non-empty, no whitespace, no further colon. Open and
// wildcard namespaces accept any value passing this check.
func validTagValue(v string) bool {
	return v != "" && !strings.ContainsAny(v, ": \t\n")
}

// projectVocab resolves the per-project extra vocabulary declared in
// memory/conventions.md frontmatter (`tag_vocabulary:`). Empty unless the
// linter was armed via WithProjectTagVocabulary — the declaration is
// inert otherwise. notes is the project note list the rule already
// loaded, so this costs no extra I/O.
func (l *Linter) projectVocab(project string, notes []projectNote) tagVocab {
	if !l.projectVocabEnabled {
		return tagVocab{}
	}
	target := ProjectVocabularyNote(project)
	for _, n := range notes {
		if n.Path != target {
			continue
		}
		entries := n.fm.List("tag_vocabulary")
		return newTagVocab(ValidVocabularyEntries(entries))
	}
	return tagVocab{}
}

// isKnownTag reports whether tag is part of the closed vocabulary. The
// project name itself is always considered valid (each project tags its
// own notes with its top-level folder name). When the linter has been
// extended via WithExtraAllowedTags (e.g. from
// .gosidian/config.toml [lint.frontmatter_tag_vocabulary]) or via a
// per-project vocabulary (extra), those entries are also accepted in
// addition to the built-in vocabulary.
func (l *Linter) isKnownTag(tag, project string, extra tagVocab) bool {
	if tag == project {
		return true
	}
	if _, ok := knownBareTags[tag]; ok {
		return true
	}
	if _, ok := l.extraAllowedTags[tag]; ok {
		return true
	}
	if _, ok := extra.exact[tag]; ok {
		return true
	}
	i := strings.IndexByte(tag, ':')
	if i <= 0 {
		return false
	}
	ns, val := tag[:i], tag[i+1:]
	if !validTagValue(val) {
		return false
	}
	if _, ok := knownOpenNamespaces[ns]; ok {
		return true
	}
	if _, ok := l.extraAllowedNamespaces[ns]; ok {
		return true
	}
	if _, ok := extra.namespaces[ns]; ok {
		return true
	}
	if vals, ok := knownTagValues[ns]; ok {
		if _, ok := vals[val]; ok {
			return true
		}
	}
	return false
}

// trimTag strips surrounding whitespace from a vocabulary entry. Used for
// extra_allowed entries from TOML where YAML/TOML round-trips can leave
// stray spaces.
func trimTag(s string) string {
	return strings.TrimSpace(s)
}

// validExtraTag reports whether s is a well-formed entry for the extra
// vocabulary. A valid entry is either a non-empty bare token (no ':') or
// a "<namespace>:<value>" pair where both halves are non-empty. Malformed
// entries (empty, leading/trailing colon, internal whitespace) are
// rejected so they can be skipped silently at load time without crashing
// the lint or producing surprising matches.
func validExtraTag(s string) bool {
	if s == "" {
		return false
	}
	if strings.ContainsAny(s, " \t\n") {
		return false
	}
	i := strings.IndexByte(s, ':')
	if i < 0 {
		return true
	}
	ns := s[:i]
	val := s[i+1:]
	return ns != "" && val != "" && !strings.Contains(val, ":")
}

func checkFrontmatterTagUnknown(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	extra := l.projectVocab(project, notes)
	fixHint := fmt.Sprintf(
		"use type:/topic:/status: namespaces, or declare the tag in %s frontmatter tag_vocabulary (exact or ns:* — needs the project's use_tag_vocabulary flag)",
		ProjectVocabularyNote(project))
	var issues []Issue
	for _, n := range notes {
		raw := rawFrontmatter(n)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		fm := n.fm.Fields()
		tags, ok := fm["tags"].([]string)
		if !ok {
			continue
		}
		for _, tag := range tags {
			if l.isKnownTag(tag, project, extra) || index.IsPlaceholder(tag) {
				continue
			}
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     n.Path,
				Rule:     "frontmatter-tag-unknown",
				Message:  fmt.Sprintf("tag %q is outside the closed vocabulary", tag),
				FixHint:  fixHint,
			})
		}
	}
	return issues, nil
}

// ---- field-tag-mismatch ----

// checkFieldTagMismatch reports a note whose namespaced tag says one value
// and whose field of that name says another (IMP-210): queries read the
// field when there is one and the tag only when there is not, so a tag left
// behind by a change of the field misleads whoever reads the tags. Checked:
// status on every note, and on the rows of a database every select and
// multi-select field of its schema. Other namespaces are left alone: a
// database note's type: database and its type:index tag mean different
// things by convention.
func checkFieldTagMismatch(_ context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	schemas, _, err := dbschema.ForProject(l.index, l.vault, project)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, n := range notes {
		raw := rawFrontmatter(n)
		if strings.TrimSpace(raw) == "" {
			continue
		}
		fm := n.fm.Fields()
		tags, ok := fm["tags"].([]string)
		if !ok {
			continue
		}
		checked := map[string]bool{"status": true}
		for _, s := range schemas {
			if !s.IsRow(n.Path, raw) {
				continue
			}
			for _, f := range s.Fields {
				if f.Type == "select" || f.Type == "multi-select" {
					checked[f.Name] = true
				}
			}
		}
		for _, tag := range tags {
			ns, val, ok := strings.Cut(tag, ":")
			if !ok || val == "" || !checked[ns] {
				continue
			}
			var have []string
			switch v := fm[ns].(type) {
			case string:
				have = []string{v}
			case []string:
				have = v
			}
			if len(have) == 0 || slices.ContainsFunc(have, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), val) }) {
				continue
			}
			issues = append(issues, Issue{
				Severity: SeverityWarning,
				File:     n.Path,
				Rule:     "field-tag-mismatch",
				Message:  fmt.Sprintf("tag %q disagrees with the field %s: %s", tag, ns, strings.Join(have, ", ")),
				FixHint:  "queries read the field: make the tag match it with memory_edit, or drop the tag",
			})
		}
	}
	return issues, nil
}

// ---- status-incoherent ----

func checkStatusIncoherent(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	hotPath := project + "/hot.md"
	hotBody, err := l.vault.Load(hotPath)
	var hot string
	if err == nil {
		hot = string(hotBody.Content)
	}
	// If there is no hot.md, we emit a single info issue at project level —
	// but status-incoherent is Warning, and absence of hot.md itself is a
	// separate project-health concern; skip silently here.
	if hot == "" {
		return nil, nil
	}

	// The notes hot.md links to, resolved by the index as broken-wikilink and
	// the backlinks resolve them: [[basename]], [[plans/basename]] and the
	// vault path all count. A substring match on the vault path only missed
	// the bare form the templates use (BUG-080).
	outs, err := l.outlinks(hotPath)
	if err != nil {
		return nil, err
	}
	linked := make(map[string]bool, len(outs))
	for _, o := range outs {
		if o.TargetPath != "" {
			linked[o.TargetPath] = true
		}
	}

	// The in-progress plans, read as memory_query reads them: the type and
	// status fields, or the type:/status: tags of a note without the field
	// (the vault states status more often as a tag), case ignored.
	plans, _, err := l.index.Query(index.QueryOptions{
		Projects: []string{project},
		Where: []index.FieldCond{
			{Field: "type", Op: "eq", Values: []string{"plan"}},
			{Field: "status", Op: "eq", Values: []string{"in-progress"}},
		},
		Sort:  "path",
		Limit: maxInProgressPlans,
	})
	if err != nil {
		return nil, err
	}
	// A plan listed by a ```view block of hot.md counts too (IMP-127): the
	// Active plans section is often a view on the plans folder, and its rows
	// exist only once the view is computed.
	// An embed counts as well (BUG-095): ![[myproject/plans#Active]]
	// brings a view of the plans database into hot.md.
	if len(views.FindBlocks(hotBody.Content)) > 0 || len(views.EmbedOffsets(hotBody.Content)) > 0 {
		inProject := func(o index.QueryOptions) ([]index.QueryHit, int, error) {
			o.Projects, o.View = []string{project}, l.view()
			return l.index.Query(o)
		}
		load := func(p string) ([]byte, bool) {
			if !strings.HasPrefix(p, project+"/") {
				return nil, false
			}
			n, err := l.vault.Load(p)
			if err != nil {
				return nil, false
			}
			return n.Content, true
		}
		c := views.Context{This: views.ThisOf(hotPath, hotBody.Content), Resolve: l.resolve, Load: load}
		rendered, _ := views.RenderNote(hotBody.Content, true, c, inProject)
		hot = string(rendered)
	}
	var issues []Issue
	for _, p := range plans {
		// A wikilink to the plan, or its path in the text.
		if linked[p.Path] || strings.Contains(hot, p.Path) || strings.Contains(hot, strings.TrimSuffix(p.Path, ".md")) {
			continue
		}
		// Hint the bare name only when it reaches this plan: another note
		// can answer it first (a title, or the same basename elsewhere).
		link := basenameNoExt(p.Path)
		if l.resolve(hotPath, link) != p.Path {
			link = strings.TrimSuffix(p.Path, filepath.Ext(p.Path))
		}
		issues = append(issues, Issue{
			Severity: SeverityWarning,
			File:     p.Path,
			Rule:     "status-incoherent",
			Message:  fmt.Sprintf("plan has status:in-progress but is not referenced in %s Active plans section", hotPath),
			FixHint:  fmt.Sprintf("add [[%s]] (or any wikilink that resolves to this plan) under ## Active plans in %s, or move the plan to status:draft/done", link, hotPath),
		})
	}
	return issues, nil
}

// maxInProgressPlans bounds the plans status-incoherent reads per project,
// far above any real project.
const maxInProgressPlans = 10000

// ---- unlinked-mentions (optional) ----

// minMentionLen is the shortest note title/basename considered a mention
// candidate. Short labels ("a", "ok", project acronyms) match too much prose
// and drown the signal, so they are skipped. 4 runes is a pragmatic floor.
const minMentionLen = 4

// wikilinkBlockRe blanks out existing [[wikilinks]] so their inner text is not
// re-flagged as an unlinked mention of some other note.
var wikilinkBlockRe = regexp.MustCompile(`\[\[[^\]]*\]\]`)

// mentionCandidate is a note plus a precompiled word-boundary matcher for one
// of its labels (title or basename). Compiled once, scanned against every note.
type mentionCandidate struct {
	path  string
	label string
	re    *regexp.Regexp
}

// checkUnlinkedMentions flags notes whose prose names another note's title or
// basename without linking to it — the "unlinked mentions" of Obsidian, adapted
// to an explicit-wikilink vault. Advisory (Info) and opt-in: it is not in the
// default rule set. False-positive guards: frontmatter, fenced/inline code and
// existing wikilinks are stripped before scanning; labels under minMentionLen
// runes are ignored; a note already linking the target is skipped for that
// target; at most one issue per (source, target) pair. And, from IMP-121 (159
// issues on a 57-note project, a third of them noise):
//   - index notes (type: index — README, hot.md, log.md) are not scanned: a
//     log or an index names pages by design;
//   - a label two or more notes share (README) is no mention: no link to
//     propose can be the right one;
//   - a database's template is neither scanned nor a target: "improvement"
//     in prose does not mean the row template.
func checkUnlinkedMentions(ctx context.Context, l *Linter, project string) ([]Issue, error) {
	notes, err := l.notesInProject(project)
	if err != nil {
		return nil, err
	}
	schemas, _, err := dbschema.ForProject(l.index, l.vault, project)
	if err != nil {
		return nil, err
	}
	templates := map[string]bool{}
	for _, sc := range schemas {
		if sc.Template != "" {
			templates[sc.Template] = true
		}
	}

	// Each note's labels (title + basename), once per note, and how many
	// notes carry each of them.
	type labelled struct {
		path   string
		labels []string
	}
	var withLabels []labelled
	owners := map[string]int{}
	for _, n := range notes {
		if templates[n.Path] {
			continue
		}
		seen := map[string]struct{}{}
		var labels []string
		for _, label := range []string{n.Title, basenameNoExt(n.Path)} {
			label = strings.TrimSpace(label)
			if len([]rune(label)) < minMentionLen {
				continue
			}
			key := strings.ToLower(label)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			labels = append(labels, label)
			owners[key]++
		}
		withLabels = append(withLabels, labelled{path: n.Path, labels: labels})
	}

	// Build mention candidates from the labels only one note carries.
	var cands []mentionCandidate
	for _, wl := range withLabels {
		for _, label := range wl.labels {
			if owners[strings.ToLower(label)] > 1 {
				continue
			}
			re, rerr := regexp.Compile(`(?i)\b` + regexp.QuoteMeta(label) + `\b`)
			if rerr != nil {
				continue
			}
			cands = append(cands, mentionCandidate{path: wl.path, label: label, re: re})
		}
	}

	var issues []Issue
	for _, n := range notes {
		if templates[n.Path] || n.is("index") || indexTagged(n.fm) {
			continue
		}
		// Resolve the set of note paths this note already links to.
		outs, err := l.outlinks(n.Path)
		if err != nil {
			return nil, err
		}
		linked := make(map[string]struct{}, len(outs))
		for _, o := range outs {
			if o.TargetPath != "" {
				linked[o.TargetPath] = struct{}{}
			}
		}

		prose := mentionProse(n.Content)
		emitted := map[string]struct{}{}
		for _, c := range cands {
			if c.path == n.Path {
				continue // a note mentioning itself is not a missing link
			}
			if _, ok := linked[c.path]; ok {
				continue // already linked → not "unlinked"
			}
			if _, done := emitted[c.path]; done {
				continue // one issue per (source, target) pair
			}
			if !c.re.MatchString(prose) {
				continue
			}
			emitted[c.path] = struct{}{}
			issues = append(issues, Issue{
				Severity: SeverityInfo,
				File:     n.Path,
				Rule:     "unlinked-mentions",
				Message:  fmt.Sprintf("mentions %q (note %s) without a wikilink", c.label, c.path),
				FixHint:  fmt.Sprintf("consider linking the first mention as [[%s]]", strings.TrimSuffix(c.path, ".md")),
			})
		}
	}
	return issues, nil
}

// mentionProse returns the scannable prose of a note: frontmatter, fenced/inline
// code and existing wikilinks removed, so mention matching sees only free text.
func mentionProse(content []byte) string {
	// Without the frontmatter: a note's own `title:` would match itself.
	src := parser.BodyAfterFrontmatter(content)
	src = parser.StripCode(src)
	return wikilinkBlockRe.ReplaceAllString(src, " ")
}

// basenameNoExt returns the file name without directory or extension.
func basenameNoExt(path string) string {
	base := path
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	if idx := strings.LastIndex(base, "."); idx > 0 {
		base = base[:idx]
	}
	return base
}

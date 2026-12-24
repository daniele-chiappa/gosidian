package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"path"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/gosidian/gosidian/internal/frontmatter"
	"github.com/gosidian/gosidian/internal/jobs"
	"github.com/gosidian/gosidian/internal/parser"
	"github.com/gosidian/gosidian/internal/vault"
)

// Env is what a node sees while it runs.
type Env struct {
	Run     jobs.Run
	Node    *Node
	Project string
	// Scope is what its expressions read: trigger, run, the outputs of
	// the nodes before it (and item, index inside an each).
	Scope  map[string]any
	Engine *Engine
	Log    *slog.Logger
	// tokens are the LLM tokens the run used before this node.
	tokens int
}

// LLMTokensLeft is what the run may still spend on language models under
// [pipelines] max_llm_tokens; capped is false when there is no cap.
func (env *Env) LLMTokensLeft() (left int, capped bool) {
	if env.Engine == nil || env.Engine.cfg.MaxLLMTokens <= 0 {
		return 0, false
	}
	return max(env.Engine.cfg.MaxLLMTokens-env.tokens, 0), true
}

// Type is a kind of node: it gets its settings with the expressions
// resolved, and returns its output, a JSON value.
type Type interface {
	Run(ctx context.Context, env *Env, with map[string]any) (any, error)
}

// TypeFunc is a Type as a function.
type TypeFunc func(ctx context.Context, env *Env, with map[string]any) (any, error)

// Run calls f.
func (f TypeFunc) Run(ctx context.Context, env *Env, with map[string]any) (any, error) {
	return f(ctx, env, with)
}

// Registry holds the node types.
type Registry struct {
	types map[string]Type
	ext   Extension
}

// Extension adds node types the registry looks up by name: the plugins'
// (IMP-168), which come and go while the server runs.
type Extension interface {
	Known(use string) bool
	Type(use string) (Type, bool)
}

// Extend adds the node types of x, after the base ones. Call it before
// the engine runs.
func (r *Registry) Extend(x Extension) { r.ext = x }

// NewRegistry is a registry with the base node types.
func NewRegistry() *Registry {
	r := &Registry{types: map[string]Type{}}
	r.Register("note.read", TypeFunc(noteRead))
	r.Register("note.write", TypeFunc(noteWrite))
	r.Register("note.list", TypeFunc(noteList))
	r.Register("note.sections", TypeFunc(noteSections))
	r.Register("note.mark", TypeFunc(noteMark))
	r.Register("wait.call", TypeFunc(waitCall))
	r.Register("pipeline.run", TypeFunc(pipelineRun))
	r.Register(TypeChoice, TypeFunc(runChoice))
	r.Register("starlark", TypeFunc(runStarlark))
	r.Register("http.request", TypeFunc(httpRequest))
	r.Register("llm.chat", TypeFunc(llmChat))
	r.Register("llm.describe", TypeFunc(llmDescribe))
	r.Register("llm.describe_media", TypeFunc(llmDescribeMedia))
	r.Register("in.list", TypeFunc(inList))
	r.Register("in.move", TypeFunc(inMove))
	r.Register("in.import", TypeFunc(inImport))
	r.Register("vault.commit", TypeFunc(vaultCommit))
	r.Register("task.context", TypeFunc(taskContext))
	r.Register("task.update", TypeFunc(taskUpdate))
	r.Register("task.complete", TypeFunc(taskComplete))
	r.Register("task.run", TypeFunc(taskRun))
	r.Register("task.gate", TypeFunc(taskGate))
	r.Register("task.verdict", TypeFunc(taskVerdict))
	r.Register("task.pr", TypeFunc(taskPR))
	r.Register("task.plan", TypeFunc(taskPlan))
	r.Register("discussion.reply", TypeFunc(discussionReply))
	return r
}

// Register adds or replaces a node type.
func (r *Registry) Register(name string, t Type) { r.types[name] = t }

// Known says whether a node type exists.
func (r *Registry) Known(use string) bool {
	if _, ok := r.types[use]; ok {
		return true
	}
	return r.ext != nil && r.ext.Known(use)
}

// Why says why use is no node type, when an extension knows (a plugin
// whose manifest is not accepted yet).
func (r *Registry) Why(use string) string {
	if h, ok := r.ext.(interface{ Why(use string) string }); ok {
		return h.Why(use)
	}
	return ""
}

// Names lists the base node types.
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.types))
	for n := range r.types {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (r *Registry) get(use string) (Type, bool) {
	if t, ok := r.types[use]; ok {
		return t, true
	}
	if r.ext != nil {
		return r.ext.Type(use)
	}
	return nil, false
}

// WaitFor is returned by a node that suspends the run until a call
// resumes it (wait.call), or Until passes.
type WaitFor struct{ Until time.Time }

func (WaitFor) Error() string { return "waiting" }

// FailedWith is returned by a node that fails with an output the nodes
// after it read (with on_error: continue): pipeline.run, whose child run
// failed, gives the child's outcome.
type FailedWith struct {
	Output any
	Err    error
}

func (f FailedWith) Error() string { return f.Err.Error() }
func (f FailedWith) Unwrap() error { return f.Err }

// RetryAfter is returned by a node that knows when to try again (a
// service answering 429 or 503).
type RetryAfter struct {
	After time.Duration
	Err   error
}

func (r RetryAfter) Error() string { return r.Err.Error() }
func (r RetryAfter) Unwrap() error { return r.Err }

// Hold is returned by a node that could not work for something outside
// it and its settings: its plugin is away or serves a manifest nobody
// accepted yet, the provider or the subscription behind it reached a
// limit. In a task's run the step goes back to the queue in the same
// attempt and tries again, each time later (up to [agents] hold_max), or
// at Until when that is sooner; elsewhere it is the failure Err says.
type Hold struct {
	// Until is when what holds it ends, when the node knows.
	Until time.Time
	Err   error
}

func (h Hold) Error() string { return h.Err.Error() }
func (h Hold) Unwrap() error { return h.Err }

// holdDelay is how long a step held n times before waits now: a minute,
// then twice as long each time, at most max.
func holdDelay(n int, max time.Duration) time.Duration {
	if max <= 0 {
		max = time.Hour
	}
	d := time.Minute
	for i := 0; i < n && d < max; i++ {
		d *= 2
	}
	return min(d, max)
}

// --- settings ---

func str(with map[string]any, key string) string {
	if v, ok := with[key]; ok && v != nil {
		return render(v)
	}
	return ""
}

func required(with map[string]any, key string) (string, error) {
	v := strings.TrimSpace(str(with, key))
	if v == "" {
		return "", fmt.Errorf("with.%s is required", key)
	}
	return v, nil
}

func number(with map[string]any, key string, def float64) float64 {
	switch t := with[key].(type) {
	case float64:
		return t
	case int:
		return float64(t)
	}
	return def
}

// projectPath resolves a path a node names: inside the run's project. A
// path that does not start with the project is relative to it.
func (env *Env) projectPath(p string) (string, error) { return projectRel(env.Project, p) }

// inFile is the vault path of f when f is a file of the project's IN folder
// (its vault path, or "IN/…"), "" otherwise. A file of the IN folder is no
// note and no attachment: a wikilink to it would never resolve, so a note
// names it as text, in in_file (ADR-035 addendum, BUG-121).
func (env *Env) inFile(f string) string {
	f = strings.Trim(strings.TrimSpace(f), "/")
	root := vault.INRoot(env.Project)
	switch {
	case strings.HasPrefix(f, root+"/"):
		return f
	case strings.HasPrefix(f, vault.INFolder+"/"):
		return env.Project + "/" + f
	}
	return ""
}

// projectRel is p as a vault path inside project: a path that does not
// start with the project is relative to it.
func projectRel(project, p string) (string, error) {
	p = strings.TrimSpace(strings.TrimPrefix(p, "/"))
	if p == "" {
		return "", errors.New("an empty path")
	}
	if !strings.HasPrefix(p, project+"/") {
		p = project + "/" + p
	}
	clean := path.Clean(p)
	if clean != p || strings.Contains(p, "..") {
		return "", fmt.Errorf("path %q: it must be a plain path inside the project", p)
	}
	return clean, nil
}

// ReadAttachment reads an attachment the node names, inside the run's
// project.
func (env *Env) ReadAttachment(p string) (string, []byte, error) {
	rel, err := env.projectPath(p)
	if err != nil {
		return "", nil, err
	}
	data, err := env.Engine.host.ReadAttachment(env.Project, rel)
	return rel, data, err
}

// StoreAttachment stores a file a node made as an attachment of the run's
// project, as the pipeline; it starts no ingest pipeline. name gives the
// extension. It returns the attachment's vault path.
func (env *Env) StoreAttachment(name string, data []byte) (string, error) {
	return env.Engine.host.StoreAttachment(env.Project, name, data, Actor(env.Run.Ref))
}

// --- note.read, note.write ---

// NoteData is a note as note.read returns it.
type NoteData struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	// Frontmatter is, as the host reads it, every value as its text
	// (parser.ParseFrontmatterFields), what the nodes that look at image
	// notes compare; note.read gives it with its types instead
	// (typedFrontmatter, IMP-198).
	Frontmatter map[string]any `json:"frontmatter,omitempty"`
	Body        string         `json:"body"`
	ETag        string         `json:"etag"`
	// Raw is the note as stored, for the nodes that change a few of its
	// keys and leave the rest as written.
	Raw []byte `json:"-"`
	// Media counts the images of the body put as text (media: inline).
	Media *MediaStats `json:"media,omitempty"`
}

func noteRead(_ context.Context, env *Env, with map[string]any) (any, error) {
	p, err := required(with, "path")
	if err != nil {
		return nil, err
	}
	rel, err := env.projectPath(p)
	if err != nil {
		return nil, err
	}
	media := str(with, "media")
	if media != "" && media != "keep" && media != "inline" {
		return nil, fmt.Errorf("with.media %q: keep or inline", media)
	}
	note, err := readNoteAt(env, rel, with)
	if err != nil {
		return note, err
	}
	note.Frontmatter = typedFrontmatter(note)
	if media != "inline" {
		return note, nil
	}
	// The body with its images as text, from their image notes (IMP-170).
	reader, ok := env.Engine.host.(NoteReader)
	if !ok {
		return nil, errors.New("this server does not read the image notes of a note: media: keep")
	}
	words, err := mediaWords(with)
	if err != nil {
		return nil, err
	}
	body, st, err := InlineNoteMedia(reader, env.Project, note.Path, note.Body, words, int(number(with, "inline_max_side", DefaultInlineMaxSide)))
	if err != nil {
		return nil, err
	}
	note.Body, note.Media = body, &st
	return note, nil
}

// VersionReader is a host that reads a note as a version holds it (IMP-201).
type VersionReader interface {
	// ReadNoteAt reads the note as at holds it: a tag of its history, or
	// "valid", its valid version, which is the note as it is when it has
	// none. The etag is no etag to write the note with.
	ReadNoteAt(project, path, at string) (NoteData, error)
}

// readNoteAt reads the note a node asks for: as it is, the draft, unless
// with.at says a version. A node that reads and writes back must not get
// another text than the note's without asking.
func readNoteAt(env *Env, rel string, with map[string]any) (NoteData, error) {
	at := str(with, "at")
	if at == "" {
		return env.Engine.host.ReadNote(env.Project, rel)
	}
	reader, ok := env.Engine.host.(VersionReader)
	if !ok {
		return NoteData{}, errors.New("this server does not read the versions of a note: without with.at")
	}
	return reader.ReadNoteAt(env.Project, rel, at)
}

// typedFrontmatter is the frontmatter of a note the host read, with the
// types YAML gives its values (parser.TypedFrontmatter, IMP-198): what a
// pipeline reads with note.read and note.list, so that a number, a bool
// or a map comes back as note.write wrote it. Without the note as stored,
// the host's.
func typedFrontmatter(note NoteData) map[string]any {
	if note.Raw == nil {
		return note.Frontmatter
	}
	fm := parser.TypedFrontmatter(parser.FrontmatterRawForPath(note.Path, note.Raw))
	if len(fm) == 0 {
		return nil
	}
	return fm
}

// WriteMode is how note.write treats an existing note.
type WriteMode string

const (
	WriteUpsert  WriteMode = "upsert"
	WriteCreate  WriteMode = "create"
	WriteReplace WriteMode = "replace"
	// WriteAppend adds the body after the note's, and merges the
	// frontmatter into its own: a turn of a conversation (IMP-191).
	WriteAppend WriteMode = "append"
)

// NoteUpdater is a host that writes a note from what it holds, as one
// change: build gets the note's content, nil when there is none, while no
// other write of the note can come in between. note.write's append and
// frontmatter_merge need it.
type NoteUpdater interface {
	UpdateNote(project, path string, build func(existing []byte) ([]byte, error), actor string) (WriteResult, error)
}

// WriteSyncer is a host whose writes during a step reach the disk together
// at its end (the vault's durability batch, IMP-185): Step calls SyncWrites
// before the step counts as done, so a step that ended has its notes and
// files on disk, and one a power loss cut short runs again.
type WriteSyncer interface {
	SyncWrites() error
}

// WriteResult is note.write's output.
type WriteResult struct {
	Path    string `json:"path"`
	ETag    string `json:"etag"`
	Created bool   `json:"created"`
}

func noteWrite(_ context.Context, env *Env, with map[string]any) (any, error) {
	p, err := required(with, "path")
	if err != nil {
		return nil, err
	}
	rel, err := env.projectPath(p)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(rel, ".md") {
		rel += ".md"
	}
	mode := WriteMode(str(with, "mode"))
	switch mode {
	case "":
		mode = WriteUpsert
	case WriteUpsert, WriteCreate, WriteReplace, WriteAppend:
	default:
		return nil, fmt.Errorf("with.mode %q: upsert, create, replace or append", mode)
	}
	merge, _ := with["frontmatter_merge"].(bool)
	if merge && mode == WriteCreate {
		return nil, errors.New("with.frontmatter_merge: a note that create writes has no frontmatter to merge into")
	}
	given := map[string]any{} // the keys the node sets
	if m, ok := with["frontmatter"].(map[string]any); ok {
		for k, v := range m {
			given[k] = v
		}
	}
	if t := str(with, "title"); t != "" {
		given["title"] = t
	}
	// Where the note comes from (ADR-035): the pipeline, the run and, for
	// a document that arrived, the document.
	prov := map[string]any{
		"pipeline":     "[[" + strings.TrimSuffix(env.Run.Ref, ".md") + "]]",
		"pipeline_run": env.Run.ID,
	}
	if src, _ := env.Scope["trigger"].(map[string]any); src != nil {
		if f, _ := src["file"].(string); f != "" {
			if in := env.inFile(f); in != "" {
				prov["in_file"] = in
			} else {
				prov["source"] = "[[" + f + "]]"
			}
		}
	}
	fm := map[string]any{}
	for _, m := range []map[string]any{given, prov} {
		for k, v := range m {
			fm[k] = v
		}
	}
	if mode != WriteAppend && !merge {
		content, err := withFrontmatter(fm, str(with, "body"))
		if err != nil {
			return nil, err
		}
		return env.Engine.host.WriteNote(env.Project, rel, content, mode, Actor(env.Run.Ref))
	}
	up, ok := env.Engine.host.(NoteUpdater)
	if !ok {
		return nil, errors.New("this server does not merge into a note: write it whole")
	}
	body, hasBody := with["body"].(string)
	return up.UpdateNote(env.Project, rel, func(existing []byte) ([]byte, error) {
		if existing == nil {
			if mode == WriteReplace {
				return nil, ErrNoNote
			}
			return withFrontmatter(mergeFrontmatter(map[string]any{}, fm), body)
		}
		old := map[string]any{}
		if raw := parser.ExtractFrontmatterRaw(existing); raw != "" {
			if err := yaml.Unmarshal([]byte(raw), &old); err != nil {
				return nil, fmt.Errorf("the note's frontmatter: %w", err)
			}
			if old == nil {
				old = map[string]any{}
			}
		}
		oldBody := parser.BodyAfterFrontmatter(existing)
		newBody := oldBody
		switch {
		case mode == WriteAppend:
			if strings.TrimSpace(body) != "" {
				newBody = strings.TrimRight(oldBody, "\n") + "\n\n" + strings.TrimLeft(body, "\n")
			}
		case hasBody:
			newBody = body
		}
		// A note that is there keeps its frontmatter as written (a date
		// stays a date, the order and the quoting stay): only the keys the
		// node sets change, line by line. The provenance goes only on a
		// note a pipeline made, one that names its pipeline: appending to
		// a person's diary does not make it the pipeline's. A value a line
		// cannot hold (a map) takes the frontmatter through YAML whole.
		set := map[string]any{} // a key set to null stays, to go
		for k, v := range given {
			set[k] = v
		}
		if _, made := old["pipeline"]; made {
			for k, v := range prov {
				set[k] = v
			}
		}
		head := existing[:len(existing)-len(oldBody)]
		content := append([]byte{}, head...)
		if len(head) > 0 && head[len(head)-1] != '\n' && newBody != "" {
			// A frontmatter that ends the note: its closing --- has no
			// newline, and the body went onto its line.
			content = append(content, '\n')
		}
		content = append(content, newBody...)
		if out, ok := setKeysInPlace(content, set); ok {
			return out, nil
		}
		return withFrontmatter(mergeFrontmatter(old, set), newBody)
	}, Actor(env.Run.Ref))
}

// setKeysInPlace writes set into content's frontmatter line by line (a key
// set to null goes); false when a value is a map, or a line cannot hold
// one, for the caller to write the frontmatter whole.
func setKeysInPlace(content []byte, set map[string]any) ([]byte, bool) {
	if len(set) == 0 {
		return content, true
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var fields []frontmatter.Field
	var unset []string
	for _, k := range keys {
		switch v := set[k].(type) {
		case nil:
			unset = append(unset, k)
		case map[string]any:
			return nil, false
		default:
			fields = append(fields, frontmatter.Field{Key: k, Value: v})
		}
	}
	out, err := frontmatter.SetKeys(content, fields, unset)
	if err != nil {
		return nil, false
	}
	return out, true
}

// mergeFrontmatter merges set into fm: a key set to a map merges into the
// map fm holds, a key set to null goes, any other value replaces fm's.
func mergeFrontmatter(fm, set map[string]any) map[string]any {
	for k, v := range set {
		switch nv := v.(type) {
		case nil:
			delete(fm, k)
		case map[string]any:
			cur, ok := fm[k].(map[string]any)
			if !ok {
				cur = map[string]any{}
			}
			fm[k] = mergeFrontmatter(cur, nv)
		default:
			fm[k] = v
		}
	}
	return fm
}

// withFrontmatter is a note: the frontmatter as YAML, then the body. A
// whole number is written as one (wholeNumbers).
func withFrontmatter(fm map[string]any, body string) ([]byte, error) {
	y, err := yaml.Marshal(wholeNumbers(fm))
	if err != nil {
		return nil, fmt.Errorf("frontmatter: %w", err)
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.Write(y)
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimLeft(body, "\n"))
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	return []byte(b.String()), nil
}

// wholeNumbers is v, through its maps and lists, with every whole float64
// that fits an int64 as an int64. A number reaches note.write from JSON (a
// run's input, a step's output, a starlark int) as a float64, and yaml.v3
// writes a float64 from a million up in exponent form: an epoch second
// 1792237963 became 1.792237963e+09, which starlark's int() does not read
// back (IMP-198, the revisions of IMP-201). The maps and lists are copied:
// v may share them with the run's values.
func wholeNumbers(v any) any {
	switch t := v.(type) {
	case float64:
		if t == math.Trunc(t) && t >= -(1<<63) && t < 1<<63 {
			return int64(t)
		}
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = wholeNumbers(e)
		}
		return out
	case map[any]any:
		out := make(map[any]any, len(t))
		for k, e := range t {
			out[k] = wholeNumbers(e)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = wholeNumbers(e)
		}
		return out
	}
	return v
}

// Actor is who a pipeline writes as, in the audit.
func Actor(pipelinePath string) string { return "pipeline:" + pipelinePath }

// --- wait.call ---

func waitCall(_ context.Context, env *Env, with map[string]any) (any, error) {
	until, err := env.Engine.waitUntil(with)
	if err != nil {
		return nil, err
	}
	return nil, WaitFor{Until: until}
}

// waitUntil is when a wait of with.timeout (default DefaultWaitTime, at
// most MaxWait) starting now ends.
func (e *Engine) waitUntil(with map[string]any) (time.Time, error) {
	d := DefaultWaitTime
	if s := str(with, "timeout"); s != "" {
		v, err := time.ParseDuration(s)
		if err != nil || v <= 0 {
			return time.Time{}, fmt.Errorf("with.timeout %q is a duration (30m, 24h)", s)
		}
		d = v
	}
	if max := e.cfg.MaxWait; max > 0 && d > max {
		return time.Time{}, fmt.Errorf("with.timeout %s is beyond the longest wait, %s", d, max)
	}
	return e.now().Add(d), nil
}

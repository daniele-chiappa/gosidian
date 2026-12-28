# MCP tool catalogue

**83 tools** cover the full retrieval → write → workflow →
orchestration → self-check cycle for agent memory.

Four belong to branches that are off by default, and `tools/list` shows
them only while their branch is on, so a branch off costs an agent no
schema: `memory_pipelines`, `memory_pipeline_run` and `memory_create_team`
with the pipelines on (`[pipelines] enabled`), `memory_in_upload` to a
token that may write in a project with an IN folder (`use_in`).
`memory_calendar` shows to a token that can read a note `type: calendar`. In the
same way `memory_create_table_note` and `memory_create_media_note` are
listed only while `table_notes` and `media_notes` are on: off, they could
only refuse, and `memory_ingest` stores a `.csv` or an image as an
attachment. The nine `layout_*` show where the owner exposed the plugin
with the page-layout engine. A token without the `write` scope does not
see the 37 tools that write at every call, from `memory_create` to
`layout_save` ([scopes](authentication.md#scopes)). Hidden, these tools
are also unknown to `tools/call`.

Consult each tool's `description` via your client's `tools/list` call
for precise schemas; the groupings below are the conceptual map.

An argument a tool does not declare is ignored, and the result ends with
a note naming it (and the likely intended argument, e.g. `Project` →
`project`), so a misspelled filter never passes for an applied one.

## Triage / bootstrap

- `memory_bootstrap(project, known_directives_version?, known_etags?,
  mode?)` — single-call session start: hot state + active plans +
  skills + recent notes + top tags. The optional knobs slim repeat
  bootstraps down to a fraction of the tokens: a matching
  `known_directives_version` omits the directives block, `known_etags`
  (path → etag from the previous call) returns unchanged files as
  `unchanged:true` with no body, and `mode="lite"` replaces the
  `hot.md` body with its frontmatter + heading outline. `mode` defaults
  to **auto**: an oversize `hot.md` is served lite automatically
  (flagged `auto_lite:true`); pass `mode="full"` to force the body. The
  size that counts is the text as written: the results of its `view`
  blocks are held to their own budget of about 8 KiB, and a view past its
  share keeps the rows that fit and ends with the `memory_query` that
  returns them all.
  `access` (`read` | `write`) says whether the token may write in the
  project. A skill in `available_skills` with reference notes carries
  `bundle` (see `memory_skills`).
  `pending_handoffs` lists the project's handoffs waiting to be claimed,
  newest first (up to 10, with their count), the alerts of its
  [automations](../vault/databases.md#automations) among them.
  A project with the `lean_read_bootstrap` flag gives tokens that cannot
  write to it only the reading sections of the directives
  (`directives_scope: "read"`) — fewer tokens, less context; off by
  default. The directives speak of the `.html`, media and table notes,
  the IN folder and the tag vocabulary only where the server or the
  project has them on. `directives_version` names the block as served:
  100 times the version of the directives (the `v=` of its marker), plus
  one for `.html` notes, 2 for media notes, 4 for table notes, 8 for the
  IN folder, 16 for the tag vocabulary and 32 for the reading sections
  only. Handed back as `known_directives_version` on the same project,
  as the directives ask, it spares the block where the same one would
  come: a feature turned on, or the token's access changed, sends it
  again.
  The payload also carries a `maintenance` digest (hot.md size/age, its
  size with the views computed when it has some (`hot_computed_size`,
  `hot_computed_oversize` past 12 KiB, `hot_views_cut`),
  broken wikilinks, stale-note count — indexed queries only): when its
  `attention` flag is true, the directives ask the agent to propose the
  relevant grooming at end of task
- `memory_recent(project)` — notes recently modified
- `memory_pinned(project)` — notes tagged `pinned`
- `memory_stale(project, older_than, exclude_closed?)` — unmodified long
  enough to review/archive; each note carries `closed` (tagged
  `status:done` / `status:archived`) and `exclude_closed: true` drops
  them. `older_than` defaults to `30d`, or to the digest's cutoff (`90d`,
  `maintenance.stale_cutoff_days`) with `exclude_closed`,
  so `exclude_closed: true` alone lists exactly what the bootstrap counts;
  the response echoes the cutoff used and sets `truncated` when `limit`
  cut the list
- `memory_plans(project, status)` — typed plan retrieval by status
- `memory_skills(project, trigger_phrase?)` — reusable procedures. A
  skill that keeps reference notes in the folder named like it
  (`skills/<slug>/` beside `skills/<slug>.md`, the shape of an imported
  skill) carries `bundle: {notes, bytes, oversize}`: how many reference
  notes, their total size, and how many are larger than `memory_get`
  returns whole (read those by section). The bootstrap's
  `available_skills` carries the same field.
- `memory_notes_by_importance(project, min_level)` — filter by the
  `importance: 1..5` frontmatter scalar
- `memory_todos(project, filter?)` — extract `- [ ]` checkboxes
  across notes, with `only_open` / `plan_status` / `path_prefix`

## Read

- `memory_search(query, any_of?=[...], projects?=[...], project?,
  include_outline?, include_frontmatter?)` — FTS5 with optional
  enrichment and cross-project scope (`project` is shorthand for
  `projects: [project]`; given together, the two are merged and the
  result says so). Ranking weighs the title most, then the
  frontmatter (tags, description, aliases), then the body, with small
  bounded boosts for backlinks (those of the notes the token reads),
  `importance`, recent edits and the `pinned` tag (`status:archived`
  sinks). Each hit carries `score`
  (relative to the best hit, 1 = best) and `why`. The search is lexical:
  `any_of` passes up to 8 alternative phrasings (synonyms, IT/EN
  translations) that are searched alongside `query` and fused by
  reciprocal rank — the agent supplies the vocabulary, the server stays
  deterministic. Each word also matches its English inflections ("retry"
  finds "retries"). For a token that does not read every note, how common
  a word is and how long a note usually is are counted on the notes it
  reads: the others change neither its hits nor their order. When the
  notes with every word are fewer than the limit, the notes with one of
  the query's less common words (in at most 10% of the notes) follow
  them, marked `partial: without "…"` in `why`
  and scored never above the last full hit; with `any_of`, the partial
  hits of each phrasing follow a fusion that falls short. The web UI's
  search and the `[[` suggestions do the same. Project and access filters
  apply before the limit
- `memory_get(path, raw?, max_bytes?)`, `memory_get_section(path, heading)`,
  `memory_get_frontmatter(path)`, `memory_get_outline(path)` — full
  body vs cheap triage variants. `memory_get` has an **oversize
  guard**: a body over 24 KiB comes back truncated (frontmatter +
  outline + first chunk, `truncated:true`, full `size`, a hint) so an
  append-only log can't flood the caller's context; `raw:true`
  bypasses it, `max_bytes` caps even below the threshold. The `etag`
  always stamps the full note, so `if_match` works unchanged. An
  Obsidian `.base` file reads as a read-only note, `kind: "base"`: its
  views translated into view blocks (computed with `render_views`), a
  warning for what has no equivalent, its YAML in `source`; no tool
  writes it ([views](../vault/views.md#obsidian-bases)). An Obsidian
  `.canvas` reads as one too, `kind: "canvas"`: its cards as text, in
  their groups and in reading order (text cards quoted, file cards as
  wikilinks to the notes the token may read, web links), then its
  connections (`A → B: label`); its JSON in `source` with `raw:true`
  only, since it is mostly coordinates
  ([compatibility](../vault/obsidian-compat.md#obsidian-canvases)).
  A note with ```` ```diagram ```` blocks also returns `diagrams`: for
  each its `kind`, `title`, `line`, the diagram in words (`text`) and its
  `problems` ([diagrams](../diagrams.md)); `memory_bootstrap` gives the
  format in `capabilities.diagrams`. One with ```` ```graph ```` blocks
  returns `graphs`: for each its `line`, its `source` and the view in
  words (`text`): the links' notes and links counted among the notes the
  token reads, with its ten most linked as wikilinks; a plugin's graph by
  its view alone, without asking the plugin; or its `problems`
  ([graph views](../vault/graphs.md)). With `media: "inline"` a note's
  images come as text, from their image notes (`[icon: label]` inside a
  sentence, `[image: label] description` on a line of their own), and
  `media_inline` counts them: a document read whole, as a model would read
  it ([pipelines](../pipelines.md#chunks-for-an-archive-of-vectors)).
  With `media: "images"` the images themselves follow the text
  ([below](#images-of-a-note)).
  `memory_get_section` takes the start of a heading when it names only
  one, such as an ID (`BUG-014` for `## BUG-014 — …`), and answers with
  the full heading; among several, the one of the highest level wins
  when it is alone there (an ADR over its addenda); otherwise, or when
  none matches, the error lists the candidates. With `render_views:
  true` both compute the note's view blocks and, on a row of a database
  that declares `row_views`, append those after the text, between
  `gosidian:row-views` markers; without it the `hint` says how many there
  are ([databases](../vault/databases.md#row-views))
- `memory_batch_get(paths, mode?, max_bytes_per_note?)` — one
  round-trip for multiple notes; `mode=outline|frontmatter` skips
  bodies entirely, `max_bytes_per_note` truncates long ones (flagged
  `truncated:true`), and every entry carries its `etag`
- `memory_list_notes(project)`, `memory_list_projects()`,
  `memory_list_tags(project?)`
- `memory_notes_by_tag(tag, project?)`
- `memory_query(where, project?, from?, sort?, order?, fields?, limit?)` —
  notes selected by their frontmatter, like a Dataview filter: every
  condition `{field, op, value}` must hold, with `eq`, `ne`, `in`,
  `exists`, `lt`, `lte`, `gt`, `gte`, `contains`. A list field matches
  element by element; a namespaced tag counts as a field when the note
  has no field of that name (`status:done` → `status = done`), and
  `tags` is the tag list. ISO dates and numbers compare as such (a
  date-time by its instant, whatever its offset; one without an offset
  in the server's zone, `TZ`; a date alone with the day a value writes),
  text ignores case; `ne` and `exists: false` also match notes without the
  field. Each note comes back with its path, title, modification time
  and the fields asked for (default: those used to filter and sort),
  plus `total` and `truncated`. `sort` is a field (or `path`, `title`,
  `modified`), or up to four keys separated by commas, each with its own
  `asc` or `desc` (`"plans desc, id asc"`): a key orders the ties of the
  one before; `order` is the direction of the keys without one. With
  `project`, a `select` field of the project's databases sorts by its
  options rather than alphabetically.
  `from` (a folder or a list) keeps the notes directly inside it, the
  rows of a database, as the `from` of a view does; with it `where` may
  be empty. A value written as a `[[wikilink]]` matches by link, however
  the note writes it: `{field: related, op: contains, value:
  "[[p/docs/bugs/BUG-089]]"}` keeps the notes whose `related` field links
  there, and the pseudo-field `links` covers every link, body and
  frontmatter alike (a path works too) — what links to a note, filtered
  by folder or by field. A link to no note the token can read is an
  error. `eq`, `ne`, `in` and `contains` apply.
  The pseudo-field `path` is the note itself: `{field: path, op: in,
  value: ["[[p/docs/improvements/IMP-1]]"]}`. Over the rows of one
  database (`from` its source), its [rollups](../vault/databases.md#rollups)
  are computed when `fields` or `sort` names them. `created_by` and
  `modified_by` are who created and last modified a note through gosidian,
  from the audit log ("claude-cli (admin)" for a token and its account, a
  username for the web UI), on every note whose frontmatter has no field
  of that name: they filter, sort and come back like any field. A note
  whose creation the log does not hold (older than the log, or created
  outside gosidian) has no `created_by`: its `created` field, if any, still
  says when. Writes outside gosidian (a `git pull`, an editor) change no
  author. `created_at` and `modified_at` are the matching times, ISO
  date-times that compare and sort as dates.
  One call replaces `memory_notes_by_tag`
  + `memory_batch_get(mode: frontmatter)` + filtering by hand
- `memory_backlinks(path)`, `memory_outlinks(path,
  include_cross_project?)` — links in the body and in frontmatter values
  alike (`related: "[[x]]"`): a backlink names in `fields` the frontmatter
  keys its links come from (absent when they are in the body only), an
  outlink its key in `field`. A link to a note of a project the token
  does not read has an empty `resolvedPath`, as one to a note that is not
  there, unless the project is public or the global one; a name that such
  a note answers first reaches the next note the token may learn of, here
  and in every tool that follows links (see
  [Multi-project](../vault/multi-project.md#scoped-tokens))

## Versions of a note

`memory_versions(path, action?, label?, sha?, message?, tag?, if_match?, limit?)`
gives a note's history and the versions that have a name, with git sync on.

A note can name its **valid version**, the one readers must see, with the key
`valid_version` in its frontmatter. The note as it is stays the draft: every
write goes there, and `memory_get` reads it, adds `valid_version
{tag, label, sha, date, same, missing}` and, when the two differ, says so in
its `hint`. `memory_get(version: "valid")`, or a tag, reads that version; the
etag that comes with it is no etag to write with, so nobody overwrites the
draft with what they read. A pipeline's `note.read` stays on the draft for the
same reason.

| `action` | Who | What |
|---|---|---|
| `list`, the default | who reads the note | `tags`, `valid`, `mcp`, the last `commits` (`limit`, 20), `can_admin` |
| `tag` | the project's admin | Names a version: `label` such as `V3`, `sha` a commit of the list or none for the note as it is, `message`. A tag never moves |
| `valid` | the project's admin | `tag`, whole or by its label, becomes the valid version, committed at once |
| `clear` | the project's admin | Removes it: every reader sees the note as it is |
| `mcp` | the project's admin | What MCP callers read: `tag`, whole or by its label, `valid` to follow the valid version, `draft` for the note as it is |

A token acts as the account behind it: it must be of the project's admin, and
have the write scope. A token of no account must be for the whole vault. Any
other write leaves `valid_version` as it was, whatever its text says, and a
text that cannot hold it is refused. `memory_search` reads the valid version,
so a word only in the draft finds nothing, while the title, the tags and the
frontmatter stay the note's as it is; a pipeline cuts it with `at: valid`.

### What a note gives MCP callers

A note can also choose what MCP callers read while it changes, with the key
`mcp_version`: a tag, or `valid` to follow the valid version. Without the key
they read the note as it is. The key changes only with the action `mcp`, or
from the version button in the web UI, as `valid_version` does.

- `memory_get`, `memory_batch_get`, `memory_get_section`, `memory_get_outline`,
  `memory_get_frontmatter`, a `memory://notes/` resource, `layout_pieces` and
  `layout_open` give that version, with `version: "V3"` and a `hint` in the
  answer. `memory_get(version: "draft")` and `layout_open(version: "draft")`
  read the note as it is.
- Writes go to the draft. The etag of the version is no etag to write with, and
  a `memory_update` without `if_match` is refused, so that the version read does
  not end up over the draft: read the draft and pass its etag. `memory_edit` and
  `memory_append` need nothing more.
- A `transfer: "http"` takes the file as it is, so it asks for `version: "draft"`.
- A tag that cannot be read, or a version that is the note as it is, gives the
  note as it is.
- `memory_search` follows the valid version, and a pipeline chooses with `at`:
  neither looks at this key.

### Images of a note

`memory_get` with `media: "images"` returns the note as usual and, after
the text, the images it shows as MCP image blocks, for a model that reads
images. It takes the `![[…]]` embeds and the `![](…)` images of the text,
outside code, in order and each once; an image note gives its own image
first, and an embed of an image note gives that note's image.

- **What a block is**: a JPEG scaled down to `mcp.images_max_side` pixels on
  its longest side (never up), upright as its EXIF orientation says, on
  white where it is transparent. It is encoded anew: the EXIF data, the GPS
  position a phone writes included, are not in it. The attachment does not
  change. A GIF gives its first frame.
- **`images`** in the JSON says which is which: `given`, in the order of the
  blocks, with `src` as the note writes it, the attachment's `path`, the
  `width` and `height` of the block and the image's own size in
  `scaled_from`; and `left_out`, each with its `reason` (past 50,
  `more_left_out` counts them).
- **What is left out**: WebP, HEIC, AVIF and SVG images, which the server
  does not convert; the images past `mcp.images_max` or
  `mcp.images_max_bytes`; one of more pixels than `mcp.images_max_pixels`,
  which is not decoded; an address outside the vault, which is never
  fetched. An image in a project the token cannot read, or hidden from MCP,
  gets the same answer as one that does not exist.
- **Whole `.md` notes only**: a truncated body comes without images, and the
  `hint` says to pass `raw: true`; an `.html` note has none either, and its
  `hint` says so. A base, a canvas, `memory_get_section` and
  `memory_batch_get` give none.
- The result has no `structuredContent`: the JSON is in the first text
  block, since some clients show the structured content alone.

The limits are settings ([configuration](../configuration.md)).

## Graph (read-only, scope-aware)

- `memory_hubs(project?, limit?)` — most-connected notes ("god nodes")
  ranked by undirected wikilink degree, descending; the inverse signal
  of orphan notes. `project` scopes to one top-level folder (degree
  then counts only intra-project links); empty = vault-wide. `limit`
  defaults to 20, max 100. Scoped tokens are forced to their project.
- `memory_path(from, to, max_depth?)` — shortest path between two notes
  over the undirected wikilink graph (resolved links only); returns the
  ordered note paths inclusive of both endpoints, or `found:false` when
  unconnected. `max_depth` defaults to 6, max 20. Both endpoints must
  be inside the token's scope, and the path goes only through notes
  inside it.

## Write (all support optional `if_match` ETag)

- `memory_create(path, content)`
- `memory_update(path, content, allow_shrink?)` — full overwrite. A
  content that would empty the note is refused, with nothing written:
  by default under 10% of a note of 1 KiB or more, which is what a
  placeholder written over a note by mistake looks like. `allow_shrink:
  true` confirms a shrink that is meant (a note split into others, or
  reset); `memory_edit` changes a part only. The thresholds are
  `[mcp] shrink_guard_percent` and `shrink_guard_min_bytes`; a percent
  of 0 turns the guard off
- `memory_append(path, content)`
- `memory_edit(path, old_string, new_string, replace_all?)` — surgical
  in-place edit
- `memory_delete(path)` — with the server's trash on, the note goes to
  the trash (`trash_id` in the result) and is restored from the web UI's
  trash, as one deleted there; without it, it is removed
- `memory_rename_note(from, to)`, `memory_move_note(path, project, folder?)` —
  the links to the note are rewritten in the notes the token may write
  (`rewritten`), each recorded as an update in its name; the notes of
  projects it may not write keep the old link, and are only counted
  (`not_rewritten`, with a notice). A link by name to another note of the
  same name stays as it is. A note moved keeps its folder
  (`a/plans/x.md` goes to `b/plans/x.md`); `folder` names another one in
  the project, `/` its root. Moved to the vault's root (`project: ""`),
  it loses the folder, which there would be a project
- `memory_ask(project, question, urgency?, context?)` — append a
  structured `### OQ-NNN` block to `<project>/docs/open-questions.md`
  without formatting it by hand

## Admin

- `memory_create_project(name)` — refuses a name MCP tokens are scoped
  to
- `memory_delete_project(name)` — into the trash when it is on
  (`trash_id`, restorable from the web UI with its access); revokes the
  MCP tokens scoped to it alone and narrows the others
  (`tokens_revoked`, `tokens_narrowed`)
- `memory_rename_project(from, to)` — the wiki-links with the project's
  path, the links to its attachments and the `media:` pointers follow it
  in the notes the token may write (`rewritten`, the first 50, and
  `rewritten_count`), each note outside the project recorded as an
  update in its name; the others keep the old path, and are only counted
  (`not_rewritten`, with a notice); views are not rewritten (see
  [Multi-project](../vault/multi-project.md#project-discovery--creation))
- `memory_global_check(project)` — owner-only: report which
  `global-private` notes a project references, for private→public
  promotion (see [Global projects](../vault/global-projects.md)); a
  token that does not read `global-private` gets a `note` saying it was
  not checked, and one that does not read the whole vault, that
  `also_used_by` names only the projects it reads

## Attachments

- `memory_ingest(project, bridge_filename|source_path|url|attachment|data, transfer?, as?, dest?, dry_run?, note_path?, title?, caption?, overwrite?, if_match?, allow_shrink?)` —
  the single front door for "store this file": routes by extension —
  `.csv` → table note, image → media note, `.md`/`.html` → the note itself
  (body read server-side, no tokens through the context), anything else →
  plain attachment. `as` forces a kind; in auto mode a table/media route
  whose vault flag is off degrades to a plain attachment with a warning.
  `url` makes the server fetch the file itself (gated by the
  `ingest_url_allowlist` prefix allowlist, `GOSIDIAN_INGEST_URL_ALLOWLIST`;
  the allowlist also gates every redirect hop). `transfer: "http"` mints a
  **single-use upload ticket** instead: POST the bytes (multipart, field
  `file`, no bearer — the ticket is the credential, TTL 5 min) to the
  returned `/ingest/<ticket>` endpoint and the server executes the parked
  intent on receipt. The dedicated tools below remain for explicit workflows.
  A note replaced with `overwrite: true` passes the same shrink guard as
  `memory_update`: `allow_shrink: true` confirms a much shorter content,
  and for a ticket it is given when the ticket is minted.
  **Files for the pipelines** go into the IN folder with `memory_in_upload`
  instead (below).
  **Packages** (`as: "package"`, `dest`, `dry_run?`): a folder or a `.zip`
  imported whole in one call — a folder or `.zip` staged in the bridge dir
  (`bridge_filename`), a server folder or `.zip` (`source_path`), a base64
  `.zip` (`data`), or a `.zip` uploaded through a `transfer: "http"`
  ticket. `.md` and `.html` files become notes under `dest`, keeping their
  paths inside the package (the folder wrapping a `.zip` is dropped); other
  accepted files become attachments; the rest is left out and listed in
  `skipped`, as are symbolic links and hidden files. Relative links between
  markdown files of the package become wikilinks (`[[dest/sub/x#part|text]]`),
  links to its attachments point at `/vault-files/…`; links in an HTML note
  to other notes stay relative, which the web UI follows. A relative link to
  a file that is not in the package stays as written and is counted in
  `unresolved`. A note without frontmatter gets a `title` and the project's
  tag (`frontmatter_added`). All or nothing: a path climbing out of the
  package (`..`, absolute) refuses it whole, a note already there stops the
  import unless `overwrite: true`, and a write failing midway takes back the
  notes written and the attachments the import created, with their bytes of
  the upload quota (not one that was there before, nor one a note names); `dry_run: true` returns the plan without writing. A
  package counts as one write of the rate limit; it is capped at
  `package_max_files` (500) and `package_max_bytes` unpacked (20 MiB), each
  note at `max_note_bytes`. The audit has an entry per note plus an
  `ingest_package` summary
- `memory_in_upload(action, project, id?, dir?, files?, policy?, drop?, files_out?)` —
  files of any size into a project's IN folder, for its pipelines
  (IMP-172): `open` lists the files (`{path, size, unzip?, modified?}`)
  and answers with the upload, a ticket and its endpoint; the agent's shell
  sends each file in pieces of at most 64 MiB, at the offset the server
  has, with `PUT <endpoint>/files/<n>?offset=X` and the ticket as the
  bearer; `complete` (or `POST <endpoint>/complete`) places them as one
  batch, a zip with `unzip` unpacked; `status` follows it, `cancel` drops
  it, `list` gives the account's uploads. The same files opened again are
  the same upload, with a new ticket. Listed only to a token that may
  write in a project with `use_in`. See [upload](upload.md#files-for-the-pipelines-memory_in_upload).
- `memory_upload_attachment(project, data|source_path, filename)` —
  single-step upload returning a ready-to-splice markdown embed
- `memory_upload_resource(project, data|source_path, filename, kind?)` —
  pre-uploader for the "stage, then attach" pattern; returns the
  resource handle without an embed
- `memory_list_attachments(project?)`
- `memory_delete_attachment(path)`
- `memory_gc_attachments(project, dry_run?, min_age_hours?)` — the
  project's attachments that no file of the vault names any more, older
  than `min_age_hours` (default 24, so an upload not linked yet is left
  alone). References count from every project, canvases, bases, the
  trash and a note's [valid version](#versions-of-a-note). A dry run (the
  default) lists them with size and age; with
  `dry_run: false` they go to the trash when it is on, else they are
  deleted (write scope; audited as `delete_attachment`)
- `memory_attachment_info(path)`
- `memory_create_media_note(project, data|source_path, filename, caption?, title?, path?)` —
  image media note (ADR-013): uploads the image **and** creates the `.md`
  with `type: image` + `media:` + the caption, atomically. Listed only
  with `media_notes` on; images only
- `memory_create_table_note(project, attachment|data|source_path|bridge_filename, caption?, title?, path?)` —
  CSV table note (ADR-016): uploads (or references) the CSV **and** creates
  the `.md` with `type: table` + `media:` + the caption, atomically; column
  headers + row count are inlined into the body for search. Listed only
  with `table_notes` on; `.csv` only

The single-step / pre-uploader split, the equivalent REST endpoint
`POST /api/upload`, and the full error catalogue live in
[Upload flow](upload.md). The read-side twin — `GET /mcp/download?path=`
serving a note's raw bytes with the same bearer token, so a large note
reaches the agent's disk without crossing the model context, or the
single-use URL of `memory_get` with `transfer: "http"` for an agent that
cannot read its bearer — is documented there too, as is `POST /mcp/append?path=`, the append-only
write for scripts that hold a bearer but no MCP session (the Claude Code
hooks in `contrib/claude-code/`); it runs the same pipeline as
`memory_append`.

## Calendars

The events of a note's ```` ```calendar ```` blocks ([calendars](../calendars.md)):
the server computes the days of the repeated ones, so that an agent never
works a rule out by itself.

- `memory_calendar(from?, to?, project?, notes?, limit?)` — the times of
  the events from one day to another (default today and two weeks), in
  order, from the notes `type: calendar` the token can read, or from the
  notes named. Each time has its note and block line, title, `id`, `start`
  and `end` (a day for an event without hours, its last day included;
  otherwise RFC 3339 with the calendar's offset), `all_day`, `place`,
  `link`, `text`, `tags`, `repeats`, `changed_from` (the day the rule
  gave a time moved or changed) and `reminders` (when they go). A row of
  a database that a calendar's sources bring has `row` (its note),
  `source`, `field` and `end_field` instead of an event. The times are in
  the order of the instants they start, a day without hours first. The
  blocks that have problems list them.
- `memory_get` of a note with calendars adds `calendars`: each block's
  events in words, its problems and its next ten times.
- A write that leaves a block with problems says them in the call's
  notes; the lint rule `calendar-invalid` lists them until they are fixed.

## Page layouts

A note and its design, built one block at a time ([page
layouts](../vault/layouts.md#an-agents-session)). They show where the owner
exposed the plugin with the engine (`gosidian plugin expose layout <project>`).

| Tool | Does |
|---|---|
| `layout_pieces` | The note's pieces, with number, hash, kind, text and an image's path |
| `layout_add_piece` | A text or an image into the note, after a piece or at its end |
| `layout_number_pieces` | Numbers the blocks, so each can be placed |
| `layout_open` | The note's design in a session, with the installation's fonts; a new document for a note without one |
| `layout_run` | Commands on the session's design, in order |
| `layout_render` | One page as a PNG |
| `layout_commands` | The engine's commands and their parameters |
| `layout_save` | The session's design into the note, against the etag of the opening |
| `layout_close` | Ends the session |

## Orchestration (agent-to-agent handoffs + change feed)

The handoff lifecycle is `pending → claimed → done | rejected`;
`created_by` / `claimed_by` / `completed_by` are stamped server-side
from the caller's token identity and cannot be forged, while
`from_agent` / `to_agent` stay declarative role slugs. See
[Agent patterns](patterns.md#agent-to-agent-handoff) for the flow.

- `memory_create_handoff(project, from_agent, to_agent, summary,
  pending_items?)` — create a `status:pending` handoff note under
  `<project>/handoffs/`
- `memory_pending_handoffs(project, for_agent?, status?)` — list
  handoffs by lifecycle status (`pending` default, or
  `claimed`/`done`/`rejected`/`all` to monitor work in flight)
- `memory_claim_handoff(path)` — atomically flip `pending → claimed`
  under a per-note lock: when several agents race for the same
  handoff exactly one wins, the others get an "already claimed" error.
  A `status:*` tag follows the status, here and on completing, however the
  note writes its `tags` (on one line or a list on several): the other
  tags, their order and their comments stay as written
- `memory_complete_handoff(path, outcome, note?)` — close a claimed
  handoff as `done` or `rejected` (claimer or admin token only),
  optionally appending an `## Outcome` section
- `memory_wait_changes(project?, cursor?, timeout_s?)` — long-poll for
  note changes inside the token's scope instead of polling in a loop:
  blocks up to `timeout_s` (max 55s), returns as soon as something
  changes, and resumes gap-free from the returned `cursor`.
  `resync:true` means the cursor fell out of the short replay window —
  reconcile with `memory_recent`

## Teams of agents (tasks)

The tasks of a project's [teams of agents](../agents.md) (IMP-195) and
the cards of its [boards](../board.md) (IMP-216): notes in
`<project>/tasks/`, rows of the database `tasks.md`, with the states
`backlog`, `submitted`, `working`, `input-required`, `review`,
`completed`, `failed`, `canceled`. A pipeline's run moves and closes its
task with the task nodes; the agent of a run (a run token) reads the tasks
and creates sub-tasks (cards of its own card's board), but moves none and
takes no card. An outside agent
moves and closes the tasks and cards it claimed; a card goes to the
columns of its board, within their limits.
All but `memory_create_team` are in the `core` profile.

- `memory_tasks(project, team?, board?, status?, role?)` — the tasks
  (`open` by default, `all`, or one status), each submitted one with why
  it does not start yet, and each team with its spend of the day against
  its budget; with `board`, its cards, its columns with their counts, its
  flow, its iteration in progress and the retrospectives to write
  ([board](../board.md#flow))
- `memory_task_create(project, team, assignee, title, body?, parent?,
  depends_on?, paths?, forbid?, budget_usd?, hold?)` — a task for a role.
  A run token creates tasks only for the roles its own role delegates
  to, under its own task; one level of sub-tasks, `[agents] max_tasks`
  per objective. With `board` instead of `team` and `assignee`, a card
  (`column?`, `for?`, `done_by?`, `iteration?`), at the bottom of a column
  of `backlog` or `submitted`
- `memory_task_claim(path | board)` — an outside agent takes a ready
  task, or the board's next card, with a lease of `[agents] lease`. One
  that waits for a person keeps its state when the lease ends, held by
  nobody ([agents](../agents.md#outside-agents))
- `memory_task_heartbeat(path)` — renews the lease
- `memory_task_update(path, status | column | iteration, message?)` —
  `working`, `input-required`, `review`, or `submitted` to give it back; a
  card, to a column of those, or into an iteration of its board, held or
  not (an empty one takes it out)
- `memory_task_complete(path, report, status?)` — closes it with the
  `## Report` section the tasks after it read; a card a person closes
  goes to review instead
- `memory_create_team(project, name?, roles?, run?, coordinator?)` —
  writes a team's note, an agent note per role, the pipelines that give
  its tasks to their agents and, with a coordinator, its objectives to
  it, the database `tasks.md` when there is none, and a note that shows
  the team's tasks. Listed only while the server runs pipelines, which run
  the team
- `memory_discussion(path, action?, as?, text?, reply_to?, priority?,
  since?, limit?, timeout_s?, status?)` — a [discussion](../discussions.md)
  of a team's roles and the project's people: `read` its topic, status,
  roles with their levels and messages after `since`; `wait` for the next;
  `post` a message as the role `as` (the token is stamped beside it);
  `status` open, paused or closed (the chair). In the `core` profile

## Workflow

- `memory_compact(path, keep_last_n, archive_summary, dry_run?)` —
  shrink log-shaped notes safely
- `memory_snapshot(path)` — freeze a note as it reads now into a dated
  note beside it, `<name>.snapshots/YYYY-MM-DD.md`: views as their rows,
  `=count(…)` values as numbers, embeds included, so it never recomputes;
  `type: snapshot`, `source: [[note]]`. The note itself does not change.
  Returns the path and how many views, values and embeds it froze
  ([snapshots](../vault/views.md#snapshots)).
- `memory_automations(project, as_of?, run?)` — the automations of the
  project's database notes and a dry run of them at `as_of` (a date or a
  datetime, default now) with nothing written: each rule with its trigger
  and action, whether it fires, the rows it would hand off or the slot it
  would fire, when it acts next, the rows coming later with their day,
  those already handed off, the rules that do not parse and the last runs.
  `run: true` runs the rules now (write access to the project)
  ([automations](../vault/databases.md#automations)).
- `memory_pipelines(project?, path?, run?, limit?)` — the pipelines
  (notes `type: pipeline`) with their trigger and nodes, or the problem
  that keeps one from running, and a `notice` for one that starts on a
  commit while git sync is off; with `path` its last runs, with `run` one
  run and its steps (outputs cut at 4 KiB; a queued step says why it
  waits, in `queue`, a skipped one why it was, in `skip`). Without `path` and `run` it also lists the plugins
  with their status and the node types they add (`<plugin>.<node>`,
  [plugins](../plugins.md)), and the project's `queue`: its steps queued
  by plugin, model and shared resource, with the places taken and the
  limits ([calls at once](../pipelines.md#calls-at-once)). Read-only. Listed only while
  the server runs pipelines, and off for a project without `use_pipelines`
  ([pipelines](../pipelines.md)).
- `memory_pipeline_run(action?, path?, input?, idempotency_key?,
  callback_url?, wait?, run?, step?, data?)` — `start` (default) runs a
  pipeline with `input` as `trigger`; the same `idempotency_key` gives
  back the same run; `wait` (max 60 s; unset, the wait of the pipeline's
  [category](../pipelines.md#categories)) waits for it to end or stop at
  a `wait.call`. A category with its most runs not ended refuses the
  start, and says so. `resume` hands `data` to the waiting step of
  `run`, `cancel` stops it. Write access to the pipeline's project.
  Listed only while the server runs pipelines.
- `memory_self_stats()` — token identity (including the multi-project
  scope list), `access` (every project the token reaches with its live
  level, `read` or `write`: a write-scoped token can still be read-only
  on projects where its account holds only a read grant) + rate-limit
  snapshot of the session, with the token's shared cap (for
  auto-throttling)
- `memory_project_scaffold(project, template?, variables?)` — idempotent
  Karpathy-Wiki-Stack bootstrap
- `memory_init_agent(project, existing_content?)` — produce the
  init-prompt payload to (re)generate the thin agent `gosidian_block`
  stub in the instruction file (CLAUDE.md / AGENTS.md / …). Augment mode
  when `existing_content` is supplied (merge preserving sections),
  from-scratch otherwise. Without `agent_profile` the profile comes from
  `filename_hint` (`CLAUDE.md` → claude, `.cursorrules` or `.cursor/…` →
  cursor, `CONVENTIONS.md` or `.aider*` → aider), else `generic`; the
  response's `agent_profile` says which. `user_hints` fill the stub's
  placeholders; those left as `{{NAME}}` are listed in the prompt for the
  agent to fill. Read-only: the agent materialises the file.
- `memory_refresh_hot(project)` — regenerate the "Recent decisions"
  section of `hot.md` between opt-in markers
- `memory_list_bootstrap_templates()` — discover available templates
  + their intended-use prompts

## Self-check

- `memory_lint(project, rules?, min_severity?)` — structural vault
  hygiene: `broken-wikilink`, `broken-anchor` (a `[[note#Heading]]`
  whose heading is not in the note; the heading's text, its anchor id or
  an ID alone such as `ADR-010` for `## ADR-010 — …` all count),
  `orphan-note`, `frontmatter-missing`, `frontmatter-invalid-yaml` (a
  frontmatter that is not valid YAML, usually an unquoted `: `,
  `[[wikilink]]` or `{{placeholder}}`; a write of such a note also says
  so in `notices`),
  `frontmatter-tag-unknown`, `status-incoherent`, `field-tag-mismatch`
  (a `status:*` tag, or on a database's rows a `field:value` tag of a
  select field, that disagrees with the field), `hot-oversize`
  (a `hot.md` past 8 KiB has usually become a chronicle that belongs in
  `log.md`, and it is inlined into every bootstrap — threshold
  configurable via `[lint] hot_oversize_bytes`), `skill-oversize` (a
  `type:skill` note over 24 KiB, which `memory_get` hands back truncated
  to its outline and first chunk: split it into an entry note plus
  reference notes under `skills/<slug>/`), `pipeline-invalid` (a
  `type: pipeline` note the server would refuse to run: no ```` ```pipeline ````
  block, YAML that does not parse, an unknown node type, a reference to
  a node that does not run before, or that would fail at a node for a
  secret its project does not have; [pipelines](../pipelines.md)),
  `diagram-invalid` (a ```` ```diagram ```` block that does not read as a
  diagram of the format, on the line of the problem, or a `type: diagram`
  note without exactly one block; [diagrams](../diagrams.md)),
  `diagram-twin-stale` (a diagram's ```` ```mermaid ```` twin made from an
  earlier version of it, as a write that changes the diagram leaves it, or
  a twin with no diagram right above), `graph-invalid` (a ```` ```graph ````
  block that does not read as a saved view of the graph, or a
  `type: graph` note without exactly one block;
  [graphs](../vault/graphs.md)), `team-invalid` (a ```` ```team ```` block
  that does not read as a team of agents, on the line of the problem, a
  `type: team` note without exactly one block, or a role whose agent is
  no note of the vault; [agents](../agents.md)), `board-invalid` (a
  ```` ```board ```` block that does not read as a board, on the line of
  the problem, a `type: board` note without exactly one block, a card
  whose board is no board of the project or whose column is not its
  state's, as a note edited by hand leaves it, or, in a project with
  cards, a database of the tasks that lost the fields the cards need;
  [boards](../board.md)), `task-cycle` (open tasks whose `depends_on` go
  round in a circle, one issue a circle with its tasks named;
  [agents](../agents.md#a-task)). Zero `severity:error` on a coherent vault.
- `memory_self_improve(category, title, friction, confidence, …)` —
  *experimental, opt-in, off by default*: record a structured insight
  about gosidian's own ergonomics (see
  [Self-improvement loop](self-improvement.md))

## Audit

- `memory_audit_tail(filters?)` — stream the audit log
- `memory_pending_handoffs(project, for_agent?, status?)` — see
  Orchestration

## Invariants

- **ETag optimistic locking** is uniform across every write tool: pass
  `if_match=<etag>` from the matching `memory_get*` to refuse a
  concurrent modification. The whole load → check → write sequence
  runs under a per-note lock, so `if_match` is a true
  compare-and-swap: among N concurrent writers carrying the same etag
  exactly one wins.
- **Scoped tokens** restrict every call transparently: a token scoped
  to one or more projects (`--project foo` or `--project foo,bar`)
  can only read/write inside them, and `memory_search` with
  `projects=[...]` silently intersects with the scope. Multi-project
  tokens must name the project explicitly where a single-project
  token would be defaulted — an omitted argument never widens a
  query.
- **Cross-project** is opt-in — `memory_search projects=["a","b"]`
  and `memory_outlinks include_cross_project=true` — so default
  behaviour stays tightly scoped.
- **One reading of a note's type**: the frontmatter's `type` when the
  note has the key, a scalar or a list's items, whatever the case;
  without the key, a tag `type:<x>`. `memory_query` reads it so, and so
  do the bootstrap's skills, agents and active plans, `memory_skills`,
  `memory_plans`, the handoffs, the insights, `memory_lint` and the
  server's own checks of boards, tasks, iterations, teams, profiles,
  pipelines and image and table notes. A note `type: doc` with the tag
  `type:skill` is a doc for all of them. A database note keeps its
  convention, `type: database` with the tag `type:index`: the tag alone
  keeps it out of `unlinked-mentions`, as it does a note of type index.

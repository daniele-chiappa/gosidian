# Vault format

The vault is a **directory of plain markdown files**. Everything
gosidian does — search, backlinks, graph, MCP retrieval — is built
from the file contents + a small frontmatter convention.

## Source of truth

The markdown files on disk are authoritative. The SQLite index at
`<state-dir>/index.db` (default `<vault>/.gosidian/index.db`) is a **cache**: wipe it and the next
startup rebuilds it from the files. This has three consequences:

- **External edits are supported**. Edit from Obsidian, VS Code,
  `vim`, or any tool that writes markdown; the watcher picks up the
  change and reindexes. See
  [Obsidian compatibility](obsidian-compat.md) for the detailed
  compatibility table.
- **Zero lock-in**. Stopping gosidian leaves the vault untouched.
  You can fork, archive, migrate — the vault is just files.
- **Git works**. Commit the `vault/` directory (minus `.gosidian/`)
  and you have a versioned history. Optional built-in git sync
  debounces and automates that.

## Directory layout

```
vault/
├── .gosidian/          # machine-owned (not versioned); state files move out with --state-dir
│   ├── index.db        # SQLite FTS5 index (rebuildable)
│   ├── tokens.json     # MCP bearer tokens (hashed)
│   ├── auth.json       # webauth accounts + invites
│   ├── audit.jsonl     # append-only audit log
│   ├── config.toml     # persistent settings
│   ├── templates/      # bootstrap templates (v1.8+)
│   └── trash/          # soft-deleted notes (if enabled)
├── projectA/
│   ├── README.md       # project landing page
│   ├── hot.md          # session cache (optional convention)
│   ├── log.md          # append-only activity log
│   ├── memory/         # stable knowledge (ADRs, conventions, …)
│   ├── plans/          # one file per non-trivial task
│   ├── skills/         # reusable procedures
│   ├── docs/           # Q&A, bug tracker, improvements
│   └── attachments/    # hashed image / document uploads
└── projectB/…
```

Top-level folders are **projects**. See
[Multi-project layout](multi-project.md) for how cross-project links
and scoped tokens interact.

## Markdown conventions

Notes support standard markdown plus two gosidian-specific affordances:

### Wiki-links

```markdown
This references [[other-note]] or [[other-project/some-note]].
Aliased: [[target|display text]].
```

Unresolved targets render with an `unresolved` CSS class so authors
notice typos. The MCP tool `memory_lint` reports them as
`broken-wikilink` warnings. A link to a heading of the same note
(`[[#heading]]`, `[[#^block]]`) is an anchor on the current page and is
never reported. In the web UI a link to a heading, of the same note or of
another, opens the note at that heading, found as `memory_get_section`
finds it: its text, or an ID alone at its start (`[[decisions#ADR-010]]`
for `## ADR-010 — …`).

A wikilink in a frontmatter value is a link too, as a link property is in
Obsidian: `related: "[[other-note]]"` or a list of them, at the top level
of the frontmatter (not inside a nested map or inline code). It shows in
backlinks, with the key it was written under, in the graph and in lint,
and a rename rewrites it like a link in the body. A link resolves by path,
by title or by file name alike in the index and in the web UI.

A name may be in several projects (`README`, `log`). A link by title or by
file name reaches the note of its own project first, by either, and only
then another project's, the first by path: `[[squat]]` in a note of `gym`
is `gym/squat.md`, whatever `archive/squat.md` is titled. A whole path
comes before any name, so `[[archive/squat]]` reaches the other one, and
`[[README]]` a `README.md` at the root of the vault, if there is one. A
condition of `memory_query` with a `project` reads its links as a note of
that project does.

Full-text search reads a link as the words a reader sees: its alias, or
else the linked note's file name and heading (`[[plans/2026-x|the plan]]`
is searchable as "the plan", `[[docs/bugs#BUG-065]]` as "bugs BUG-065").
The folders of the path are not searchable text, so a word like `plans`
or `services` finds the notes that say it, not every note linking a page
under that folder. To find the notes that link a page, use its backlinks
(`memory_backlinks`). Links inside code are left as written.

### Frontmatter

```yaml
---
title: Example note
description: Optional one-liner.
tags: [gosidian, type:plan, topic:mcp, status:in-progress]
type: plan
importance: 3
updated: 2026-04-23
---
```

- **`tags`** is the primary discovery surface. Vocabulary is closed
  — see [Conventions](conventions.md).
- **`importance`** is a scalar in `[1, 5]` read by
  `memory_notes_by_importance`. Default 3 when the field is absent.
- **`pinned`** in the `tags` array flags notes as read-every-session;
  retrieved by `memory_pinned`.
- **`updated`** is informational (gosidian uses `mtime` for
  retrieval, not this field).
- **`type: database`** makes a note the schema of the rows in a folder:
  see [Database notes](databases.md). A ```` ```view ```` block in the body
  lists notes live: see [Views](views.md).

**How the frontmatter is read.** A frontmatter that is valid YAML is read
as YAML, with every value kept as the text written: `007` stays `007`, a
date stays its text, and a database's schema gives the types. A list is a
list (`[a, b]` or `- item` lines), and `tags: a, b` still reads as two
tags. An unquoted `[[wikilink]]` reads as the link. Quote a value that
holds `: `, a `[[wikilink]]` among other text, a `{{placeholder}}`, or a
` #` that belongs to the text: unquoted, ` #` starts a YAML comment and
cuts the value there. A frontmatter that is not valid YAML is still read,
line by line as before, so the note does not disappear; lint
(`frontmatter-invalid-yaml`) and the write tools' `notices` report it,
and a value cut by a comment.

**Imported content.** A note copied from somewhere else — a skill or a
guide taken from a public repository — says where it comes from, so it
can be brought up to date later. gosidian reads these fields as plain
frontmatter and checks none of them:

```yaml
upstream: https://github.com/owner/repo   # where the original lives
upstream_version: 1.1.0                   # the release copied, if it has one
upstream_commit: 13ac0ec7e148…            # the exact commit copied
license: MIT                              # if known; information only
```

They go on the note that is the entry point of what was imported. The
other notes of the same import may carry just
`upstream: "owner/repo@<commit> · <path in the repo>"`. Whether the
content may be used is up to whoever imports it; `license` only records
what was found. To know whether the original has moved on, compare
`git ls-remote <upstream> HEAD` with `upstream_commit` — agents do it when
asked; the server makes no network call for it.

### Diagram notes

A ```` ```diagram ```` block of YAML draws a flow, a tree, a mind map, a
fishbone, a Venn, a matrix or a Gantt (ADR-036). It can sit in any note,
or in a note of its own with `type: diagram` in the frontmatter, which
other notes embed with `![[…]]`. The links of its nodes count as the
note's links. Format and examples: [diagrams](../diagrams.md).

### `.html` notes

A single-file `.html` document can be a **first-class note** alongside
`.md`, when the operator opts in. The feature is **off by default**;
enable it with `[vault] html_notes = true` in `config.toml` (or the
`GOSIDIAN_VAULT_HTML_NOTES` environment variable).

- **Frontmatter** lives in a leading **HTML comment** at the top of the
  file (instead of the YAML `---` fence used by markdown).
- The body is rendered inside a **sandboxed iframe** rather than the
  goldmark pipeline.
- An `.html` note still **participates in the graph, full-text search,
  and backlinks** exactly like a `.md` note.
- **Links** in the page work as in a site of their own: `href="#part"`
  scrolls to the element with that id; a relative link (`other.html`,
  `../notes/x.md`) opens the note it names, resolved against the note's own
  folder, in a window of the web UI; a link to `/vault-files/…` or to an
  external URL opens in a new tab. An image may reference a vault
  attachment by `/vault-files/…` or by a relative path to an
  `attachments/` folder. The page itself never reaches the network.

See **ADR-011** for the rationale and security boundary.

### Image media notes

An image can be a **first-class note** (ADR-013). The note stays a normal
`.md` whose frontmatter declares `type: image` and a `media:` pointer to an
image attachment; the body is the **caption/transcript** — the searchable
text (it lands in full-text search and is what an agent retrieves; the image
bytes are not indexed). Off by default; enable with `[vault] media_notes =
true` (or the `GOSIDIAN_VAULT_MEDIA_NOTES` environment variable).

```markdown
---
title: Architecture diagram
type: image
media: project/attachments/abc123.png
tags: [project, type:image]
---

The plancia in tiling mode with three side-by-side windows… (caption → FTS)
```

- The note participates in tags, links, backlinks, graph and full-text
  search **exactly like any markdown note** — it *is* one.
- On read the backend resolves `media:` and exposes `kind: "image"` plus a
  `media` object (`url`, `mime`, `size`); the web UI renders the image +
  caption, and a broken pointer degrades to a placeholder.
- **Images only** (`png/jpg/jpeg/gif/webp/svg`); video is intentionally not
  supported (a git-synced vault should not carry large binaries).
- Create one from the web UI (the `+` on a tree folder → **Immagine**) or via
  the MCP tool `memory_create_media_note` (upload + note, atomic).

See **ADR-013** for the rationale.

### CSV table notes

Long tabular data (audit reports, exports) can be a **first-class note**
(ADR-016) with the same mechanism as image media notes: a normal `.md`
whose frontmatter declares `type: table` and a `media:` pointer to a
`.csv` attachment. The web UI renders the CSV as a **paginated table**;
the report note links the table note with a wikilink instead of embedding
thousands of rows in its body. Off by default; enable with
`[vault] table_notes = true` (or the `GOSIDIAN_VAULT_TABLE_NOTES`
environment variable).

```markdown
---
title: Access audit July
type: table
media: project/attachments/def456.csv
tags: [project, type:table]
---

Portal access log, July export. (caption -> FTS)

Columns: user, action, ts
Rows: 12480
```

- The **column headers and row count** are inlined into the body (the MCP
  tool does it automatically) and land in full-text search; the cell
  **values are not indexed** — write a caption saying what the table
  contains.
- On read the backend resolves `media:` and exposes `kind: "table"` plus a
  `media` object (`url`, `mime`, `size`); a broken pointer degrades to a
  placeholder.
- `.csv` only; the comma / semicolon / tab delimiter is auto-detected.
- Create one via the MCP tool `memory_create_table_note` (upload + note,
  atomic).

See **ADR-016** for the rationale.

## Bootstrap templates

With `--state-dir` (recommended, see [Configuration → State
directory](../configuration.md#state-directory)) the credential store,
config, audit log and index move out of the vault root and `.gosidian/`
holds vault content only: `templates/` and `trash/`.

Three templates ship with the binary and are seeded into
`.gosidian/templates/` on first start:

| Name | When to pick |
|---|---|
| `karpathy-wiki` (default) | Full layout — `memory/`, `plans/`, `skills/`, `docs/`, `agents/`. Best for long-lived projects. |
| `minimal` | Just `hot.md` + `README.md` + `log.md`. For experiments or spike notes. |
| `team` | Karpathy-Wiki + `agents/` with backend / frontend / devops role stubs. |

Discover and invoke them with
`memory_list_bootstrap_templates()` and
`memory_project_scaffold(project, template="karpathy-wiki")`. See
[Agent patterns → Bootstrap a project](../mcp/patterns.md#bootstrap-a-new-project)
for the typical flow.

Custom templates: copy `karpathy-wiki` to a new directory under
`.gosidian/templates/<name>/`, edit `_template.toml` (name,
description, prompt, variables) and the files inside. The new
template appears immediately — no rebuild needed.

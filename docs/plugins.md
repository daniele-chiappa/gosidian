# Plugins

A plugin adds node types to the [pipelines](pipelines.md): converting
documents, reading pictures, computing embeddings, talking to a service.
It is an **MCP server** reached over Streamable HTTP, written in any
language and run beside gosidian, usually as a container (IMP-168). The
server calls it as an MCP client; the plugin never sees the vault, only
the files a pipeline hands it.

A plugin's nodes are named `<plugin>.<node>` (`docling.convert`) and run
only once the owner has **accepted the manifest** the plugin serves. A
plugin that later serves another manifest (a new version, other
permissions) stops running until its new manifest is accepted too.

A plugin may also offer **tools** to the agents: gosidian's MCP server
lists them as its own, `<plugin>_<tool>`, in the projects the owner
exposes the plugin in, and forwards each call to the plugin ([Tools](#tools)).

## Registering a plugin

```toml
[[pipelines.plugins]]
name = "docling"                          # its node types: docling.<node>
url = "http://gosidian-docling:8000/mcp"  # the MCP endpoint
token_secret = "docling-token"            # gosidian secret set docling-token
timeout = "10m"                           # default: the step timeout
files_url = "http://gosidian:8080"        # where it fetches files; default [pipelines] files_url
max_concurrent = 1                        # its calls at once; default its manifest's, else none
resources = ["gpu"]                       # shared resources it takes a place in
```

`max_concurrent` and `resources` limit the calls at once, the steps' and
the agents' together ([pipelines](pipelines.md#calls-at-once)).

`GOSIDIAN_PIPELINES_PLUGINS="docling=http://gosidian-docling:8000/mcp,…"`
registers plugins from the environment too. The plugins exist only while
`[pipelines] enabled` is on.

**From the environment alone**, as the [presets](deployment.md#presets)
do, each plugin has variables of its own, named after it in upper case
with `_` for `-` (`vec-qdrant` → `VEC_QDRANT`), so that each compose file
adds its plugins without replacing another file's list:

| Variable | In the file | |
|---|---|---|
| `GOSIDIAN_PLUGIN_<NAME>_URL` | `url` | registers the plugin `<name>` at that MCP endpoint |
| `GOSIDIAN_PLUGIN_<NAME>_TOKEN` | `token_env = "<variable>"` | the plugin's bearer token, in place of a `token_secret` |
| `GOSIDIAN_PLUGIN_<NAME>_ACCEPT` | `accept_sha = "<sha>"` | the manifest you expect (at least its first 8 characters) |
| `GOSIDIAN_PLUGIN_<NAME>_MAX_CONCURRENT` | `max_concurrent` | its calls at once |
| `GOSIDIAN_PLUGIN_<NAME>_RESOURCES` | `resources` | the shared resources it takes a place in, comma-separated |

A plugin serving the manifest its `accept_sha` names, and not that one
accepted yet, is accepted by the next check, by `preset`. You pinned it
together with the image's version, so the server does not wait for you;
any other manifest waits for an owner as before, with a warning in the
log, and `plugin show` says which one the preset expects. When you move
the image to a new version, move its `accept_sha` with it.

A plugin whose manifest depends on your own configuration cannot be
pinned that way: the database plugin names the hosts its preset calls,
and storage lists the sources of its `storage.yaml`. For those,
`gosidian plugin accept --pending` accepts in one command every manifest
waiting, printing first what each reads and calls.

Then read what the plugin asks for, and accept it:

```bash
docker exec gosidian /gosidian plugin show docling
# Plugin:      docling 0.1.0
# SHA:         3f9c2a71d0e4…
# Reads files: yes, the files a pipeline hands it
# Calls:       none (declared: the plugin's container enforces it)
# Nodes:
#   docling.convert (tool convert), files in file
docker exec gosidian /gosidian plugin accept docling 3f9c2a71d0e4
docker exec gosidian /gosidian plugin list
```

`accept` takes the first characters of the sha `show` printed, so you
accept the manifest you read. The accepted manifests live in
`<state-dir>/plugins.json`; `gosidian plugin forget <name>` drops one.
The server checks every plugin once a minute: the Runs window and
`memory_pipelines` show each one's status and node types.

| Status | Meaning |
|---|---|
| `ok` | up, serving the accepted manifest: its nodes run |
| `unaccepted` | up, its manifest not accepted yet |
| `changed` | up, serving another manifest than the accepted one: its nodes fail until you accept the new one |
| `down` | unreachable, a wrong token, or no valid manifest |
| `unknown` | not checked yet |

## Writing a plugin

A plugin serves `gosidian_manifest`, the tools behind its nodes, and the
tools it offers the agents, if any (a node's tool may be one of these too).

### The manifest

`gosidian_manifest` takes no arguments and returns the manifest, as
structured content or as JSON text:

```json
{
  "name": "docling",
  "version": "0.1.0",
  "gosidian": 1,
  "description": "Documents to markdown with docling",
  "nodes": [
    {
      "name": "convert",
      "tool": "convert",
      "description": "A document to markdown; its pictures come back as files",
      "files": ["file"],
      "input_schema": {"type": "object", "required": ["file"], "properties": {"file": {"type": "string"}}},
      "output_schema": {"type": "object", "properties": {"markdown": {"type": "string"}}}
    }
  ],
  "permissions": {"files": true, "network": []}
}
```

| Field | |
|---|---|
| `name` | the name it is registered with: lower-case letters, digits and `-` |
| `version` | any string; a new one asks for a new accept |
| `gosidian` | the manifest format: `1` |
| `nodes[].name` | the node's name: lower-case letters, digits and `_` (at most 32 nodes) |
| `nodes[].tool` | the MCP tool that runs it |
| `nodes[].files` | the settings that name a vault file: the tool gets the file's content in their place. With `file_refs`, a setting may name a list of files instead (1 to 100: vault paths, or entries with a `path`, as `in.list` gives them), and the tool gets a list of references |
| `nodes[].file_refs` | `true`: the tool gets where to fetch each file instead of its content (below) |
| `nodes[].input_schema`, `output_schema` | JSON Schemas of the settings (as a pipeline writes them) and of the output, for the reader and the editor |
| `permissions.files` | the plugin reads the files a pipeline hands it (needed by `files`) |
| `permissions.network` | the hosts the plugin itself calls; empty for none. Declared: whoever runs its container enforces it |
| `sources` | the archives it reads, which the owner binds to IN folders (below): `name`, `kind`, `description`, `changes`, `move`. A manifest with sources may have no nodes |
| `tools` | the tools it offers the agents ([below](#tools)): `name`, `description`, `access` (`read` or `write`), `input_schema`, `output_schema`; with `internal: true`, a tool of gosidian's own, which only its code calls and no agent is offered. A manifest with tools may have no nodes |
| `graphs` | the graphs it offers the views of the graph ([below](#graphs)): `name`, `description`, `input_schema` |
| `apps` | the pages it offers for a window of gosidian's own ([below](#apps)): `name`, `title`, `description`, `url`, `alt_urls`, `note_type`, `bridge`, `block`, `inline`, `engine`. A manifest with apps may have no nodes |
| `permissions.source_hosts` | the hosts the URLs of its sources' files may point at, besides the plugin's own: gosidian reads no file from another (a name or an address, with a port or not) |
| `nodes[].contract` | the common contract the node keeps, a name and a version: `agent-run/1` for an agent ([below](#agent-nodes-agent-run1)), `command-run/1` for a command ([below](#command-nodes-command-run1)) |
| `nodes[].mcp` | `true`: the node's setting `mcp` (`read` or `write`) gets, for the call, a token of gosidian's MCP ([below](#gosidians-mcp-for-a-call)) |
| `permissions.mcp` | the access its nodes may ask gosidian's MCP for: `read`, `write`. Needed by `mcp`; accepting the manifest grants it |
| `max_concurrent` | how many calls at once the plugin bears (a model on one GPU: `1`): its limit until the server's config sets one ([pipelines](pipelines.md#calls-at-once)) |
| `nodes[].max_concurrent`, `tools[].max_concurrent` | how many calls at once of the node's MCP tool the plugin bears, apart from its other tools: an agent with three workers says `3` on its `run`, so a fourth run waits in gosidian's queue, where its time does not run, and its `pr` or a tool that reads its quota does not wait for a worker. The smallest of the nodes and the tool that name the same MCP tool counts, beside the plugin's own limit |

The sha that `accept` takes is the SHA-256 of the manifest as gosidian
reads it: a field it does not know, or the spacing of a schema, changes
nothing.

### A node's call

When a pipeline runs `docling.convert`, gosidian:

1. opens a session with the plugin (bearer token from `token_secret`, no
   redirects followed) and reads its manifest again: one other than the
   accepted one fails the node;
2. calls the node's tool with the node's settings (`with`, expressions
   resolved) as arguments. Each setting listed in `files` names a vault
   file of the pipeline's project, an attachment or a file of its
   [IN folder](in.md), and is replaced by
   `{"name": "1f3c….pdf", "mime": "application/pdf", "data": "<base64>"}`
   (20 MiB at most), or, for a node with `file_refs`, by
   `{"name": "fattura.pdf", "mime": "application/pdf", "size": 1048576, "sha256": "…", "url": "…/api/v1/run-files/<ticket>"}`.
   A file setting the node's `input_schema` declares and does not require
   may be left out, or be an empty list: the plugin then gets none (a
   node without a schema needs each of its files);
3. takes the tool's **structured content** (else its text, read as JSON,
   else `{"text": …}`) as the node's output;
4. stores every **file** in the result as an attachment of the project,
   as the pipeline: an embedded resource with a blob
   (`file:///fig-1.png`, its name from the URI) or an image. The output
   gains `files`: `[{name, path, mime, markdown}]`, and `skipped` for the
   files it refused (an extension attachments do not take, more than 200
   files, more than 100 MiB together). These files start no ingest
   pipeline. A text file of a type attachments do not take (`scheda.md`,
   `page.html`, `out.yaml`: UTF-8, without a NUL) is not stored: it comes
   back in `files` as `{name, mime, text}`, and a node after it writes it
   where it belongs (`{{ agent.files.0.text }}` in a `note.write`). The
   texts of one result are at most `[pipelines] max_output_bytes`
   together, as a node's output; a binary file of such a type stays in
   `skipped`;
5. writes, in every string of the output, a markdown link to one of those
   files by its name (`![caption](fig-1.png)`, also with a title or in
   `<…>`) as gosidian links an attachment
   (`![caption](/vault-files/p/attachments/1f3c….png)`): a note made of
   the output, `{{ convert.markdown }}`, shows its pictures as they are,
   with no step of the pipeline to rewrite them.

**The call's `_meta`.** Every call of a node carries
`gosidian/project`, the pipeline's project, and `gosidian/run`, the
run's id. Only gosidian holds the plugin's token, so a plugin that keeps
data for several projects (an archive of vectors) may trust the project
to keep them apart.

**Language-model tokens.** When `[pipelines] max_llm_tokens` caps a
run, the call carries the tokens the run may still use in its `_meta`:
`{"gosidian/llm_tokens_left": 12000}`. A plugin that calls language models
(an agent) should stay within them, and report what it used in its output
as `usage: {"total_tokens": …}`, as `llm.chat` does: gosidian adds it to the
run's count, so the nodes after it see it, and an `llm.chat` past the cap
fails. A plugin that calls no model ignores both.

### gosidian's MCP for a call

An agent may need the vault while it works: read the notes of its task,
write its report. A node whose manifest says `"mcp": true` takes the
setting `mcp`: `none` (or no setting), `read` or `write`. With `read` or
`write`, gosidian:

1. checks the level against `permissions.mcp` of the accepted manifest:
   more fails the node;
2. mints an MCP token for the call alone: the run's project, the scopes
   of the level (`write` reads too), the `core` tool profile, an expiry at
   the call's deadline, and a name `run-<run>-<node>` that the audit log
   and the `claimed_by` of a handoff show;
3. hands it in the call's `_meta`, with the endpoint as the plugin
   reaches it: `gosidian/mcp_url` and `gosidian/mcp_token`;
4. revokes it when the call returns, however it ends; a token a crash
   left behind expires, and goes with the next one minted.

The token can do what the pipeline can: its project, no more. The
endpoint is the plugin's `mcp_url`, else `[pipelines] mcp_url`, else
`files_url` (or `public_url`) with `/mcp`. A server that runs without MCP
tokens (none created) refuses `mcp`: a first token would turn them on
for every client.

What the agent reads can steer it (prompt injection), so `write` is for
the pipelines that need it, and a plugin should ask for `permissions.mcp`
only with the levels its nodes use.

### Agent nodes: agent-run/1

An agent is a plugin whose node hands a prompt to a model that works in
several turns with tools: Claude Code (`gosidian-claude`), pi
(`gosidian-pi`). A node that declares `"contract": "agent-run/1"` keeps
the settings and the output below, so a pipeline, or the coordinator of a
team of agents, picks an executor without learning each one. A plugin may
add settings and output fields of its own; it lists in its
`input_schema` the values its preset allows (models, effort, tools,
repositories). The JSON Schema is
[`schemas/agent-run-1.json`](schemas/agent-run-1.json).

| Setting | |
|---|---|
| `prompt` | the task (required) |
| `system`, `system_mode` | the role: added to the agent's own system prompt (`append`, default) or in its place (`replace`) |
| `role` | an agent note (`"[[p/agents/dev]]"`): gosidian reads it and gives its body, below its title, as `system`, before the node's own; the plugin never sees the setting ([teams of agents](agents.md)) |
| `model` | one of the models of the plugin's preset, which knows the endpoint each one is on |
| `effort` | how much the model may think: `off`, `low`, `medium`, `high`, `max`, as the plugin lists them |
| `files` | files by reference ([above](#files-by-reference)), in the agent's `in/` |
| `access` | what the agent may do, within its preset: `read` (read and search the files), `edit` (also write them), `exec` (also run commands) |
| `tools` | the plugin's own names of the tools, for finer control; they narrow `access` |
| `max_turns`, `max_seconds`, `max_tokens`, `max_cost` | the limits of the step (`max_cost` in US dollars), within the preset's and the run's tokens left. `max_tokens` counts every token the endpoint bills, those read again from its cache too: on a long step they are most of the count and little of the cost, so `max_cost` is the limit that follows the money |
| `json`, `schema` | the answer as JSON, checked against `schema` when given |
| `repo` | a repository of the preset to work on: `name`, `base`, `branch`, `push`, `pr` (`title`, `body`). The plugin clones and commits; the agent only edits |
| `mcp` | `none`, `read`, `write`: gosidian's MCP for the call ([above](#gosidians-mcp-for-a-call)) |
| `session` | keep the agent's session, to resume it later: `new`, or the `id` of a session an earlier step of the project kept, which the step resumes with what the agent read, did and answered then; one the plugin no longer has starts a new one. Only a plugin whose `input_schema` lists it (`gosidian-claude` from 0.5.0) |
| `agents` | the sub-agents the agent may hand work to: a list of `name`, `description` (when to use it), `prompt` (its system prompt) and `tools` (of the step's tools, those it may use; none: all). They never have more than the step, its tools, MCP token and model, and count in its limits. gosidian fills it for a [role that names some](agents.md#sub-agents), with the role's guides in each `prompt`. Only a plugin whose `input_schema` lists it (`gosidian-claude` after 0.5.1) |

| Output | |
|---|---|
| `text`, `json` | the answer; `json` with `json` or `schema` |
| `files` | the files the agent wrote in `out/`, stored as attachments |
| `model` | `name`, `id` (the endpoint's), `endpoint` |
| `stop` | `done`, or `length` when the model's output was cut |
| `turns` | the agent's turns |
| `usage` | `input`, `output`, `cache_read`, `cache_write`, `total_tokens`: the run counts `total_tokens` |
| `cost` | US dollars: the endpoint's bill when it gives one, else the preset's prices |
| `tools` | how many calls of each tool |
| `denials` | the calls the agent's limits refused |
| `repo` | `name`, `base`, `branch`, `commit`, `changed`, `files` (the paths the commit changed), `insertions`, `deletions`, `pushed`, `pr_url` |
| `executor` | `plugin`, `version` |
| `agents` | with the setting `agents`: each one's `name`, the `tools` it had, those `left_out` and its `calls` |
| `session` | with the setting `session`: `id` (to pass to a later step), `resumed`, `kept` (a later step may resume it; a failed step keeps nothing), `note` (why not, or why a new one started) |

A step that hits a limit (turns, time, tokens, cost) or whose answer is
not the JSON asked for fails the node, with the reason. The error's
structured content says what the step spent before (`cost`, `usage`).

A step that could not work for a limit outside it and its settings (the
provider's key reached its limit, the subscription has no quota left)
says so in the error's structured content, with `wait`: `{"wait":
{"reason": "...", "until": "2026-11-16T00:00:00Z"}}`, `until` when the
plugin knows when the limit ends, else `{"wait": {}}`. In the run of a
[team's task](agents.md#limits) gosidian then holds the step instead of
failing it: it tries again later, in the same attempt. Elsewhere the
node fails as with any other error.

An agent plugin may also have a node `pr` (`repo`, `url` or `number`,
`action`: `merge` or `close`, `delete_branch`), which merges or closes a
pull request its `run` opened, with its preset's credentials: the
pipelines of a [team of agents](agents.md#the-pipelines-of-a-team) call
it through `task.pr`.

### Command nodes: command-run/1

A command node runs a script or a command and gives back what it did:
the tests and the build of a branch an agent pushed (a gate a pipeline
checks before it takes the agent's work as done), or an operation on a
server. A node that declares `"contract": "command-run/1"` keeps the
settings and the output below; a plugin lists in its `input_schema` the
targets and the repositories of its preset, and may add fields of its
own. The JSON Schema is [`schemas/command-run-1.json`](schemas/command-run-1.json).

| Setting | |
|---|---|
| `script` or `command` | a script, run by the target's shell with errors stopping it; or a command and its arguments as a list, with no shell. One of them |
| `target` | where it runs: `local` (the plugin's own sandbox, the default) or a host of the preset |
| `files` | files by reference ([above](#files-by-reference)), in the step's `in/` |
| `repo` | a repository of the preset at a ref, in the step's `repo/`: `name`, `ref` (a branch, a tag or a commit; default its base branch). Its changes are never committed |
| `env` | variables of the script, besides the plugin's own |
| `timeout` | seconds, within the preset's |
| `fail_on_error` | `true` (default): an exit code other than 0 fails the node. `false`: the node gives the code, and the pipeline decides (`when:`) |
| `output_limit` | the bytes of stdout and of stderr the output keeps, their end |

| Output | |
|---|---|
| `exit_code`, `signal`, `timed_out` | how it ended |
| `stdout`, `stderr`, `truncated` | the end of what it wrote, within `output_limit` |
| `seconds` | how long it ran |
| `files` | the files it wrote in `out/`, stored as attachments |
| `repo` | `name`, `ref`, `commit`: the commit it ran on |
| `target` | where it ran |
| `executor` | `plugin`, `version`, `image` |

A step that cannot start (a target or a repository outside the preset,
a ref that does not exist, a host whose key does not match) fails the
node whatever `fail_on_error` says.

A tool result with `isError` fails the node with its text: a retry
policy on the node (`retry`) applies, as to any node. A call lasts at
most the node's `timeout` (5 minutes unless the pipeline sets one) and
the plugin's `timeout`, and never longer than the step timeout: a slow
conversion wants `timeout: 14m` on its node.

A node's output is at most `[pipelines] max_output_bytes` (1 MiB unless
the installer raises it), as any node's: a plugin that makes a long text
should keep it in its output once, not twice.

### Files by reference

A node with `file_refs` fetches each file it is handed with a plain
`GET` of its `url`, without a token: the ticket in the address is the key,
bound to the run and to the file, valid while the step may run (the step
timeout) and gone when the run ends. Ranges and retries work. The plugin
should check the size and the SHA-256 it was given. The URL starts with
the plugin's `files_url`, else `[pipelines] files_url`
(`GOSIDIAN_PIPELINES_FILES_URL`), else the public URL: on the network of
a compose file, `http://gosidian:8080` lets the plugin reach gosidian
directly, not through a proxy that caps the size of an answer. The
plugin then calls that address, which its manifest declares in
`permissions.network`.

### Sources

A plugin may offer **sources**: archives it reads (a Nextcloud folder, an
S3 bucket, a Drive folder), set up in the plugin with their credentials,
which never leave it. `gosidian-storage`, in
[gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins)
(folder `storage/`, image `ghcr.io/daniele-chiappa/gosidian-storage`),
offers WebDAV (Nextcloud), S3, Google Drive and local folders. The owner
binds a source to a project's [IN folder](in.md#sources), where it shows
as a folder:

```bash
gosidian plugin bind storage fatture archive --as nextcloud --write
gosidian plugin list        # the plugins, then the bound sources
gosidian plugin unbind archive nextcloud
```

A source in the manifest:

```json
"sources": [{"name": "fatture", "kind": "webdav", "description": "Nextcloud, the folder Fatture", "changes": true, "move": true}],
"permissions": {"files": false, "network": ["nc.lan"], "source_hosts": ["nc.lan"]}
```

and four tools, each taking the source's name in `source`; paths are
relative to the source's root, with `/`, plain, no hidden segment (gosidian
leaves out the others, but for the batch marker `.done`):

| Tool | Arguments | Result |
|---|---|---|
| `gosidian_source_list` | `cursor` (`""` at first), `limit` | `files: [{path, size, modified, etag, sha256?}]`, `next` (the cursor of the next page; `""` at the last). `size` is `-1` for a file whose size is known only when it is read (a native Google document, exported): `open` then gives it |
| `gosidian_source_changes` | `cursor` | `changes: [{path, size, modified, etag, sha256?, deleted?}]`, `cursor`, `more?`, `reset?`; with `cursor` `""`, the cursor of now. Only with `changes` |
| `gosidian_source_open` | `path` | `url`, `size`, `etag`: where to `GET` the file, ranges too, for a while |
| `gosidian_source_move` | `from`, `to` | `path`, `size`, `etag`: the file, or the folder, moved inside the source. Only with `move` |

gosidian checks a bound source every minute (`--every`, at least 20
seconds): its changes from the cursor of the last check when it gives them,
else, and once an hour all the same, its list in full, a page at a time.
`reset: true` asks for the list. A file is new when its content changed:
another SHA-256 when both have one, else another etag or size. An etag
should stay the same when a file only moves.

The bytes of a file stay in the source until a node, a download or a
plugin with `file_refs` reads it: gosidian then asks `gosidian_source_open`
for a URL and reads it in ranges, streaming what it reads, with nothing on
its disk. A plugin node fetches a source's file through its run's ticket,
as any file: it calls gosidian, never the source. The URL must be http(s),
without credentials, on the plugin's host or a host of `source_hosts`;
gosidian follows no redirect, and an answer of `401`, `403`, `404` or `410`
asks for another URL once. For S3, `open` can give the archive's presigned
URL; for the others, an address of the plugin that streams the file.

gosidian moves a source's files only with a binding's `--write`, only
inside the source (a target outside it is read inside it), and never
deletes them.

### Tools

A plugin's tools are for the agents that use gosidian's MCP server: a
search over the archive the plugin keeps, say. The manifest lists them:

```json
"tools": [
  {"name": "search", "access": "read", "description": "Chunks similar to a text",
   "input_schema": {"type": "object", "required": ["query"], "properties": {"query": {"type": "string"}, "k": {"type": "integer"}}}},
  {"name": "upsert", "access": "write", "description": "Store chunks and their embeddings"}
]
```

- `name` is the plugin's MCP tool: lower-case letters, digits and `_`,
  not `gosidian_…`, and not a node's tool that takes files (an agent has
  none to hand it). The agents see it as `<plugin>_<tool>`, which stays
  within 48 characters (a client prefixes it: Claude Code with
  `mcp__gosidian__`). A plugin may not be named `memory`.
- `access` is the scope a token needs: `read`, or `write` for a tool that
  changes the plugin's data or gives back files, which gosidian stores in
  the project (below).
- `input_schema` is a JSON Schema of type object. It must not declare
  `project`: gosidian adds that argument itself.
- `files` lists the arguments that name **files of the project** (from
  2.89, IMP-184): an attachment or a file of its IN folder, by its vault
  path, or a list of up to 100 by default (`[pipelines] max_plugin_files`;
  paths, or entries with a `path`). The tool
  needs `file_refs: true` and `permissions.files`. A node's tool that takes
  files may be a tool too, when it lists them here.

The owner accepts the tools with the manifest, then **exposes** the plugin
in the projects whose agents may use them:

```bash
docker exec gosidian /gosidian plugin expose vec-pg rag-prove
docker exec gosidian /gosidian plugin list        # … Exposed plugins: PLUGIN PROJECT
docker exec gosidian /gosidian plugin unexpose vec-pg rag-prove
```

A token sees a plugin's tool only when the plugin is exposed in a project
the token reaches, and a `write` tool only when it may write there; the
`core` tool profile sees them too. The tools appear at a client's next
session (or at once, for a client that listens to `tools/list_changed`).

When an agent calls `vec-pg_search`, gosidian:

1. checks the token: its scope, the project (the argument `project`,
   which a token of one project may leave out) and that the plugin is
   exposed there;
2. opens a session with the plugin and reads its manifest again, as for a
   node;
3. calls the plugin's tool `search` with the other arguments as they
   came, and in the call's `_meta` `gosidian/project`, `gosidian/caller`
   (the token's id) and `gosidian/access`;
4. gives the agent the plugin's result as it is (but for the files of a
   `write` tool, below), up to `[mcp] max_plugin_result` (1 MiB unless the
   installer raises it), within two minutes or the plugin's `timeout`;
5. writes the call in the audit log (`plugin_call`, the project and the
   tool), and counts a `write` call against the token's write limits.

**A tool that takes files.** gosidian reads each path the agent gives in
the call's project (a path of another project is read inside this one,
where it is not), and hands the plugin, in its place, where to fetch it,
as a node gets it ([files by reference](#files-by-reference)): the ticket
is bound to the call, and ends with it.

**The files a `write` tool gives back** (embedded resources with a blob,
or images, as a node's) become attachments of the project, written as the
agent (`upload_attachment` in the audit), whether the tool took files or
not (IMP-262; before, only a tool that takes files stored them): an agent
has no way to store the bytes itself. The agent gets the plugin's result
with them as `files` (`[{name, path, mime, markdown}]`, the links to them
by name rewritten as for a node) in place of their bytes, a text of a type
attachments do not take as `{name, mime, text}`; `skipped` lists those
refused. A plugin's preview, for instance, gives back a picture, and the
agent puts its `markdown` in the note. A `read` tool's result comes back
as the plugin gave it.

`memory_pipelines` lists each plugin's tools and the projects they are
exposed in.

### Graphs

A plugin may offer **graphs**: nodes and edges it makes of its data, for
the Graph window and the [```graph blocks](vault/graphs.md) of the
projects the owner exposes it in (`gosidian plugin expose`, as for its
tools). The manifest lists them:

```json
"graphs": [
  {"name": "chunks", "description": "The chunks of a collection, each linked to its nearest neighbours",
   "input_schema": {"type": "object", "required": ["collection"], "properties": {"collection": {"type": "string"}, "k": {"type": "integer"}}}}
]
```

gosidian reads a graph with the tool `gosidian_graph`, the graph's name in
`graph` and the view's arguments in `with`, and the project in the call's
`_meta` (`gosidian/project`). The answer is JSON:

```json
{
  "nodes": [{"id": "c1", "label": "Carburation, idle", "group": "carburation.md", "link": "rag/carburation.md", "text": "Turn the idle screw…"}],
  "edges": [{"source": "c1", "target": "c2", "weight": 0.83}],
  "stats": {"truncated": false}
}
```

- `group` colours the node; `link`, a note of the vault the viewer reads,
  opens it on a click; `text` is what the node shows; `x`, `y` (and `z`),
  about -1 to 1, fix its place, for a layout of the plugin's.
- At most 5000 nodes, 50,000 edges, 8 MiB by default (`[web]
  graph_max_nodes`, `graph_max_edges`, `[pipelines] max_plugin_graph_bytes`
  in [the configuration](configuration.md)). gosidian drops an edge twice or
  to a node the graph does not have, and a link to a note the viewer may
  not read.
- `GET /api/v1/graph?source=<plugin>/<graph>&project=<p>&with=<JSON>`
  serves it to the web UI, kept for 15 minutes (`refresh=1` asks again);
  `GET /api/v1/graph/sources?project=<p>` lists a project's sources. Each
  call is in the audit log as `plugin_call`.

### Apps

A plugin may offer **apps**: a page gosidian opens in a window of its own
for the notes of a type, such as the page-layout editor (the plugin
`layout`), or frames to convert a document into a note ([below](#the-bridge-convert1)).
The manifest lists them, at most 8:

```json
"apps": [
  {"name": "layout", "title": "Impaginazione", "url": "https://layout.example.com/app/",
   "note_type": "layout", "bridge": "layout/2", "engine": "designcraft v0.17.0",
   "description": "Opens and saves a note's design, its pages and the images of the vault it places"}
]
```

- `url` is the page's address, which the browser loads: absolute, `http`
  or `https`, without credentials, query or fragment. Its origin goes in
  the `frame-src` of the web UI's CSP once the manifest is accepted, and
  not before. The page must let gosidian's origin frame it
  (`frame-ancestors`).
- `alt_urls`, at most 4, are the same page at other addresses, each like
  `url`, for a gosidian reached more than one way: a name and the LAN, or
  the LAN and an SSH tunnel. The window opens the address on the host
  gosidian was opened at, else `url`. Their origins go in `frame-src` the
  same way, and `plugin show` lists them.
- `note_type` is the type of the notes it opens: one app a type in a
  manifest. An app of the bridge `layout/2` also lays out the notes no app
  claims, from **Lay out this note**. An app of `convert/1` opens no
  notes, and has none.
- `bridge` is the contract of the messages between the page and the
  window (`postMessage`), a name and a version: `layout/2` (a page
  layout, [page layouts](vault/layouts.md)), `office/1` (a team's map,
  [below](#the-bridge-office1)), `tools/1` (an app that reads its
  plugin's tools, [below](#the-bridge-tools1)), `block/1` (one that also
  saves a fenced block of the note, [below](#the-bridge-block1)) or
  `convert/1` (one that makes markdown of a document,
  [below](#the-bridge-convert1)). The window takes a message only from its
  frame and from the origin of the address it opened, and writes only to
  the note it opened, with the rights of whoever is logged in: the page
  holds no credentials.
- The window frames every app the same way: `sandbox="allow-scripts
  allow-same-origin allow-downloads allow-popups"`, `allow="fullscreen;
  clipboard-read; clipboard-write"`. A plugin does not choose them.
- `GET /api/v1/plugins/apps` lists the apps of the accepted manifests to
  every signed-in account, with each one's `origin` and the plugin's
  `status`.
- A page `about` beside `url` holds the project's references: with the
  bridge `layout/2` the window's bar shows it in a frame that runs no
  script, so it must let gosidian's origin frame it too.
- The window that opens an app is `app:<note path>`, from **Open in the
  editor** on a note of the app's type. A note's design, its window and
  the API it uses are in [page layouts](vault/layouts.md).

#### The bridge office/1

An app of the bridge `office/1` shows a team of agents
([teams](agents.md#a-team)), a note `type: team`, as a map: the plugin
`office` (IMP-233). Every message is an object with `bridge: "office/1"`
and a `type`, and the window takes one only from its frame and from the
app's origin.

The page changes the team through the window (phase C): it sends the
changes, the window keeps them as a draft and has the server check them at
every step, then hands the page the team as the draft makes it. **Only the
window saves**, with the **Save** of its own bar, which shows while the
draft has changes: a page cannot write the team by itself, and plancia
asks before it closes a window with a draft.

From the page:

| `type` | |
|---|---|
| `ready` | the page is loaded: the window answers with `team` |
| `refresh` | the page asks for a fresh `team` |
| `open` | with `path`: the window opens that note of the team's project in the web UI (a task, an agent note, the team note); a path of another project, or not a note, it leaves alone |
| `editing` | `on`: true starts the draft, where the team's `editable` says the person may write it; false ends it, only once it has no changes |
| `edit` | `op`: one change of the team, as `POST /api/v1/fleet/teams/<path>` takes it (below) |
| `undo` | takes the draft's last change back |
| `discard` | throws the draft's changes away |

From the window:

| `type` | |
|---|---|
| `team` | `team`: the team as the server reads it, the answer of `GET /api/v1/fleet/teams/<path>` (below); `theme`: `light` or `dark`; `lang`: the web UI's language. It comes after `ready`, after a `refresh`, when the team's note or a task of its project changes, and every 10 seconds while the window is on screen |
| `error` | `message`: the team could not be read (the note is gone, the reader may no longer read it) |
| `refused` | `index`, `op`, `message`: the server refused a change of the draft, which left it; the others are checked again without it |
| `saved` | `ok`: the window saved the draft (`creates`: the notes it wrote besides the team's), or not: `error` is `conflict` when the note changed since the last check, else the server's message |

While the draft is on, `team` is the `view` of the draft and carries
`draft`: `editing`, `ops` (its changes), `rebased` (the note changed under
the draft since it began, and the changes go on the version it is now),
`block` and `line`, `creates`, `problems` and `palette`, as the answer of
`POST` gives them.

`GET /api/v1/fleet/teams/<path>`, the path of the team's note, answers
the team for whoever may read the note:

```json
{
  "path": "fitness/squadra.md",
  "title": "squadra",
  "line": 9,
  "team": {"path": "fitness/squadra.md", "coordinator": "capo", "split": "context",
           "budget": {"day_usd": 15, "task_usd": 3}, "max_agents": 3, "max_rounds": 5,
           "reopen_on": "serious", "alert": ["#lab/agents"],
           "roles": [{"name": "capo", "agent": "fitness/agents/capo.md", "run": "claude.run",
                      "model": "sonnet", "delegates_to": ["dev"], "approve": "none"}]},
  "problems": [{"line": 14, "message": "role dev: run must be <plugin>.run"}],
  "pipelines": true,
  "spent_today": {"cost_usd": 0.6, "tokens": 3076168, "steps": 4},
  "roles": {
    "capo": {"state": "working",
             "agent": {"path": "fitness/agents/capo.md", "title": "capo", "missing": false},
             "notes": [{"path": "fitness/rules.md", "title": "Rules", "missing": false, "kind": "team_guide"}],
             "tasks": [{"path": "fitness/tasks/20261118-090000-app.md", "title": "The app",
                        "status": "working", "waits": ""}],
             "spent_today": {"cost_usd": 0.4, "tokens": 2100000, "steps": 2}}
  },
  "now": "2026-11-18T16:00:00+01:00"
}
```

- `line` is the first line of the ```team block in the note, 0 without
  one; `team` is null when the note has no block or the block does not
  read at all, and `problems` give the lines of the note.
- `team` has the fields of [a team](agents.md#a-team), the roles in the
  block's order, each role's `agent` a vault path.
- `rooms` are the team's [rooms](agents.md#rooms), each with its `name`,
  its `path` and its `view`: the room's team as this message gives a team
  (without rooms of its own), or null when its note is missing or the
  person may not read it.
- `pipelines` is false while the pipelines are off: then no task waits
  and nothing is spent, and `spent_today` is missing.
- `roles` has every role of the team. `state` is the first that holds:
  `waiting` (a task waits for a person, `input-required` or `review`),
  `held` (a task submitted or at work waits, the reason in its `waits`: a
  budget spent, a limit of agents, the tasks it depends on), `working` (a
  run holds a task), `queued` (a task is ready and no run holds it yet),
  `idle`. `notes` are the [guides and skills](agents.md#guides-and-skills)
  its agent receives, in their order, after the role's
  [profile](agents.md#profiles) when it has one, each with its `kind`
  (`profile`, `team_guide`, `guide`, `skill`), `missing` when it is no
  note of the project and
  `not_skill` for a skill whose note is no `type: skill`; `sub_agents` its
  [sub-agents](agents.md#sub-agents), when it names some, with `missing`
  and `not_agent` for a note that is no `type: agent`, and in `problems`
  what else its run would say of it; `sub_agent_problems` what it would say
  of all of them (an executor that takes none). Both need the pipelines on,
  and neither keeps a draft from being saved;
  `unexposed_tools` the role's [tools](agents.md#a-roles-tools) whose
  plugin is not exposed in the project. In `team`, a role's `tools` is
  `null` when the block names none (every plugin of the project) and `[]`
  for none. `tasks` are its
  open tasks, at most 20, the most recently
  changed first; `spent_today` what the steps of its tasks' runs spent
  today, in the server's [time zone](configuration.md#time-zone).
  `fields` are the fields the block writes for the role: the others it
  has come from its profile.
- `etag` is the version of the team's note, `editable` whether the
  person may write its project and so change the team from the map.

`POST /api/v1/fleet/teams/<path>` takes a draft of the map: the changes
of the team's block since the version `etag`, which the server checks,
and writes when `save` is true, for whoever may write the project
(IMP-233, phase C):

```json
{"etag": "1795069…-1204", "save": false, "ops": [
  {"op": "set", "role": "dev", "field": "model", "value": "sonnet"},
  {"op": "add_role", "role": "verifica", "profile": "reviewer"},
  {"op": "set", "role": "capo", "field": "delegates_to", "value": ["dev", "verifica"]}
]}
```

| `op` | |
|---|---|
| `set` | `role`, `field`, `value`: a field of the role ([a team](agents.md#a-team)); without `role` a field of the team (`coordinator`, `split`, `max_agents`, `max_rounds`, `reopen_on`, `alert`, `approvers`, `guide`, `budget.day_usd`, `budget.task_usd`). `null`, `""` and an empty list (but `tools`', `skills`' and `agents`', which say none) take the field away |
| `add_role` | `role`, and `profile` and `run` when given: the profile's executor and agent, or the first role's executor and the agent note `agents/<role>.md`, which the save writes when it is missing |
| `rename_role` | `role`, `to`: the delegations and the coordinator follow |
| `remove_role` | `role`: it leaves the delegations; not the coordinator |
| `add_room` | `room`, `path`: a team of the project becomes a [room](agents.md#rooms) |
| `create_room` | `room`, and `coordinator`, `roles`, `run` when given (lead; lead, dev; the first role's executor): a new team, the notes `memory_create_team` writes, becomes a room |
| `remove_room` | `room`: it leaves the delegations; its team's note stays |

A role with open tasks is neither renamed nor taken away: the server says
which tasks to finish or give to another role first.

The server changes the block's YAML and writes again only the entries
that change: the other lines stay as the note writes them, comments and
blank lines too, and so do the fields the map does not know. The answer:

- `view`: the team as `GET` gives it, read from the draft, the notes the
  save writes among them;
- `block` and `line`: the new block and where it starts in the note;
- `etag`: the version the changes were made on; `changed`: the note
  changed since the draft's `etag`, and the changes go on the version it
  is now;
- `creates`: the notes the save writes besides the team's (an agent's, a
  room's team and its pipelines); after a save, those it wrote;
- `problems`: what keeps the draft from being saved, each with its `line`
  in the note, and its `role` or `room`: the block's problems, an agent
  note, guide, skill or sub-agent missing, a skill or a sub-agent of
  another type, a room without a coordinator or with rooms of its own;
- `palette`, without `save`: the project's `profiles` (each with the
  `name` a role writes and its `fields`), the `teams` that may become
  rooms, the executors `runs` of the accepted plugins, the `skills` and the
  `agents` (the notes `type: agent`, for a role's sub-agents).

A change that cannot be made answers 422, with `details.op` the index of
the change; a save on another `etag` 412; a save with problems 422.

#### The bridge tools/1

An app of the bridge `tools/1` shows what its plugin keeps: a watch's
health data (the plugin `zepp`), an archive's statistics. Its page asks
the window, and the window calls the plugin's **read tools** in the
project of the note it opened, with the rights of whoever is logged in:
the page holds no credentials, reaches no other plugin and writes
nothing. Every message is an object with `bridge: "tools/1"` and a
`type`, and the window takes one only from its frame and from the app's
origin.

From the page:

| `type` | |
|---|---|
| `ready` | the page is loaded: the window answers with `note` |
| `refresh` | the page asks for a fresh `note` |
| `call` | `id` (a string of at most 64 characters, or a number), `tool` (the plugin's tool, as its manifest names it), `arguments` (an object, at most 16 KiB of JSON): the window answers with `result`. At most 4 calls are under way at once; one more is answered `busy` |
| `open` | with `path`: the window opens that note of the note's project |

From the window:

| `type` | |
|---|---|
| `note` | `note`: `path`, `project`, `title`, `etag` and `frontmatter` (the note's, as JSON; `{}` without one), which says what the page shows (a view, a window of days); `theme`: `light` or `dark`; `lang`: the web UI's language. It comes after `ready`, after a `refresh`, when the note changes, and when the theme or the language does |
| `result` | `id`, the call's; `ok`: `true` with `result`, the tool's structured content (else its text read as JSON, else `{"text": …}`), or `false` with `error`, the server's or the plugin's message (`busy`, `invalid call` for a call that is not one) |
| `error` | `message`: the note could not be read |

`POST /api/v1/plugins/<plugin>/tools/<tool>` with `{"project": …,
"arguments": {…}}` serves the window, for whoever may read the project,
and answers `{"result": …}`:

- only a plugin whose accepted manifest has an app of the bridge
  `tools/1`, exposed in the project (`gosidian plugin expose`), as its
  tools are for the agents;
- only its `read` tools, and none that takes files or is `internal`;
- the call carries `gosidian/project`, `gosidian/caller` (`web:<user>`)
  and `gosidian/access` (`read`) in its `_meta`, waits in the plugin's
  calls at once with the steps' and the agents' (`max_concurrent`), and
  lasts at most `[web] plugin_timeout`;
- the tool's own error answers 422 (`plugin.refused`) with its message; a
  result over `[mcp] max_plugin_result` (1 MiB) answers 502;
- each call is in the audit log as `plugin_call`, the project and the
  tool.

#### The bridge block/1

An app of the bridge `block/1` edits what a note keeps as text in a
fenced block: an exercise of Gesto in ` ```gesto `, written in YAML so an
agent writes it too. It is `tools/1` with one block of the note more:
the manifest names it, and the page reads and saves only that one.

```json
"apps": [
  {"name": "gesto", "title": "Gesto", "url": "https://gesto.example.com/app/",
   "note_type": "gesto", "bridge": "block/1", "block": "gesto", "engine": "gesto 0.1.0"}
]
```

- `block` is the first word of the block's info string, lower-case
  letters, digits, `_` and `-`; only an app of `block/1` has it, and it
  must.
- The page talks as with `tools/1`, every message with `bridge:
  "block/1"`: `ready`, `refresh`, `call` (its plugin's read tools, the
  same endpoint and rules), `open`.
- `note` carries `block` too: `name`, `content` (the first block of the
  name in the note, its lines as they are without the fences; `''`
  without one) and `found`.
- The page saves with `save`: `id` (as a call's, optional), `content`
  (the block's new text, at most 256 KiB) and `etag` (the note's, as
  `note` gave it). The window reads the note, rewrites that block alone
  (or adds one at the end of a note without it; a fence grows when a
  line of the content would close it) and writes the note on that etag,
  with the rights of whoever is logged in, as any edit of the web UI:
  in the note's versions and in the audit log as an update of the note.
- The window answers `saved`: `id`; `ok: true` with the note's new
  `etag` (the same when nothing changed), or `ok: false` with `conflict:
  true` and the note's `etag` now (the note changed since the page read
  it: the page reads it again with `refresh` before it saves), or with
  `error` (`busy` while another save is under way, `invalid save`, the
  server's message). A note it saved comes back as a `note` too.

#### A block drawn inside the note

An app of `block/1` may also draw its block where the web UI shows a
note (IMP-263): Gesto plays the exercise of a ` ```gesto ` block in 3D,
in the note and in the notes that embed it.

```json
"apps": [
  {"name": "gesto", "title": "Gesto", "url": "https://gesto.example.com/app/",
   "note_type": "gesto", "bridge": "block/1", "block": "gesto", "inline": true}
]
```

- `inline: true` is for an app of `block/1` only. The web UI then frames
  the app's `url`, with `view=inline` in its query beside `host`, `origin`
  and `lang`, in place of each top-level block of that name, in any note
  it shows, the notes it embeds included; a block in a list or a quote
  stays its code. The frame is the window's: the same address on the host
  gosidian was opened at, the same `sandbox` and `allow`.
- A frame runs only while its block is on screen, and one at a time in
  the whole web UI, since each may hold a 3D view: the block clicked last
  while it shows, else the one running, else the most visible. Another
  shows a button that starts it; a block off screen loses its frame, and
  what the page held with it. Under the frame, **Open in the editor**
  opens the app's window on the note the block is written in, and
  **Block text** shows the block as the note keeps it.
- The page talks with `bridge: "block/1"`, read-only. It says `ready`
  (or `refresh`), and gets `note` with `inline: true`: `note.block` is
  this block (`name`, `content`, `found: true`), `note.path`,
  `note.project` and `note.title` are the note it is written in (`''`
  when an embed's note did not resolve), `frontmatter` is `{}` and `etag`
  `''`; `theme` and `lang` as in the window. A new `note` comes when the
  block's text, the theme or the language changes. `edit` asks for the
  app's window on that note. A `call` is answered `result` with `ok:
  false, error: "read-only"`, a `save` `saved` the same way: the frame
  reads no tool and writes nothing.

#### The bridge convert/1

An app of the bridge `convert/1` turns a document into markdown **in the
reader's browser**, before anything is uploaded (IMP-254): the plugin
`docling-rs` serves one, docling.rs compiled to WebAssembly. With such an
app accepted, **New note** has one more kind, **Document**: the reader
chooses a PDF with text, a Word, Excel or PowerPoint document, sees the
text the note will have, and creates it or not.

```json
"apps": [
  {"name": "browser", "title": "docling-rs", "url": "https://docling-rs.example.com/browser/",
   "bridge": "convert/1", "engine": "docling.rs-wasm 2.89.1"}
]
```

- It has no `note_type`: it is handed files, not notes. gosidian uses the
  first accepted one.
- The page is framed out of sight, with the `sandbox` and `allow` of every
  app, and only while a document is being converted: whatever it loads, it
  loads after a document was chosen. gosidian's own pages and their CSP
  carry nothing of the converter but its origin in `frame-src`.
- The document goes from gosidian's window to the page's, inside the
  browser. **The page must not send it anywhere**: gosidian cannot enforce
  that, as it cannot for any app; docling-rs's page has a policy
  (`connect-src 'self'`) that lets it reach only its own address, where
  nothing takes a document.
- To stop a conversion the window drops the frame, and tells the reader
  after 20 seconds of a page that does not answer. The limits on size and
  time are the page's, set by whoever installs the plugin.

Every message is an object with `bridge: "convert/1"` and a `type`. The
page says `ready`; the window answers with one `convert`: `id` and `file`
(a `File`). From the page, with the same `id`:

| `type` | |
|---|---|
| `progress` | `stage`: `loading` (the converter) or `converting` |
| `converted` | `markdown`, where a picture is `![caption](fig-N.png)`; `title`; `pages` (0 for a kind without) and `tables`, counted; `thin_pages`, the numbers of a PDF's pages without text; `missing_pictures`, how many could not be kept; `pictures`, each `name` (`fig-N` and `png`, `jpg`, `gif` or `webp`), `mime` and `data` (an `ArrayBuffer`); `engine`, its name and version |
| `failed` | `code`: `no_text` (a scan), `too_large` or `timeout` (with the `limit`, bytes or seconds), `unsupported`, `locked` (a password) or `unreadable`, with `detail` |

On **Create** the window uploads the document, unless the reader unticks
it, and its pictures, as attachments of the project, and writes the note:
the document's markdown with the pictures linked, and in its frontmatter
`title`, `source` (a link to the document) and `converter` (the engine).
A document is held to the size of an attachment (`[uploads]
max_attachment_bytes`). An attachment that arrives starts the pipelines
`on: ingest` of the project, here too: one that converts each PDF or DOCX
makes its own note of the same document, as the form says.

### What gosidian does not do for a plugin

- It does not run it: the plugin is a container or a service its owner
  starts, with the network it needs, nothing more.
- It does not pass secrets: a plugin that calls a paid service keeps its
  own key, a source its credentials.
- It does not let it read the vault: the plugin gets the files a node
  names, in the pipeline's project, or a ticket for each, and gives back
  files and data. A tool gets the arguments of the agent's call, and a
  ticket for each file of the project its `files` arguments name.

## The docling plugin

`gosidian-docling` ([gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins),
folder `docling/`, image `ghcr.io/daniele-chiappa/gosidian-docling`) converts
PDF, DOCX, XLSX, PPTX, HTML and images to markdown with
[docling](https://github.com/docling-project/docling), on the CPU, its
models inside the image. Since 0.2.0 it takes its file by reference, any
size up to 512 MiB. Its node `docling.convert` takes `file`, `ocr`
(default true), `pictures` (default true), `max_pages` and
`images_scale`, and returns `markdown` (a picture is `![caption](fig-N.png)`),
`title`, `pages`, `tables` and `pictures` (`name`, `page`, `caption`);
its pictures come back as files.

A pipeline that turns each PDF or DOCX arriving in the project into a
note, its pictures described by a vision model (a describe that fails
leaves the pictures without a caption, `on_error: continue`):

````markdown
---
title: Arrivals
type: pipeline
---

```pipeline
trigger: {on: ingest, kinds: [pdf, docx]}
nodes:
  - id: convert
    use: docling.convert
    with: {file: "{{ trigger.file }}"}
    timeout: 14m
    retry: {attempts: 2, backoff: 1m}
  - id: describe
    use: llm.describe
    each: "{{ convert.files }}"
    with:
      image: "{{ item.path }}"
      prompt: "Describe this figure of a document in two sentences, in Italian."
      max_tokens: 300
    on_error: continue
  - id: compose
    use: starlark
    with:
      input: {markdown: "{{ convert.markdown }}", files: "{{ convert.files }}", captions: "{{ describe }}"}
      code: |
        md = input["markdown"]
        captions = input["captions"] or []
        for i, f in enumerate(input["files"] or []):
            caption = ""
            if i < len(captions) and captions[i]:
                caption = captions[i].get("text", "")
            link = "](/vault-files/" + f["path"] + ")"
            if caption:
                link += "\n\n> " + caption
            md = md.replace("](" + f["name"] + ")", link)
        output = md
  - id: save
    use: note.write
    with:
      path: "documents/{{ trigger.stem }}"
      title: "{{ convert.title }}"
      body: "{{ compose }}"
```
````

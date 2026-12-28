# Changelog

All notable changes to gosidian are documented here. The format loosely
follows [Keep a Changelog](https://keepachangelog.com/); dates are
`YYYY-MM-DD`; versions follow [SemVer](https://semver.org/). Skipping
releases? [docs/upgrading.md](docs/upgrading.md) lists, version by
version, what an upgrade asks of you.

This file is the single source for per-release notes — each GitHub Release
pulls its body from the matching section below. There are no separate
`RELEASE_NOTES_*` files.

## [2.199.0] — 2026-12-28 — "documents"

A document becomes a note in the browser, secrets that belong to projects,
directory accounts tied to the person, and faster runs, queries and starts
(2.197.0 to 2.199.0). Pull the image and restart; the indexes are not made
again, and `jobs.db` and `in.db` change by themselves at the first start.

**Before the update, read [upgrading](docs/upgrading.md)**, from 2.197.0
on. What most installations meet:

- the secrets saved until now belong to no project, and the notes that use
  them (`secret_header`, a bot's `keys` or `signed`) stop until the owner
  gives each to its projects with `gosidian secret assign`;
- an entry of `[pipelines] http_allowlist` must name its host whole;
- gosidian refuses a command line it does not understand, with exit code 2;
- with LDAP sign-in, disable the accounts of who left before the update;
- pipelines that did not start until now may start: those past the first
  500 notes of a vault, and those of IN batches held by an unreadable file;
- with the presets, `gosidian plugin accept --pending` afterwards.

### Added
- **A document becomes a note without being uploaded first**
  ([plugins](docs/plugins.md#the-bridge-convert1)): **New note →
  Document** converts a PDF with text, a Word, Excel or PowerPoint document
  in the browser, shows the text, and uploads the document and its pictures
  only on Create. A plugin does it, through the new bridge `convert/1`:
  `gosidian-docling-rs` 0.2.0, with its `CONVERT_PUBLIC_URL` set. The kind
  shows only with such a plugin accepted. A scan is sent to the server's
  conversion, and of a PDF only the text is read.
- **PowerPoint presentations as attachments**: a `.pptx` is taken like a
  `.docx`, in the web UI, the uploads of the agents and the pipelines
  `on: ingest` that name it among their `kinds`.
- **The lint reports tasks that wait for one another in a circle**
  ([agents](docs/agents.md)): the rule `task-cycle`, a warning, names the
  open tasks whose `depends_on` go round, which would never start.

### Changed
- **Runs, pipelines, the office and the IN folder answer sooner**: on
  20,000 runs the page of the latest ones takes 0.3 ms instead of 172 for
  the owner, and 0.7 instead of 47 for a member of five projects. With 5,000
  tasks a tick of the pipelines goes from 0.36 s to 0.17, a claim from 0.46
  to 0.21, and the map of a team with five rooms from 1.7 s to 0.12. 20,000
  small files in an IN folder are taken in in 4.7 s instead of 68, and with
  5,000 steps queued taking the next ones reads 23 ms instead of 71.
- **Queries on the frontmatter no longer wait for each other, nor for the
  writes**: with eight at once on 20,000 notes the median wait goes from 57
  ms to 0.3.
- **A start no longer reads the whole audit log** for the authors of the
  notes, only the lines added since the last one: with 5,000 notes and
  100,000 lines it goes from 0.59 s to 0.16. The first start of each release
  still reads it whole.
- **A command line gosidian does not understand is refused**
  ([configuration](docs/configuration.md#cli-reference)): a misspelt command
  started a server, and most commands left out the arguments they did not
  know. They now end with exit code 2 before they do anything, and name the
  argument and, when one is close, the command meant. `gosidian help` lists
  the commands.
- **`import-vault` ends with exit code 1 when it did not copy everything**,
  and its last line counts what it left out.
- **A second `Ctrl-C` or `SIGTERM` ends the server at once**
  ([deployment](docs/deployment.md#stopping)), without waiting for the last
  git push. `docker stop` works as before.
- **A service's `Retry-After` is honoured up to an hour**
  ([pipelines](docs/pipelines.md#nodes)); `[pipelines] max_retry_after` sets
  another ceiling.
- **A step that brings the server down is not run at every start for ever**
  ([pipelines](docs/pipelines.md#what-a-run-leaves)): after three such
  starts it fails and says so. Stopping or updating the server never counts.
- **A task that waits for a person keeps waiting when its agent's lease
  ends** ([agents](docs/agents.md#outside-agents)): one in `input-required`,
  `review` or `backlog` went back to `submitted`, and its work was done
  again.

### Fixed
- **Every pipeline is listed, and starts**: in a vault with more than 500
  pipeline notes those after by path were left out, with nothing to say so.
- **A folder of the vault that the server may not read no longer keeps it
  from starting**
  ([deployment](docs/deployment.md#a-folder-the-server-cannot-read)): it is
  skipped with a line in the log.
- **A stop of the server at the wrong moment loses less**: the callback, the
  count and the `on: run` pipelines of a run that had just ended, the
  `on: in` pipelines of a batch that had just closed, and a run or a task
  left between two writes are taken up at the next start. A callback may
  come twice, with the same `run`. The last git commit has the last writes,
  and a start that refuses its configuration runs nothing first.
- **A file of an IN folder that cannot be read says why, and no longer holds
  its batch** ([the IN folder](docs/in.md#how-files-arrive)): it has status
  `error` with its reason, and is new once it reads.
- **IN folders**: a `plugins.json` that did not read for a moment made the
  files of the bound sources new again; two folders whose names differ by
  case alone were mixed; a file dated 1 January 1970 was new at each scan;
  the `.done` marker could be used up too early.
- **Tasks and objectives**: a task held by an agent gone silent can be taken
  again by its path; no sub-task waits for its own objective or for itself;
  a title that YAML reads as something else, or a code block left open in a
  report, no longer breaks the note; a coordinator's run that fails says so
  in its objective.
- **Discussions**: `max_turns` and `per_agent` count all the messages, not
  the last 200; `messages.keep` trashes the discussion's own messages only;
  no message is behind its reader's cursor; an agent woken again reads what
  was written while it answered, and the block shows a message written just
  before one's own.
- **Pipelines**: an automation's action is done once; a canceled run starts
  no other step; `max_llm_tokens` holds between the elements of an `each`,
  and a failed try counts its tokens; `llm.describe_media` keeps what was
  written in a note while the model looked at its image; a plugin that
  answers a task's step with an error counts as a failed attempt.
- **What does not answer no longer holds gosidian**: a silent mail server
  stopped the digests until the restart, and a plugin's settings waited
  without end.
- **The web UI**: the Runs window tells how a run ended and draws it on its
  pipeline; the office keeps a change made while its draft is saved; a card
  moved after the question on its run shows once; the kinds of **New note**
  go on a second line on a phone.
- **`import-vault` goes on past what it cannot copy**, says it, and leaves no
  cut file.
- **`token create`, `user add` and `user setup` refuse a stray argument**:
  they left unread every option after it, so a token could reach further, or
  an account have a higher role, than was meant. Look at those made by a
  script.
- **Links and searches**: a link by title follows a title that changes, and
  an embed of a title with a "#" reaches the note its reader may see.
- **`gosidian token list` without tokens no longer says that auth is
  disabled**: without a token every MCP request is refused, unless `[mcp]
  open` is on.

### Security
- **A note uses only the secrets of its project**
  ([pipelines](docs/pipelines.md#secrets)): whoever wrote notes in one
  project could have the server use the secrets of another. A secret now
  belongs to the projects the owner gives it to, and the editor, the list of
  the pipelines and the lint say when one is missing.
- **An LDAP account stands for an entry of the directory, not for a name**
  ([authentication](docs/web-ui/authentication.md#the-account-and-the-directorys-entry)):
  a name given again to another person opened the account of the one who had
  it. The same entry now has the same account under any name, in any case,
  and a disabled one stays disabled. `gosidian user ldap-reset` unties the
  accounts of a directory made again.
- **What a reader may not read stays out of what they get**: whether a note
  of an unreadable project exists could be learned from the backlinks, the
  graph, `memory_hubs`, `memory_path`, `memory_query`, `memory_lint` and
  `memory_global_check`, and such notes moved the order of a search's hits,
  never their content. A plugin's graph now has each reader's links. Who
  reads the whole vault gets the answers they got.
- **`http_allowlist` matches the scheme, the host and the port whole**
  ([pipelines](docs/pipelines.md#what-a-pipeline-may-do)), and the value of
  `secret_header` stays with the host of `url` when a request is redirected.
- **A pipeline's script can no longer stop the server**, and an output too
  deep or too large fails its step before it takes the memory.
- **An agent speaks in a discussion as its own role**, in its team's
  discussions alone, and `/decide` and `/close` need the right to write the
  note.
- **The caps of an upload into IN hold whatever sizes it declares**, and **a
  bot's name stays with the note that holds it**.
- **vue-i18n 11.4.22 and postcss-selector-parser 7.1.8 in the web UI**:
  GHSA-786j-gfwp-vhm5 (medium), in a part gosidian does not use, and
  GHSA-67xj-gfww-g738 (medium), in a build tool that never reaches the
  browser.
- **The presets on the plugins of 26 December**
  ([deployment](docs/deployment.md#presets)): docling 0.5.13, images 0.2.11,
  chat 0.6.0, database 0.7.1, storage 0.2.12, pi 0.5.0, exec 0.2.0, preview
  0.1.10 and notify 0.4.2, with hono 4.13.26 (GHSA-fchq-xxfc-3c5m, low) in
  pi, exec and preview. **pi and exec refuse a repository whose address
  holds a password or a token**: move it to SSH, with a deploy key.

## [2.196.0] — 2026-12-24 — "choices"

A choice with named exits in the pipelines, sub-agents for a role of a
team, a note's images for an agent, faster searches, and less said of
what a reader cannot read (2.195.1 to 2.196.0). Pull the image and
restart; nothing to migrate and nothing read again. MCP clients see the
new words of `memory_get` once they reconnect.

### Added
- **A choice in a pipeline, with named exits**
  ([pipelines](docs/pipelines.md#a-choice)): a `choice` node takes the
  first of its `cases` that is true, or its `default`, and the nodes after
  it start from an exit, `after: [kind.icons]`; those of the other exits
  are skipped. An exit that does not exist, or that leads nowhere without
  `end` saying so, is an error that names the node and the exit. The Runs
  window, the REST API and `memory_pipelines` say why a step was skipped
  (`skip`), and the pipeline window draws the choice as a rhombus with its
  exits, to edit there too.
- **Comparisons in a pipeline's expressions**: `==` and `!=` between two
  references, or a reference and a text in quotes, a number, `true`,
  `false` or `null`. The expressions valid before read the same.
- **Sub-agents for a role of a team**
  ([teams of agents](docs/agents.md#sub-agents)): a role, or its profile,
  names notes `type: agent` in `agents`, and its agent may hand them
  pieces of its work. A sub-agent has the role's model, at most its tools
  and MCP token, and the team's and the role's guides; its time and cost
  count in the role's run. A note that is missing or no agent, or an
  executor that takes none, stops the run before the agent and says why; a
  guide that does not fit is left out and the task's report says so. It
  needs `gosidian-claude` 0.6.0 with its manifest accepted; the map of
  `gosidian-office` 0.2.0 shows and changes them. Roles without `agents`
  run as before.
- **An agent sees a note's images**
  ([tools](docs/mcp/tools.md#images-of-a-note)): `memory_get` with `media:
  "images"` returns the text and, after it, the images the note shows as
  MCP image blocks: JPEG, PNG and GIF, scaled down to 1280 pixels on the
  longest side, upright, and without the EXIF data, a phone's GPS position
  included. `images` lists the ones given and the ones left out, with the
  reason; WebP, HEIC, AVIF and SVG are not converted. The caps are settings
  ([configuration](docs/configuration.md)): `mcp.images_max`,
  `images_max_bytes`, `images_max_side` and `images_max_pixels`.
- **The `rag` template can keep the versions of its chunks**
  ([pipelines](docs/pipelines.md#versions-of-the-chunks-and-pruning-them)):
  with `keep_versions: true` in its `pipelines/cut` a paragraph that
  changes or goes away stays in the archive, `superseded`, with the dates
  it held, and the bot answers from the others; `prune_after_months`
  removes them after that many months. The page gives the same two nodes
  for a pipeline of your own. With `gosidian-database` 0.7.0 the graphs
  `chunks` and `docs` show the active chunks, and the option `status` the
  others.
- **Words left out of the `rag` template's search**: `exclude`, a list in
  the node `words` of its `pipelines/answer`, for a word every document
  holds, such as a product's name. The model still reads the question as
  it is. This and the versions above are off as they come, and a project
  made before keeps its own notes.

### Changed
- **Searches are faster**: gosidian cuts every snippet itself, in one pass
  over the note. On 3,000 notes from 1 KB to 3 MB the 95th percentile of a
  search goes from 212 to 61 ms with 10 hits and from 586 to 119 with 50;
  on 3,000 notes under 8 KB the median goes from 1.2 to 1.0 ms and from 2.7
  to 1.9. The hits, their order and the snippets do not change; only in
  notes of 256 KB or more a snippet can start a few words off
  ([benchmark](docs/benchmark.md#the-snippet-in-go-2026-12-24)).
- **The lists of tasks and handoffs read only what they show**: on 5,600
  notes the open tasks take 3.8 ms instead of 14.7, a new task 8.6 instead
  of 24.0, all the handoffs of a project 4.8 instead of 10.4.
- **The web UI draws less and asks less while it is used**: a card dragged
  over a board, a canvas moved or zoomed, the marks of the cut view and the
  picture of a large graph no longer draw again what did not change. An
  HTML note with images of the vault loads its page once per change, and a
  window that closes drops the requests it was waiting to make.

### Fixed
- **A change made from the CLI while the server runs is kept**: the CLI and
  the server each read a state file, change it and write it whole, and of
  two changes in the same instant the last one written dropped the other.
  Of 20 `gosidian plugin accept` at once 6 were kept, and a token revoked
  with `gosidian token revoke` could come back with the last use the server
  was recording. The changes to the tokens, the web sessions, the accounts,
  the projects, the secrets and `plugins.json` now hold a lock among
  processes, on an empty `<file>.lock` beside it. Not on Windows, nor on a
  filesystem without locks.
- **A package import that stops leaves no attachments behind**: when a note
  could not be written, `memory_ingest` with `as: "package"` took back the
  notes only. The attachments it created now go too, with their bytes of
  the quota; a file that was there before stays, as does one a note names.
- **An attachment sent as base64 `data` follows the attachments' limit
  only**, not `mcp.max_note_bytes` too, as every other way of uploading.
- **`memory_ingest` refuses a file too large before it reads it**, not
  after reading it whole in memory.
- **The status tag of a handoff follows its status however the tags are
  written**, in a list on several lines too, whose style, order and comments
  stay.
- **Tasks created at the same instant are all created**, each with its own
  path, and calls at once no longer take an objective past `[agents]
  max_tasks`.
- **`memory_gc_attachments` leaves a file uploaded again** between the scan
  and its removal.
- **The excerpts of handoffs and skills end on a whole letter** in a text
  without spaces, such as Chinese.

### Security
- **Whether a note or a file of an unreadable project exists**: whoever may
  write a note could learn it, never the content, from a link or an embed
  to it, in `memory_outlinks`, `memory_lint`, the bootstrap's broken
  links, `memory_path`, a note moved to another project, and the `media` of
  an image or table note. These now answer as for one that is not there. An
  agent held to one project may see more broken links than before, those
  into projects it cannot read; so may any token for the links into a
  project hidden from MCP.
- **The attachments of a project hidden from MCP stay out of the listings**
  of `memory_list_attachments` and `memory_attachment_info`.
- **A package's attachments respect the folders a token writes in**: a token
  held to some folders could put them in the project's `attachments/`. Such
  a package is now refused, with nothing written.
- **The names in a handoff are data**: a line break in `from_agent`,
  `to_agent` or the token's name could write keys of its own in the note's
  frontmatter.
- **es-toolkit 1.53.2 in the web UI**: CVE-2026-144776 (high), code
  injection through the options of `template()`. mermaid brings the library
  and does not use that function: it was never in the web UI's build.
- **The rag preset on docling 0.5.12 and images 0.2.10**
  ([deployment](docs/deployment.md#presets)): transformers 5.25.0
  (GHSA-p9cj-vqc4-6qf6, high) and GLib 2.88.4-r1 (CVE-2026-58016). Neither
  plugin runs the code the two are about. gosidian accepts the two new
  manifests by itself.

## [2.195.0] — 2026-12-21 — "mentions"

Discussions, continued (2.193.0 to 2.195.0): a woken agent resumes its
own session, a mention can reach a person's phone, a token speaks as its
account, and the web UI shows a message's Markdown. Pull the image and
restart; nothing to migrate. MCP clients see the new words of
`memory_discussion` once they reconnect.

### Added
- **A woken agent resumes its session**
  ([discussions](docs/discussions.md#agents-woken-by-a-mention)): with an
  executor that keeps sessions, `discussion.reply` resumes for each role
  the session of its last answer in the discussion, so the agent has what
  it read, did and answered before, not only the messages it is given; the
  first answer starts one. agent-run/1 takes a new optional setting,
  `session` (`new`, or the id an earlier step gave back), and gives back
  `session` (`id`, `resumed`, `kept`), for a plugin whose `input_schema`
  lists it: `gosidian-claude` from 0.5.0, which keeps a session a week
  from its last step and resumes it with Claude Code's `--resume`.
  `with: {session: false}` on the node starts a new one every time. With
  an older plugin nothing changes.
- **A mention on the phone**
  ([discussions](docs/discussions.md#a-mention-on-the-phone)): a message
  may mention any account that reads the discussion's project, not only
  who wrote in it, and the web UI offers them. A message that mentions
  people starts the project's pipelines on the new event `mention` of
  `on: discussion` (a discussion of a team or of people alone), which
  tell them: `trigger.tell`, `title`, `text` and `priority` go to
  `notify.send`, with `skip_unknown: true` (`gosidian-notify` 0.4.0) for
  the people its preset does not have. Not its author, and not who has
  the discussion open in the web UI and in sight: the page says so every
  minute (`POST /api/v1/discussions {path, seen: true}`), and for two
  minutes a mention does not ring that phone. The answer to the message
  says whom it told (`wake.told`), and the web UI shows it.
- **A token speaks as its account in a discussion**
  ([discussions](docs/discussions.md#taking-part)): a token an account
  owns (made in the web UI, or a client's OAuth token) writes with
  `memory_discussion` as that person: `as` the account's name, or no `as`
  in a discussion of people alone, which took the web UI's messages only.
  The message is the person's, at their level, the token stamped beside
  it; it wakes, mentions and tells as one written in the web UI, and
  `wait` with `for` the account's name ends on a message that mentions
  it. A run's token and the CLI's speak as roles only. tools/list grows by
  the words that say so.

### Changed
- **A message's Markdown in the web UI**: the web UI shows each message's
  light Markdown as a note's (emphasis, lists, code, links, and links to
  notes resolved for the reader), sanitized as a note is and set compact.
  The note of the day and `memory_discussion` keep the text as written,
  and a woken agent is told that light Markdown shows.

### Fixed
- **A woken agent no longer posts its answer itself**: the prompt of
  `discussion.reply` now says that gosidian writes the agent's answer in
  the discussion as the role's message. An agent could also post it with
  `memory_discussion`, and a resumed session kept that habit.

## [2.192.0] — 2026-12-18 — "discussions"

Discussions: a note where the people of a project talk on a topic, and,
when it names a team of agents, the team's roles too, their agents woken
by a mention and bound by limits. Pull the image and restart; nothing to
migrate. MCP clients see the new tool `memory_discussion` once they
reconnect.

### Added
- **Discussions** ([discussions](docs/discussions.md)): a note `type:
  discussion` whose ```` ```discussion ```` block names the team, if any,
  who takes part and its moderators; its title is its topic. The server
  writes the messages, a note per day in a folder, each with its author,
  the token that wrote it for a role, its mentions, the message it answers
  and its priority; the days older than `keep` go to the trash. Who speaks
  has a level, as Matrix's power levels: 100 for the moderators, the
  team's approvers and the owners, 75 for the chair, 50 for the roles and
  the other people, 0 for the observers. The chair and level 100 pause,
  open and close a discussion; in a pause only people write. The web UI
  shows the conversation as it goes, with a field to write in, mentions, a
  reply and a priority (`/api/v1/discussions`); **New note → Discussion**
  creates one, with a team of the project or none. Agents take part with
  `memory_discussion` (`read`, `wait`, `post` as a role, `status`), in the
  `core` profile. The lint rule `discussion-invalid` and a write of the
  note report a block that does not read or names a role the team has not.
- **Agents that answer one another**: a message that mentions a role, from
  someone who may wake it (people and the chair wake every role, a role
  the chair and those it delegates to), starts the team's pipelines on the
  new trigger `on: discussion`. Their node `discussion.reply` gives the
  role's agent only what it has not seen (the messages since its last one
  and the one that woke it) and writes its answer as the role's message;
  `NO REPLY` writes nothing. The discussion's `limits` bound them:
  `max_turns` agents' messages in a row and `day_usd` pause it, with a
  message of the server's and the team's alert told; `per_agent` and the
  team's budget hold a role; a role woken again within its `cooldown` runs
  when it ends. `memory_create_team` writes the team's two pipelines for
  it. A **resident** role is an agent that listens by itself, for example
  Claude Code on a server of its own: `memory_discussion` `wait` with
  `for` ends on its mention, and the web UI shows whether it is listening.
- **From the conversation to the work**: a message whose first line is
  `/task @role title` creates a task of the team for the role; `/decide
  text` adds a line to the note's `## Decisions`, and `/close summary`
  writes its `## Summary` and closes it.

## [2.191.0] — 2026-12-18 — "links and moves"

A link by name now reaches the note of its own project, a note moved to
another project keeps its folder, and the presets run plugins built again
with BusyBox's and shadow's security fixes. The first start resolves the
links again, with nothing to index again; an agent or a script that moves
notes reads [upgrading](docs/upgrading.md) first. This release covers
2.190.4 too, which was not published on its own.

### Security
- **The presets on the plugins of 18 December**
  ([deployment](docs/deployment.md#presets)): docling 0.5.11, images
  0.2.9, chat 0.5.9, database 0.6.9, storage 0.2.11, pi 0.4.9, exec
  0.1.12, preview 0.1.9 and notify 0.3.2 are their images built again
  with BusyBox 1.37.0-r35 (CVE-2026-124747, high: `wget` resuming a
  download from an FTP server, which no plugin runs) and, in docling,
  shadow 1:4.17.5 (CVE-2026-150246, high: `usermod`, which the image never
  runs). The plugins' code is the same, and their manifests change in
  version and SHA only: the rag preset accepts docling's, images' and
  chat's new ones by itself, as before, and the others wait for
  `gosidian plugin accept --pending`. gosidian's own image already has
  BusyBox 1.37.0-r35.

### Changed
- **A note moved to another project keeps its folder**:
  `memory_move_note` put it at the project's root, and a plan in `plans/`
  took a `memory_rename_note` to go back there, its links rewritten twice.
  `a/plans/x.md` moved to `b` is now `b/plans/x.md`; the new `folder`
  names another folder of the project, `/` its root. At the vault's root a
  note has no folder, as before. A move that would leave the note where it
  is says so, instead of recording a rename
  ([tools](docs/mcp/tools.md), [upgrading](docs/upgrading.md)).

### Fixed
- **A link by name reaches the note of its own project**: with a `squat`
  in two projects, `[[squat]]` and `![[squat]]` went to the first of the
  two in the index, whichever project the link was in: the page showed
  and embedded another project's note, and backlinks, graph, lint and the
  conditions of views counted it. `README`, `hot` or `log` are in every
  project. The project's notes now come first, by title or by file name,
  then the others', by path; a whole path reaches what it did
  ([format](docs/vault/format.md)). A note written later takes the links
  of its project at once, without a restart. The links are resolved again
  at the first start, with nothing to index again: on a test vault of
  30,776 notes, 1,056 links of 77,327 change note, each to its own
  project's.
- **A rename leaves alone the links to another note of the same name**: a
  note that linked the renamed one by its path, and its own project's note
  of that name as `[[squat]]`, had both rewritten. A link by name whose new
  name another note answers now takes the path, and so do the links of a
  note moved to a project that has notes of those names.

## [2.190.3] — 2026-12-17 — "dependency fixes"

Security updates of what gosidian is built with and of two plugins of the
agents preset. The web UI is the same, byte for byte, and the server's code
too: pull the image and restart; nothing to migrate.

### Security
- **vite 8.1.7 in the web UI's build tools**: CVE-2026-140097
  (GHSA-p4f5-76q4-ffq7, critical, exploited in the wild). One request to
  a vite development server open to the network (`--host`) runs code on
  it. Only who develops the web UI with such a server was exposed: gosidian's
  image and binaries are not.
- **minimatch 11.0.10, glob 14.0.7 and semver 7.8.6**, development packages
  of the web UI: GHSA-3924-r96c-gp9w, GHSA-c6wh-w8c3-cv3g,
  GHSA-3g3m-2fjr-6pw4 and GHSA-rfgr-cjwv-66j6.
- **The agents preset on pi 0.4.8 and exec 0.1.11**
  ([deployment](docs/deployment.md#presets)): pi takes the same minimatch
  and semver, exec Alpine's SQLite 3.54.1-r1 (CVE-2026-119586, in a command
  the image does not have). The plugins' code is the same, and their
  manifests change in version and SHA only: `gosidian plugin accept
  --pending` accepts them.
- **BusyBox 1.37.0-r34** in the images of gosidian, pi and exec
  (CVE-2026-38753 and CVE-2026-38754, low).

## [2.190.2] — 2026-12-14 — "faster views and lint, a plugin's app inside the note"

The releases from 2.187.0 to 2.190.2 in one: views over a database that
answer in a fraction of the time, a lint four times faster and a lighter
boot scan; the bridge `block/1`, by which a plugin's app edits a fenced
block of its notes, and draws it inside the note; files a plugin's write
tool gives back stored as attachments; a page that no longer misses a
change made while it opened; DOMPurify 3.5.0 and vue-i18n 11.4.19 in the
web UI; the presets on the plugins of 13 and 14 December, built with Go
1.27.5. Pull the image and restart: at the first start an index no query
uses is dropped, and the notes are not indexed again. In the presets, the
rag preset pins the new SHAs of docling, images and chat; database,
storage, exec and notify ask for `gosidian plugin accept --pending`.

### Security
- **DOMPurify 3.5.0 and vue-i18n 11.4.19 in the web UI**: DOMPurify's
  GHSA-hrxw-jjj6-2g2j and GHSA-qm7q-q8h9-jg8q (a template expression
  could come back when sanitized output was parsed again, with
  `SAFE_FOR_TEMPLATES`) and vue-i18n's GHSA-9qc3-h48f-7h96 and
  GHSA-7356-3q55-jvxm (gaps in the sanitizer of `escapeParameter`). The
  web UI sets neither option, so none of them reached it. vue-i18n's
  moderate GHSA-786j-gfwp-vhm5 (11.4.22) asks for that option and for
  server-side rendering too, which the web UI does not do: it comes with a
  later update.
- **The presets on the plugins of 13 and 14 December**
  ([deployment](docs/deployment.md#presets)): docling 0.5.10, images
  0.2.8, chat 0.5.8, database 0.6.8, storage 0.2.10, exec 0.1.10 and
  notify 0.3.1 are their images built again. Go 1.27.5 fixes six
  advisories of the standard library (GO-2026-7037, -7038, -7039, -7049,
  -7051, -7052) in the Go plugins, and storage takes golang.org/x/net
  0.64.0. Debian's glibc (CVE-2026-100290) and dbus (CVE-2026-120749)
  are fixed in docling, and Alpine's Python and SQLite in exec. The
  plugins' code is the same, and their manifests change in version and
  SHA only. gosidian's own image already had Go 1.27.5 in 2.186.2.

### Added
- **The bridge block/1: a plugin's app edits a block of its notes**
  ([plugins](docs/plugins.md#the-bridge-block1)): an app of a plugin opens
  the notes of its type, reads its plugin's tools as with `tools/1`, and
  gets one fenced block of the note, which the manifest names
  (` ```gesto `, say). The page saves it with `save` on the etag it read:
  the window rewrites that block alone, with the rights of whoever is
  signed in, and answers the new etag or a conflict. The text stays in the
  note, so an agent writes the same block with the note tools.
- **A plugin's app draws its block inside the note**
  ([plugins](docs/plugins.md#a-block-drawn-inside-the-note)): an app of
  the bridge `block/1` whose manifest says `inline` is framed in place of
  each of its blocks where the web UI shows a note, the notes it embeds
  included. The frame is read-only: it gets the block's text, calls no
  tool and saves nothing, and **Open in the editor** opens the app's
  window on the note the block is written in. It loads when the block
  comes on screen, and one runs at a time in the whole web UI, since each
  may hold a 3D view: another shows a button that starts it. **Block
  text** shows the block's text. A note without code of a language the
  web UI does not draw asks the server nothing more.
- **A plugin's write tool may give back files without taking any**
  ([plugins](docs/plugins.md#tools)): the pictures and files a `write`
  tool gives back become attachments of the project, written as the
  agent, and the agent gets their paths and markdown links in `files`
  instead of their bytes, as for a tool that takes files. Before, only a
  tool that takes files stored them, and an agent had no way to keep the
  picture of a preview. A `read` tool's result is unchanged.

### Changed
- **Views over a database answer in a fraction of the time**: a condition
  on a relation (`related contains this`) asked every note of the folder
  for its links; it now starts from the few notes that link there. A
  value most notes have (`status = open`) made SQLite list every note
  with it, the whole vault's, before it used the list: such a value is
  now asked of each note in the scope, while a rare value still starts
  from its notes. The rollups of 300 rows over 600 plans take 0.42 s
  instead of 3.34; a note with six views of three databases reads, views
  computed, in 1.44 ms instead of 22.3; a query by a value 20,000 notes
  have, 0.15 ms over a folder instead of 26.9. A table's links are
  resolved once each (500 rows: 13.3 to 4.7 ms), and a request looks a
  database's schema up once per folder. A note with no views, values or
  embeds, as the web UI opens most notes, renders in 16 µs instead of
  2.66 ms.
- **The lint is four times faster**: every rule read and parsed the
  project's notes again; a run reads them once. The lint of a project of
  26,000 notes takes 8.9 s instead of 66.4, of 34 projects 10.9 s instead
  of 79.5.
- **The boot scan is lighter**: the links are resolved in chunks of
  5,000, each target once a chunk and only the links that change written
  (−55% after a first load, −57% at a restart with nothing changed); a
  note is written with fewer statements, each prepared once a transaction
  (`UpsertMany` −34%). The index of the links' raw targets, which no
  query has used since 2.94.0, goes at the first start: every link
  written paid for it, and the notes are not indexed again. The start of
  the large vault in the release's benchmark takes 2,078 ms instead of
  2,604.
- **A rollup's min and max are what a sort by the field shows first and
  last**: they read numbers as Go does (NaN, Inf and 1e3 among them) and
  compared a mix of values byte by byte, where a view sorted by the field
  orders by the index's types: a min could disagree with the sort on the
  same values. They now follow the sort: dates by instant, numbers, text
  without case, and in a mix a text before the numbers and the numbers
  before the dates ([databases](docs/vault/databases.md)).
- **A project's hubs and a sort by a rollup cost less**: the graph of a
  project reads only its links (its hubs, 19.4 to 2.2 ms), and a sort of
  500 rows on a rollup reads each row's values once (7.27 to 0.91 ms).

### Fixed
- **A page sees what changed while it opened**: a page opens its event
  stream after it read its notes, since 2.186.2 a third of a second
  after, when it has asked the other tabs whether one holds the stream,
  and the server repeats no past event: a change made meanwhile never
  arrived, and a table, the tree or the note itself stayed as it was
  until the next change. The API's answers to a session now carry the
  number of the server's last event (`X-Events-Seq`), and the stream's
  first open asks for the events after the oldest answer the page holds
  (`since` on `/api/v1/events`); when the server no longer holds them all
  (it keeps the last 256), it says `resync` and the page reads again what
  it shows.
- **A row's rollups count with a field named path or name**: a row with
  `path: /opt/app` in its frontmatter counted the notes linking to
  /opt/app, none. The row's own path and name come first.
- **A snapshot of a note with a board shows the board**: it showed "view:
  spec is not valid YAML" in its place, the ```` ```board ```` block read
  as a view.
- **Embeds expand in a note with Windows line ends**: a note saved with
  CRLF kept its `![[note#Heading]]` lines as links, while its outline
  counted them.
- **The graph with other projects' links keeps every node's degree**: with
  `include_cross`, the project's notes came back with a degree of 0 or too
  low in `memory_graph` and the graph view.
- **A point chart links its notes as a table does**: its rows kept the
  note's `.md` and the title's backticks, which opened a code span that
  swallowed the link.
- **A sort of more than four keys is refused even when nothing matches**:
  a query that found no note answered empty instead of the error it gave
  when it found some.

## [2.186.2] — 2026-12-14 — "a lighter web UI, one stream for its tabs"

The releases from 2.185.1 to 2.186.2 in one: a web UI whose first load is
about 21 KB lighter, 14%, with its API client on fetch and most of its
messages sent as plain text; the tabs of a session sharing one event
stream, so that a sixth tab opens over HTTP/1.1; the open mode's guest let
in; a language never chosen that follows the operator's default; the
presets on the plugins of 2026-12-07, with notify rewritten in Go. Pull
the image and restart; nothing to migrate. In the agents preset, notify
0.3.0 asks for an accept (`gosidian plugin accept --pending`); the rag
preset pins the new SHAs of docling, images and chat.

### Security
- **A note's name cannot forge a line of the server's log**: the log line
  of a folder sync that fails, added with the folder's fsync in 2.185.0,
  printed the note's path as it is, and a note's name may hold a line
  end: `a\nvault: …` wrote a second line of the server's own making. The
  path is now quoted, as slog quotes an attribute.
- **The presets on the plugins of 2026-12-07**
  ([deployment](docs/deployment.md#presets)): chat 0.5.7, database 0.6.7,
  images 0.2.7 and storage 0.2.9 take mcp-go 1.6.0 (GO-2026-6911), and
  database bounds a request to its `/mcp` by its own limits, where mcp-go
  would have refused an upsert past 4 MiB; exec 0.1.8 and preview 0.1.8
  take the MCP SDK 1.32.2; docling 0.5.9 takes docling 2.150.1, whose
  text read from a PDF comes closer to its reference on our conversion
  bench. The manifests change in version and SHA only: the rag preset
  pins the new SHAs of docling, images and chat.

### Changed
- **notify 0.3.0 in the agents preset, rewritten in Go**: the same
  manifest but for the version, the same nodes, settings, messages and
  state on its volume, from an image of about 40 MB instead of 296 MB,
  with mcp-go and no Node. Pull it and accept it
  (`gosidian plugin accept --pending`).
- **The web UI's first load is 17.5 KB gzip lighter, 12%**: its API client
  is on fetch, without axios, which went in the first load whole. The
  calls, the 401 to the sign-in, the password and enrolment gates and the
  etag conflict are the same; the pieces of an upload in the IN folder go
  by XMLHttpRequest, which tells their progress. A failed download now
  says the server's reason, where it gave only the status. Four pieces of
  the first load (the catalogs' loader, Vue Router, the web UI's routes,
  Vue's DOM runtime) come in the main one: fewer requests at the first
  visit.
- **The web UI's catalogues are 3.7 KB gzip lighter in the first load**: a
  message with no parameter, link or plural, 1,421 of the 1,658 in
  English, went in the build as the tree vue-i18n compiles, around the one
  text it holds; it goes as the text, which the web UI's runtime, without
  the message compiler, shows as it is. Less to download and to parse at
  the start; the texts are the same.

### Fixed
- **The open mode's guest gets in**: with `GOSIDIAN_OPEN_MODE=readonly`
  the web UI sent the guest to the sign-in at every load, even for a note
  of a public project, since open mode came: the first navigation ran
  before the web UI had asked the server whether it runs open mode. It now
  waits for the answer, at most 3 s, when there is no session. A page that
  needs an account, such as a client's consent, still sends the guest to
  sign in, and the way back leads to the notes it read; with open mode
  turned off meanwhile, the guest is one no more.
- **The sixth tab opens**: each tab held its own event stream, and a
  browser opens six connections to an address over HTTP/1.1, so with five
  tabs open the sixth stayed blank, and in Chromium the other tabs'
  requests waited too. The tabs of a session now share one stream: the
  tabs agree on which one holds it, and it passes its events on; when that
  tab closes, or stops answering, another takes it over and every tab
  reloads what it shows. A server behind a TLS proxy that speaks HTTP/2
  ([deployment](docs/deployment.md#reverse-proxy--tls)) did not have the
  limit. Browsers without BroadcastChannel keep a stream a tab.
- **A language never chosen follows the operator's default**: the first
  visit stored the default as the browser's language, as if chosen, and a
  later change of `i18n.default_lang` never reached that browser. A
  language picked in the Settings stays; one stored before this release
  and other than today's default counts as picked, so nobody's language
  changes with the update.
- **The Query window's suggestions hold beside a note**: a note's headings
  have ids, and a heading such as `## Query fields` took the id of the
  Query window's fields' suggestions. In the strip, with such a note open
  left of the window, the fields gave no suggestions and their labels
  named nothing. The window's ids are now its own.
- **A plugin's app keeps what it has not saved when the language
  changes**: the frame's address named the web UI's language, so changing
  it reloaded the app (the page layout editor, the office, the watch) and
  lost its unsaved work. The address keeps the language the app opened
  in, until it is reloaded; the office's and the watch's apps take the new
  one through their bridge, as they did, and the layout editor at its next
  opening.
- **The IN window's list stays where it was when the folder changes**:
  every change of the IN folder (a file uploaded, a run's status) and
  every action on its files loaded the list from its first page again,
  500 files: a folder scrolled past More lost its place and the files
  shown below it. The list now loads as many files as it showed, page
  after page past 5,000, and the page a More is asking too. More waits for
  a load on its way: clicked during one, it could add the page after the
  old list's end, leaving out the files uploaded meanwhile.
- **A file of a source read during the source's first listing is found**:
  the first listing of a source just bound wrote its files into the IN
  folder's state, then the source's row, by which a read finds a folder a
  source's: a read, a download or a pipeline step that opened one of those
  files in between looked for it on the disk, and did not find it. The
  folder is the source's from before its first listing, and shows as
  checking until the listing ends; a first listing that fails leaves
  neither the folder nor a file of it, and its error is the binding's, as
  before.

## [2.185.0] — 2026-12-07 — "charts in the views, settings in tabs"

The releases from 2.178.16 to 2.185.0 in one: charts drawn from the notes
a view lists; the Settings in tabs, with a tab for each plugin that
declares its own settings, and apps that read their plugin's tools; a
vault indexed in a quarter of the time and read with fewer calls, whose
saves survive a power cut and whose start no broken link, named pipe or
byte order mark stops; a web UI that asks the server less and always shows
the answer asked last; a git push that gives up after a limit; mcp-go
1.6.0, a bound on the size of an MCP request, and the presets on plugins
at their latest fixes. Pull the image and restart. Read the entries from
2.185.0 down to 2.178.16 of [docs/upgrading.md](docs/upgrading.md); in
short:

- the first start re-indexes the vault once, also when you skip 2.184.0,
  and the server answers 503 until the scan ends;
- a synced write costs one more fsync, about 3 ms on our test disk;
- in a frontmatter that is not valid YAML, a key write that the
  line-by-line reader would read back otherwise is refused (422);
- some heading ids on the rendered page change; `[[note#Heading]]` links
  do not;
- a plugin that declares settings asks for a new accept;
- a request to `/mcp` larger than what a tool can take is refused 413;
- `[webauth] open_mode` and `[ldap] url` with a value they do not know
  stop the start;
- a `.gosidian` committed to git leaves it at the first commit: if the
  push token went to the remote with it, revoke it;
- accounts with recovery codes older than 2.178.12 are asked to renew
  them;
- the image starts gosidian under `tini`; a compose file with its own
  `entrypoint` replaces it.

### Added
- **Charts in the views** ([charts](docs/vault/views.md#charts)): a
  ```` ```view ```` block with `as: chart` draws the notes it lists as
  lines, bars or points: `x` names the field along the axis (or
  `modified`, `title`, `path`), `y` up to 8 number fields (none counts
  the notes), `chart` is `line`, `bar` or `point`, `aggregate` how notes
  that share an x combine (`avg`, `sum`, `min`, `max`, `count`),
  `group_by` a series for each value, and `band` (`[low, high]`) the
  range shaded around one line. The axis is time, a number or categories
  by the schema of the database the view lists, else by the values. A
  missing value is a gap, never a zero; notes without an `x` are left out
  and counted under the chart. A chart reads up to 500 notes, from the
  latest `x` when it sets no `sort`; past eight groups, those with the
  fewest notes draw as one series, `(other)`. The server computes the
  points as it computes a table, with the reader's scope; the web UI
  draws them in an SVG of its own, with no chart library: lines broken
  where a value or days are missing, bars from zero (stacked by
  `group_by`, side by side for several `y`), points. The pointer or the
  arrow keys read every series at an x, and a click or Enter opens the
  note behind a value. Under the chart come its caption, the legend from
  two series up, what was left out, and the table of the values. The
  eight colours are checked for colour blindness on the theme presets: on
  Catppuccin Mocha and Tokyo Night all pass, on Catppuccin Latte and
  Solarized Light four fall under 3:1, which the table under every chart
  makes up for. Agents read the caption and the table (`render_views`),
  cut to fit a session file from the latest rows. The chart loads with
  the first note that has one, its words in a catalogue of their own: the
  first load's files are the same, 8 bytes more in gzip for the new
  chunks' names. The skill `design-project-databases` names `as: chart`
  for a trend.
- **The Settings in tabs** ([settings](docs/web-ui/settings.md)): the
  Settings were one long page; they show one tab at a time, as Admin
  does: Account (password, two-factor, my MCP tokens), Appearance (theme,
  language), Projects (the owner's: project access) and Server (git sync,
  trash, languages, read only but for the owner). The tab is in the
  window's address (`/settings/<tab>`) and title. Nothing changes inside
  a tab; a member's read-only notice says where the account's own
  settings are. The tabs' names and the plugin tab's texts take the first
  load from 149,977 bytes to 150,346 (+369), in the English and Italian
  catalogues.
- **A plugin's own settings, saved from gosidian's Settings**: a plugin's
  manifest may declare `settings: {schema, get, set, test?}`: a JSON
  Schema object of up to 32 fields, strings (with an `enum`, or
  `writeOnly` for a secret), numbers and integers (with a `minimum` and a
  `maximum`) and booleans, their `title` and `description` in English and
  in the web UI's other languages (`titles`, `descriptions`), and the
  plugin's internal tools that read, save and check them. A manifest
  whose fields or tools are not so is refused. The owner gets a tab,
  named after the plugin, for each plugin whose accepted manifest has
  settings: the plugin's state, read only (version, state, the projects
  it is exposed in, the accept command while its manifest waits), and a
  form drawn from the schema, its labels in the reader's language. A
  secret is a password field that says only whether one is saved; Save
  sends the fields changed alone, a secret only when typed; Check runs
  the plugin's test of what is saved. The values live in the plugin:
  gosidian hands a secret on and never keeps it, never gives it back
  (even when the plugin's `get` does) and never writes it in the audit.
  `GET` and `PUT /api/v1/plugins/<plugin>/settings` and
  `POST …/settings/test` serve the tab, the owner's alone: a save, up to
  64 KiB, is checked against the schema and goes to the audit as
  `plugin_settings` with the fields' names, never a value. The list of
  the plugins says which have settings, and `gosidian plugin show` names
  them, which of them are secrets and the tools, before the manifest is
  accepted. A manifest that adds settings has another SHA: accept it
  again (`gosidian plugin accept --pending`).
- **Apps that read their plugin's tools: the bridge `tools/1`**
  ([plugins](docs/plugins.md#the-bridge-tools1)): a plugin's app
  for the notes of a type may now show what the plugin keeps (a watch's
  data, an archive's statistics): its page asks the window, which calls
  the plugin's `read` tools in the note's project, with the rights of
  whoever is logged in, and hands the page the note's frontmatter, which
  says what to show. The page holds no credentials and writes nothing.
  `POST /api/v1/plugins/<plugin>/tools/<tool>` serves the window: only a
  plugin with an app of that bridge, exposed in the project, and only its
  read tools that take no files; in the plugin's calls at once, in the
  audit log as `plugin_call`, its result within `[mcp] max_plugin_result`.
- **An account with older recovery codes is told to renew them**:
  codes made before 2.178.12 keep their bcrypt hash, and the
  time it costs, until the set is renewed, and nothing said so. While
  unused ones remain, **Settings → Two-factor** asks for a new set,
  `/api/v1/me` and the sign-in answer carry `"recovery_codes_older":
  true`, and `gosidian user list` shows `yes, renew the recovery codes`.
- **`git.push_timeout`** (`GOSIDIAN_GIT_PUSH_TIMEOUT`): the
  longest a push may take, `5m` unset, from `10s` to `1h`. A remote that
  stopped answering held the push for good, and with it every commit
  after it. At the limit git and its helper for the remote are stopped,
  git sync's status says so, and the commits go on; the next push takes
  what this one left. Over HTTP a remote that sends nothing for half that
  time ends the push first, with git's own message ("Operation too
  slow").

### Changed
- **A save survives a power cut that comes right after it**
  ([durability](docs/configuration.md#durability)): a synced write synced
  its temporary file and renamed it over the note, but left the rename to
  the filesystem's next commit: a power cut in the seconds after could
  lose a new note, or bring back the one before, though the write had
  returned. The folder is now synced after the rename, and the folder
  above each folder the write made, so new folders stay with it; an
  attachment's the same. It costs one more fsync per write: in the
  release's benchmark, the median of an MCP create went from 4.0 to
  6.5 ms, of an edit from 4.0 to 7.0, of an append from 4.0 to 7.0. With
  `vault.durability: batch`, the default, a pipeline step's writes are
  still synced together when it ends, and `syncfs` covers their folders;
  with `always` each of them pays the fsync; `none` syncs nothing, as
  before. A folder's sync that fails does not fail the write, which is
  done by then: the log says it. A filesystem that cannot sync a folder
  (EINVAL, ENOTSUP) has nothing to sync. A rename or a move of a note
  does not sync its folder yet.
- **A frontmatter key is not written where the line reader would read it
  otherwise**
  ([editing fields](docs/vault/databases.md#editing-fields-over-http)): a
  frontmatter that is not valid YAML is read line by line, and a key
  write there refused only a list item holding a comma, which that reader
  splits. An item with a quote or a backslash was written escaped, and
  the line reader, which does not unescape list items, read something
  else: `[a\b]` came back as `a\\b`. Every value written is now read back
  from the whole frontmatter with that reader, and one that reads
  otherwise is refused, with an error that says why and asks to fix the
  frontmatter's YAML first: 422 on `PATCH /api/v1/notes/<path>/frontmatter`
  (a property, a tag or a board move in the web UI), an error for the
  other writers in place (a pipeline's `note.write`, a page layout, a
  team's task). A frontmatter that is valid YAML is written as before.
- **A heading's id on the page is the one links and the outline give it**:
  the page took goldmark's ids, links, sections and the outline gosidian's
  own: `## Step 2 — setup` was `step-2--setup` on the page and
  `step-2-setup` in a link's anchor, and a heading with a link or a tag
  took for id the HTML the renderer had written in its line
  (`see-a-classwikilink-unresolved-hrefnotesnew…`), so an anchor missed
  its heading where the web UI did not find it by its text. The page now
  takes the id of the heading's line as the note writes it, as links do:
  an alias keeps its link's target (`[[Other|alias]]`), and `Vec<T>`,
  `<small>v2</small>` or `&amp;` count as written. A repeated heading
  takes a number, as before; one with no letter or digit is `heading`; a
  setext heading or one in a quote, which the outline does not list, takes
  the id of its text. Links, sections and the outline keep their ids. A
  note of 40 sections renders with 2,675 allocations instead of 2,603, in
  the same time.
- **The index reads a note in a quarter of the time**: what the index
  takes from a note's text, at every save and for each note the boot
  scan finds changed, took 697 ms for the 5,087 notes of a benchmark
  vault, now 169 (−75.8%), with 0.86 million allocations instead of
  3.38. A note's frontmatter was parsed five times or more (title and
  tags, links, fields, each list field, importance) and looked for with
  its pattern three times: it is parsed once. Inline `#tags` are scanned
  from `#` to `#`, where a pattern was tried at every byte. A note's
  headings are found in one pass, with their offsets, so the MCP outline
  no longer scans the note again (a note of 200 sections: 171 to 61 µs).
  Looking for a ```` ```view ```` block in a note whose prose holds the
  word ("review") takes 3.4 µs on 20 KB instead of 51.6. A boot scan that
  indexes the whole vault takes 9.1% less, with 225 MB allocated instead
  of 499. What the index stores is the same, byte for byte, for that
  vault and for a real one of 30,710 notes.
- **A note read costs less**: a note was stat'ed, then opened and
  stat'ed again; it is now read through one open file, its stamp taken
  from that file, so its ETag describes the bytes read even when a save
  renames another file in meanwhile. The media and table check that runs
  at every read, MCP and HTTP, parsed the frontmatter three times even
  with both kinds off, the default: it now returns at once (5,087 notes,
  245 ms to 18 µs), and with them on reads it once (−57%). On the
  benchmark vault a cold read takes 14.5% less, with 10.26 MB allocated
  instead of 11.96, and the boot scan of an unchanged vault 9.4% less;
  `memory_get`'s median in the release's benchmark went from 0.37 ms to
  0.29 (−20%), its 95th percentile down 27%. The watcher starts in 7.4 ms
  instead of 24.7 (−70%): it read every file's metadata only to find the
  folders, and a file gone between the listing and that read stopped it.
  An image embed and the attachment list find the projects in the root
  listing the vault keeps (an image found nowhere, 13.0 to 7.9 µs).
- **The web UI asks the server less**: in a probe of eight steps, with
  one tab and with two, 42 requests became 31: opening a note to edit
  8 → 7, a save 4 → 3, a note written elsewhere 2 → 1 in each tab, a new
  note elsewhere 3 → 1, a save with two tabs open 10 → 7.
  - The sidebar read the access levels again at every tree event, that
    is every note anyone wrote, in every tab; it does for an event about
    the whole vault or a project it does not know.
  - A note opened beside its editor was drawn twice, one `POST /preview`
    more per note opened and per reload in each other tab at a save; back
    in View with nothing changed or saved, no preview is asked again.
  - The IN window asked a folder's whole list at every key of a search,
    and up to three times when a folder opened; the search waits for a
    pause of 300 ms, and a folder is asked once.
  - A job event made the runs window read the pipelines of every project
    and the plugins too, four requests where two tell it; a pipeline's
    window read its run twice.
  - The plugins' apps were asked once a minute, answered 404 with the
    pipelines off, the default; they are asked once the server's version
    says the pipelines are on, or did not answer, and a failure is not
    kept for a minute.
  - Every Ctrl+K downloaded the command palette's list again; the list is
    kept until an event says a note, a project or the vault may have
    changed, and shows at once while the new one comes.
  - Inside `[[` every key asked for the note titles; the completion waits
    150 ms, a key typed meanwhile aborts the query, and Ctrl+Space asks
    at once.
  - The board's, the calendar's and the audit's catalogues were merged
    into the messages at every mount, ten times for a note with five
    boards; once a language now.
- **A lighter first load, and a lighter note window**: the first load is
  148,812 bytes in gzip -9 instead of 152,965 (527,081 instead of 543,486
  before compression): the build kept vue-i18n's message compiler, though
  every catalogue is compiled at build time, and its devtools hooks. A
  note window loads the graph, chat, calendar and pipeline blocks with
  the first note that has one: what it loads past the first load is
  95,006 bytes in gzip instead of 133,483 (−29%). The binary no longer
  embeds Vite's manifest, 71 KB nothing read. Three packages nothing
  imported leave the web UI (reka-ui, msw and @types/dompurify), 67
  packages out of the lockfile; `@eslint/js`, which ESLint's config
  imports, is declared.
- **A request to `/mcp` has a size bound** (mcp-go 1.6.0): its body
  may be as large as the largest a tool takes, a package in base64 up to
  `mcp.package_max_bytes` (20 MiB by default), an attachment's base64,
  or a note with JSON's escapes, and 1 MiB more: about 28 MiB by default,
  moving with those settings. A larger one is refused 413; it was read
  whole before. mcp-go's own default, 4 MiB, would have refused such a
  package. A plugin's answer is bounded the same way, by its files in
  base64 up to `max_plugin_files_bytes`, its text and its graph, where
  mcp-go's default, 32 MiB, would have refused a conversion with large
  files.
- **A write made through gosidian reaches git a debounce sooner**:
  the watcher saw the file a few milliseconds after the write
  and started the commit's debounce again, a whole debounce more for
  every write gosidian had already noted. A change a noted write accounts
  for now leaves the timer alone; any other change pushes it back as
  before.
- **The MCP check of a member's token costs a fifth**: a token
  with no project list read the vault root at every request, 20 µs with
  20 projects and 110 with 200. The listing is now kept while the root's
  mtime stays, which a project made, renamed or deleted, from outside
  too, changes: 3.8 µs and about 10.

### Fixed
- **A note that starts with a UTF-8 byte order mark has its frontmatter
  read**: some editors on Windows write the mark, and every reader then
  lost the frontmatter: no title, tags or fields in the index, the
  frontmatter in the full-text body, and on the page a heading made of
  its lines. The parser, the rename of a project, the import of a
  package, `memory_todos` and the web UI (a note's tag warnings, the
  frontmatter the bridge `tools/1` hands an app, a page layout's fields)
  now read it after the mark. A key write keeps the mark first and edits
  the frontmatter after it, where it put a second frontmatter before the
  mark; removing the only version key leaves the mark and the text. A
  package's note keeps its own frontmatter, where the import put a new
  one in front of it, and one without a frontmatter gets its title from
  its first heading, not from the file name; `memory_todos` no longer
  takes the frontmatter's lines for the body, or a YAML comment for a
  heading. A note with the mark and no frontmatter has its first heading
  read, on the page, in the outline and by `memory_get_section`, where
  the mark made it a paragraph. The index's version is 14: the first
  start re-indexes the vault once.
- **A named pipe, a socket or a device with a note's name no longer stops
  the server**: the boot scan opened every note listed, and the open of a
  named pipe waits for a writer: a pipe `x.md` in the vault kept the
  server from ever starting, and a request reading or writing it waited
  forever. A socket `x.md` could not be opened (ENXIO) and stopped the
  start. A note is now opened without waiting, and anything but a
  regular file is no note: a read answers 404, where it answered 500 with
  the vault's path, the scan passes it over, and a write puts a note in
  its place. A folder with a note's name stays an error.
- **A broken link in the vault no longer stops the server at start**: the
  boot scan failed, and the server exited, at a note it listed and could
  not read as a file: a symbolic link `x.md` to nothing (a git checkout
  can leave one) or to a folder, a link to itself, a note removed while
  the scan ran, or one whose folder had become a file. Each counts as a
  note gone, dropped from the index if it was there.
- **A folder renamed in its case alone keeps its notes in the index**:
  renaming `p/docs` to `p/Docs` dropped the notes just indexed under the
  new name, since the index's match ignores ASCII case, until a restart
  or an edit of each.
- **A rename leaves code alone**: renaming a note or a project read the
  fences its own way, not as the index reads them: a ```` ```` ````
  block showing a ```` ``` ```` sample had its link rewritten, and the
  real link after the block was left pointing at the old name. A
  ```` ``` ```` line in a frontmatter value (a block scalar) hid the
  links after it from the rename, though the index counts them. A
  project's rename also looked for links in IN folders, in a state folder
  under a visible name and in hidden notes, which no listing shows: it
  could not rewrite them, and counted them as not rewritten.
- **Code in a note renders and indexes as CommonMark reads it**:
  - a line with an odd number of backticks got one more: ``Use ` for
    code`` rendered " for code" as code, and a code span over two lines
    came out cut in two;
  - a callout written inside a code block (`> [!note]`) rendered as the
    callout's HTML, in the code;
  - a run like ```` ```js``` ```` opened a block, where CommonMark, and
    so the page, reads inline code (a backtick fence's info string holds
    no backtick): the rest of the note was code for the index (no link,
    tag or heading after it), the sections, the views and the embeds.
  With the frontmatter's fix below, the index's version is 13: the first
  start re-indexes the vault once (30,178 notes in 63 s on a test
  vault).
- **A frontmatter whose closing `---` ends the file is read**: the
  pattern wanted a line end after it, while the vault and the frontmatter
  writer accept such a note: a write succeeded on it while the index saw
  no title, tags or fields, and the page showed the block as text. A
  pipeline's `note.write` with `frontmatter_merge` on such a note dropped
  its frontmatter; it keeps it, closed.
- **A project's note count leaves out hidden notes**: the count in the
  list of the projects, in the command palette and in
  `memory_list_projects` took in hidden notes, which the listings, the
  index and the reads never show. The vault's five walks (the notes, a
  project's notes, the counts, the bases and canvases, a project's
  attachments) share one, with one set of filters.
- **A note moved to a trash on another disk is not lost**: the note is
  copied there, then removed. The copy lost the error of its close,
  which a full disk can wait for, so the note went after a cut copy; a
  failed copy stayed in the trash as an entry listed and restorable; a
  note that could not be removed after its copy was said discarded while
  it stayed in the vault. A failed copy is now removed, and the discard
  fails with the removal's error.
- **An attachment from a file on the server is read up to the cap**:
  `memory_upload_attachment` with `source_path` or `bridge_filename` read
  the whole file, then refused it past `uploads.max_attachment_bytes`: a
  file of gigabytes went into memory for a refusal. It reads one byte
  past the cap at most; the answer is the same.
- **A diagram's problems come in a stable order**: two problems of one
  position (the `x` and `y` of a matrix item, the `x`, `y`, `w` and `h`
  of a layout's position) came out in either order from one read to the
  next, in lint and in the write notices. They follow the fields.
- **A template's bot and pipelines are not the global project's**
  ([templates](docs/vault/global-projects.md#templates-live-in-the-global-project-too)):
  the notes under the public global project's `templates/` are what
  `memory_project_scaffold` copies into a project. The bots' service took
  the `rag` template's bot for one of global's, and logged at every
  change that its pipeline `global/pipelines/bot.md` was missing; the
  templates' pipelines were listed as global's, in `memory_pipelines` and
  the Pipelines window, with their problems, and would have run with
  `use_pipelines` on in global. They are neither now, as they were
  already no skill or agent for the bootstrap; one asked for by name says
  it runs once copied into a project. Without global projects the folder
  is an ordinary one.
- **The web UI shows the answer asked last**: an older answer landing
  after a newer one replaced it. A note window showed a preview of text
  already replaced, or an older reload's version, and the next save got
  412; the runs window listed every project's runs under a filter chosen
  meanwhile, and a run opened while another loaded got that one's steps;
  the node catalog came back old after a plugin was accepted; the next
  page of an IN folder went into the folder opened meanwhile; a piece's
  preview, the accounts, the audit after Apply, Reset or a new order, a
  note's history and a graph's sources came back over newer ones. Each
  drops an older answer now.
- **A change the server refused is not shown as saved**:
  - a tag change queued behind one refused, because someone changed the
    tags meanwhile, still sent its list: the refused tag was written
    anyway and theirs lost. The changes queued behind a refused one are
    dropped, and the field shows the tags of now and says so;
  - a board move refused put the order of before over a view drawn
    meanwhile; it goes back only on the view the move was made on;
  - a settings save refused replaced the whole form with its error,
    hiding what was typed; the error shows beside Save, and the form
    stays;
  - a role or a TOTP policy refused in the users' table stayed in its
    select, as if saved; the select shows the saved one again.
- **The windows that edit a block tell a change from a resync**: the
  diagram, pipeline and calendar windows took a resync of the event
  stream for a change of the note: one with unsaved edits got a false
  changed-elsewhere banner, a clean one reloaded for nothing. And the
  event of their own save, when it came before the reply, was taken for
  someone else's. They compare the note's etag after a resync, and hold
  what comes during a save until the reply, as the note window does; the
  calendar window reads its times again after a resync, since its rows'
  notes may have changed in the gap.
- **Smaller things of the web UI**:
  - a graph opened from a block in a note put its filters in the address
    and title of the sidebar's graph, or nowhere; it uses its own window;
  - a graph or a chat block kept what it read at the mount after its code
    changed (a project or a filter in its YAML, in the split editor or by
    an agent); it follows its code;
  - typing the name of a new row put the focus back in its title after
    the first key, and ticking an option of a multi-select put it on the
    first box; the focus is given once;
  - two images pasted at once, both `image.png`, could end up swapped;
    each lands where it was pasted;
  - Copy in View copied the unsaved draft while the window showed the
    saved note; it copies what View shows, as Download does;
  - an upload paused and resumed during the wait before a retry sent the
    file twice, and a later pause could not stop it; an upload cancelled
    while it opened stayed open on the server, its files attached to a
    job already gone, and showed in IN as interrupted. It is cancelled
    there as soon as its id comes;
  - the recent notes were no longer kept once the sidebar had been
    unmounted (a sign-out and back, the password or TOTP gate);
  - the version button's warning read the versions of the panel's last
    opening, even on another note: a pinned version deleted elsewhere was
    never shown in warning;
  - the sidebar kept the width of the move before the last when the
    pointer was let go quickly;
  - Edit of a diagram or a calendar in a note's preview, and Export, did
    nothing and said nothing when the note did not load, the block was
    gone or the drawing could not be exported; each says why, and an SVG
    export with no drawing says that;
  - the owner's insights badge had an English tooltip in every language.
- **`note.write` keeps the frontmatter of a note it appends to or merges
  into** ([what a run leaves](docs/pipelines.md#what-a-run-leaves)): it
  read the note's frontmatter into a map and wrote it back, so a date
  became a date and time (`created: 2026-12-04` →
  `2026-12-04T00:00:00Z`), the keys took another order and form, and a
  person's note a step appended to (an agent's diary) got `pipeline` and
  `pipeline_run` as if the pipeline had made it. Now only the keys the
  step sets change, line by line; the origin goes only on a note a
  pipeline made. A map value still takes the frontmatter through YAML
  whole.
- **The CLI's times in the server's zone**: `plugin show` and `plugin
  list` (an acceptance, a bound source, an exposure), `secret list`, the
  pipeline tokens and `token list`/`token show` printed UTC with no zone
  while the notes follow `TZ`; they now print the server's zone, the one
  of the note times ([time zone](docs/configuration.md#time-zone)), with
  its name (`2026-12-04 11:04 CET`), and the days in it. The state keeps
  them in UTC as before.
- **Moving the state dir out of the vault moves all of it**:
  from `<vault>/.gosidian` to `GOSIDIAN_STATE_DIR`, the files of the
  features that came after the first list stayed behind, and the server
  started them empty: the secrets, the plugins' accepted manifests, the
  calendars' links, the chat bots, the jobs, the marks, the IN folders'
  state and the fonts. They move now; a database with its `-wal` and
  `-shm`, all three or none, even when a copy fails or the process ends
  halfway (the next start undoes the move and makes it again), and a
  folder whole, its links as links. One already in the new
  state dir stays in the vault, and the log says so.
- **A write that comes while the server shuts down is in its last
  commit**: once stopping, git sync noted the write but asked
  for no commit, and the shutdown's commit found nothing to do; a
  pipeline step put down by the shutdown, made to land before that
  commit, waited for the next start.
- **Spaces around a variable's value are not part of it**:
  `GOSIDIAN_GIT_ENABLED="true "`, from an env file for instance, was off
  in silence, and a number, a duration or a choice with a space was
  refused. Every `GOSIDIAN_*` value is now read without them, but for
  the two passwords, LDAP's bind and self-improve's SMTP, which may hold
  them.
- **`open_mode` in the file is checked**: only
  `GOSIDIAN_OPEN_MODE` was, and `[webauth] open_mode` other than `off`
  and `readonly` (`"ReadOnly"`, `"on"`) left the server closed in
  silence. Now it does not start, and says why.
- **A save of the second factor that fails changes nothing**:
  an enrolment, a renewal of the recovery codes and a reset changed the
  account in memory before the save, and kept it when the save failed:
  after a failed renewal, the old codes no longer worked in that process,
  and the new ones had never been shown.
- **No more git processes left as zombies in the container**:
  gosidian was the container's PID 1, and the helper git leaves behind
  when a push fails was never reaped: one zombie at the start and one per
  failed push, for instance while the remote was down, until the next
  restart. The image now starts gosidian under `tini`, which reaps them
  and passes the signals on; a compose file that sets its own
  `entrypoint` keeps it.
- **A `max_report` under 16384 without `max_prompt_report` no longer
  stops the server**: `max_prompt_report` took its default,
  16384, before the file and the environment were read, and the check
  refused it against the lower `max_report`. Unset, it is now 16384, or
  `max_report` when lower; a value set by hand over `max_report` is
  refused as before.
- **The automations of the databases past the first 500 run**:
  the automations read one page of the index, the first 500
  database notes by path, and the databases after them never fired.

### Security
- **A tab whose session was revoked goes to the sign-in, and a sign-out
  leaves no folder names behind**: the server refuses the event stream of
  a session revoked or ended, and the browser closed it for good; the tab
  asked for it again, every 30 s at most, as long as it stayed open,
  still showing the account's notes. Once the stream is refused, one
  ordinary request now asks for the session, and its 401 ends it and goes
  to the sign-in, as for any request. The keys of the folders open in the
  tree and of the folded row views name what the account could read, and
  stayed in the browser at the sign-out: the next account found them, and
  a project of its own with the same name opened as the other had left
  it. They go with the rest of the account's state; a folder closed takes
  its key away.
- **The agents preset on pi 0.4.7** ([deployment](docs/deployment.md#presets)):
  pi 1.5.2 pins minimatch 11.0.3, whose GHSA-cf2h-pxjq-68xw (high, a long
  wildcard pattern took quadratic time to compile) and two moderate
  advisories 11.0.9 fixes; pi 0.4.7 takes it through an override, with
  the MCP SDK's patch release 1.32.2. The plugin's code is the same, and
  its manifest changes in version and SHA only: pull the image and accept
  it (`gosidian plugin accept --pending`).
- **The presets on plugins with busybox 1.37.0-r32 and OpenSSL 3.5.10-r0**
  ([deployment](docs/deployment.md#presets)): chat 0.5.6, database 0.6.6,
  images 0.2.6 and storage 0.2.8 in rag and storage, exec 0.1.7,
  preview 0.1.7 and notify 0.2.6 in agents, built again for
  CVE-2026-140044 and CVE-2026-107494, CVE-2026-121482 and CVE-2026-84786
  (high). The plugins' code is the same, and their manifests change in
  version and SHA only: the rag preset pins the new SHAs of images and
  chat; elsewhere, pull the images and accept them
  (`gosidian plugin accept --pending`).
- **mcp-go 1.6.0** (GO-2026-6911): its default HTTP clients followed a
  cross-origin redirect with their headers and tokens. gosidian's one
  MCP client, to its plugins, already refused every redirect, so the
  advisory stayed accepted until a fix; with 1.6.0 it is gone. With it
  come modernc sqlite 1.62.0, goldmark 1.8.7, yaml 3.0.6 and x/term
  0.48.0.
- **minimatch 11.0.9 and ws 8.23.0 in the web UI's build tools**: a high
  advisory of each (GHSA-cf2h-pxjq-68xw, a long wildcard pattern took
  quadratic time to compile; GHSA-37g9-w4hg-h9qr) and two moderate ones
  of minimatch. ESLint, glob and happy-dom bring them; neither is in the
  image.
- **With LDAP on, a sign-in's time no longer tells a local account from
  a directory's name**: a local account paid a bcrypt and no
  directory, a name for the directory the directory and no bcrypt, and a
  name the directory does not have stopped after the search: against an
  OpenLDAP on the same host, 47.0 ms for a local account, 1 to 2 for the
  others. Every sign-in now pays one bcrypt comparison and one round in
  the directory: a local account's is a decoy, the search for the name
  and the service account's bind, which succeeds (never the entry, whose
  lockout a wrong bind would feed, and no failure for the directory to
  count). The four cases take 47.2 to 47.9 ms, 50 to 51 with StartTLS or
  `ldaps://`. One deadline of 10 s holds for a whole round, set on the
  socket: a directory that does not answer, or that accepts StartTLS and
  then says nothing, held a sign-in a minute or with no end; now 10 s,
  a local one and a directory's alike. A verified StartTLS works (it
  needed `insecure_skip_verify`), and an `[ldap] url` other than
  `ldap://`, `ldaps://` or `ldapi://` stops the start.
- **A commit's or tag's message holds no control character**:
  the messages of `vault.commit` and of a note's tag refused a NUL only,
  so an escape sequence, a backspace or a C1 control went into git and
  played in the terminal of whoever read the log. They are now refused,
  but for the line end and the tab, and so are the bidi controls, which
  reorder what the reader sees, and the Unicode line and paragraph
  separators; a `\r\n` or a `\r` from a client becomes a line end.
- **A committed `.gosidian` leaves git**: with the state dir at
  its default, `.gosidian` inside the vault, git sync never took it out of
  git's index when a commit made before gosidian hid it held it, so the
  push token file and the accounts went on to the remote with every
  change. It now leaves the index at the first commit, as a state dir
  elsewhere in the vault did already; the files stay on disk, and the
  remote's history keeps what was pushed before: rotate the push token if
  your remote holds it.

## [2.178.15] — 2026-12-01 — "presets on OpenSSL 3.5.9-r2"

The rag and storage presets on plugin images with Alpine's OpenSSL
3.5.9-r2; gosidian's code is the same as 2.178.14, whose image already
had it. Pull the images and restart; nothing to migrate. To take the
presets' new plugins, pull their images and accept the changed manifests
of database and storage (`gosidian plugin accept --pending`).

### Security
- **The rag and storage presets on plugins with OpenSSL 3.5.9-r2**
  ([deployment](docs/deployment.md#presets)): images 0.2.5, chat 0.5.5,
  database 0.6.5 and storage 0.2.7 are their images built again, whose
  Alpine packages take OpenSSL 3.5.9-r2 (CVE-2026-107493 and
  CVE-2026-124709, high). The plugins' code is the same, and their
  manifests change in version and SHA only: the rag preset accepts
  images' and chat's new ones by itself, as before, and database's and
  storage's wait for `gosidian plugin accept --pending`. gosidian's own
  image has had OpenSSL 3.5.9-r2 since 2.178.14.

## [2.178.14] — 2026-12-01 — "plugins without their advisories"

The releases 2.178.13 and 2.178.14 in one: the presets on plugins that fix
their advisories, among them a critical one of cross-spawn that only
Windows reaches; a git sync round with fewer git commands; and fixes, of
an automation still queued that stopped the server at its next start, of
the languages' settings that wrote the environment into `config.toml`, of
a pipeline's step taken up again after a restart, of the board's "Move
to…" menu from the keyboard, and several of git sync. Pull the image and
restart; nothing to migrate. To take the presets' new plugins, pull their
images and accept the changed manifests (`gosidian plugin accept
--pending`).

### Changed
- **A git sync round runs two git commands fewer**: no `git status`
  before `git add`, one `git diff --cached` instead of two. On a
  5,000-note vault a round of one note took 46 ms of git, now 36. The
  commit read for the pipelines' listeners is one call, the folders git
  sync takes out of git one `git rm`, and the rows of a due automation
  are sorted on keys made once (a rule of 10,000 rows: 107 ms to 18).
  What is committed and pushed is the same.

### Fixed
- **The board's "Move to…" menu keeps the column chosen**: with the menu
  open from the keyboard, a board drawn again meanwhile (a save that
  ended, the view again after a write) took the focus back to the card's
  own column, and Enter left the card where it was.
- **An automation whose first action is still queued no longer stops
  the server at its next start**: its state was saved without the map of
  what it fired, and the run that ended meanwhile was written into it
  before any tick made it again: a panic at every start, until the jobs
  database forgot the run.
- **`GOSIDIAN_AUTOMATIONS_INTERVAL` of 0 or less is refused**, naming
  the variable, as the other durations are: it reached the ticker, which
  panicked, and the server did not start. In `config.toml` the same value
  still means the default, 5m.
- **Saving the languages in the settings no longer writes the
  environment into `config.toml`**: for a plugin of the file that the
  environment also configures, the saved file took the environment's
  URL, `token_env` in place of `token_secret`, `accept_sha` and
  `max_concurrent`, and the environment's `default` LLM provider took the
  place of the file's.
- **A pipeline's step taken up again after a restart finds its
  executor**: the job runner started before the automations' and the
  pipelines' executors were registered, and a step it took back at once
  could fail with "no executor for kind". It now starts once both are
  in place, with the plugins' limits.
- **Git sync**:
  - a tag is read by its very name: `note/<path>`, no tag, read as the
    last of the note's tags under it (`memory_versions`, a valid version);
    a tag holding a control character is no version, not an error that
    stopped `memory_gc_attachments`;
  - a tracked IN file renamed and grown past 50 MB in the same round
    stays out of git, as one added or modified does;
  - a note named `corrupted.md` that git could not add no longer reads
    as "repository corruption detected" in `/healthz`;
  - the push token file (`gitsync.json`) is read again when it is
    rewritten within the same second as before;
  - a git sync that failed to start no longer keeps every write in
    memory until a restart.
- **Of two wrong values in the environment, the same is told at every
  start**, and `GOSIDIAN_GIT_DEBOUNCE` and `GOSIDIAN_GIT_MAX_WAIT` name
  themselves when wrong.

### Security
- **The agents preset on plugins with cross-spawn 7.1.2, and on pi
  1.5.2** ([deployment](docs/deployment.md#presets)): pi 0.4.6, exec
  0.1.6, preview 0.1.6 and notify 0.2.5 take cross-spawn 7.1.2, which the
  MCP SDK and pi bring: a critical advisory (GHSA-ghv9-86vm-4v8m) that only
  Windows reaches, where an argument passed to a batch file through
  `cmd.exe` could break out of its quotes; the plugins run in Linux
  images. They also take hono 4.13.18 and its Node server 2.1.7, under
  the HTTP transport of the MCP SDK: two moderate advisories of the
  server (GHSA-jpvv-r467-5p4w, GHSA-qv5m-9pm6-hqp3) and five of hono, four
  moderate and one low. pi 0.4.6 also brings pi 1.5.2, whose minimatch
  11.0.3 fixes a moderate advisory (GHSA-g3hv-75wg-m249: a pattern of
  many brace groups expanded into an amplified set of parts). Its
  breaking changes are for pi's extensions, themes and SDK, which the
  plugin does not use; an OpenAI-compatible endpoint no longer gets
  `"tools": []` once a step's tools are off, which vLLM 0.20 and later
  refused. The plugins' code is the same, and their manifests change in
  version and SHA only: an install on the earlier images keeps working,
  and to take these pulls them and accepts the changed manifests
  (`gosidian plugin accept --pending`).
- **The rag and storage presets on plugins without their images'
  advisories** ([deployment](docs/deployment.md#presets)): docling 0.5.8
  takes Debian's fixes of gpgme, krb5 and glibc (high) and
  opentelemetry-api 1.45.2; images 0.2.4 takes libxml2 2.13.9-r5 (high)
  and expat 2.11.0; storage 0.2.6 takes OpenTelemetry for Go 1.47.0 and
  golang.org/x/net 0.62.0. The manifests change in version and SHA only:
  the rag preset accepts docling's and images' new ones by itself, as
  before, and storage's waits for `gosidian plugin accept --pending`.
  storage 0.2.6's arm64 image also starts on arm64, where up to 0.2.5 it
  held the amd64 binary.
- **cross-spawn 7.1.2 in the web UI's build tools**: ESLint and glob
  bring it, and 7.0.6 had the same critical advisory (GHSA-ghv9-86vm-4v8m),
  which only Windows reaches. It is not in the image; only a build of the
  web UI on Windows ran it.

## [2.178.12] — 2026-11-30 — "calendars in the notes"

The releases from 2.171.0 to 2.178.12 in one: calendars written in the
notes, which the server reads, the web UI draws and edits, an `.ics` file
fills and a phone's calendar follows by a secret link, with the dates of
the databases and reminders that start pipelines; a TOTP code that signs
in once, and refused sign-ins whose time no longer tells which names have
an account or that the password was right; the image's Alpine packages at
their latest fixes; and the requests of the web UI and of the agents
cheaper on a large vault. Pull the image and restart. The first start
re-indexes the vault once, and the server answers 503 until the scan
ends: read the entry 2.171.0 of [docs/upgrading.md](docs/upgrading.md).
An account with two-factor on keeps its recovery codes; renew them from
**Settings → Two-factor** to have them stored the new way.

### Added
- **Calendars in the notes** ([docs/calendars.md](docs/calendars.md)): a
  ```` ```calendar ```` block of YAML, in any note or in a note
  `type: calendar`, lists events: a day or days, with hours or without,
  and the rules that repeat them (every N days, weeks, months or years,
  on weekdays, days of the month or the 2nd Tuesday, until a day or for a
  number of times), with the days and periods skipped, cycles of periods
  on and off (three weeks yes, one no) and single times moved, changed or
  cancelled. The rules mean what iCalendar's do (RFC 5545); the hours are
  those of the calendar's zone, the same across the change of hour. The
  server alone computes the days of the repeats: `memory_calendar` gives
  the agents the times between two days, in order, from the notes
  `type: calendar` or the notes named, and shows only to a token that can
  read such a note; `POST /api/v1/calendar` gives them to the web UI, for
  a note or for a calendar being edited. `memory_get` says a note's
  calendars in words with their next times, a write that leaves a block
  with problems says them, and the lint rule `calendar-invalid` lists
  them. The notes of the events (`note:`) are links of the note: the
  index version is 12, and the first start re-indexes the vault.
- **Calendars in the web UI**
  ([docs/calendars.md](docs/calendars.md#in-the-web-ui)): a
  ```` ```calendar ```` block is drawn where it stands in its note, by
  plancia-calendar, in a month, a week, a day or a list (the list below
  600 px); an event's note opens its note, **Code** shows the YAML.
  **Edit** opens the calendar window: a click makes an event or opens
  one, a time drags to another day or hour, and a change to a repeated
  event asks whether it is for that time (a `changes` entry), that time
  and the following, or all of them. The times shown are the server's,
  for the YAML as it is being edited; **Save** writes the block back
  alone, in its full form with an `id` for each event (comments written
  by hand go, and the window says so), and a note changed meanwhile is
  never overwritten. The window's address keeps the view and the day.
  **New note** makes a calendar note. The preview's `diagram_links`
  resolves the notes of the calendars' events too. The calendar's words
  are a catalogue of their own, loaded with it: the first load grows by
  54 bytes.
- **.ics files imported, and calendar links**
  ([docs/calendars.md](docs/calendars.md#importing-an-ics-file)):
  **Import .ics** in the calendar window adds the events of a file from
  Google Calendar, Outlook or another app to the calendar being edited
  (saved with **Save**), and lists what the format does not say and
  stayed out; `memory_ingest` of an `.ics` does it on a note, a new one
  or the first calendar of one that exists, with `dry_run`. The rules,
  the dates skipped, the times changed (`RECURRENCE-ID`) and the zones,
  Outlook's too, come in; an event the calendar has already does not.
  **Calendar link** makes the account's secret address of the note's
  calendars, `/cal/<secret>.ics`, which a phone's calendar subscribes to:
  read only, checked against the account's access at each read,
  revocable from the window and from **Admin → Calendar links**, in the
  audit. The links are off until the admin turns them on
  (`[calendar] feeds = true`); with a link, the lint asks for the `id` of
  each event. `.ics` is an attachment type too.
- **Dates from the databases in the calendars**
  ([docs/calendars.md](docs/calendars.md#dates-from-the-databases)):
  `sources` in a calendar brings the rows of a database on the days of a
  date field, `{from, date, end, title, where}` as a view selects them,
  read with the reader's scope. In the web UI a row is drawn in outline,
  apart from the events; a click opens its note, and in the calendar
  window a drag to another day moves its date fields, checked against the
  values seen. `memory_calendar` gives the rows with their note, source
  and field; a calendar link gives them as all-day events. The lint and
  the writes say a source's conditions that do not read.
- **Reminders in the calendars**
  ([docs/calendars.md](docs/calendars.md#reminders)): `remind`, of a
  calendar for the events that write none and of an event (`[]` for
  none), says how long before each time a reminder goes: `0` at the
  start, `15m`, `2h`, `1d`, `1w`, up to 4 of them and 4 weeks before. An
  all-day event takes days only, at the calendar's `remind_at` (09:00
  without it). There is no default. The server works out when they go
  from the same times as the views: `memory_calendar` and
  `POST /api/v1/calendar` give each time its `reminders`, and
  `memory_get` and the lint say them; an event with reminders needs an
  `id`. The web UI's form has a Reminders field (the calendar's, none, or
  the event's own), and moving or cutting an event keeps them. A pipeline
  `on: calendar` sends them (the next entry). The bootstrap's calendar
  example writes one.
- **Pipelines on a calendar's reminders**
  ([docs/pipelines.md](docs/pipelines.md#on-a-calendars-reminders)):
  `trigger: {on: calendar}` starts one run per reminder, in its minute,
  of the notes `calendars` names or of every note `type: calendar` of
  the project. The calendar says when, the pipeline to whom and how, most
  often with a plugin's `notify.send`. `trigger` holds the time as
  `memory_calendar` gives it, the lead, when the reminder goes, when the
  time comes in words in the instance's language (`in 15 minutes`,
  `tomorrow at 10:00`) and the key of the reminder, which starts each
  pipeline once, after a restart too; a reminder missed by more than 10
  minutes is not sent late. A pipeline starts at most 100 runs a minute,
  the others in the next minutes. Without a pipeline that takes them, or
  with the pipelines off, `memory_get` and the writes of a calendar with
  reminders say that nobody is told. The schedules and the calendars are
  looked at a second into each minute, not up to a minute after it.
- **Reminders in .ics files**
  ([docs/calendars.md](docs/calendars.md#reminders)): the calendar links
  give an event's reminders as `VALARM`s to show, in each time changed
  too (`-PT15M`; `-P1D`, the day before at the same hour; an all-day
  event's from its midnight at `remind_at`, `-PT15H`), so an app that
  keeps them reminds by itself. An `.ics` imported, in the calendar
  window or with `memory_ingest`, brings the `VALARM`s an app shows or
  sounds before an event's start as its `remind`; the hour of a new
  calendar's all-day reminders is the file's. The others stay out, each
  with a code of its own in the import's `left_out`: `alarm_kind` (an
  e-mail), `alarm_absolute`, `alarm_end`, `alarm_repeat`, `alarm_after`,
  `alarm_far`, `alarm_many`, `alarm_hour`.

### Changed
- **The requests of the web UI cost less on a large vault**: on a vault
  of 5,600 notes in ten projects, for a member of five of them,
  `GET /api/v1/me/access` takes 48 µs instead of 9.8 ms, the tree of the
  project a write touched (each open tab asks for it after every write)
  1.9 ms instead of 5.0 ms, `/api/v1/projects/{name}` 0.5 ms instead of
  4.9 ms, `/api/v1/tags` 3.3 ms instead of 8.3 ms, and the owner's
  `/api/v1/admin/users` with 22 accounts 0.4 ms instead of 103 ms. Those
  routes walked every project's folder to count notes they did not show,
  or only to tell whether a folder exists; a project's tree read every
  note of the index; the tree looked for each note's folder among its
  siblings, 42 ms for 5,000 notes in one folder (1.6 ms now); a reader's
  access was worked out note by note; a database's rollups worked out
  the reader's scope again for each row; an export read each note twice;
  a large JSON answer was copied before going to gzip. The answers are
  the same.
- **The bootstrap and the listings cost less on a large vault**: on the
  same vault, `memory_bootstrap` takes 4.2 ms instead of 18.9 ms,
  `memory_list_notes` and `memory_notes_by_tag` without a project 4.8 ms
  and 6.6 ms instead of 21 ms, and `memory_get` of a note without embeds
  389 µs instead of 439 µs. The bootstrap counted the broken links from
  every unresolved link of the vault, with a LIKE per attachment
  extension (111 ms for a project of a tenth of a 10,000-note vault,
  3.1 ms now); it read every note of the vault with a tag for its plans,
  skills and agents, and every note of the project to count them. The
  listings read the projects hidden from MCP for every note, a lock and a
  stat each, and `memory_batch_get` looked up a folder's database again
  for each of its rows. The results are the same.
- **A read in a project with databases costs a third**: every
  `memory_get`, and every read and write of a database's row, looked up
  the project's databases in the index and parsed each one's YAML, to
  know whether the note is a row and with which views. The index now
  counts its writes, and the list of a project's databases is asked again
  only after one; each database note is still read from its file every
  time, and its YAML parsed once per text. `memory_get` of a note in a
  project with three databases takes 107 µs instead of 374 µs, of a row
  59 µs instead of 325 µs. The results are the same.
- **An MCP call over HTTP checks its token once**: the bearer guard
  validated the token and narrowed it to its account's access, and the
  context of each JSON-RPC message did it all again, a SHA-256, two file
  stats and, for an account's token without projects, a read of the
  vault's root. The guard now hands the token it checked to the message,
  on both transports; a request whose body takes more than 2 s to arrive
  has its token checked again, so a token revoked meanwhile counts, as
  before. A tool sees the same token.
- **Access checks cost less, and stop holding up other requests**:
  - an audited write no longer waits for the audit page, or
    `memory_audit_tail`, to decode the whole log: it waited for all of
    it, and the log never rotates. With 50,000 entries, from 2.6 ms of
    wait to 13 µs;
  - a sign-in checks the password outside the accounts' lock: a change
    made meanwhile waited for it, and every request reading an account
    behind the change. A request's account read while the two overlap,
    from about 18 ms of wait to 0.2 ms;
  - an MCP request narrows its token with one access check per project,
    not two, and builds no reasons it then drops: from 24 to 22 µs and
    from 84 allocations to 64;
  - a reader's grants on a project are read under one lock; the lists of
    the web UI (search, note titles, queries, history, pipelines) check a
    reader's access once per project.
- **The file tree keeps its list of bases and canvases**: it walked the
  whole vault, or the project, for its `.base` and `.canvas` files at
  every request, a quarter to two fifths of its time on a vault of 5,600
  notes, and the web UI asks for the tree again at every write in the
  vault. One walk is now kept for 30 s. The watcher drops it when a base
  or a canvas changes on disk, or a folder holding one comes or goes, and
  now tells the web UI, whose tree showed such a file only at its next
  reload; the server's own folder moves (a project renamed or deleted, a
  folder to the trash or back) drop it too. A base or a canvas changed on
  disk also asks git sync for a commit, as a note does. On a vault the
  watcher cannot follow, such as a network share written from another
  machine, a new base or canvas reaches the tree within 30 s.
- **Rows whose rollup asks the same query share it**: a view or a query
  with rollups ran one index query per row and rollup; rows whose
  relation points at the same notes, or a rollup that does not read
  `this`, now ask it once per table. On 200 rows pointing at 10 notes, a
  sum rollup went from 56 to 16 ms. A rollup that counts the notes
  pointing at each row (`… contains this`) still asks one query per row.
- **A note's blocks are looked for only when their name is in it**: each
  write and read of a note looks for its view, diagram, calendar, graph
  and chat blocks, one scan of its lines each, 53 µs for a note of 20 KB;
  a note without the name of a kind of block skips that scan (3.4 µs).
  The notes a write leaves about its calendars read the blocks once, not
  twice, and nothing for a note without one: 132 µs before, 3.4 µs now.
- **A note's type is read one way everywhere**: the frontmatter's `type`
  when the note has the key, whatever its case, and without it a tag
  `type:<x>`, as `memory_query` already did. Before, four readings
  disagreed:
  - the bootstrap's skills, agents and active plans, `memory_skills`,
    `memory_refresh_hot`, the handoffs and the insights read the tag
    alone, so a skill with `type: skill` and no tag was not listed;
  - the lint took the field or the tag, exactly, so `type: Pipeline` was
    no pipeline for it, and `type: doc` with the tag `type:pipeline` was
    one; `calendar-invalid` and the notice about reminders nobody sends
    read calendars in two more ways;
  - the server's checks of boards, tasks, iterations, teams, profiles,
    pipelines, a team's skills and image and table notes read the field
    alone, exactly, while the lists they came from were the index's: a
    pipeline with the tag alone was listed and then refused as "not a
    pipeline note".

  A database note keeps its convention, `type: database` with the tag
  `type:index`, which still keeps it out of `unlinked-mentions`. A note
  whose field and tag say different types is of the field's, and one with
  the tag alone is now taken by the server's checks too.
- **The filters of the notes list combine**: `GET /api/v1/notes` took one
  of `tag`, `project` and `prefix`, the first in that order, and left the
  others out without a word, so `?tag=type:plan&project=alpha` gave the
  plans of every project the reader sees. A note now passes each filter
  given. `project` and `prefix` match a folder by its exact name (before,
  `?project=Alpha` gave the notes of `alpha`) and a trailing `/` is
  dropped. The OpenAPI spec now documents the list. A client that passed
  two filters gets fewer notes.
- **A project hidden from MCP stays out of `memory_recent` and
  `memory_backlinks`**, as it stays out of the other listings: they gave
  the paths and titles of its notes, and `memory_recent` did not refuse
  it when named. The recent notes leave it out before their limit, so a
  page stays full. A note of a hidden project is still read by its path:
  the flag hides it, it does not forbid it. The bootstrap no longer names
  `.cursor/rules.mdc` among the instruction files it looks for: in a
  hidden folder, and no note, it was never found.
- **The JSON answers read `Accept-Encoding` as the web UI's files do**:
  one function for both, by RFC 9110: gzip with a weight above zero, or
  `*` with one when the header does not name gzip. A client that sends
  only `*` now gets a large JSON answer in gzip, as it got the files, and
  `gzip;q=0, *` gets neither compressed: the files went in gzip against
  the header's own refusal.
- **`/metrics` counts every API route under its own family**: 18
  families added after the list was written counted as `/api/v1/other`
  or `/api/v1/admin/other`: `attachments`, `chat`, `cut`, `fleet`,
  `folders`, `fonts`, `in`, `layouts`, `marks`, `oauth`,
  `pipeline-check`, `pipeline-nodes`, `pipelines`, `plugins`, `run-files`
  and `runs`, and `admin/fonts` and `admin/teams`. They have their series
  now, and a test keeps the families the router's. A dashboard that read
  `other` finds less there.
- **`memory_calendar` names what it gives**: its description now lists
  `text`, `reminders` and a row's `end_field`. A time no longer carries
  `event`, the index of the event in its block, which only the web UI's
  editor uses.
- **A state file that no longer parses is said in the log**: a tokens,
  sessions, accounts or projects file broken by a hand edit left the
  server on what it read before without a word, and was read again at
  every request. It is said once, and read again when it changes; the
  server keeps what it read before, and its next save writes that over
  the file, as before.

### Fixed
- **A calendar of many dates on a rule with `times` reads in
  milliseconds** ([docs/calendars.md](docs/calendars.md#limits)): each
  date skipped or changed was checked against such a rule by walking it
  from its first date, since its times count from there, so a block with
  thousands of them, within the 256 KiB a block may hold, kept the server
  busy for minutes at each read, view, lint or feed. The rule is now
  walked once, to its last time, and each date is looked for from its
  own period; the pauses of the feed and an `.ics` import's exceptions
  likewise. A daily rule of 99,000 times with 100 dates skipped and 100
  changed reads in 17 ms instead of 3.5 s, a year of it shows in 19 ms
  instead of 0.85 s, and its feed comes in 34 ms instead of 1.7 s.
- **A large .ics file is read and written in milliseconds**: the import
  joined each folded line to the line built so far, copying it again, so
  a file with an attachment of 1 MB in base64 took over a second and 7.5
  GB of copies, and one of 10 MB, the most an import takes, minutes. A
  long description written to a calendar link copied the rest of its
  line at each fold. Both are now linear: 2.4 ms and 0.23 ms for 1 MB and
  200 KB. A value that is not UTF-8 no longer keeps the link's writer
  folding forever. When a rule's BYHOUR, BYMINUTE and BYSECOND all differ
  from its DTSTART, the import's note names the first of them, not one at
  random.
- **The calendar window takes the event clicked or dragged**: a time
  names its event by its index in the block, and right after a save that
  added an event before others (a cut from one time on, a new event) the
  times shown were still the previous YAML's until the new ones came in:
  a click opened another event's form, a drag moved another event.
  plancia-calendar 0.3.0 takes no click or drag on an event's time until
  its times are those of the YAML shown.
- **A calendar's times in one order when the clocks go forward**: an
  hour written in the hour they skip is the later hour it is (02:30 is
  03:30). Its order depended on where it was read:
  - `memory_calendar` put it after 03:10;
  - the calendar window put it before, and after only when the calendar
    had sources;
  - the next times of `memory_get` put it before.

  All of them now put it after, and a calendar cut at its first times
  keeps the right ones. Where the hour skipped ends a day (America/Nuuk
  skips Saturday 23:00 to 24:00), a time written in it comes on the next
  day, after that day's 00:10. A day without hours comes before an hour
  at 00:00 of its day everywhere: a row of a database did not, nor, in
  `memory_calendar`, a day of another note.
- **A web session whose save failed is not kept**: a sign-in whose
  session could not be saved kept it in memory, a session nobody holds;
  a refresh whose save failed answered an error and still extended the
  session in memory.
- **A project's name is literal in the queries of its notes**: the graph
  of a project, so `memory_hubs` and the graph blocks, took an underscore
  or a percent sign in the name as a wildcard: the hubs of `p_` held the
  notes of `pX/`. And the listing, tags, stale notes and counts of a
  folder `a\b`, which git can bring though gosidian refuses the name for
  a project, were those of `ab`.
- **`memory_move_note` names the project it moves to**: with spaces
  around the project's name, the note went to the project and the
  result, the audit and the change event gave the name with the spaces.
- **An OAuth client's name ends on a whole character**: a name past 100
  bytes was cut on the byte and could show a broken character on the
  consent page and in the audit.
- **The excerpt of a write conflict ends on a whole character**: with no
  newline in a note's first 200 bytes, the excerpt the conflict answer
  carries was cut at byte 200, inside a character of more than one byte,
  and showed `�` before `…`. It now ends before that character.

### Security
- **A TOTP code signs in once**
  ([docs/web-ui/authentication.md](docs/web-ui/authentication.md)): a
  code was good for its 90 seconds however many times it was presented,
  so one seen over a shoulder, from a proxy or in a log signed in with
  the password for the rest of that time, and renewed the recovery codes
  from a session. The server keeps the last time step each account used
  and refuses a code of that step or an earlier one. A user who signs in
  twice within 30 seconds waits for the next code.
- **The time of a refused sign-in no longer tells which names have an
  account**: a name with no account, a disabled account and an LDAP
  account with LDAP off were refused at once, a wrong password after its
  bcrypt comparison, about 47 ms. Every refusal now takes the comparison,
  and a disabled account is said only after the right password. The
  answer is "invalid credentials" in every case, as before. With LDAP on,
  a name the server does not know goes to the directory, whose time is
  its own.
- **The time of a refused sign-in no longer tells that the password was
  right**: with two-factor on, a wrong code of a recovery code's shape
  (`xxxxx-xxxxx`) was compared with the bcrypt hash of every unused
  recovery code, a step only the right password reaches: about 450 ms,
  against 50 for a wrong password. Recovery codes are now stored as an
  HMAC-SHA256 keyed with the account's TOTP secret, which the accounts
  file holds already, so a slow hash protected nothing more; a code is
  checked in microseconds. Codes issued before keep their bcrypt hash,
  and its time, until the set is renewed from **Settings → Two-factor**.
- **A token revoked or an account disabled from the CLI while the server
  writes is no longer kept**: the stores of MCP tokens, web sessions,
  accounts and projects knew their file by its modification time alone,
  taken after the read. A write landing between the read and that stat,
  or in the same tick as the server's last one on a coarse clock, or an
  edit in place read halfway, was never read: the token stayed valid and
  the server's next save wrote the old copy back. A store now stamps the
  bytes with the open file's own stat and reads again a file that is
  another file, or has another time or size; every writer, the server
  and the CLI, renames a temporary file of its own, where both shared one
  name.
- **The refresh tokens the OAuth server keeps to tell a reuse have a
  bound**: each rotation kept the token rotated away for its 30 days,
  unbounded, so a grant refreshed at the token endpoint's rate from many
  addresses grew the server's memory for a month. At 50,000 tokens, about
  7 MB, the expired go first, then the ones closest to expiry, whose
  reuse is then refused without revoking the grant.
- **A client metadata fetch of the OAuth server leaves no connection
  open**: each fetch of an `https` client_id kept its connection idle in
  a transport nobody used again, with two goroutines, until the other
  side closed it; an unauthenticated `/oauth/authorize` naming a new
  client_id each time, at the rate limit, piled them up. One request per
  fetch now.
- **An invented HTTP method no longer adds series to `/metrics`**: Go's
  server accepts any token as a method, and the `method` label of
  `gosidian_http_requests_total` and
  `gosidian_http_request_duration_seconds` took it as sent, so any
  client, logged in or not, could grow the server's memory one series
  per method. A method outside GET, HEAD, POST, PUT, PATCH, DELETE,
  CONNECT, OPTIONS and TRACE now counts as `OTHER`, like an unknown path
  counts in its route family's `other`. A dashboard that read a
  non-standard method finds it under `OTHER`.
- **The image's Alpine packages at their latest fixes**: the runtime
  stage runs `apk upgrade`, since an Alpine image tag lags its
  repository: on 2026-11-20 `alpine:3.24` still had zlib 1.3.2-r1
  (CVE-2026-4738) and OpenSSL 3.5.9-r0, when the repository had 1.4-r0
  and 3.5.9-r1. The runtime's files are copied as one layer, so the
  upgrade adds no second copy of the packages it changes. The release
  image is built without a cache, so it takes the fixes of its day.
- **The presets on the plugins' latest images**
  ([docs/deployment.md](docs/deployment.md#presets)): `rag` takes
  docling 0.5.7, images 0.2.3, chat 0.5.4 and database 0.6.4, `agents`
  exec 0.1.4, preview 0.1.4 and notify 0.2.3, `storage` storage 0.2.5.
  They are the same plugins built again with their bases' fixes (OpenSSL
  3.5.9-r1, zlib 1.4-r0, pip 26.1.2-r1 in exec), and docling's 0.5.6 and
  0.5.7 fixes of what its image holds. The manifests gosidian accepts by
  itself in `rag` are now docling's `c67c5094c13d`, images'
  `d9dffad0826c` and chat's `278951de4324`. An install on the earlier
  images keeps working: to take these, pull and accept the changed
  manifests (`gosidian plugin accept --pending`).

## [2.170.0] — 2026-11-23 — "the agents' office"

The releases from 2.165.0 to 2.170.0 in one: a team of agents opens as
the map of an office, where it can be changed and saved; a team gives
objectives to its rooms, its roles take their fields from profiles and
see only the tools they name, and receive their guides and skills; a
preset starts what a team of agents needs. Pull the image and restart;
nothing to migrate. pi and claude 0.4.3 give their `run` a limit of
its own, so their manifest changes and is accepted again: coming from
2.164.1, read the entry 2.165.0 of [docs/upgrading.md](docs/upgrading.md).

### Added
- **A team of agents as a map**
  ([docs/agents.md](docs/agents.md#the-office)): a plugin's app of the
  new bridge `office/1` opens a note `type: team` in a window and draws
  the team's office from above. Each role has a desk, with the arrows of
  whom it delegates to and a state: waiting for a person, held by a
  budget or a limit, at work, queued, idle. It also shows its open tasks
  and today's spend, and a click opens a task or an agent's note.
  `GET /api/v1/fleet/teams/<path>` gives the team as the server reads
  it, its problems on the note's lines, and each role's state and spend,
  for whoever may read the note. The window hands it to the page when
  the note, a task or a run changes, and every 10 seconds. The plugin
  `office` of [gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins)
  is that app; a note of another type never opens in it.
- **A team changed from the office's map**
  ([docs/agents.md](docs/agents.md#the-office)): `POST
  /api/v1/fleet/teams/<path>` takes a draft of changes of a team's block
  (a field of a role or of the team, a role added from a profile,
  renamed or taken away, a room linked, created or taken away), checks it
  as the server reads teams and writes it when saved on the version it
  began from. Only the entries that change are written again: comments,
  blank lines and the fields the map does not show stay. A role with
  open tasks keeps its name; a role added gets its agent note, a room
  created the notes of a new team. Each problem of a team says its role
  or room, and the office's API gives the note's etag, whether the person
  may write it, and the fields each role writes itself.
  `memory_create_team` and the map write a new team the same way. The
  bridge `office/1` takes the page's changes (`editing`, `edit`, `undo`,
  `discard`): the window keeps the draft, the server checks it at every
  step, and only the window's **Save** writes it; the web UI asks before
  it closes a window with a draft.
- **Rooms** ([docs/agents.md](docs/agents.md#rooms)): a team lists in
  `rooms` the teams its roles give objectives to, by a name in their
  `delegates_to`. A task for a room (in a coordinator's plan, or
  `memory_task_create` with the room's name) is an objective of the
  room's team, for its coordinator, under the team's objective: the room
  splits it among its roles and its summary comes back as the report.
  The team's `day_usd` counts its rooms' spend too, and a room's task
  waits while its team's day is spent. One level more: a room has no
  rooms and is one team's; the lint rule `team-invalid` reports a room
  that cannot be one, and the office's API gives each room's view.
- **Profiles of the roles** ([docs/agents.md](docs/agents.md#profiles)):
  a note `type: profile` with a ```profile block gives the roles that
  name it (`profile: reviewer`, from the project's `profiles/`) the
  fields they do not write themselves: executor, model, effort, limits,
  access, review, guide, skills, tools. The team reads with them as if
  the role wrote them, its checks included, and the role's own fields
  win. A missing profile or one with a team's field (`repo`, `writes`…)
  is a problem of the team. `memory_create_team` writes three to start
  from in a project without them (`developer`, `reviewer`, `analyst`),
  the lint rule `team-invalid` reports a profile that does not read, and
  the office shows a role's profile first among its notes. The tag
  `type:profile` joins the vocabulary.
- **A role's tools** ([docs/agents.md](docs/agents.md#a-roles-tools)): a
  role's `tools` names the plugins (`vec-pg`) or the plugins' tools
  (`vec-pg_search`) its agent sees through gosidian's MCP, `[]` none.
  The MCP tokens of its runs carry the list, so a tool outside it is
  neither listed nor callable; it only narrows what the project exposes.
  A role without the field sees every plugin of its project, as before.
  The coordinator reads each role's tools, and the office says which
  name a plugin not exposed in the project.
- **A role's guides and skills**
  ([docs/agents.md](docs/agents.md#a-team)): a team's `guide` is a note
  of rules every role follows, a role's `guide` one of its own, and a
  role's `skills` are notes `type: skill`. Its agent receives them whole
  in its system prompt, after its agent note: the team's guide, the
  role's, then the skills, each under a heading with its note's path.
  They are notes of the team's project, at most 20 skills a role, within
  `[agents] max_prompt_notes` (64 KiB, `GOSIDIAN_AGENTS_MAX_PROMPT_NOTES`):
  a role over it, or a skill that is no note `type: skill`, stops its run
  before the agent with why. The coordinator reads the skills of the
  roles it gives tasks to, and the lint rule `team-invalid` reports a
  guide or a skill missing from the project. A team without them is as
  before.
- **The agents preset**
  ([docs/deployment.md](docs/deployment.md#presets)):
  `deploy/presets/docker-compose.agents.yml` starts, on top of the base,
  what a team of agents needs: pi for the agents, on the models of your
  choice (`pi.yaml`), exec for a role's checks (`exec.yaml`), preview for
  its build, notify for the questions before a merge (`notify.yaml`),
  each from an example to copy. `AGENTS_AT_ONCE` sets pi's workers and
  `[agents] max_running`, `PIPELINES_WORKERS` the server's pipeline
  workers, the agents and two more, since each agent's step holds one
  while it works. `init.sh` writes the four plugins' tokens and makes
  `keys/` (root's: the deploy keys and the git token) and
  `notify-secrets/`. `test/smoke.py agents` runs it on a fake endpoint:
  the four manifests accepted, a team from `memory_create_team` whose
  pipelines load, a task closed by an agent of pi. A `.gitignore` keeps
  an install's `.env`, data, credentials and copied files out of a
  commit of the repository.
- **A role that reads its repository**
  ([docs/agents.md](docs/agents.md#a-team)): a role with a `repo` and
  `access: read` gets a clone of the repository's base branch to read,
  the work merged so far, and changes none of its files: no branch
  pushed, no pull request, `approve` `none` by default, and the gate
  judges it on its report, as a role without a repository. A reviewer of
  an app reads the app's files, where before it read only the notes and
  the reports about them. The coordinator is told which roles read a
  repository, and to make their tasks depend on the work they read.
  `paths`, `forbid`, `checks`, `preview` and `approve: merge` are refused
  on such a role. A team that used `access: read` only without a repo
  changes nothing.
- **A node's own calls at once**
  ([docs/plugins.md](docs/plugins.md#the-manifest)): a manifest may give
  a node or a tool `max_concurrent`, a limit of its MCP tool's apart
  from the plugin's. An agent's plugin runs as many steps as its workers
  (`PI_WORKERS`, `CLAUDE_WORKERS`) and queued the others inside, where
  gosidian did not see them: a step waited there on its own time, and in
  a trial with open-weight models one ran out of it after ten minutes in
  that queue. With its `run` at its workers, a further run waits in
  gosidian's queue, where its time does not run, while the merge of a
  task's pull request (`task.pr`, the plugin's `pr`) and a tool that
  reads a quota take no worker's place. A manifest without it changes
  nothing. [docs/agents.md](docs/agents.md#limits) now says how the
  limits of agents at once add up, `[pipelines] workers` among them:
  each agent's step holds one of them while it works, and with the
  default 2 two agents held every other pipeline.

### Changed
- **hot.md at the end of every task** (directives v29): the end-of-task
  workflow asks to update hot.md even when it is old or does not name
  the work just done. The outcome goes to the entry the work served,
  found in the notes that cite it, or to a new one, and what the agent
  cannot check stays as it is, which is no reason to skip the step. On
  our writing benchmark an agent that had fixed a bug hot.md did not
  name updated hot.md 3 times in 10. It now does 12 in 12 (Claude Code
  2.1.326, sonnet), the other eleven tasks the same, 24 in 24 against
  23, at the same cost. The block says the same rules in fewer words, 18
  bytes shorter. Agents read it at their next bootstrap; nothing to do.

### Fixed
- **Search keeps its text in tabs mode**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md#search-window)):
  the web UI keeps five windows alive in tabs mode, and Search held its
  text and project only in itself, so after a hit opened and a look at
  more than five other tabs it came back with its field empty. The
  window now keeps them, in the address too (`search:q=…&p=…`), writing
  them back at each search: a Search made again, or reloaded, searches
  them again. The same text asked again from the palette still searches
  again.

### Security
- **vue-i18n 10.0.8 and minimatch 9 and 10 out of the web UI's build
  tools**: `@intlify/unplugin-vue-i18n` 11.2.8 compiles the messages
  with `vue-i18n-extensions` 9, which takes the app's vue-i18n 11, where
  11.2.3 brought its own vue-i18n, `@intlify/core-base` and
  `@intlify/shared` 10.0.8 (GHSA-83rm-6c8r-g728, high, and
  GHSA-8rc2-428q-7ww3, low, with no fix for 10); typescript-eslint, glob
  and editorconfig get minimatch 11.0.4 (GHSA-g3hv-75wg-m249, medium)
  through `overrides`. All were tools of the build and the tests, never
  in the bundle: its 169 files hold the same code, only the catalogues'
  pieces are named after them. Nothing to do to upgrade.

## [2.164.1] — 2026-11-16 — "agent teams on boards"

The releases from 2.159.0 to 2.164.1 in one: a team of agents takes the
cards of a board, waits out a provider's limit instead of failing, keeps
its agents' whole reports, counts a review's verdict and keeps its
coordinator's plan in order; a reader's token no longer receives the
tools that write, and the slowest searches of a large vault are faster.
Pull the image and restart; nothing to migrate. A team made before has
no `<team>-alert` pipeline, and two of its tasks on the same repository
now wait one for the other unless their `paths` are apart: coming from
2.158.0, read the entries 2.159.0 to 2.163.0 of
[docs/upgrading.md](docs/upgrading.md).

### Added
- **A team's cards on a board** ([docs/board.md](docs/board.md#teams)):
  a card with `team` and `assignee` (`memory_task_create` with `board`
  and both, or the two fields in the web UI) is that team's task. Its
  runs take the ready cards in the board's order, into the first column
  of `working` within its limit: at a full column of a board `hard` for
  agents the card waits, and `memory_tasks` says why. The card follows
  its run from column to column, with its dates; given back, it goes to
  the top of the first column of `submitted`. An objective's sub-tasks
  are cards of its board, and an objective that waits for them takes no
  place of its column's limit. After the team's own gate, a card done by
  a person goes to review for the person to close. A person who takes
  back or closes a card a run holds cancels the run, and the web UI asks
  first. No new tool.
- **A team that waits says so**
  ([docs/agents.md](docs/agents.md#limits)): in the run of a team's
  task, a step whose plugin is away (unreachable, restarting, a manifest
  not accepted yet) or says it waits for a limit outside it (`wait` in
  the error of an agent-run node: a provider's key, a subscription's
  quota) is held. It goes back to the queue in the same attempt and
  tries again after a minute, then twice as long each time up to
  `[agents] hold_max` (`GOSIDIAN_AGENTS_HOLD_MAX`, an hour); the task's
  attempts do not grow. A team with open-weight models lost three
  attempts of five tasks in seconds to a 403 before. `memory_tasks` says
  why a task at work waits, the events `budget` and `waiting` carry the
  team's `alert` and a message, and `memory_create_team` writes a
  pipeline `<team>-alert` that sends it. An objective whose open
  sub-tasks all wait behind one that failed or was canceled goes to
  `input-required` with the reason.
- **A task keeps its agent's whole report**
  ([docs/agents.md](docs/agents.md#the-pipelines-of-a-team)): the gate
  cut the report at 3,000 bytes and a prompt read 4 KiB of another
  task's, so long reviews reached neither the note nor the coordinator
  whole. The note now keeps up to `[agents] max_report` (64 KiB), a
  prompt up to `max_prompt_report` (16 KiB), and a cut says so with the
  note that holds the rest. The gate also says when an answer was cut at
  the model's output limit and why a node of the checks or of the
  preview failed; it sends back a role whose work is its report when the
  answer is empty or cut; and it counts the notes written by an attempt
  that ended at a limit.
- **A review's verdict, counted**
  ([docs/agents.md](docs/agents.md#a-team)): a role with `review: true`
  is asked to end its report with its open problems, each `[serious]` or
  `[minor]`, and a line `VERDICT: passed` or `VERDICT: to correct`. The
  gate counts them among its findings and sends back a review without
  the line. A team's `reopen_on` (`serious`, the default, or `any`) is
  what the coordinator is told: with `serious` it gives no task for
  minor problems, lists them in its summary, and brings derived work in
  line once, after the review that leaves no serious problem.

### Changed
- **A reader's token does not see the tools that write**
  ([docs/mcp/authentication.md](docs/mcp/authentication.md#scopes)): a
  token without the `write` scope received the schemas of the 37 tools
  that write at every call, which could only refuse it. With the
  branches off, its agent now receives 37 tools and 47 KB instead of 66
  and 82 KB; with the `core` profile 14 tools and 21 KB instead of 27
  and 38. The hidden ones answer `tool not found`, like a tool outside
  the profile. The tools that also read stay, such as `memory_versions`
  and the dry runs of `memory_gc_attachments`.
- **Searches cut only their hits' snippets**
  ([docs/benchmark.md](docs/benchmark.md#the-search-on-the-large-vault-the-partial-hits-2026-11-15)):
  the pool of candidates cut the snippets of the notes under 8 KB, also
  of those it then left out, about a hundred for the ten hits of a word
  found in a fifth of the notes. Every snippet now waits for the hits.
  The snippets are the same; on the benchmark's large vault the p95 of a
  search over MCP goes from 4.65 to about 3.4 ms.

### Fixed
- **A search's partial hits leave out a common date or inflected word**:
  a word in more than a tenth of the notes brings no partial hits, but
  the count missed a word the index cuts in several tokens ("2026-05",
  in a fifth of the benchmark's large vault, counted as in none) and the
  inflections a word's search adds ("name", "names" to "naming"). Their
  notes followed as partial hits, and scoring them was most of the
  slowest searches. A date such as "2026-04-02", rare though each of its
  tokens is common, still brings its notes. On 1,257 questions of our
  test data the hits change in 15 searches, never ranking the expected
  note lower.
- **A coordinator's plan kept in order**
  ([docs/agents.md](docs/agents.md#the-coordinator)): `task.plan` takes
  `replaces` on a task given in the place of one that failed or was
  canceled, and points to it the tasks that waited for that one; it does
  not write again a task with the role and title of one still open (a
  small model repeated three); and it makes two open tasks on the same
  repository wait one for the other unless their `paths` are apart (two
  side by side made pull requests in conflict). An objective sent to a
  person at `max_rounds` gets its rounds back, so that putting it to
  `working` runs the coordinator again.
- **A task's budget within its team's and its preset's**: `task.run`
  passed the task's budget as `max_cost` whatever the executor's preset
  allowed, so a budget above it failed every attempt at the plugin's
  door, and a preset of a free endpoint (`max_cost` 0) took no task with
  a budget at all. It now keeps `max_cost` within the `maximum` of the
  executor's input schema, and sends none when that is 0. `task.plan`
  lowers a `budget_usd` above the team's `task_usd` to it and says so
  (`lowered`). A task's note says what each failed attempt spent and
  what the closing one did, apart from the total.

### Security
- **The image built from fresh bases** (2.163.1): the image had git
  2.54.0 (CVE-2026-105437, high) after Alpine shipped 2.54.1, and a
  binary of Go 1.27.3, whose GO-2026-6859 the code calls, after 1.27.4
  was out: the build kept the bases and the runtime's packages its cache
  had. It now takes the bases fresh and builds the runtime stage again
  every time. Nothing changes in the code.
- **A serious advisory past its days keeps the nightly check red**: once
  its fix is out, a serious advisory has the days
  [SECURITY.md](SECURITY.md) gives it, from none to fourteen; past them
  the night's check is red every night until it is fixed or accepted,
  and says by how many days.

## [2.158.0] — 2026-11-09 — "page layouts and iterations"

The releases from 2.134.0 to 2.158.0 in one: notes laid out as pages in
the app of a plugin, a note's valid version that readers, search and the
agents see while the draft goes on, iterations and the flow of a board,
a web UI in five whole languages that fits a phone and reaches 4.5:1 in
every theme, and a project renamed that takes its links along. Pull the
image and restart: the first start re-indexes the vault once, so that
search reads the valid version of a note. A project renamed now rewrites
the links to its files, and a board's cards get dates the server writes:
the next move of a card adds `started`, `finished` and `iteration` to
the fields of its project's `tasks.md`, and a `PATCH` that sets
`started` or `finished` by hand answers 400. The page-layout editor comes
with the `layout` plugin, not published yet: without it no note shows
its buttons. Coming from 2.133.0, read the entries 2.134.0 and 2.158.0
of [docs/upgrading.md](docs/upgrading.md).

### Added
- **Notes laid out as pages** ([docs/vault/layouts.md](docs/vault/layouts.md)):
  any markdown note can have a page layout and stays a normal markdown.
  A comment no reader sees numbers each block of the note, `<!-- 3 -->`,
  or keeps it out of the design, and a frame on a page shows the piece of
  its number, so the note keeps its order whatever the pages do. The
  design the editor saves is kept as attachments the note names in
  `layout_file`, its document as a `.json` and its images one file for
  the same bytes, put back together when it opens (`GET`/`PUT
  /api/v1/layouts/{path}`, capped by `[web] layout_max_bytes`,
  `layout_max_document_bytes` and `layout_max_entries`). A note with a
  design shows a card with its first page; any other has **Lay out this
  note**, and **New note** and the palette make a page layout from a page
  size or a layout to start from. The editor opens in a window of its
  own, with Save, Place image (from the project's attachments or your
  computer), Export, and **PDF in the vault**, which keeps a PDF for each
  version beside the note (`layout_pdfs`). A design saved over a newer
  one offers Reload or Save anyway. Downloading a note leaves its design
  behind, its images are no orphans for the GC, and renaming a project
  keeps it.
- **The pieces of a note, from the design**
  ([docs/vault/layouts.md](docs/vault/layouts.md#the-pieces-of-a-note)):
  the editor's Pieces panel lists them in the order of the note, with a
  search and filters by status, for booklets of hundreds of pieces. A
  piece dragged by its handle, or moved with `Alt+↑` / `Alt+↓`, moves in
  the note with its number; **Sort the note as the pages** lists the
  moves and applies them. **Add text** asks the kind and places the piece
  at once, below the one before it or on a page added when there is no
  room. **Edit** changes a stretch of the note over its design, and the
  frames that show it catch up. Words changed in a frame are no longer
  lost: the panel says a piece changed in the design, or on both sides,
  and **Bring to the note** writes the frame's words in the piece's text,
  headings, links and tables kept, while Update leaves such a frame
  alone. `GET`, `POST /api/v1/layouts/{path}/pieces` with `/edit` and
  `/reorder`, each checked with the piece's hash.
- **An agent composes a note and its design**
  ([docs/vault/layouts.md](docs/vault/layouts.md#an-agents-session)): nine
  `layout_*` tools, shown where the owner exposed the plugin with its
  engine, add the note's pieces, open its design in a session, run the
  engine's commands, show a page as an image and save, against the etag
  of the opening. The engine runs in the plugin, one process a session
  that reaches only its folder; gosidian brings it the design with the
  token's rights.
- **A plugin may offer apps** ([docs/plugins.md](docs/plugins.md#apps)):
  a page gosidian opens in a window of its own for the notes of a type,
  such as the page-layout editor for `type: layout`. The manifest lists
  them in `apps`, with an address, the notes type and the contract of
  its messages, and may give `alt_urls`, the same page at other
  addresses, of which the window opens the one on the host gosidian was
  opened at. Once the owner accepts the manifest, the apps' origins enter
  the `frame-src` of the web UI's CSP, and `GET /api/v1/plugins/apps`
  lists them. Every app runs in a sandboxed frame. A manifest's tool with
  `internal: true` is called by gosidian alone and offered to no agent.
- **The installation's fonts**
  ([docs/vault/layouts.md](docs/vault/layouts.md#fonts)): the owner adds
  them in Admin → Fonts or with `POST /api/v1/admin/fonts`, up to `[web]
  layout_max_font_bytes`, outside the vault; the editor gets them before
  a document opens, each cached by its hash.
- **The largest attachment is a setting**
  ([docs/configuration.md](docs/configuration.md)): `[uploads]
  max_attachment_bytes` (`GOSIDIAN_UPLOAD_MAX_ATTACHMENT_BYTES`), 10 MiB
  as before unless it says otherwise, for the web UI, the MCP uploads and
  ingest, the page layouts' images and PDFs. The errors say the cap in
  use, and `memory_bootstrap` gives it to the agents.
- **The valid version of a note**
  ([docs/web-ui/editor.md](docs/web-ui/editor.md#the-valid-version)): a
  note can name the version readers must see while it goes on changing
  as a draft. The project's admin names versions and pins one, from the
  version button in the bar of a note or of its design, from the
  history, or with the new `memory_versions`, which also brings a note's
  history to MCP (`GET`/`POST /notes/{path}/versions`, `PUT`/`DELETE
  /notes/{path}/valid`). Search reads the valid version, so a word only
  in the draft is found nowhere, while the title, tags and frontmatter
  stay the note's as it is; the GC keeps its attachments; a design opens
  at a version to read. `note.read` and `note.sections` take `at: valid`
  or a tag, so a pipeline that cuts notes for a bot reads what was
  approved ([docs/pipelines.md](docs/pipelines.md#the-valid-version-of-a-note)).
  Any other write leaves `valid_version` as it was.
- **A note chooses what MCP callers read**
  ([docs/mcp/tools.md](docs/mcp/tools.md#what-a-note-gives-mcp-callers)):
  the latest change, the same as readers, or a named version, from the
  version button, `memory_versions` with `action: mcp` or `PUT
  /notes/{path}/mcp-version`. The tools that read a note give that
  version and say so, `version: "draft"` reads the draft, and writes go
  there: a `memory_update` without `if_match` is refused on such a note.
  Without a choice nothing changes.
- **Iterations and the flow of a board**
  ([docs/board.md](docs/board.md#flow)): a card gets `started` and
  `finished`, which the server writes as it moves, and a board measures
  its flow at each read: the cycle time (median and 85th percentile of
  the last 28 days, from 3 cards), the cards closed in each of the last
  4 weeks, and the cards stale in a column of work, waiting or review
  past the block's new `stale` (3 days by default, 0 for never). An
  iteration is a note `type: iteration` with its board, goal, first and
  last day, and its cards link it with `iteration`. When its last day is
  over the server closes it, with the pipelines on or off: it writes in
  the note a review (the cards done, those left with their column, the
  times, the stale ones) and an empty retrospective, in the instance's
  language, sets `retro: pending` until someone writes it, and takes the
  iteration away from the cards not done, which stay in their column; a
  pipeline `on: iteration` starts then. `memory_tasks` with `board`
  answers with the `flow`, the `iteration` in progress and the `retro`
  to write, and `memory_task_create` and `memory_task_update` take an
  `iteration`. The web UI shows above the board its iteration, with
  *Only the iteration* or a form for a new one, the retrospectives to
  write and the three measures, and marks a stale card with its days.
  The lint reports iterations that do not read or overlap, a card's
  iteration of another board, and dates not written by the server.
- **A note's tags as chips**
  ([docs/web-ui/editor.md](docs/web-ui/editor.md#tags)): every markdown
  note shows its tags above its text; a × takes one away, and a field
  adds one with Enter, a comma or a space, suggesting the project's tags
  and its declared vocabulary. Each change is saved at once, checked
  against the tags the note had; in the editor a line says which tags of
  the frontmatter are empty or have a space. `GET
  /api/v1/notes/{path}/fields` gives the `tags`, whether the reader may
  write them, and the `tag_vocabulary`.
- **A database names its fields and options in each language**
  ([docs/vault/databases.md](docs/vault/databases.md#names-in-the-web-ui)):
  a field of the schema takes `label`, a text or a map such as
  `{it: Stato, en: Status}`, and a select its `option_labels`. The web UI
  shows them in the properties panel, the tables, the boards and the
  forms, else the names of gosidian's own fields, else the key as words,
  with the codes in the tooltips and dates as *Nov 3, 2026*; the values
  written stay the codes.
- **`memory_get` says a note's graph views in words**
  ([docs/mcp/tools.md](docs/mcp/tools.md)): a note with ```` ```graph ````
  blocks returns `graphs`, each view's notes and links counted among the
  notes the token reads, with its ten most linked.
- **Full screen for a window, and a sidebar that closes**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md)): a button in the
  bar of every window makes it cover the page, with the browser full
  screen too, until `Esc`, the button again or its close. The button at
  the left of the bar, or `Ctrl+\`, closes the sidebar on a wide screen
  and opens it again, and the browser keeps the choice.

### Changed
- **The web UI starts on the tabs**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md)): one window at a
  time, each with its tab. The bar's *Strip* puts the windows side by
  side, and the browser keeps the view picked from now on; a strip saved
  before, which could not be told apart from the old default, gives way
  to the tabs once. In the tabs a window put aside keeps what it had,
  and a plugin's app stays in the page, hidden, instead of reloading.
- **The browser's Back closes the last window opened**: each window
  opened is a step of the history; Back closes it, Forward opens it
  again, its × goes back the same step, and Back asks before it closes
  unsaved edits.
- **The web UI fits a narrow screen** (WCAG 1.4.10,
  [docs/web-ui/overview.md](docs/web-ui/overview.md#the-plancia-window-manager)):
  at 640 px and under, a phone or a desktop zoomed to 400%, the sidebar
  is a drawer and one window takes the width; the bar keeps the search
  and the badges and puts the account in a ⋯ menu, and a long word in a
  note breaks instead of leaving the window.
- **Every theme's text reaches 4.5:1** (WCAG 1.4.3 and 1.4.11,
  [docs/web-ui/settings.md](docs/web-ui/settings.md#theme)): in the four
  presets each text colour reaches 4.5:1 on the page, the panels, the
  fields and a hovered row, and a button's label on the accent; a colour
  keeps its hue and only its lightness moves. Chips take a 10% tint,
  hints keep their colour at a smaller size instead of fading, a field's
  border reaches 3:1 (`--color-border-input`) and takes the theme's
  focus colour. Tests compute every pair from `tokens.css`.
- **The admin's audit shows the newest entries first, in pages**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md#admin-audit)):
  *1–100 of 1,234* with *Previous page* and *Next page*, *When* sorting
  from the oldest, and the filter, the order and the page in the
  window's address; the Action filter is a menu of the actions, each
  said in words. `GET /api/v1/admin/audit` takes `order` and `offset`,
  and its `total` counts the entries the filters keep.
- **A write reloads the tree of its project alone**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md#sidebar-tree)): every
  open web UI downloaded the whole tree at each write; the sidebar now
  asks for the project the write is in, with its ETag, so an edit that
  leaves the tree as it was costs a 304. `GET /api/v1/tree` carries an
  `ETag` and answers 304 to `If-None-Match`.
- **The API sends a large JSON answer in gzip**: 8 KB or more, to a
  client that takes it (`Accept-Encoding`), with `Vary: Accept-Encoding`;
  the events stream, downloads and files go as they are. A tree of
  287 KB goes out as 26.
- **The binary and the image are about 20 MB smaller**: the web UI they
  embed came with its source maps, 20.8 of the binary's 71.8 MB. The
  build leaves them out.

### Fixed
- **A project renamed takes its links and its images along**
  ([docs/vault/multi-project.md](docs/vault/multi-project.md#project-discovery--creation)):
  a rename moved the notes and rewrote nothing, though the documentation
  said the wiki-links followed, so `[[old/x]]`, an image under
  `/vault-files/old/…` and the `media:` of the project's image and table
  notes led nowhere. In the notes the renamer may write, the project's
  own included, the wiki-links and embeds with its path, in the body and
  the frontmatter, the links to its attachments and the `media:`
  pointers now follow. The notes of projects the renamer may not write
  keep the old path and are counted (`not_rewritten` in the MCP answer,
  `links` in the REST one). Views, databases and boards name a project
  in their `from:` as text, and keep it.
- **German, Spanish and French say every text** (WCAG 3.1.2,
  [docs/web-ui/settings.md](docs/web-ui/settings.md#language)): they held
  327 of the web UI's texts, and the rest showed in English. All three
  are whole now, translated with an AI model and not yet read by a
  native speaker; they load the first time they are chosen, while the
  first load holds Italian and English only. Levels, roles and token
  scopes are words in every language, the code in the tooltip; the
  windows already open change language with the page.
- **The web UI's fields and labels say what they are** (WCAG 4.1.2,
  3.3.2, 2.4.6): the note's editor is *Text of <note>*, a select in a row
  says whose it is, an editable cell starts with what it shows, a label
  sits over the fields that had a placeholder alone, the project flags
  and a window's buttons are words, and a note's toolbar says a word next
  to each icon when wide enough. Tests walk every template for a name.
- **A diagram's nodes and edges work from the keyboard** (WCAG 2.1.1,
  [docs/diagrams.md](docs/diagrams.md)): each is named in your language
  (*from Start to Check, edge*), shows the focus, and Enter or Space
  selects it, so its panel opens and Delete removes it. With
  plancia-diagrams 0.8.0.
- **A graph and a canvas say themselves as text** (WCAG 1.1.1 and 2.5.7):
  a **List** beside 2D and 3D gives the graph as a table of its nodes and
  links ([docs/vault/graphs.md](docs/vault/graphs.md)); a canvas lists its
  cards by group and its connections, and moves and zooms from the
  keyboard
  ([docs/vault/obsidian-compat.md](docs/vault/obsidian-compat.md#obsidian-canvases)).
- **"Move to…" moves a card only with Enter**
  ([docs/board.md](docs/board.md#the-web-ui)): its list moved the card at
  the first arrow key. It is a menu now: the arrows choose, Enter or a
  click moves, Esc closes without a move. A board says its columns out
  of view, with an arrow at the edge and a line such as *2 of 5 columns*.
- **The admin from the keyboard** (WCAG 2.1.1 and 1.3.1): a table that
  scrolls sideways is a region the Tab reaches, and the open section
  carries `aria-current="page"`, in the window's address and title.
- **Windows that survive a reload**: a project's access window and a new
  note's window, rebuilt from the address, kept neither their project
  nor their folder; they do now, and a history window says
  *History · <name>*.
- **A filter taken out of the query or the graph stays out**: it stayed
  in the window's address, so a reload brought it back. A graph of every
  project says so in the address (`p=*`).
- **The palette**: the same text asked again searches again, and a
  project chosen opens Projects with the focus on it.
- **A bot follows its note restored, or its folder or project moved**
  ([docs/chat.md](docs/chat.md#what-gosidian-does)): within a couple of
  seconds, as a note saved does, instead of the next round up to five
  minutes later.
- **Edit shows the text of the note**: after the Preview layout the next
  Edit had no text, and the pane beside it showed the note as saved
  until the first keystroke.
- **A page older than the server says so**: a tab left open across a
  release showed empty windows with no word of why; a notice offers the
  reload.
- **A select's word no longer runs under its arrow.**
- **A code-scanning alert on the notes' names is closed**
  (`go/uncontrolled-allocation-size`): the result grows by append, at
  most the cap of names, so no allocation depends on the caller's limit.
  The 2.133.0 notes called it closed too early. Nothing changes for a
  caller.

### Security
- **vue-i18n 11.4.16 and follow-redirects 1.16.2**: vue-i18n's advisory
  (GHSA-83rm-6c8r-g728, through `v-html` and `escapeParameter`) and
  follow-redirects' (GHSA-mrwp-f3q8-3g9p, in axios' adapter for Node,
  not in the web UI) do not reach gosidian. We now check the lockfiles,
  the images and the Go code every night
  ([SECURITY.md](SECURITY.md#how-we-watch-the-dependencies)), and
  [`osv-scanner.toml`](osv-scanner.toml) keeps open, each with its reason
  and a date, the advisories we evaluated that do not reach us.

## [2.133.0] — 2026-11-03 — "the history of a note"

The releases from 2.131.0 to 2.133.0 in one: a note's history that opens,
compares and restores its versions, git commits in the name of who wrote
each change and saying what was done, a sidebar that shows the notes'
titles and answers the keyboard, and a rename that writes only where its
token may write. Pull the image and restart; nothing to migrate. With git
sync on, the commits of gosidian's writes are no longer `auto: <date>` by
the configured author: a hook, a CI job or a script on the remote that
picks the commits by that author or that prefix sees these as others.
Coming from 2.130.0, read the entries from 2.131.0 to 2.133.0 of
[docs/upgrading.md](docs/upgrading.md).

### Added
- **The History window opens, compares and restores a version**
  ([docs/web-ui/editor.md](docs/web-ui/editor.md#history)): the window
  listed the commits of a note, and none could be opened nor brought
  back. Each entry is now a button that opens the version under it: the
  diff from it to the note now first, its lines removed and added marked
  and said to a screen reader, then its text on request, and for who may
  write the note, *Restore this version*, after a confirmation that opens
  on *Cancel*. The restore is committed at once and the new entry at the
  top of the list takes the focus; a note changed meanwhile is not
  overwritten, and the window says so. An entry shows its author's name,
  the email in its tooltip.
- **A version of a note, and its diff to the note now, through the API**
  (`GET /api/v1/notes/{path}/history/{sha}`): a version gives the note's
  text in that commit, under the name it had then, and the unified diff
  from it to the note as it is now, with the note's `etag` that diff was
  made with; one over 1 MiB, one that is not text, or the commit that
  deleted the note, gives neither and says why. Each commit of the
  history now has the note's `path` in it, and `from` in the one that
  renamed it. The commits of a note in a project its reader cannot read
  are left out, and the subject of its move from there does not name it.
- **A version of a note written back, through the API**
  (`POST /api/v1/notes/{path}/restore`): who may write a note restores
  one of its versions as a save, the index, the event an open editor
  sees and the audit log with a new action, `restore`, which counts as a
  write for `modified_by`; it is committed at once in their name,
  `restore <path> to <sha7>`, so it shows at the top of the history, and
  the push, with push on, follows in the background. `if_match`, or
  `If-Match`, refuses it with 412 when the note changed since it was
  read; a version the same as the note writes nothing, and says so.
  `memory_audit_tail` filters by the new action too.
- **A longest wait for git sync's commit** (`git.commit_max_wait`,
  `GOSIDIAN_GIT_MAX_WAIT`, *Longest wait* in the settings): see Fixed.

### Changed
- **A commit names who wrote the change, and what was done**
  ([docs/web-ui/settings.md](docs/web-ui/settings.md#git-sync)): with git
  sync on, every save was committed by the configured author with the
  message `auto: <date>`, so the history of a note could not say who
  changed it, nor how. A write through gosidian is now committed in the
  name `modified_by` shows, the account of the web UI, the token of an
  MCP client with its account or `automation`, with the configured email,
  and the subject says what was done: `update notes/plan.md`,
  `rename a.md -> b.md`, `delete project old`,
  `restore notes/old from the trash`, `upload notes/attachments/1a2b.png`.
  A rename or a move also commits, as an `update` in the renamer's name,
  each note whose links it rewrote. Two writers in the same debounce
  window make a commit each, and so does one writer in two projects, so
  that the history of a note never names a note of a project its reader
  cannot see; one writer of several notes of a project makes one, which
  names the first and how many more and lists them all in its body. What
  git sync changes itself, the block of `.gitignore` it manages and the
  folders it takes out of git or tracks again, is a commit of its own in
  the configured author's name, whose message says what:
  `git sync: stop tracking old`. What no write of gosidian names, a pull
  or an editor on the disk, keeps the configured author and
  `auto: <date>`. A write on its way while a commit runs waits for the
  next commit, which knows who wrote it.
- **The audit log records the uploads of the web UI**:
  `POST /api/v1/attach` and `POST /api/v1/upload` now write an
  `upload_attachment` entry, as the MCP tools do.
- **A note read says its title, not its file name**:
  `GET /api/v1/notes/{path}`, its `/excerpt`, `memory_get` and
  `memory_batch_get` gave as `title` the file name without its
  extension, while the list of notes, the search and `memory_search`
  gave the frontmatter's title. They now give the frontmatter's title,
  and the file name only for a note without one. `GET /api/v1/tree`
  gives a note's `title` where it is not its file name, so the sidebar
  can show it (documented in the OpenAPI spec, where the tree was a
  placeholder).
- **The tree and Recent show a note's title**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md#sidebar-tree)): a
  note's row showed its file name, cut at its end, so a folder of
  date-named notes read as a column of dates, `20261031-004…`. A row now
  shows the note's title, with its file name on hover; a note without a
  title shows its file name cut in the middle, its last ten letters
  always in sight. The window a row opens starts with the title. The
  rows stay in file-name order, so date-named notes stay in time order.
- **The sidebar's width changes from the keyboard**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md#sidebar-tree)): the
  sidebar's edge moved with the pointer only, and a screen reader heard
  a separator with no value (WCAG 2.1.1). `Tab` now reaches it, it says
  its width and its bounds, and the arrows move it by 24 px, 64 with
  `Shift`; `Home`, like a double click, brings it back to 260 px, as a
  window's separator does.
- **A folder of the tree is a button that opens it, its + beside it**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md#sidebar-tree)): a
  folder's row held its **+** (new note here) inside the row that opens
  the folder, a control in a control that a screen reader announces as
  neither, and every row said it opened a menu. A folder's row is now a
  button that says whether the folder is open, with the **+** beside it;
  no row says it opens a menu, and the menu stays on the right click, the
  Menu key and `Shift+F10`. The **+** is 24 px, not 18, and shows with
  the pointer on the row, with the focus in it, and always on a touch
  screen, where it was there but unseen. A closed folder draws nothing
  inside it: on a vault of 30,000 notes the page held them all, hidden.
- **The sidebar's small buttons are 24 px**: the entries of *Recent*
  were 20 px tall, the tree's refresh 14 x 14 and the clear button of a
  search select, in the graph's note picker, 22 x 14, small to hit with
  a finger or an unsteady hand (WCAG 2.5.8). They are now 24 px tall,
  the two buttons 24 x 24, and the rows around them keep their height.

### Fixed
- **The tables follow notes that change without a pause**: a note's
  views, the views of a database row, the tree and the IN window load
  again after a pause in the events. With events closer than the pause,
  as many writers send them, they never did: a table kept a row that had
  left its filter until the writes stopped. They now load again while
  the events keep coming too: the views and the IN window every 2 s, the
  tree every second.
- **A commit no longer waits for the writes to stop**
  ([docs/web-ui/settings.md](docs/web-ui/settings.md#git-sync)): with git
  sync on, each change pushed the commit back by a debounce, so changes
  closer than the debounce, such as an agent saving a note every 20 s
  with the 30 s default, held the commit back until they stopped, and
  the remote got nothing meanwhile. A commit now waits at most
  `git.commit_max_wait` after the first change it takes
  (`GOSIDIAN_GIT_MAX_WAIT`, *Longest wait* in the settings): by default
  4 debounces, 2 minutes with the default debounce, and never less than
  the debounce.
- **Attachments, folders and a project's git sync reach the remote
  without waiting for a note**: with git sync on, only the save of a
  note started a commit, so an attachment uploaded or deleted, a folder
  deleted or restored through the web UI, or a project whose git sync
  went off or on waited for the next save of a note, off the remote
  meanwhile. Each now asks for its commit.

### Security
- **A rename writes only where its token may write**
  ([docs/mcp/tools.md](docs/mcp/tools.md#write-all-support-optional-if_match-etag)):
  `memory_rename_note` and `memory_move_note` rewrote the links to the
  note in every note of the vault, so a token that writes in one project
  changed the notes of others, and the answer named notes of projects it
  may not see. The links are now rewritten in the notes the token may
  write; the others keep the old link, and the answer only counts them
  (`not_rewritten`, with a notice).

## [2.130.0] — 2026-11-02 — "boards and a faster search"

The releases from 2.119.0 to 2.130.0 in one: boards of cards for a
project's tasks, a search that also finds a note lacking one of its words
and takes a fraction of the time, a web UI that keeps the focus where you
work and speaks to a screen reader, web sessions that last what the
configuration says, and a benchmark that guards the base. Pull the image
and restart. The first start re-indexes the whole vault once, and the
server answers 503 until the scan ends: give a healthcheck that restarts
the container time for it. The settings of web sessions and failed
logins now count, and a value that would refuse every login stops the
start. Coming from 2.118.x, read the entries from 2.119.0 to 2.127.0 of
[docs/upgrading.md](docs/upgrading.md).

### Added
- **Boards of cards** ([docs/board.md](docs/board.md)): a note
  `type: board` with a ```` ```board ```` block puts a project's tasks in
  columns, each of a state and with its limit of cards at work, and
  orders the cards of a column by `rank`, which the server keeps. A card
  is a task without a team, with `board`, `column`, `rank`,
  `column_since`, `done_by` and `for` (the notes it serves); the new
  state `backlog` holds what is not ready yet. The task tools work on the
  cards: `memory_task_create` with `board`, `memory_task_claim` with
  `board` takes the board's next ready card, `memory_task_update` with
  `column`, `memory_task_complete` puts a card a person closes in review,
  and `memory_tasks` with `board` gives its columns and their counts;
  each answer on a card holds the board's text, where it says what done
  means. A full column refuses a card to an agent and warns a person, by
  default (`wip: {agents: hard, people: warn}`); the count and the write
  happen under the board's lock, so two agents never both get the last
  place; a card whose agent kept it past its lease goes back to the top
  of the first ready column. In the web UI the note shows the board: its
  columns, each with its count against its limit, red past it; a card
  dropped onto another takes its place, Alt with the arrow keys moves it,
  and the "+" of a column of `backlog` or `submitted` adds one.
  `PATCH /api/v1/notes/<card>/frontmatter` with `column` or `status` and
  `at` moves a card by the same rules. The lint rule `board-invalid`
  reports a block that does not read, a card whose column disagrees with
  its board, and a `tasks.md` that lost what the cards need. The first
  card of a project rewrites the `fields` of its `tasks.md` (see
  docs/upgrading.md).
- **Another attempt at a task continues its branch**
  ([docs/agents.md](docs/agents.md#the-pipelines-of-a-team)): a task that
  the gate or a person sends back keeps the branch its agent pushed, and
  the next attempt finds the files as the attempt before left them (the
  repository's `resume` of the claude and pi plugins 0.4.0). Every
  attempt used to start again from `main` and rewrite everything. A
  branch with a file the role must not change, or outside its paths, goes
  with its pull request. `task.gate` gives `resume`, `task.verdict`
  `branch` and `delete_branch`, `task.update` takes `branch`, `task.pr`
  `delete_branch`; a task keeps `branch` until it closes. A work pipeline
  written before needs two settings (see docs/upgrading.md).
- **A role's `access`**: `read`, `edit` or `exec`, the agent-run
  contract's levels. With `exec` the agent runs commands in its
  executor's sandbox, and is told to run the role's checks before it
  finishes; the pipeline runs them again, and its run counts.
- **The benchmark measures and guards the base**
  ([docs/benchmark.md](docs/benchmark.md#level-b--the-base-across-versions-2026-10-27)):
  `bench/base` starts any image of the server in a throwaway container on
  a copy of the benchmark vault and measures it from outside, as an agent
  uses it: search results, the tools and bootstrap an agent receives, the
  latency of the everyday tools, cold and warm starts on a small and a
  large vault, memory and CPU, image, binary, index, the web UI's first
  load, and the code of the version. `bench/base/reference.json` gives
  each number a reference, a room the wrong way and, for some, an
  objective; `bench/base check` fails when a number is past its limit,
  `bench/base reference` moves a reference in a commit that says why, and
  `bench/base/guard.sh` waits for the load to go down, measures, checks,
  and measures again before it fails. `bench/backlog` writes one backlog
  of 180 entries as a note with a section per entry and as a database
  note with one note per entry, with 22 status questions: every answer is
  right in both shapes, and the database costs less than half a session.

### Changed
- **The command palette and Search find what you look for**
  ([docs/web-ui/editor.md](docs/web-ui/editor.md#command-palette),
  [docs/web-ui/overview.md](docs/web-ui/overview.md#search-window)):
  - `[[` suggests a note by its title or its file name, ignoring case,
    and no longer offers notes that only mention the word in their text;
    a title that starts with the letters comes first, and each
    suggestion shows the title with its path beside. A `relation` field
    of the properties suggests the same way; `/api/v1/note-titles` does
    this, and the OpenAPI describes it;
  - the palette, a finder for names, ends with **Search the text for
    "…"** once there is a text: it opens Search with it, or hands it to
    the Search already open. The **Search** button in the top bar no
    longer shows `Ctrl+K`, which opens the palette;
  - to a screen reader the palette is a dialog named *Jump to a note, a
    project or a tag*, its field an ARIA combobox that says the entry
    chosen; `Tab` stays in the field, `Home` and `End` go to the first
    and the last entry once the arrows are in the list, and the entry
    chosen stays in view;
  - Search shows how many notes it found and the project beside each
    title; a search that finds nothing suggests checking the spelling,
    removes the project filter with one button when there is one, and
    with another looks for the text in the names, in the palette. Under
    the title of a note without every word of the query it says the
    words it lacks ("Without: deploy"); `/api/v1/search` returns them as
    `missing`, and the OpenAPI describes the endpoint.
- **The focus stays where you work**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md)): after an action
  the focus fell to the page and a keyboard started over from the top.
  - A window you open, from the tree, the palette, a link or a search
    result, takes the focus on its title, which a screen reader says,
    once it has loaded, unless a key moved it meanwhile; the windows a
    reload brings back leave it where it is.
  - A window closed or minimized gives the focus back where it was
    opened from, if that is still on the page, or else to the title of
    the window that takes over, and to the main once no window is left;
    `Alt-←` / `Alt-→` take it to the title of the window they move to.
    In tabs mode the tabs are one `Tab` stop that a screen reader hears
    as tabs: the arrows, `Home` and `End` move between them, `Delete`
    closes one, and their close button is bigger.
  - A note just made opens with the focus in its editor; a creation the
    server refuses puts it on the name field, with the reason; a field
    of a note's properties, once saved, and a card moved on a board, in
    its new column, keep it; the palette closed without a choice gives
    it back where it was opened. *Save* stays in the `Tab` order when
    there is nothing to save, and does nothing then.
  - A confirmation that loses something, a delete or a revoke, now
    starts on *Cancel*: `Tab` reaches the red button.
  - From the top of the page, the first stop is *Skip to the active
    window*. The parts of the page are landmarks, and headings go down
    one level at a time.
- **A screen reader hears what changes**: one live region of the shell
  says a save, a card moved on a board ("Moved to Review, place 2"), how
  many notes a search found or that none did, how many entries an audit
  filter keeps, and a change made elsewhere to the note being edited. The
  browser's tab says the focused window and its project
  ("nota-alfa · agile-lab · gosidian"), the login page "Sign in ·
  gosidian".
- **A search finds a note that lacks one of its words**
  ([docs/mcp/tools.md](docs/mcp/tools.md)): every word of a query was
  required, so a note without one of them was no hit even with all the
  others. When the notes with every word are fewer than the limit, the
  notes with one of the query's less common words (in at most 10% of the
  notes) now follow them, in `memory_search`, the web UI's search and the
  `[[` suggestions: scored never above the last full hit, and marked
  `partial: without "…"` in `why`. With `any_of`, the partial hits of
  each phrasing follow a fusion that falls short, and the fusion counts
  each list's first places more (Reciprocal Rank Fusion constant 5
  instead of 60). On the benchmark's questions, one query's R@5 goes
  from 0.71 to 0.80; on a vault of 24,000 real notes, the searches that
  found nothing, one in eight, find something.
  `gosidian_search_queries_total` counts a search with only partial hits
  as `result="partial"`.
- **A search takes a fraction of the time**
  ([docs/benchmark.md](docs/benchmark.md)): the full-text index keeps
  the prefixes of one to three characters, so a short word no longer
  merges thousands of lists; the snippet of a note of 256 KB or more is
  cut in one pass (FTS5's took 35 s on a report of 2.4 MB), and a note
  of 8 KB or more gets its snippet only if it is among the hits; the
  inflections of its words no longer write to a table, its queries are
  prepared once, and the index is read through a memory map. On a vault
  of 30,000 notes, with the queries agents write, the median search
  drops from 11.7 to 8.0 ms and the 95th percentile from 269 to 65; with
  variants the slowest search from 167 s to 0.9. The hits are the same.
  The index file grows (434 to 558 MB there), and the first start after
  the upgrade re-indexes the whole vault.
- **A view, a search or a query no longer reads the whole vault**: to
  keep a reader who is not the owner to the projects it may see, the
  server read every note and tested each against a `LIKE` the path index
  never served. The projects are now listed a lookup each, and the index
  gains `notes_path_nocase` (about 3 MB for 30,000 notes, built once at
  the first start). On 29,000 notes, a member's preview with a view goes
  from 27 ms to 1.9, a search from 22.5 to 5.1.
- **A large vault starts in a third of the time**: the scan at start
  writes the notes 256 to a transaction, and reads and parses the next
  ones on every core while it writes. On 5,087 notes with two CPUs the
  cold start drops from 5.7 s to 2.0 s.
- **The web UI's files go gzipped** to a browser that accepts it, each
  compressed once and kept in memory: the first load drops from 590 KB
  to 163 KB sent.
- **An agent receives less, and the same rules**
  ([docs/mcp/tools.md](docs/mcp/tools.md)):
  - `memory_pipelines`, `memory_pipeline_run` and `memory_create_team`
    are listed only while the server runs pipelines, `memory_in_upload`
    only to a token that may write in a project with an IN folder, and
    `memory_create_table_note` and `memory_create_media_note` only while
    their format is on; hidden, they are also unknown to `tools/call`.
    The heaviest descriptions say the same in fewer words. With the
    default configuration and the formats off, `tools/list` goes from 71
    tools and 93.5 KB to 65 and 78.8 KB;
  - the directives speak of the `.html`, media and table notes, the IN
    folder and the tag vocabulary only where the server or the project
    has them on, and say the same rules in fewer words: the bootstrap of
    the benchmark project goes from 25,237 to 21,604 bytes. The
    directives are at v28, and `directives_version` names the variant
    served (see docs/upgrading.md).
- **A `mermaid` or `view` block no longer costs 5 ms a render**: the
  renderer highlights fenced code itself, without
  `goldmark-highlighting`, and keeps the answer for a language chroma
  does not know; the server keeps about 0.6 MiB less at rest. The HTML is
  the same, byte for byte.
- **A team's coordinator and checks**: a review task depends on every
  task whose work it checks; the agent of a role with `checks` is told
  the command, and whether it may run it.

### Fixed
- **An unsaved draft survives the end of the session**
  ([docs/web-ui/overview.md](docs/web-ui/overview.md)): when a session
  ended, the editor's unsaved text was lost. The editor now keeps it in
  the browser, per account and note, and the note offers it back
  (*Restore* · *Discard*) after the login, a reload or a crash; a note
  changed meanwhile asks before it is overwritten.
- **A web session renews while you work, and lasts what the
  configuration says** ([docs/configuration.md](docs/configuration.md)):
  `GOSIDIAN_LOGIN_SESSION_TTL` was read and never used, and the web UI
  never renewed its session, so it ended 24 hours after the login even
  while in use. A key, a click or the wheel now renews it once less than
  half of the TTL is left, until the new
  `GOSIDIAN_LOGIN_SESSION_MAX_TTL` (`168h` by default). The server
  refuses to start with a TTL under `2m` or a maximum shorter than it.
- **The limits of the failed logins are the configured ones**:
  `GOSIDIAN_LOGIN_WINDOW` and `GOSIDIAN_LOGIN_MAX_FAILURES` were read and
  never used (always 5 failures in 15 minutes). They now count, and a
  value that would refuse every login stops the start.
- **A save no longer flashes "Changed elsewhere while you were
  editing"**: the event of the save itself, when it came before its
  reply, was taken for another writer's change.
- **A reload leaves the focus to the active window**, not in Search's
  field; and a Search field cleared no longer says there was nothing for
  the text it held.
- **A note format off says where it is turned on**: the refusals of a
  `.html`, table or media note sent an admin to project toggles that
  have no such switch; they now name `[vault] html_notes`, `media_notes`
  and `table_notes`, read at start.
- **The diagrams** (plancia-diagrams 0.6.2): the short form of an edge
  (`a -> b: label`) and the id the pipeline editor makes from a node type
  took a time quadratic in a run of blanks or underscores; a link card
  of an Obsidian canvas lost its link when its label ended in a
  backslash.

## [2.118.2] — 2026-10-26 — "Pillow 13 for the rag preset"

The `rag` compose preset takes docling 0.5.5; gosidian itself is the same
as 2.118.1. Pull the preset again (or set the docling image and its
`GOSIDIAN_PLUGIN_DOCLING_ACCEPT` by hand) and restart.

### Security
- **The `rag` preset takes docling 0.5.5**, manifest `15da2dcf635c`
  (0.5.4 before): its image carries Pillow 13.0.0, for twelve advisories
  of Pillow 12.3.0 fixed only there (one critical, in FlashPix decoding,
  and six high, among them the bundled OpenJPEG) in the decoders a
  document's pictures go through, and docling 2.138.0. See the plugin's
  [release notes](https://github.com/daniele-chiappa/gosidian-plugins/releases/tag/docling/v0.5.5).
  The OCR plugin (0.1.1) takes Pillow 13 as well.

## [2.118.1] — 2026-10-26 — "DOMPurify"

A security update of the web UI's sanitizer, a change in how a plugin's
text files come back, and three fixes. Pull the image and restart;
nothing to migrate.

### Security
- **DOMPurify 3.4.17 in the web UI** (3.4.16 before), for
  [GHSA-cg2g-xh64-v4q7](https://github.com/advisories/GHSA-cg2g-xh64-v4q7)
  (critical, `SAFE_FOR_TEMPLATES` with a shadow root),
  [GHSA-mrv2-3pqr-j5jr](https://github.com/advisories/GHSA-mrv2-3pqr-j5jr)
  (high, `IN_PLACE` with a hook that removes a node) and
  [GHSA-c6gr-qvv4-5v3f](https://github.com/advisories/GHSA-c6gr-qvv4-5v3f)
  (low, SMIL with `PARSER_MEDIA_TYPE` XHTML). The web UI sanitizes
  strings with two hooks and uses none of those modes; mermaid gets the
  same version.

### Changed
- **A plugin's text files come back as text**
  ([docs/plugins.md](docs/plugins.md)): a file of a type attachments do
  not take, such as the `scheda.md` an agent writes, went to `skipped`
  with `unsupported file type`. When it is UTF-8 text it now comes back
  in `files` as `{name, mime, text}`, not stored, for a node after it to
  write (`{{ agent.files.0.text }}` in a `note.write`), and so for an
  agent's `write` tool. The texts of one result are at most
  `[pipelines] max_output_bytes` together; a binary file stays in
  `skipped`.

### Fixed
- **The `rag` compose preset left the chat plugin waiting for an owner**
  (2.118.0): it pinned chat 0.5.0 with the manifest of chat 0.4.1, so
  gosidian did not accept it by itself, and `smoke.py` timed out on the
  pinned plugins. It now pins chat 0.5.0's manifest, `c74514a18afe`, and
  takes docling 0.5.4 (Word headings deeper than level 6 become level 6),
  manifest `5bf7c2419f1d`.
- **An empty file's part was closed without its error** (2.118.0): the
  part of a file of no bytes, made when an upload into IN completes, now
  fails the placing of the files when it cannot be closed, which leaves
  the upload open with its error (CodeQL
  go/unhandled-writable-file-close).
- **A git sync test failed now and then on a busy machine**: it skips
  git's own `maintenance.lock` and the files that vanish while it walks
  the repository.

### Notes
- The README has a section on what is experimental: pipelines, plugins,
  the IN folder, RAG with its benchmarks, teams of agents and the compose
  presets. The FAQ says how a project's documents differ from the
  agents' memory.
- `bench/flotte/results/` holds the fourth run of the fleet pilot.

## [2.118.0] — 2026-10-26 — "teams of agents"

The releases from 2.105.0 to 2.118.0 in one: teams of agents that work on
a project's tasks by themselves, uploads into the IN folder in resumable
pieces, compose presets for a purpose, a fair queue with limits per
plugin, provider and resource, answers streamed as the model writes them,
and a few fixes. Pull the image and restart: jobs.db gets its new
columns at start. Coming from 2.104.0, read the entries from 2.106.1
to 2.116.0 of [docs/upgrading.md](docs/upgrading.md), new in this
release: a proxy in front of gosidian must let 64 MiB requests through
for the uploads, a variable `GOSIDIAN_PLUGIN_<NAME>_URL` now registers a
plugin, and a new default lint rule may warn about tags left behind.

### Added
- **Teams of agents** ([docs/agents.md](docs/agents.md)): a note
  `type: team` with a ```team block (roles with their agent note,
  executor, model, limits, repository or host, paths, checks, the folders
  they write, whom they delegate to, approval; a budget of a day and of a
  task; agents at once; the coordinator's rounds) and tasks, notes of
  `<project>/tasks/` with the A2A states and `review`.
  - The trigger `on: task` (`ready`, `children_done`, `budget`) takes a
    ready task for the run it starts and gives it back when the run ends;
    the nodes `task.context`, `task.update`, `task.complete`; the tools
    `memory_tasks`, `memory_task_create`, `memory_task_claim`,
    `memory_task_heartbeat`, `memory_task_update`, `memory_task_complete`
    and `memory_create_team`; the lint rule `team-invalid`.
  - `memory_create_team` writes, with the team, an agent note per role, the
    pipeline that gives the roles' tasks to their agents and the
    coordinator's. The nodes `task.run` (the role's executor with its
    agent note, model, limits, repository, MCP and the task's budget),
    `task.gate` (the files the agent changed against the paths, the notes
    it wrote, the checks, the preview), `task.verdict` (the gate and a
    person's answer: merge, redo, discard), `task.pr` (merges or closes the
    pull request through the executor plugin's `pr` node) and `task.plan`
    (writes the tasks a coordinator planned, after checking the whole
    plan).
  - The pipeline runs a role's checks, in a subshell of their own, only on
    a branch the agent pushed, and publishes the preview only when they
    pass; work that fails them goes back with their output, and its pull
    request is closed. A role that writes in the vault and wrote nothing
    goes back too. A task's report starts with what the pipeline found,
    then the agent's own words; its headings go two levels down, so a
    report reaches the coordinator whole.
  - A coordinator is called when its sub-tasks are all closed, or once for
    one that failed or waits for a person, and may answer `wait`. Its
    prompt says which repository or host each of its roles sees.
  - **The cost of the steps**: jobs.db keeps each step's cost and tokens,
    a failed step's too when its plugin says what it spent, and each run's
    task and team; a team's spend of the day holds its ready tasks once it
    reaches the budget. `[agents]` (`max_running`, `lease`,
    `max_attempts`, `max_tasks`) sets the server's limits.
  - A run of a team's task gets an MCP token that writes only in its
    role's `writes`; `memory_bootstrap` gives them as `write_paths`. An
    agent node takes `role`, an agent note given as its system prompt.
- **Uploads into the IN folder, in pieces and resumable**
  ([docs/in.md](docs/in.md)): the IN window uploads files, a folder or
  zips (unpacked on the server, each into its own folder) into the folder
  it shows. The uploads go on in the background, three files at a time,
  in pieces of 1 to 32 MiB that follow the line's speed, with pause,
  resume, cancel and a retry per file, in the new Uploads window and the
  top bar. The server keeps each piece and the state of the file's SHA-256
  on the IN folder's disk, so an upload resumes after a lost connection, a
  restart or a reload. A file whose place is taken is replaced into the
  trash, kept as `name (2).ext` or skipped. The REST API
  (`/api/v1/in/<project>/uploads`) is the same protocol, for curl.
  - `[in]` caps the uploads: the free disk the server keeps
    (`reserve_bytes`, 5 GiB; under it a piece is refused with 507), the
    zips' files, bytes and ratio, and by way in the bytes of a file, of an
    upload, and the kinds taken.
  - **`memory_in_upload`**: agents upload files of any size into the IN
    folder for the project's pipelines. `open` answers with a ticket, the
    agent's shell sends the pieces with curl to `/mcp/in-upload/<id>` with
    the ticket as the bearer, then `complete`, `status`, `cancel` and
    `list`. The ticket survives a restart, a revoked token stops it;
    `[in.mcp]` caps the agents' uploads.
- **Compose presets for a purpose** ([docs/deployment.md](docs/deployment.md)):
  `deploy/presets/` has a base `docker-compose.yml` (gosidian from its
  image, the state dir out of the vault, hardened) and files added with
  `-f`: `rag` (docling, images, the database plugin on Qdrant, chat, the
  pipelines and a local git sync) and `storage` (remote stores as sources
  of the IN folders). One `.env` configures them, `init.sh` writes the keys
  and tokens, and `test/smoke.py` runs the whole rag chain on a fake model
  endpoint. With them:
  - **the project template `rag`**: pipelines that turn a file of the IN
    folder into a note, cut the notes into paragraphs at each commit and
    store them in the collection `documents`, answer a question from them
    with its sources, and a bot that asks it;
  - **a plugin from the environment alone**: `GOSIDIAN_PLUGIN_<NAME>_URL`
    registers it, `_TOKEN` is its token and `_ACCEPT` the manifest the
    installer expects, which the plugin check then accepts by itself;
    `GOSIDIAN_PIPELINES_LLM_KEY_ENV` names the variable with a provider's
    key;
  - **`gosidian plugin accept --pending`** accepts every manifest waiting
    in one command, printing first what each reads and calls.
- **Limits and a fair queue for the pipelines** ([docs/pipelines.md](docs/pipelines.md)):
  - `max_concurrent` on `[[pipelines.plugins]]` and `[[pipelines.llm]]`,
    and `[[pipelines.resources]]` (a `gpu` with `max = 1`, say) that
    several of them name: a step whose plugin, provider or resource is
    full waits in the queue without holding a worker. A plugin's manifest
    may set its own limit.
  - Categories: `category:` in a pipeline and `[[pipelines.categories]]`
    in the config, with `max_running`, `max_runs` (beyond, a start from
    outside answers 429 with `Retry-After`), `replace`, `priority`, `wait`
    and `projects`.
  - A fair queue (`[pipelines] fair`, on by default): the steps of a
    priority are taken in turn among the projects.
  - The queue in sight: a Queue panel in the Runs window, why a queued step
    waits, `GET /api/v1/runs/queue`, a `queue` in `memory_pipelines`, and
    the gauges `gosidian_pipeline_steps_queued`, `_steps_running` and
    `_queue_oldest_seconds`.
  - The `queue` trigger starts a pipeline when a project's queue grows long
    or waits long, once per episode: a notice, say.
- **The answer as it comes**: `llm.chat` takes `stream: true`, and a start
  of a pipeline with `Accept: text/event-stream` answers with server-sent
  events, the text of its streaming nodes as the model writes it, then the
  answer. A node streams only while someone follows its run. A chat plugin
  shows the bot's answer while it is written.
- **When a collection becomes a database**: the directives (v26) tell
  agents which collections of a project make database notes and which
  stay text, with the rules that keep a database honest. With global
  projects on, the start seeds the skill
  `global/skills/design-project-databases`, never overwriting an edited
  copy. The new lint rule `field-tag-mismatch` (on by default, warning)
  reports a `status:*` or `field:value` tag that disagrees with the note's
  field.
- **An upgrade guide**, [docs/upgrading.md](docs/upgrading.md): for an
  install that skips releases, what each release asks of you, newest
  first, from 2.0.0 on.
- **Every trigger in the pipeline editor**: the trigger's menu offers the
  triggers the server knows, `chat`, `commit` and `run` included, and the
  panel sets their fields. The editor is plancia-diagrams 0.6.1, whose
  node types have a search.

### Changed
- **The automations' actions run on the job runner, which is on with the
  pipelines off**: the handoff or snapshot a rule fires is a run of its own
  in `<state-dir>/jobs.db`, tried three times and taken up again after a
  restart. `pipelines.enabled` governs only the pipelines.
  `memory_automations` with `run: true` waits up to 15 s for the actions
  it queued. The log says `job runner: on` at start.
- **Go modules**: `prometheus/client_golang` 1.25.0, `go-ldap` 3.4.15,
  `x/crypto` 0.58.0, `x/term` 0.47.0, `x/text` 0.43.0, with `x/sys`
  0.49.0, each over two weeks old (Dependabot's #86, #87, #88, #90 and
  #91).

### Fixed
- **A push with a token kept the operator's git configuration**: the push
  handed git its token as `GIT_CONFIG_COUNT=1`, which replaced a
  `GIT_CONFIG_KEY_0`/`VALUE_0` set in the environment. A `safe.directory`
  set that way made every push fail with "detected dubious ownership". The
  token now takes the next free index.
- **Staging folders inside the vault stay out of git sync**: the bridge dir
  and the upload roots set inside the vault were committed and pushed like
  notes. The managed `.gitignore` now names them, a commit that already
  holds them drops them from the index, and the log says at each start
  which folders it leaves out.
- **A source in a hidden folder of the vault says how to stage there**: the
  refusal names the bridge dir (`GOSIDIAN_MCP_BRIDGE_DIR`) and the upload
  roots (`GOSIDIAN_MCP_ALLOWED_UPLOAD_ROOTS`).
- **A field named `path` or `name` no longer hijacks `this`**: the note's
  path and file name win, and lint and the writes warn about a database
  field named `path`, `name`, `modified`, `links`, `created_by`,
  `modified_by`, `created_at` or `modified_at`.
- **The node types of the pipeline editor wrote over each other**: the
  entries under «Add a node» took the toolbar buttons' 28px whatever their
  text. They are as high as their text, a description shows two lines, and
  a search finds a type by name or description.

## [2.104.0] — 2026-10-22 — "git at night"

With git sync on, git now packs the vault's repository at night instead of
right after a commit, and no longer looks for deltas between images. Pull
the image and restart; nothing to migrate. One default changes: the
maintenance runs at 03:30 in the server's time zone; set
`[git] maintenance = "auto"` for git's own, as before.

### Changed
- **Git packs the vault at night**: left to itself, git repacked the
  repository right after a commit, in the middle of the writes; after a
  pipeline import of 1,634 notes into a vault full of images that kept a
  core at 100% for about 20 s. `[git] maintenance`
  (`GOSIDIAN_GIT_MAINTENANCE`) is a time of day, `03:30` by default in the
  server's time zone: gosidian sets `gc.auto = 0` and
  `maintenance.auto = false` in the repository and runs `git gc` then,
  while no commit is running (`gitsync: maintenance done in …` in the
  log). `auto` gives the maintenance back to git, taking back only the
  values gosidian wrote; `off` runs none. A value that is none of these
  stops git sync at start, as a bad branch does. On the same import the
  commit's git CPU went from 2.5-3 s to 1.6 s, and the nightly run packed
  a 1.1 GB repository in 7.9 s.
- **No delta search on compressed attachments**: at start a managed block
  of the repository's `info/attributes` puts `-delta` on png, jpg, jpeg,
  gif, webp, pdf, zip, docx and xlsx, in any case. A delta between two
  images saves next to nothing: on a copy of a 1.1 GB repository, 95% PNG,
  a repack went from 21.5 to 6.4 s of CPU and the full one from 60.8 to
  21.0 s, the pack 0.1% larger. The notes, svg, csv, json and txt keep
  their deltas. The file is not in the vault and does not reach the
  remote; lines outside the markers stay, for formats of your own. See
  [`docs/configuration.md`](docs/configuration.md#git-maintenance).

## [2.103.2] — 2026-10-21 — "dependencies"

An update of the web UI's build dependencies for five advisories of
2026-10-21. Nothing changes for users: pull the image and restart;
nothing to migrate.

### Security
- **`vite`** 8.0.16 → 8.1.6 (GHSA-587h-7wmj-h5pm, GHSA-r825-w8mm-5pxw,
  GHSA-698v-4r3x-3vcv). They concern vite's development server, which
  builds the web UI but is not part of the image.
- **`follow-redirects`** 1.16.0 → 1.16.1 (GHSA-q3jh-wrc6-jgq8,
  GHSA-8r9p-f939-6h3c). axios brings it for its Node.js adapter, which the
  browser bundle does not use.
- With them, rolldown 1.0.3 → 1.1.5 and its bindings, `@oxc-project/types`,
  `@napi-rs/wasm-runtime` and `@emnapi/*`. Every package that changes was
  published at least two weeks before this release. The lint, the 342
  unit tests and the build pass unchanged.

## [2.103.1] — 2026-10-21 — "mass writes"

Mass writes are several times faster: the same pipeline import of 1,634
notes (5 documents and their 1,629 image notes) into a vault of about
28,000 notes went from 26.8 s to 6.1-7.9 s, and the server's CPU from
24.1 s to about 8 s. Pull the image and restart; the index builds its new
index itself at the next start, with no re-index. One default changes:
a pipeline step's writes are now synced to disk together when the step
ends (`[vault] durability = "batch"`); set `always` for the behavior of
every release before. The 2.103.0 tag was never released: its build
stopped at a test whose address the public tree rewrites, and 2.103.1
carries the same code.

### Added
- **`[vault] durability`** (`GOSIDIAN_VAULT_DURABILITY`), when the vault's
  writes reach the disk:
  - `batch` (the default) syncs a write on its own (MCP, the web UI, the
    API) before it returns, as before, and the notes and attachments of a
    pipeline step with one `syncfs` for each filesystem they went to,
    before the step counts as done. A power loss in the middle of a step
    can lose what it wrote, and the step runs again. One fsync per note
    was 39% of an import's time;
  - `always` syncs every write before it returns, as every release did
    until now;
  - `none` never syncs.

  Without `syncfs` (not Linux) `batch` syncs one by one. The log says it
  at start (`vault durability: batch`); see
  [`docs/configuration.md`](docs/configuration.md#durability).
- **Go's profiler on a loopback address, `GOSIDIAN_PPROF_ADDR`**: set to
  `127.0.0.1:6060`, it opens `/debug/pprof/` (CPU, heap, blocking and
  mutex profiles, an execution trace) to measure a slow server where it
  runs, under its real load, e.g.
  `docker exec gosidian wget -qO- 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30' > cpu.out`.
  Unset, nothing opens; another host is refused, since the profiles have
  no authentication.

### Fixed
- **Mass writes did their work twice**:
  - the watcher indexed again every note a write through the server had
    just saved and indexed, with the same content: a third of the
    server's CPU during an import, and the import waited on the index
    while the watcher held it. It now compares the note's content hash
    with the indexed one, as the boot scan does, and only stores a new
    mtime. Those notes are no longer re-indexed at the next start either;
  - an attachment already there with the same bytes (an import run again,
    an image two notes share) was written again with its fsync, a quarter
    of an import's time. Now only its mtime is renewed, which
    `memory_gc_attachments` reads as its age;
  - the index parsed its write statements again at every run, a sixth of
    the CPU: they are prepared once.
- **A condition field = value asked every note of its scope**:
  `memory_query`, the views, the automations and the check of a project's
  databases at every write (`eq`, `in`) tested each note with a subquery,
  and the index on key and value compared with case, so no condition could
  use it. A condition `eq` or `in` now starts from the notes that have the
  value, through a new index on key and value without case. A project's
  databases on 20,000 notes: 4.6 ms → 0.06 ms a query; a note's write
  through MCP on that vault: 9.1 → 6.5 ms.

## [2.102.1] — 2026-10-21 — "sort"

A fix for large vaults: sorting by a frontmatter field is fast again.
Pull the image and restart; the index builds the new index itself at the
next start (under a second for a 400 MB index), with no re-index.

### Fixed
- **A sort by a frontmatter field grew with the square of the notes**:
  `memory_query`, the views and the databases sort each note by
  subqueries on its field, and for the one reading the value SQLite walked
  the field's values in the index on key and value until it met the note's,
  half the field's rows for every note. On an index of about 28,000 notes,
  23,746 sorted by one field took 6 min 57 s, and 19,550 by another
  3 min 38 s, with the index locked meanwhile; now 0.2 s each, in the same
  order. A new index on note, key and value replaces the one on the note
  alone, which it serves too. A test checks the plan of the sort's
  subqueries.

## [2.102.0] — 2026-10-21 — "local time"

What gosidian writes into notes now follows the server's time zone, set
with the standard `TZ` variable. Pull the image and restart; nothing to
migrate. Without `TZ` a container stays in UTC, as before.

### Changed
- **Times and dates in notes follow `TZ`**: handoff names
  (`YYYYMMDD-HHMMSS-<from>-to-<to>`) and their `created`, `claimed_at` and
  `completed_at`; the `{{TODAY}}` of scaffolds, database rows and the
  agent stub; `memory_ask`'s dates and `updated`; insights and their
  digest; `memory_compact`'s archive line; the `described` of image notes;
  snapshots (name, `date`, and the zone in the line that says when); the
  modification date views show; `{{ run.created }}` and a schedule's
  `{{ trigger.slot }}`; the names of downloaded zips. Times are RFC 3339
  with the offset (`2026-10-20T22:04:05+02:00`), dates the local day.
- **What stays in UTC**: the server's own records and the API's answers
  about them (audit, tokens, accounts, invites, tickets, trash, runs,
  `modified`), and the keys of a schedule's slots, so changing `TZ` fires
  no slot twice. Automations and pipelines already took the server's zone
  when they have none of their own; a `timezone` set for them still wins.
  Notes written before keep their names.
- The server logs the zone it writes notes in at start
  (`note times: CEST +02:00`). An image without zoneinfo works: the zone
  comes from the database built into the binary, also when something reads
  local time before it is registered. See
  [`docs/configuration.md`](docs/configuration.md#time-zone).

### Fixed
- **`memory_ask` wrote the day before** between midnight and the zone's
  offset, since it took the date in UTC.
- **Times written with different offsets compare by instant**:
  `memory_query`, views, the `min` and `max` of rollups and the rows of an
  automation's handoff compared a date-time as text, so
  `2026-10-20T22:04:05+02:00` came after `2026-10-20T20:30:00Z`, which is
  later, and `20:04:05.5Z` before `20:04:05Z`. Now a date-time counts by its
  instant (`eq` too); one without an offset, and a date, in the server's
  zone. A date alone in a condition still compares with the day a value
  writes. The index stores what it stored: no re-index.

## [2.101.0] — 2026-10-20 — "on-run"

A pipeline trigger on the end of a run: a project can now have a pipeline
that tells someone its runs failed. Pull the image and restart; nothing to
migrate.

### Added
- **The trigger `on: run`**: `trigger: {on: run, status: [failed],
  pipelines: "pipelines/*"}` starts a pipeline when a run of a pipeline of
  the same project ends with one of `status` (`failed` by default, `done`,
  `canceled`), for the pipelines whose note matches `pipelines` (one glob,
  relative to the project; by default all of them). It fires once per run
  that ended, across restarts too. Its `trigger` holds `run`, `pipeline`,
  `project`, `status`, `error` (cut at 4 KiB) and `failed_step`, the node
  that failed the run. With a plugin's node that sends a message (the
  [gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins)
  notify 0.1.0, for one) the pipeline tells the people of a project that a
  run failed. Documented in
  [`docs/pipelines.md`](docs/pipelines.md#on-the-end-of-a-run).

### Notes
- **No loops**: a run started by the trigger, and the runs it starts with
  `pipeline.run` at any depth, start no `run` pipeline when they end; a
  chain that cannot be read counts as one. What a `run` pipeline writes
  starts no `commit` pipeline either, or a failing commit pipeline would be
  started again by the note about its failure.
- The pipeline editor's trigger menu does not offer `run` yet: write it in
  the pipeline's block; saving from the editor keeps its fields.

## [2.100.1] — 2026-10-20 — "command-run"

Documentation only: the contract of the nodes that run commands, beside
the agents'. The code is that of 2.100.0. Pull the image and restart;
nothing to migrate.

### Added
- **The command nodes' contract, command-run/1**: a plugin's node that
  runs a script or a command (the tests of a branch an agent pushed, an
  operation on a server) may declare `"contract": "command-run/1"`, the
  settings and the output every such executor keeps: script or command,
  target, files, a repository at a ref, env, timeout, `fail_on_error`;
  the exit code, the end of stdout and stderr, files, the commit it ran
  on. Documented in
  [`docs/plugins.md`](docs/plugins.md#command-nodes-command-run1), with its
  JSON Schema in [`docs/schemas/command-run-1.json`](docs/schemas/command-run-1.json).
  The [gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins)
  exec 0.1.0 implements it: a pipeline can now check an agent's branch
  with its tests before it takes the work as done.

## [2.100.0] — 2026-10-20 — "agents"

The agents' plugins get a common contract, and gosidian's MCP for the
length of a call: an agent of a pipeline can read the notes of its task
and write its report, with a token that lasts the step. Nothing changes
for a pipeline that does not ask for it. Pull the image and restart;
nothing to migrate.

### Added
- **The agents' contract, agent-run/1**: a plugin's node may declare
  `"contract": "agent-run/1"`, the settings and the output every agent
  keeps: prompt and role, model and effort, `access` (read, edit, exec),
  limits of turns, time, tokens and cost, JSON with a schema, a
  repository to work on; text, usage, cost, the repository's branch,
  commit and pull request. A pipeline, or later a coordinator of a team
  of agents, picks an executor without learning each one. Documented in
  [`docs/plugins.md`](docs/plugins.md#agent-nodes-agent-run1), with its
  JSON Schema in [`docs/schemas/agent-run-1.json`](docs/schemas/agent-run-1.json).
  The [gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins)
  claude 0.2.0 and pi 0.2.0 implement it.
- **gosidian's MCP for a node's call**: a node whose manifest says
  `"mcp": true`, in a manifest that asks for `permissions.mcp`, takes the
  setting `mcp: read|write`. gosidian mints an MCP token for the call
  alone: the run's project, the `core` tools, an expiry at the call's
  deadline, named `run-<run>-<node>` in the audit log. It hands the token
  in the call's `_meta` with the endpoint, and revokes it when the call
  returns. The token can do what the pipeline can, its project and no
  more; accepting the manifest grants the levels it asks for. A server
  without MCP tokens refuses `mcp`, so its first token never turns them
  on for every client.
- **`[pipelines] mcp_url`** (`GOSIDIAN_PIPELINES_MCP_URL`): gosidian's
  MCP endpoint as the plugins reach it; by default `files_url` (else
  `public_url`) with `/mcp`, and a plugin's own `mcp_url` wins.
  `gosidian plugin show` prints a manifest's contract and MCP levels.

### Notes
- The new manifest fields are optional: an accepted manifest keeps its
  sha, and a plugin that does not declare them works as before.

## [2.99.2] — 2026-10-20 — "vidore"

Documentation and benchmark tools only: the RAG pipelines measured on a
public benchmark that anyone can run again. The code of the server is
that of 2.99.0. Pull the image and restart; nothing to migrate.

### Added
- **A public RAG benchmark, ViDoRe V3 end to end**:
  [`bench/rag/vidore/`](bench/rag/vidore/README.md) downloads the eight
  public corpora of [ViDoRe V3](https://arxiv.org/abs/2601.08620)
  (CC-BY 4.0) at the revision of the reference results (`--latest` takes
  the current one), writes one note per document with a section per page,
  cuts them into two indexes (paragraphs and whole pages), measures the
  search on all 14,514 questions (NDCG@10, recall@10 and MRR@10 per page,
  with and without the reranker), and the answers of the reference
  configuration on 200 questions in six languages, judged by two local
  models. `report.py` writes the JSON of `bench/results`; the pipelines it
  runs are in `bench/rag/vidore/pipelines/`.
- **The results open [`docs/rag-benchmarks.md`](docs/rag-benchmarks.md)**:
  the embedding search is level with the paper's for the same model
  (NDCG@10 51.9 on whole pages against 51.1; 52.7 on paragraphs), the
  reranker adds nothing on these documents, the answers score 5.24 out of
  10 and go wrong on numbers in tables and charts; 5.5 s median per answer,
  one at a time, on one RTX 4060 Ti 16 GB.

## [2.99.1] — 2026-10-19 — "benchmarks"

Documentation only: the benchmarks behind the defaults of the RAG
pipelines. The code is that of 2.99.0. Pull the image and restart;
nothing to migrate.

### Added
- **RAG benchmarks page**: [`docs/rag-benchmarks.md`](docs/rag-benchmarks.md)
  gives the reference results of the RAG pipelines measured in the
  maintainers' lab, with the configuration and the hardware that produced
  them (one RTX 4060 Ti 16 GB for every model): answers scored by local
  judges, search recall, timings, VRAM. Three private corpora have answers
  judged: the wiki of a management software (8.17 out of 10), the
  security procedures of a company (8.89) and a family of machine manuals
  in eight languages (7.86). The corpora are described only by
  statistics. A second part has the benchmark behind each default:
  embedding model, chunk level and index, reranker, image descriptions
  and how they go into the chunks, answer context and model, document
  converter, OCR.
- **The numbers as JSON**: `bench/results/rag-*.json`, one file per
  benchmark or configuration, with versions, hardware, settings and
  date; `bench/rag/render.py` writes the page's tables from them, and
  `--check` says when a table is out of date.

## [2.99.0] — 2026-10-19 — "images"

Two rules for how `note.sections` writes the images of a document as
text, for a search over manuals and other documents full of figures and
symbols. Both are off by default: the pieces of an existing pipeline do
not change until it asks for them. Pull the image and restart; nothing to
migrate.

### Added
- **`note.sections` joins an image to its text**:
  `media_paragraphs: join` puts an image on a line of its own, which
  until now was a paragraph of its own (`[image: label] description`),
  in the paragraph before it, or in the one after it when images open the
  section, as long as the paragraph stays within `max_chars`; past that
  the image starts a paragraph, which the images after it join. The
  sections and the parts of a long one do not change: an image joins
  only a paragraph of its part, so a pipeline that cuts the sections
  again to answer still finds the parents of the paragraphs. In manuals
  with their figures described, the paragraphs of the descriptions alone
  filled the reranker's candidates and pushed out the technical tables
  that answered; joined, a description weighs with the text it
  illustrates.
- **`note.sections` describes the icons**: `icon_descriptions: first`
  writes an icon as `[icon: label (short description)]`, the first
  sentence of its description after its label, the first time the icon
  is in the note; `all` every time; `none`, the default, the label alone
  as before. A label says what a symbol means, not what it looks like: a
  question that described a safety pictogram found no word of its own in
  the table of symbols, and the model answered that the manual did not
  say. On the questions about figures of a multilingual set of manuals,
  the answers went from 4.8 to 8.1 out of 10, and those on pictograms
  from 4.2 to 9.96, with the same score on the other questions.
- The **cut view** of a note has both rules among the rules of the cut
  ("Images on a line of their own", "Icons"), and `POST /api/v1/preview`
  takes them in `cut` (`media_paragraphs`, `icon_descriptions`).

### Fixed
- A test of `note.list` wrote the notes of its fake host without the lock
  while a run that had ended was still reading them: a data race that
  could fail the tests under `-race`.

## [2.98.0] — 2026-10-18 — "downloads"

Downloads keep their images: a zip of a folder, a project or the vault,
and a single note, now open in Obsidian or any markdown viewer with the
images and files their notes show. Pull the image and restart; nothing to
migrate.

### Added
- **Downloads keep their images**: the zip of a folder, of a project and
  of the vault brings along the files the notes show or link
  (`/vault-files/…`, an `![[embed]]`, the `src` or `href` of an HTML note)
  and rewrites those references as paths relative to the note,
  `![photo](../attachments/x.png)`. Files the zip holds already are
  pointed at where they are; the others go into `attachments/` at the top
  of the zip, once each, with the project's name in front when the name is
  taken. A file of another project comes only when the account can read
  it; a reference the account may not follow, or that names no file,
  stays as written. The stored notes do not change. Until now the zip of a
  folder held its notes without the images, which live in the project's
  `attachments/`.
- **A note downloads with its files**
  (`GET /api/v1/notes/{path}?export=zip`, used by the web UI's download):
  a zip with the note and its files when it shows any, the note as it is
  otherwise. It used to come as a markdown file with its images inlined as
  `data:` URIs.

## [2.97.1] — 2026-10-18 — "chroma"

A dependency update: the highlighter of the code blocks. Pull the image
and restart; nothing to migrate.

### Changed
- **`github.com/alecthomas/chroma/v2`** 2.2.0 → 2.27.0 (closes #89), with
  `github.com/dlclark/regexp2/v2` 2.2.1 in place of `regexp2` 1.11.0. The
  tokens of a code block and their classes are the same; the spaces
  between them now come in `<span class="w">`, which the SPA's code styles
  leave alone. chroma no longer puts `tabindex="0"` on a block's `<pre>`:
  the renderer now writes it itself, so a code block too wide for the page
  still scrolls with the keyboard.

## [2.97.0] — 2026-10-18 — "arrivals"

A pipeline can now start runs one after another and wait for each, and a
commit pipeline can ignore what an import already handles. Pull the image
and restart; nothing to migrate.

### Added
- **`pipeline.run` waits in an `each`**: the elements go one after
  another, the run of each starting when the one before ended, and the
  step gives their outcomes in order, a list. A run that fails fails the
  step at its element, and the elements after it start nothing. Until now
  an `each` had to start its runs with `wait: false`, all at once, and a
  pipeline that needed an order (the revisions of a document, oldest
  first, each with its commit and its index) started itself once per
  element: a chain that `max_run_depth` stopped at the fourth. Each time a
  run ends the step reads again the runs of the elements before it, so it
  is meant for tens or hundreds of elements, not thousands; `timeout` is
  each run's wait. See "One pipeline starting another" in
  `docs/pipelines.md`.
- **`skip` for the commit trigger**: `skip: [pipelines/arrival]` leaves
  out of a commit run the files a run of those pipelines wrote last, as
  its own runs' are. An import that commits and cuts its own notes, one
  revision after the other, is then not cut a second time by the commit
  pipeline, which would read a note that may already hold the next
  revision. Only the pipelines named: what the ones they start write still
  starts it.

## [2.96.0] — 2026-10-17 — "typed frontmatter"

A pipeline now reads a note's frontmatter with its types, and pipeline
runs no longer wait behind newer ones in the queue. Pull the image and
restart; nothing to migrate. **A pipeline that compares a frontmatter value
read by `note.read` or `note.list` with `"true"`, or calls a string method
on a number, must change** (see Changed).

### Changed
- **`note.read` and `note.list` give the frontmatter with its types**: a
  bool is `true`, not `"true"`, a number a number, and a map a map, nested
  as written. Until now every value came as text and the maps were left
  out, so a pipeline that kept a map such as `revisions: {V1: …}` in a note
  lost it at the next read and write. `title` stays its text, `tags` the
  note's tags, an unquoted `[[wikilink]]` the link, a date and a code with
  leading zeros (`007`) their text. Compare with `True` (or
  `in [True, "true"]` for servers of both versions); `int()` and `float()`
  read a number as they read its text. In `note.list`, a field that a tag
  gives, the audit's fields and `tags` come as the index has them. See
  "Frontmatter values" in `docs/pipelines.md`.

### Fixed
- **Pipeline runs no longer starve in the queue**: the runner took the
  queued steps ordered by their delay and then by the run's id, which is
  random, and a step queued with no delay has none. With the workers always
  busy, a run whose id sorted last waited behind every newer one: in a test
  with long chains of runs, ten of them stayed queued for over three hours.
  Within a priority the oldest run now goes first.
- **`note.write` writes a whole number as one**: a number that came from
  JSON (a run's input, a step's output, a starlark int) was a float, and
  from a million up YAML wrote it in exponent form, so an epoch second
  `1792237963` became `1.792237963e+09`, which starlark's `int()` does not
  read. Every write of a pipeline's frontmatter, `frontmatter_merge` and
  `append` included, now writes `1792237963`; a number that is not whole
  stays as it was.

## [2.95.0] — 2026-10-17 — "revisions"

Revisions of a document as git history: a pipeline can now commit the
vault at once and tag the commit. Pull the image and restart; nothing to
migrate. With git sync's push on, the push now takes along the annotated
tags of the branch (`--follow-tags`).

### Added
- **`vault.commit`**, a pipeline node: it commits the vault at once, as
  git sync would after its debounce (the same author, the same files left
  out, the commit pipelines started the same way), with a `message`, and
  may put an annotated `tag` on the commit (on HEAD when nothing was
  pending). One commit and one tag per revision of a document, say
  `doc/<code>/<revision>`, and `git show <tag>:<path>` gives that revision
  back. A tag needs the new project flag **`pipeline_tags`** (off by
  default: the chip `git tags` in the Projects window, or the API), at
  least one `/`, and a first part that is neither a release tag (`v2…`)
  nor one of git's own names; it never moves: on another commit the step
  fails. Without git sync the node fails and says so. See "Revisions as
  git history" in `docs/pipelines.md`.

### Changed
- git sync pushes with `--follow-tags`: a tag whose push failed goes with
  the next push. An annotated tag made by hand in the vault's repository
  goes too.

## [2.94.0] — 2026-10-17 — "images in place"

Images where they belong in a bot's answer, bots back at once after their
plugin restarts, and writes that cost the same as the vault grows. The
index gains two columns: **the first start after the upgrade re-indexes
the whole vault** (about 85 s for 22,000 notes, answering 503 "starting"
meanwhile); the starts after it are as quick as before. The images in
place and the bots back at once need `gosidian-chat` 0.4.0 of
[gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins);
0.3.0 keeps working, its bots coming back within five minutes.

### Added
- **Numbered images**: `note.sections` takes `media_numbers`: the images
  (not the icons) are numbered in the note's order, `[image 3: label]
  description`, and each chunk lists its own in `media` (`n`, `path`,
  `note`, `label`). A bot's pipeline can ask the model to mark where an
  image goes with a line `[img:n]` and show it there.
- **Every hour** for a schedule: `every: "hour :05"` starts a pipeline
  (or fires an automation) each hour at five past, `"hour"` on the hour.
  The night the clocks go back has both its slots at 02:05.

### Fixed
- **A bot is back at once after its plugin restarted**: every 30 seconds
  gosidian asks the plugins that have bots which ones they still have
  (`chat_bots`), and hands them again when one is missing or the plugin
  started anew; a restarted chat plugin answered 404 for up to five
  minutes. A bot that could not be handed because its plugin was down, or
  served a manifest not accepted yet, goes the same way as soon as the
  plugin answers. A plugin without `chat_bots` waits for the five minutes
  as before.
- **Writing many notes whose links do not resolve no longer slows down as
  the vault grows**: each write retried every unresolved link whose target
  contained the note's name, and resolving a link read every note, so an
  import of thousands of notes went quadratic. The index now finds a note
  by its title or file name, and the links a new note answers by what they
  name, through indexes: a write costs the same with 500 notes as with
  10,000, and resolving every link at start is faster too.
- **A note a pipeline writes from a file of the IN folder names it as
  text**, in `in_file`, as `in.import` does: `note.write` wrote
  `source: '[[<file>]]'`, a wikilink no note answers, which the lint
  flagged as broken. An attachment keeps its `source` wikilink.
- A plugin node's file setting that its schema does not require may be
  left out, or be an empty list: the plugin gets none. It failed, and a
  node whose files are optional could not be called without files.

## [2.93.0] — 2026-10-16 — "handoff"

A person, and a day, for a bot; folders six levels deep; and a start that
waits no longer comes back early between two writes of its run. Pull the
image and restart; nothing to migrate. The button for a person, the day
and the images of an answer show in the chat with `gosidian-chat` 0.3.0
of [gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins);
0.2.0 keeps working without them.

### Added
- **A person, and a day, for a bot**: a bot's block takes `handoff`
  (`label`, the button's text; `contact`, whether the chat asks how to
  answer: an address, a number), a button that asks for a person, and
  `dates: true`, a day the chat offers. `chat_configure` gets both. The
  trigger `chat` takes `kind: handoff` (`message`, `contact`, the
  conversation in `history`) and, in a message, `as_of`, a day checked as
  YYYY-MM-DD: the pipeline can answer from the documents as they were
  then. See `docs/chat.md`.

### Changed
- `folders.levels` goes up to 6 (it was 3): a documentation four or five
  folders deep is offered from its root.

### Fixed
- **A start that waits, between two writes**: when a run's child ended,
  its step was taken again a moment before the run left `waiting`, and a
  start that waited came back then, without its answer (a bot answered
  "the run ended waiting" now and then). A waiting run with no step
  waiting is now at work.
- A test of `pipeline.run` wrote the host's notes outside its lock, a data
  race the race detector caught now and then.

## [2.92.0] — 2026-10-16 — "folders"

A bot's scopes from a folder's tree, and a start that waits goes on while
its run waits for a run it started. Pull the image and restart; nothing to
migrate. The nested scopes show in the chat with `gosidian-chat` 0.2.0 of
[gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins);
0.1.0 keeps working with the first level.

### Added
- **Scopes from folders**: a bot's block takes `folders` (`path`, a
  folder of the project; `levels`, 1 to 3; `key`; `labels`). Each time
  gosidian hands the bot to its plugin it makes a scope of each folder
  under `path` that holds notes, and of those between, nested down the
  levels: labelled with the folder's name, named after its path. A
  scope's filter keeps the chunks whose `meta.<key>` (default `folder`)
  is that folder or one under it, at any depth; the pipeline that cuts the
  documents writes that key. A note's media folder (`<note>_img/`) is no
  scope. `chat_configure` gets the scopes with their `children`, and
  `scope_labels`, what the chat calls each level. See `docs/chat.md`.

### Fixed
- **A start that waits goes on while its run waits for the runs it
  started**: a run at a `pipeline.run` step was taken as one that waits
  for a call from outside, and the start came back at once without its
  answer; a bot whose pipeline starts another did not answer. The start
  now comes back when the run ended, or `202` when the time passed; a run
  at a `wait.call` comes back as before.

## [2.91.1] — 2026-10-16 — "bots"

A bot's note opens its chat. Pull the image and restart; nothing to
migrate. Goes with the chat plugin, `gosidian-chat` 0.1.0, of
[gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins).

### Fixed
- **A bot's note opens its chat**: the web UI's Content-Security-Policy
  allowed frames of its own origin only, and the chat of a bot's note, the
  chat plugin's page, did not load. `frame-src` admits the origin of each
  configured bot's page, checked to be a bare http(s) origin; the frame is
  sandboxed.
- `chat_configure` gets the project in the call's `_meta`, as every call of
  gosidian's: an argument `project` made a chat plugin's manifest one
  gosidian refuses.

## [2.91.0] — 2026-10-16 — "bots"

Runs someone waits for, and bots: a note `type: chat` that a chat plugin
serves as a chat on the documents of a project, answered by a pipeline of
the project. Pull the image and restart: the jobs database gets a column
of its own at the first start; nothing else to migrate, and nothing
changes for a vault without bots.

### Added
- **Starts that wait for an answer** — `wait` (seconds) on `POST
  /api/v1/pipelines/<path>/runs`, in the body or as `?wait=`, waits for the
  run and gives `200` with its **answer**, the output of the node the
  pipeline names with `answer:`; `202` as before when it did not end in
  time. `memory_pipeline_run`'s `wait` gives the answer too, and so does
  the callback. `[pipelines] max_sync_wait` (60 s) caps the wait.
- **The trigger `chat`** — a message (`message`, `history`, `scopes`,
  `session`, `user`) or the rating of an answer (`kind: rating`, `turn`,
  `rating` from -10 to 10, `comment`), with a checked input: a run token
  of a chat pipeline starts chat runs.
- **Interactive runs** — a pipeline with `priority: interactive`, or one
  that starts on `chat`, and the runs it starts, have their steps taken
  before the others'; `[pipelines] interactive_workers` (1, on top of
  `workers`) run only those. A message gets an answer in its usual time
  while a batch fills the other workers.
- **`note.write` appends and merges** — `mode: append` adds the body
  after the note's and merges the frontmatter into its own;
  `frontmatter_merge` merges the frontmatter (a map into a map, `null`
  removes a key) and keeps the body. Each is one write of the note: a
  conversation's turns and ratings, written by runs at once, do not
  overwrite each other.
- A key of a map in a node's `with` may hold expressions:
  `ratings: {"{{ trigger.turn }}": "{{ trigger.rating }}"}`.
- **Bots: notes `type: chat`** — a ```` ```chat ```` block names the
  pipeline that answers, the scopes the bot opens (each a filter of the
  archive of vectors), who may chat (gosidian's users, a site's keys and
  origins, tokens a site signs, anyone), where the conversations go and
  how long they stay. The server hands the bot to its chat plugin when
  the note is saved and every five minutes, with a run token of the
  pipeline and the values of the secrets the block names (the note holds
  their names only); a bot whose note goes is taken out of the plugin and
  its token revoked. The note shows where the bot stands, opens its chat
  with a token the server signs for the reader (`POST
  /api/v1/chat/token`), and gives the code that puts the widget in a
  site's page. The lint rule `chat-invalid`; conversations older than
  `keep` go to the trash. docs/chat.md describes the block and the
  contract a chat plugin follows.
- `[pipelines] run_token_rate` (60): the runs a run token starts in a
  minute, which was a constant: a chat's widget starts one per message of
  everyone who chats.

### Changed
- `memory_pipeline_run` waits up to `[pipelines] max_sync_wait` instead
  of a fixed 60 seconds, and wakes when its run changes instead of
  polling.

## [2.90.0] — 2026-10-15 — "limits as settings"

The caps the pipelines, the plugins, the agents' tools and the web UI's
views had in the code are settings, each with a `GOSIDIAN_*` variable,
their defaults the old values: a vault larger than the ones they were
measured on raises them. Pull the image and restart; nothing to migrate,
and nothing changes for who sets none, but for the few lines under
Changed.

### Added
- **The limits are settings** — `[pipelines] max_run_depth`,
  `max_list_items`, `max_chunk_meta`, `max_mark_sets`, `max_marks`,
  `max_mark_label`, `max_mark_text`, `max_plugin_files`,
  `max_plugin_files_out`, `max_plugin_files_bytes`,
  `max_plugin_graph_bytes` and `starlark_steps`; `[mcp]
  plugin_tool_timeout` and `max_step_output_shown`; a new `[web]` section
  with `graph_default_nodes`, `graph_max_nodes`, `graph_max_edges`,
  `cut_max_chunks` and `plugin_timeout`. A setting a plugin mirrors goes
  up with the plugin's own. See docs/configuration.md.
- `in.import` takes `convert_batch`, the images of one call of its
  convert node (25 by default).

### Changed
- **A run starts at most 1000 runs** with `pipeline.run`, in an `each`
  too (`[pipelines] max_run_children`): an `each` over thousands of notes
  in a pipeline that starts itself started them at every level of the
  chain.
- `GET /api/v1/graph` gives at most `[web] graph_max_nodes` nodes, a limit
  asked or none; it had no most. `/api/v1/version` gives
  `graph_default_nodes` and `graph_max_nodes`, which the Graph window
  names.
- The cut view waits for an archive up to `[web] plugin_timeout` (2
  minutes), as a plugin's graph does; it waited 30 seconds for the chunks
  and 15 for the collections.
- `note.sections`' `max_chars` goes up to `max_output_bytes`, in the node
  and in the cut view; it stopped at 1 MiB.

## [2.89.0] — 2026-10-15 — "chunks and commits"

The pipelines learn to keep an archive of vectors in step with the notes:
a node cuts a note into chunks for it, a commit of git sync starts the
pipelines of the folder it changed, and the web UI shows a note as it is
cut and what the archive holds of it. Pipelines start one another, a
plugin's tool takes files of the project, and imported images are
converted without loss. Pull the image and restart; nothing to migrate.
Where the pipelines are off, only the fixes below change anything.

### Added
- **Chunks for an archive of vectors** — `note.sections` cuts a note by
  its headings into sections (a long one in parts up to `max_chars`), each
  with its headings as context (`heading`, `path` or `none`), and into
  their paragraphs: each chunk with a stable id, its parent, the path of
  its headings and the hash of its text, as a plugin that keeps vectors
  takes them. `levels: [paragraph]` gives the paragraphs alone, `only` the
  chunks asked, `version` ends the ids after an `@`, and `meta` is added
  to each. Images read as text from their image notes (`[icon: label]` in
  a sentence, `[image: label] description` on a line of its own);
  `note.read` and `memory_get` give the same text with `media: inline`.
- **The commit trigger** — `trigger: {on: commit, folder, match}` starts a
  pipeline on each commit of git sync that changes files under its
  folder, with the commit, its date and the files with their change; the
  commit is the run's idempotency key, so an archive follows the versions
  of the notes. What the pipeline wrote, or a pipeline it starts, and the
  runs notes, start nothing: no pipeline starts itself, nor two each
  other. The Runs window says when git sync makes no commits.
- **The cut view** — **Cut**, in a markdown note's view mode, shows the
  note as `note.sections` cuts it: sections and paragraphs with their
  sizes, its images as a model reads them, those without a description in
  red. Given a collection of an archive exposed in the project, each block
  says whether the archive holds it as it is, holds another text of it,
  or does not. Its rules are kept per project in the browser.
- **Marks on a note** — `note.mark` puts coloured marks, with a label and
  a text, on a note's sections, paragraphs or chunks, in named sets kept
  beside the vault; the cut view shows them and says when a set was made
  on another text of the note. `GET /api/v1/marks` reads them.
- **Pipelines that start pipelines** — `pipeline.run` starts a pipeline of
  the project with an `input`, and waits for it (the step gets its status,
  its steps and its outputs) or not (`wait: false`, inside an `each`); a
  chain stops at 4 runs, and a run that ends without the children it
  waited for cancels them. `note.list` lists the notes of a folder, with
  `memory_query`'s conditions, in pages.
- **A plugin's tool that takes files** — a tool of a plugin's manifest may
  list in `files` the arguments that name files of the project: the agent
  gives vault paths, the plugin gets a reference bound to the call, and
  the files a write tool gives back become attachments, which the agent
  gets as paths. See docs/plugins.md.
- **Images converted as they arrive** — `in.import` with `convert:
  images.convert` hands a document's images to the images plugin
  ([gosidian-images](https://github.com/daniele-chiappa/gosidian-plugins/tree/main/images)),
  25 at a time, and the vault gets the converted files (an optimized PNG,
  or WebP); an image it keeps or fails on is stored as it is. An image
  note keeps the original's hash: a new conversion keeps its description.
- **Images described in passes** — `llm.describe_media` with `images:
  icons` or `others` describes the small images inside a sentence or the
  rest, each pass with its own model and prompt.
- **What a thinking model does** — the `llm` nodes take
  `reasoning_effort` (`none` turns a model's thinking off on Ollama) and
  give `finish_reason` (`length` when `max_tokens` ran out) and
  `reasoning`.
- **`run.created`** in a pipeline's expressions: when the run was made.
- **Caps that are settings** — `[pipelines] max_input_bytes` and
  `max_output_bytes` (`GOSIDIAN_PIPELINES_MAX_INPUT_BYTES`,
  `_MAX_OUTPUT_BYTES`), and `[mcp] max_plugin_result`
  (`GOSIDIAN_MCP_MAX_PLUGIN_RESULT`), the bytes of a plugin tool's result
  an agent gets. See docs/configuration.md.

### Changed
- **A graph asked without a limit keeps its 2000 most linked nodes**, the
  focus among them, and `stats.total` says how many there were: a vault of
  tens of thousands of notes sent them all.
- **A plugin's own error** — a plugin's graph the plugin answers with an
  error is a 422 with code `plugin.refused` and the plugin's message, not
  a «server not available»; the Graph window asks for a plugin graph's
  required arguments before it calls it.

### Fixed
- `memory_gc_attachments` finds the orphan attachments in time linear in
  the vault: with tens of thousands of notes its dry run did not end.
- Thousands of files removed at once no longer open a SQLite connection
  each: the watcher works through a queue, on a bounded pool.
- `llm.describe_media` gives the one-line prompt only to a small image in
  a sentence, and asks again when the model's JSON does not read.
- A node skipped while nothing else runs decides the nodes after it: the
  run no longer stops with «it could not start».

## [2.88.0] — 2026-10-13 — "documents from IN"

Two node types for the pipelines: a markdown document of a project's IN
folder becomes a note with its images, and a vision model describes those
images in image notes, the document left as it was. Pull the image and
restart; nothing to migrate. Where the pipelines are off, nothing changes.

### Added
- **`in.import`** — a `.md` of the IN folder becomes a note of the
  project, its tree under `base` kept under `dest`. The files it links are
  stored as attachments (named by their content, so a file linked twice is
  stored once) and its links point at them, as a package import does; a
  link to another `.md` becomes a wikilink to the note it becomes. The rest
  of the text and the frontmatter stay as written, with `pipeline`,
  `pipeline_run` and `in_file` (the file's path in the IN folder) added.
  Each image gets an **image note** (`type: image`) in `<note>_img/`, with
  `media`, `article` (the document, which lists its images among its
  backlinks), `position`, `occurrences`, `inline`, `section`,
  `alt_original`, `width` and `height`. Imported again, an image note keeps
  its description and any key added to it; the note of an image no longer
  there goes to the trash. `list_images: false` keeps only their count in
  the output, for an `each` over many files.
- **`llm.describe_media`** — asks a vision model about each image note of
  a note still without a description, with the document's title, the
  headings the image is under and the text around it (or the sentence of
  an image inside one), and writes the answer's label as the note's title
  and its description as the body, the text the search finds. Each note is
  written as soon as it is described, so a step cut short, or run again,
  goes on where it stopped; `concurrency` makes up to 8 calls at once; an
  image over `max_pixels` (2 megapixels by default) goes to the model
  scaled down, the attachment kept whole, so that a 4K screenshot fits the
  4096 tokens of context Ollama gives a model by default. An image that
  fails three tries gets `describe_error`; the step fails when most fail
  or the run's `max_llm_tokens` would be passed.
- An image note has no title until it is described: thousands of them do
  not outrank their document in a search.

## [2.87.0] — 2026-10-13 — "graph views"

Views of the graph saved in notes, and graphs that plugins offer, such as
the map of an archive of vectors. Pull the image and restart, nothing to
migrate.

### Added
- **Saved views of the graph** — a ```` ```graph ```` block saves a view:
  its `source` (`links`, the vault's wikilinks, or `<plugin>/<graph>`),
  the links' filters (`project`, `tag`, `focus`, `depth`, `min_degree`,
  `limit`) or a plugin graph's arguments (`with`), `color` and `mode`
  (`2d` or `3d`). The web UI draws it in the note, with «Open in the
  Graph» and «Code»; a note `type: graph` is a saved view. A write says
  what does not read in a block, and the lint lists it (`graph-invalid`).
  See [docs/vault/graphs.md](docs/vault/graphs.md).
- **Graphs of the plugins** — a plugin's manifest may list `graphs`, which
  gosidian reads with the tool `gosidian_graph`, with the project in the
  call's `_meta`, in the projects where the plugin is exposed
  (`gosidian plugin expose`). `GET /api/v1/graph?source=<plugin>/<graph>`
  serves them, checked (at most 5000 nodes and 50,000 edges, links only to
  notes the viewer reads) and kept for 15 minutes; `GET
  /api/v1/graph/sources` lists a project's sources. See
  [docs/plugins.md](docs/plugins.md#graphs).
  [gosidian-database](https://github.com/daniele-chiappa/gosidian-plugins/tree/main/database)
  0.2.0 offers two: a sample of an archive's chunks, each linked to its
  nearest neighbours, and its documents.
- **The Graph window** chooses the source among the links and the graphs
  of the plugins exposed in the project, shows a graph's arguments from its
  schema, «Compute again», the text of the node clicked, and «Save as a
  note», which writes the view on screen as a note.

### Changed
- `gosidian plugin show` and `accept` list a manifest's graphs.

## [2.86.0] — 2026-10-13 — "plugin tools"

A plugin may offer tools to the agents: gosidian's MCP server lists them
as its own, in the projects where you expose the plugin, and forwards
each call to it. Pull the image and restart, nothing to migrate.

### Added
- **Tools of the plugins** — a plugin's manifest may list `tools`, each
  with an `access` (`read` or `write`) and its input schema. Once you have
  accepted the manifest and exposed the plugin in a project
  (`gosidian plugin expose <plugin> <project>`, and `unexpose`), the MCP
  server lists them as `<plugin>_<tool>` to the tokens of that project. A
  `write` tool shows only to tokens that may write there, and the `core`
  tool profile sees them too. A call goes to the plugin with the agent's
  arguments and, in its `_meta`, `gosidian/project`, `gosidian/caller` and
  `gosidian/access`. The result comes back as the plugin gave it, up to
  1 MiB, and the call is in the audit log as `plugin_call`.
  `memory_pipelines` and `gosidian plugin list` show each plugin's tools
  and where they are exposed. See [docs/plugins.md](docs/plugins.md#tools).
  The first plugin to use them is
  [gosidian-database](https://github.com/daniele-chiappa/gosidian-plugins/tree/main/database),
  an archive of vectors on PostgreSQL with pgvector, Qdrant or SQLite.
- **The project in a plugin node's call** — the `_meta` of every node's
  call carries `gosidian/project` and `gosidian/run`, so a plugin that
  keeps data for several projects keeps them apart.

### Changed
- **A plugin may not be named `memory`**: its tools would be `memory_*`,
  gosidian's own.

## [2.85.0] — 2026-10-12 — "plugin file lists"

A plugin node may get a whole batch of files at once, and a plugin that
calls language models learns the run's token budget. Pull the image and
restart, nothing to migrate.

### Added
- **A list of files for a plugin node** — a setting a plugin lists in
  `files` may name several files when the plugin takes them by reference
  (`file_refs`): vault paths, or entries with a `path`, as `in.list` and an
  `in` trigger give them (`files: "{{ trigger.files }}"`), from 1 to 100.
  The plugin gets a list of references. A plugin that takes its files in
  base64 still gets one. See [docs/plugins.md](docs/plugins.md).
- **The run's token budget for plugins** — when `[pipelines]
  max_llm_tokens` caps a run, a plugin node's call carries the tokens the
  run may still use in its `_meta` (`gosidian/llm_tokens_left`). A plugin
  that calls language models, an agent say, can stay within it; the
  `usage.total_tokens` it reports counts in the run, as `llm.chat`'s does.

### Changed
- **The plugins are public** — `docs/plugins.md` links the
  [gosidian-plugins](https://github.com/daniele-chiappa/gosidian-plugins)
  repository and the images of its plugins on GHCR: `gosidian-docling`,
  `gosidian-storage`, and `gosidian-pi`, an agent of
  [pi](https://pi.dev) as a node of the pipelines.

## [2.84.0] — 2026-10-12 — "unsized files"

A source of the IN folder may list a file whose size it knows only once
the file is read, as a native Google document a plugin exports. Pull the
image and restart, nothing to migrate.

### Added
- **Files of a source without a size** — a plugin's source may list a file
  with `size: -1` when it knows the size only once the file is read (a
  native Google Docs, Sheets or Slides file, which has no bytes until it
  is exported). gosidian asks the file's URL, and the size it comes with,
  at the first read, and reads it whole and in ranges as any other file.
  Such a file counts no bytes in the IN folder, and the IN window shows no
  size (—). See [docs/in.md](docs/in.md) and
  [docs/plugins.md](docs/plugins.md).

## [2.83.0] — 2026-10-12 — "linked pictures"

A converted document's pictures come linked, a pipeline that only reads
the IN folder leaves its files alone, and two fixes of the IN folder.
Pull the image and restart, nothing to migrate.

### Added
- **Links to a plugin's files, ready** — in the output of a plugin's node,
  a markdown link to one of the files the plugin gave back by name
  (`![](fig-1.png)`, also with a title or in `<…>`) is written as gosidian
  links an attachment (`![](/vault-files/<path>)`). A note made of a
  converted document shows its pictures with no step of the pipeline to
  rewrite the links. See [docs/plugins.md](docs/plugins.md).
- **`take: false` on the `in` trigger** — a pipeline that reads the files
  of the IN folder only (a summary of each batch, a count, a notice) does
  not take them: it marks them neither working nor done, from its trigger
  or by hand, and leaves their status to the pipeline that works on them.
  See [docs/in.md](docs/in.md).

### Fixed
- **A move where the file is** — `in.move` to the folder a file is in
  (`done/` for a file of `done/`, of a source too) leaves it there; it
  failed with «is there already».
- **A project deleted forgets its IN folder** — its state in `in.db` and
  the sources bound to it go with the project; a later project of the name
  found the old state and the old bindings.

## [2.82.0] — 2026-10-12 — "IN sources"

The IN folder of a project can show a remote store, through a plugin
that reads it: its files are taken by the pipelines like the files on the
disk, and their bytes stay in the store. Pull the image and restart,
nothing to migrate: `in.db` gains a column and a table at start, and
nothing changes until the owner binds a source.

### Added
- **Sources in a plugin's manifest** — a plugin may list `sources`, the
  remote stores it reads (a Nextcloud folder, an S3 bucket, a Drive
  folder), set up in the plugin with their credentials, which never leave
  it; `permissions.source_hosts` names the hosts its files' URLs may point
  at. Four tools serve them: `gosidian_source_list`, `gosidian_source_changes`
  (optional, from a cursor), `gosidian_source_open` (a URL to read a file
  from, ranges too) and `gosidian_source_move` (optional). A manifest
  without sources keeps its sha. See [docs/plugins.md](docs/plugins.md#sources).
- **Binding a source to an IN folder** — `gosidian plugin bind <plugin>
  <source> <project> [--as <folder>] [--write] [--every 1m]`, and
  `gosidian plugin unbind`; `gosidian plugin list` shows the bindings. The
  source shows as `IN/<folder>/`: its files are in `in.db` with their
  etag (and their SHA-256 when the source gives one), in batches by their
  first folder, taken by the `in` pipelines and `in.list`, and handed to
  the plugins by reference. See [docs/in.md](docs/in.md#sources).
- **Checks of a source** — every minute (at least 20 seconds): its changes
  from the cursor of the last check when it gives them, else its list in
  full, and in full once an hour all the same. `POST
  /api/v1/in/<project>/scan` and **Check now** in the IN window check at
  once.
- **The IN window and the sources** — at the root, the sources bound with
  their state, the time of their last check and their error; a cloud on
  their folders; inside one, what its files allow. The Runs window lists
  the sources of each plugin, and `GET /api/v1/plugins` returns them.

### Changed
- **A source's bytes are read where they are** — a file of a source is
  read from the URL its plugin gives, a range at a time, streamed with
  nothing on the server's disk, for a node, a download from `/vault-files/`
  or a plugin that fetches it by reference: the plugin still calls the
  server only. The URL must be http(s), without credentials, on the
  plugin's host or a declared one; no redirect is followed.
- **What a source's file allows** — statuses, as any file. It is never
  deleted from gosidian and never leaves its source; with `--write` it
  moves inside it, and a target outside the source is read inside it
  (`done/` is the source's `done/`), so a pipeline moves the disk's files
  and a source's alike.
- **Batches close under the project's lock** — the scan of the disk and
  the check of a source both close batches; neither closes one while a
  file is joining it.

## [2.81.0] — 2026-10-11 — "IN folder"

A project can hold files to work on, under their own names and in their
own tree, and the pipelines take them in. Pull the image and restart,
nothing to migrate: a new file of the state dir, `in.db`, is made at
start, and nothing changes for a project that does not turn the folder on.

### Added
- **The IN folder** — a project with `use_in` (the **IN** chip of the
  Projects window; turning `use_pipelines` on turns it on too, and it stays)
  has `<project>/IN/`: files of any kind, under their own names, in
  folders. Nothing in it is a note, a `.md` included: the scan, the search,
  the graph, the note count and the zips of the vault and of the project
  leave it out, and the note and attachment operations refuse its paths;
  links and hidden entries are not there. A folder named `IN` that already
  holds notes keeps the flag off, as they would leave the index. See
  [docs/in.md](docs/in.md).
- **Arrivals and batches** — files arrive on the server's disk (rsync, a
  sync client, a volume mounted at the folder). A scan every 20 seconds
  keeps their state in `<state-dir>/in.db`: size, SHA-256, status (new,
  working, done, error, ignored) and the run that took them. Files that
  arrive together in a first-level folder form a batch, which closes after
  60 seconds without a change, or at once when a `.done` marker appears.
- **Out of git by default** — the managed `.gitignore` leaves each IN
  folder out; `track_in_git` (the **IN git** chip, asked first) puts it in
  the vault's history, but its files over 50 MiB.
- **The IN window** — the tree shows the IN folder as one row, with its
  new files and its files; a click opens a window that lists it a folder
  at a time, with each file's size, date, status and run, and searches
  under a folder. Who writes in the project moves the files chosen, sets
  them aside or back as new, deletes them into the trash, downloads a file
  or a folder as a zip, and starts a pipeline on them, the way its trigger
  would (a run per file for a pipeline that runs per file; the files its
  trigger does not take are skipped, and the window says why). It follows
  the folder live; the address keeps it.
- **The `in` trigger, `in.list` and `in.move`** — `trigger: {on: in}`
  starts a pipeline when a batch closes: one run per file (`trigger.file`,
  `name`, `stem`, `ext`, `dir`, `size`, `sha256`), keyed by path and
  content, or, with `batch: true`, one run per batch (`trigger.batch`,
  `count`, `bytes`, `files`). `folder`, `kinds` and `match` (a glob on the
  name) choose the files. Each file a run takes is marked working, then
  done or error as the run ends. `in.list` pages through the IN folder
  (folder, recursive, match, kinds, status, batch); `in.move` moves a file
  or a folder inside it and sets its status. The pipeline editor has the
  trigger and the nodes ([plancia-diagrams](https://github.com/daniele-chiappa/plancia/tree/main/diagrams) 0.5.0).
- **Files by reference for the plugins** — a plugin node whose manifest
  says `file_refs` gets, for each file it names, its name, type, size,
  SHA-256 and a URL, `/api/v1/run-files/<ticket>`, to fetch it from: a file
  of any size, an attachment or a file of the IN folder. The ticket is
  bound to the run and to the file, lasts the step timeout, and goes when
  the run ends; ranges and retries work. `files_url`, per plugin or in
  `[pipelines]` (`GOSIDIAN_PIPELINES_FILES_URL`), is the address the
  plugins reach the server at, `http://gosidian:8080` on a compose
  network. `llm.describe` and the plugins without `file_refs` read the
  IN folder's files too, 20 MiB at most.
- **The API** — `GET /api/v1/in/<project>` (counts, subfolders, a page of
  files, filters) and `POST /api/v1/in/<project>/move`, `/status`,
  `/delete` and `/run`; `/vault-files/` serves the IN folder's files, inert,
  with ranges. The project API takes `use_in` and `track_in_git`.

### Fixed
- **`/vault-files/` followed a symbolic link** under an `attachments/`
  folder, and could serve a file from outside the vault to an account that
  sees the project. Attachments now open with no link along the way.

## [2.80.0] — 2026-10-11 — "pipeline editor"

Pipeline notes are drawn in the web UI and edited on their drawing, and
their runs show on it, live. Pull the image and restart, nothing to
migrate.

### Added
- **Pipelines drawn** — a pipeline note's ```` ```pipeline ```` block is drawn
  where it stands, by
  [plancia-diagrams](https://github.com/daniele-chiappa/plancia/tree/main/diagrams) 0.4.0:
  the trigger, the nodes with their types and what each waits for, with
  **Code** for the YAML as written.
- **The pipeline window** — **Edit**, on the drawing or beside a pipeline
  in the Runs window, opens the pipeline in an editor; the window's
  address keeps the note, so a reload opens it again. It works with the
  pipelines off too, with the base node types only.
  - **Add a node** lists the node types, the base ones and those of each
    accepted plugin; a line dragged from a node's dot onto another makes
    the second wait for the first, from the trigger the node starts with
    the run (`after: []`). The first drag fixes the places of the nodes in
    `layout:`, which the server ignores; **Lay out again** takes it away.
  - A panel sets the selected node's id (`after`, the `{{ }}` and
    `layout:` follow a rename), its type and its settings, as a form made
    from the type's JSON Schema, then `when`, `unless`, `each`, `retry`,
    `timeout` and `on_error`; the trigger's panel sets its kind and
    fields. A text offers, as you type `{{`, what the node may read: the
    trigger's fields, the run's, and the outputs of the nodes before it.
  - A YAML tab edits the text. Every change is checked by the server as it
    is typed, and its problem shown.
  - **Save** (Ctrl+S) writes the block in place: the rest of the note, the
    comments and the order of the fields stay as written. A note changed
    meanwhile gets a banner: reload it, or put the pipeline into the new
    version.
- **Runs on the drawing** — where the pipelines run, the window lists the
  pipeline's runs and draws the last one, or one chosen, on its nodes:
  each with its state and attempts, the selected one with its output,
  error and times, live while the run goes. **Start** runs the saved
  pipeline with a JSON input, **Resume** hands its data to a run that
  waits, **Cancel** stops one. The Runs window draws the run it opens.
- **`GET /api/v1/pipeline-nodes`** — the node types with the JSON Schemas
  of their settings and output: the base ones, and with the pipelines on
  the nodes of the accepted plugins, whose output carries the files the
  server stores for them.
- **`POST /api/v1/pipeline-check`** — `{source}` → `{ok, problem}`: the
  server's reading of a block that is not saved yet. Both routes answer
  every signed-in account, with the pipelines off too.

### Changed
- **plancia 0.3.3** — in tabs mode, the events of a window's content
  (closing it, its title, its unsaved state) now go to the window that
  sent them, not to the window in front: a form that creates a note,
  opens it and closes itself no longer closes the new note instead.

## [2.79.0] — 2026-10-11 — "diagram forms and conversions"

Every kind of diagram is drawn and edited in the web UI, and diagrams
convert to and from Mermaid and Obsidian canvases. Pull the image and
restart, nothing to migrate.

### Added
- **Venn, matrix and Gantt drawn** — with
  [plancia-diagrams](https://github.com/daniele-chiappa/plancia/tree/main/diagrams) 0.3.0
  a Venn and a Gantt chart are drawn by Mermaid in the theme's colours,
  light or dark, and a matrix by the package itself: the quadrants with
  their axes and points, or the grid as a table.
- **Forms for them** — the diagram window edits a Venn's sets and shared
  parts; a matrix's axes, quadrants and points, a point also dragged on
  the drawing, and a grid as a table of rows, columns and cells; a Gantt's
  sections and tasks, a task starting on a date or after another and
  lasting days or until its last day, with its status and link. Each form
  sits beside the drawing, or under it in a narrow window.
- **Export** — in the head of a diagram and in its window: the drawing as
  SVG, the diagram as Mermaid (`.mmd`), a flow as an Obsidian canvas
  (`.canvas`).
- **Import** — in the editor, a pasted Mermaid (a flowchart, a mind map, a
  Gantt, a quadrant chart, read by Mermaid's own parser) or the JSON of an
  Obsidian canvas takes the place of the diagram, and what the conversion
  left out is listed.
- **Convert to a diagram** — on a top-level ```` ```mermaid ```` block of a
  note, for who may change it: the block becomes a ```` ```diagram ```` block
  in its place. On an Obsidian canvas: a note `type: diagram` beside it
  holds a flow of its cards, at their places; the canvas stays as it is.
- **A Mermaid twin for Obsidian** — a box in the diagram window keeps a
  ```` ```mermaid ```` block under the diagram, which Obsidian draws. It is
  written again at every save, marked with the hash of the YAML it was
  made from, and the web UI does not show it.
- **Ready templates** — the **+** of a folder offers ten diagrams to start
  from: a process with a decision, an architecture, an organisation chart,
  a brainstorm, the 6M fishbone, three sets, the Eisenhower matrix, impact
  and effort, SWOT, a project in phases.
- **`diagram-twin-stale`** — a lint rule and a write notice for a Mermaid
  twin made from an earlier version of its diagram (as an agent leaves it
  when it changes the diagram through MCP), or with no diagram above it.
  `memory_get` says each diagram's `twin` state, and the bootstrap tells
  agents to change the diagram, not the twin.

### Changed
- A Gantt task's `end` is its last day, included, as the docs now say.

### Fixed
- With one window on screen (the tabs layout), **Create** in the new-note
  window, and **Create it here** of a missing note, could close the new
  window instead of their own.

## [2.78.1] — 2026-10-11 — "diagram editor"

The diagrams of the notes are edited in the web UI. Pull the image and
restart, nothing to migrate. Version 2.78.0 was not released: three new
tests that counted on time held its build.

### Added
- **The diagram editor** — **Edit**, in the head of a drawn diagram (for
  who may change the note), opens the diagram window beside the note, on
  the diagram's block in the note it is written in (a diagram embedded
  with `![[…]]` opens in its own note). The window's address keeps the
  note and the block, so a reload opens it again. Drawn and edited by
  [plancia-diagrams](https://github.com/daniele-chiappa/plancia/tree/main/diagrams) 0.2.0:
  - a **flow** on its drawing: drag a node (the first drag fixes every
    node where it is, in `layout`), add one, join two by dragging from a
    node's dot onto the other, delete what is selected; a panel for a
    node's label, shape, class, link (with the notes found as you type)
    and group, and an edge's label and line; groups; **Lay out again**;
  - a **tree**, a **mind map** or a **fishbone** as indented lines beside
    their drawing: Enter, Tab and Shift+Tab, Alt+↑ and Alt+↓, drag;
  - a **YAML** tab for every kind (a Venn, a matrix and a Gantt chart are
    edited there for now), with the problems listed line by line;
  - undo and redo.
- **Only what changes** — the editor changes only what it edits in the
  YAML: comments, short forms and the order of the fields stay as written,
  what it adds is in the full form.
- **Saving** — **Save** (Ctrl+S) writes the block in place of the old one,
  and nothing else of the note, with the note's etag. A note changed since
  the window opened gets a banner: reload, or put the diagram in the new
  version of the note, whose other changes stay.
- **A new diagram** — the **+** of a folder in the tree has the kind
  **Diagram**: a note `type: diagram` from a small template of the kind
  chosen, opened in the editor.

### Changed
- An edge between nodes placed by hand curves from side to side instead
  of a straight line, and two edges between the same nodes bend apart.

## [2.77.1] — 2026-10-11 — "diagrams drawn"

The diagrams of the notes are drawn in the web UI. Pull the image and
restart, nothing to migrate. A ```` ```diagram ```` block, and the block
of a note `type: diagram` embedded with `![[…]]`, shows as a drawing
instead of its YAML; the drawing code loads only in a note that has a
diagram, so the web UI's first load stays the same size. Version 2.77.0
was not released: a flaky test held its build.

### Added
- **Diagrams drawn** — by [plancia-diagrams](https://github.com/daniele-chiappa/plancia/tree/main/diagrams)
  0.1.0, a package of the plancia repository: a flow and a tree with Vue
  Flow and dagre (shapes, classes, groups, edge styles and labels, the
  positions of `layout`, x and y being the top left corner in pixels), a
  mind map and a fishbone with Mermaid. A Venn, a matrix and a Gantt chart
  show their text until they are drawn too. A block at the top level of a
  note is drawn; one inside a list or a quote stays its code.
- **In a diagram** — a node with a `[[link]]` opens its note, at the
  heading the link names, and a web address opens in a tab; **Code** shows
  the YAML as written, **Export SVG** saves the drawing in the theme's
  colours; zoom buttons for a flow or a tree, whose drawing pans by
  dragging. What is wrong in a block is listed above the drawing, line by
  line. The colours follow the theme, light or dark.
- **`diagram_links`** — `POST /api/v1/preview` returns the `[[links]]` of
  a note's diagrams, embeds included, resolved as the note's other links
  are.
- **One format, two readers** — `docs/diagrams/examples/expected.json`
  holds what the server's reader makes of every example (its problems, on
  their lines, and its text); the web UI's tests run plancia-diagrams'
  reader on the same examples against it.

### Changed
- The build leaves out the kinds of Mermaid that no diagram uses, so the
  binary, which embeds the web UI, carries only what it draws.
- KaTeX, which Mermaid brings, is held at 0.18 (Mermaid asks for a 0.16
  with a published advisory; no diagram label reaches it).

### Fixed
- A data race in a test of the pipeline plugins (the test's own in-memory
  host, read without its lock).

## [2.76.0] — 2026-10-10 — "diagrams"

Diagrams in the notes, first as a format: a block of YAML that describes
a flow, a tree, a mind map, a fishbone, a Venn, a matrix or a Gantt chart,
which an agent writes and reads as text and the server checks. Pull the
image and restart, nothing to migrate: the first start re-indexes the
vault, since the links of a diagram's nodes are now links of the note
(seconds for a vault of a few thousand notes). The drawing and the editor
of the web UI come in the next releases; until then a diagram shows as
its YAML. The format, its kinds and examples are in `docs/diagrams.md`.

### Added
- **The diagram format** — a ```` ```diagram ```` block in any note, or
  a note `type: diagram` holding one that other notes embed with
  `![[…]]`: `diagram: 1`, a `kind` (`flow`, `tree`, `mindmap`,
  `fishbone`, `venn`, `matrix`, `gantt`), its content (nodes and edges
  with shapes, classes and groups; branches; sets and the areas they
  share; quadrants or a grid of cells; tasks with dates, lengths,
  dependencies and milestones) and an optional `layout` of positions by
  id, for an editor. Short forms are accepted: an edge as
  `"from -> to: label"`, a leaf as a text, a branch as
  `{Label: [children]}`.
- **Checks** — a write through the MCP tools that saves a block that does
  not read gets a notice with the problems on the note's own lines, and
  the note is saved as written; the lint rule `diagram-invalid` reports
  the same, and a note `type: diagram` without exactly one block.
- **Links** — a node, a branch, a set, an item or a task can carry
  `link: "[[note]]"` (or a web address): the note it names shows a
  backlink.
- **For agents** — `memory_get` adds `diagrams` for a note that has some:
  each one's kind, title, line, the diagram said in words and its
  problems; `memory_bootstrap` gives the format with an example in
  `capabilities.diagrams`.
- **Examples** — `docs/diagrams/examples/` holds valid examples of every
  kind and broken ones, each naming its problem: the format's contract,
  which the server's tests read.

## [2.75.0] — 2026-10-10 — "pipeline plugins"

Plugins for the pipelines: an MCP server running beside gosidian adds
node types to the pipelines, once the owner has accepted what it asks
for. Pull the image and restart, nothing to migrate. Like the pipelines,
plugins do nothing unless `[pipelines] enabled` is on and a plugin is
registered; with them off nothing changes. The contract for whoever
writes a plugin, and how to register and accept one, are in
`docs/plugins.md`.

### Added
- **Plugins** — a plugin is an MCP server reached over Streamable HTTP,
  registered in `[[pipelines.plugins]]` (`name`, `url`, `token_secret`,
  `timeout`) or `GOSIDIAN_PIPELINES_PLUGINS` (`name=url,…`, without a
  token). It serves its manifest through a tool `gosidian_manifest`: its
  nodes, the MCP tool behind each, the settings that name files, the
  permissions it asks for. Its nodes, `<plugin>.<node>`, run once the
  owner accepted that manifest: `gosidian plugin show <name>` prints it
  with its sha, `gosidian plugin accept <name> <sha>` accepts it
  (`<state-dir>/plugins.json`), `list` and `forget` complete the set.
  The manifest is read again at every call: a plugin that serves another
  one (a new version, other permissions) stops running until it is
  accepted again.
- **What a plugin sees and gives back** — a setting the manifest lists
  in `files` names an attachment of the pipeline's project; the plugin
  gets its content (`{name, mime, data}`), nothing else of the vault. The
  files it gives back (embedded resources, images) are stored as
  attachments of the project, as the pipeline, listed in the node's
  output `files` (`name`, `path`, `mime`, `markdown`), and start no
  ingest pipeline. Its bearer token is a sealed secret; redirects are not
  followed.
- **Where plugins show** — the server checks its plugins once a minute.
  `GET /api/v1/plugins` (signed-in accounts, while the pipelines are on),
  the Runs window and `memory_pipelines` list each one's status (`ok`,
  `unaccepted`, `changed`, `down`) and node types; only the owner sees
  their addresses and errors, which name hosts of the network. The lint
  rule `pipeline-invalid` says why a plugin's node is missing (not
  registered, manifest not accepted, no such node).
- **A first plugin**, `gosidian-docling`, converts PDF, DOCX, XLSX, PPTX,
  HTML and images to markdown with docling on the CPU, its pictures given
  back as files; `docs/plugins.md` shows a pipeline that turns each
  arriving document into a note, its pictures described by a vision
  model. It will be published in a repository of its own.

### Changed
- **A `starlark` node's code is a script** — loops and `if` at the top
  level, a name set again (`md = md.replace(…)` in a `for`), `while` and
  `set` are allowed, where the code had to wrap them in a function. The
  step cap bounds them the same. The docs now say that a starlark node's
  output is the value of `output` itself (`{{ node }}`).

## [2.74.0] — 2026-10-10 — "pipelines"

Pipelines: a note can tell the server what to do with a file that arrives
in a project, at a time of the day or week, or when a person, an agent or
a service starts it. Pull the image and restart, nothing to migrate.
Pipelines are off unless `[pipelines] enabled`
(`GOSIDIAN_PIPELINES_ENABLED=true`), and even then they run only in the
projects with the new `use_pipelines` flag. With them off nothing else
changes: the two new MCP tools answer that pipelines are off, and the new
REST routes answer 404. The format, the nodes and a worked example are in
`docs/pipelines.md`.

### Added
- **Pipeline notes** — a note `type: pipeline` holds a
  ```` ```pipeline ```` block of YAML: a trigger and the nodes to run. The
  trigger is `manual` (the web UI, an MCP tool or the REST API),
  `external` (a service holding a run token), `ingest` (every file stored
  as an attachment of the project, once per file) or `schedule`
  (`every: "day 18:30"`, `"monday 09:00"`, in `[pipelines] timezone`; a
  slot missed by more than 10 minutes is not run late).
- **Base nodes** — `note.read` and `note.write` (notes of the pipeline's
  project), `llm.chat` and `llm.describe` (a text or an image through any
  OpenAI-compatible API: Ollama, vLLM, OpenRouter…), `http.request`
  (only addresses in `http_allowlist`), `starlark` (a sandboxed script)
  and `wait.call`, which waits for an answer from outside, POSTed to
  `{{ run.resume_url }}`: an asynchronous job, a person's approval. Nodes
  run in order or in parallel (`after`), with `when` and `unless`, `each`
  over a list, `retry` with a doubling wait (a service's `Retry-After` is
  honoured), `timeout` and `on_error`. A node reads the others' output as
  `{{ node.field }}`.
- **Durable runs** — runs and their steps live in `<state-dir>/jobs.db`.
  A step cut by a restart runs again at the next start, a waiting run
  survives restarts, and the same idempotency key starts a run once. Runs
  are kept for `retention` after they end; `max_llm_tokens` caps the
  tokens one run may spend.
- **Provenance and audit** — every note a pipeline writes goes through the
  same write path as the tools, is audited with source `pipeline`, and its
  frontmatter names the pipeline, the run and the file it comes from. A
  note beside the pipeline, `<pipeline>-runs.md`, keeps one line a day of
  its runs.
- **MCP tools** — `memory_pipelines` lists a project's pipelines (trigger,
  nodes, problems, last run), a pipeline's runs and a run's steps;
  `memory_pipeline_run` starts (optionally waiting up to 60 seconds for the
  end), resumes and cancels a run. 63 tools in all. `memory_bootstrap`
  says whether pipelines run in the project.
- **REST API** — `GET /api/v1/pipelines`, `POST
  /api/v1/pipelines/{path}/runs` (202 for a new run, 200 for a known
  idempotency key), `GET /api/v1/runs`, `GET /api/v1/runs/{id}`, `POST
  /api/v1/runs/{id}/resume` and `/cancel`, in the OpenAPI spec under the
  tag `pipelines`. A run token (`gosidian pipeline token create --pipeline
  <path> --name <service>`) starts one pipeline and nothing else; a
  `callback_url` in the allowlist receives the run's summary when it ends.
- **Runs window** in the web UI (in the menu when the server runs
  pipelines): a project's pipelines with their problems and last run, the
  runs, updated live, and each run's steps with their output; start,
  resume and cancel from there. The Projects window gains a `pipelines`
  flag.
- **Encrypted secrets** — the API keys and headers the nodes send are
  sealed with AES-GCM under `GOSIDIAN_SECRETS_KEY` in
  `<state-dir>/secrets.json` (`gosidian secret set <name>` reads the value
  from standard input; `list`, `delete`) and named in a pipeline, never
  written in it: their values appear in no note, run or audit entry.
- **Lint rule `pipeline-invalid`** (warning) — a pipeline the server would
  refuse to run, with the reason.
- **Configuration** — `[pipelines]` with `enabled`, `workers`,
  `step_timeout`, `retention`, `max_wait`, `max_llm_tokens`,
  `http_allowlist`, `public_url`, `timezone` and `[[pipelines.llm]]`
  providers, and the matching `GOSIDIAN_PIPELINES_*` variables
  (`docs/configuration.md`).

### Changed
- `npm run dev` proxies the API to `GOSIDIAN_API`, by default
  `http://127.0.0.1:8084`, where the address was fixed.

## [2.73.0] — 2026-10-09 — "web UI details"

The low findings of a graphic review of the web UI: hierarchy, control
sizes, capitals, icons and dialogs. Pull the image and restart, nothing to
migrate; the API is unchanged. Confirmations now open in gosidian's own
dialog instead of the browser's, and the design rules behind these changes
are written in `web/design.md`.

### Changed
- **Confirmations in gosidian's own dialog** — deleting a note, a folder,
  a project or a team, revoking a token, a session or an invite, disabling
  an account, renaming a project and the tree menu's error notice used the
  browser's `confirm()`, `prompt()` and `alert()`, which followed neither
  the theme nor the language of the buttons (16 places). They open in a
  themed dialog in the user's language, with the focus kept inside: Enter
  confirms, Esc cancels, and a destructive action has a red confirm button.
  Closing a window with unsaved changes still asks with the browser's
  dialog.
- **Headings are not repeated** — a view no longer repeats its window's
  title in a heading (search, query, trash, tags, settings, admin,
  projects, history, new note, access): the heading stays for screen
  readers. A note's header holds its toolbar, where it named the note a
  second time. Window titles are translated and carry no symbol: "History
  · …", "Links · …", "Graph · …", "Access · …".
- **Two control heights** — inputs, selects and buttons are 32 px high in
  a form and 28 px in a toolbar, a banner or a list row, where they went
  from 28 to 44 px by view.
- **Weight instead of capitals** — section titles, the legends of
  Settings, the properties panel and table heads use normal case with
  weight. The command palette names an entry's kind, translated, only when
  the list mixes kinds.
- **Projects** opens with one line on visibility; the flags are explained
  in a "What the flags do" legend, closed at first, and in each chip's
  tooltip, where twelve lines of help came before the list.
- **The properties panel** names a field in words (`open_plans` reads
  "Open plans", the key in the tooltip) and keeps a label on the first line
  of a value that wraps.
- **A large canvas opens at a readable scale** — no less than half size,
  from its top left corner, where it was shrunk until the cards could not
  be read. The fit button still shows it whole.
- **The system font stays**, a choice now recorded in `web/design.md`.

### Fixed
- Icons are all Lucide: the Unicode glyphs and emoji (the tree's arrows
  and dots, ×, ✓, ●, ⟳, the eye and the die of the account forms) are gone.
  A closed folder inside an open one no longer shows its chevron turned.
- The shortcut hint reads Ctrl+K outside Apple systems, where it showed ⌘K
  to everyone; the palette's note counts are translated.
- A search hit's excerpt drops the markdown marks: asterisks, heading
  marks, list dashes, link targets.
- Cancel in New note looks like a button; the View/Edit toggle shows only
  where the note can be edited, where a canvas, a base or a reader saw a
  lone View button.
- In Admin → Teams the Add button of a grant no longer runs out of the
  team's card.

### Accessibility
- The flag chips of Projects say whether they are on (`aria-pressed`); the
  in-progress dot of the tree has a name for screen readers.
- A disabled control shows the `not-allowed` cursor, besides its opacity.
- With `prefers-reduced-motion`, transitions and animations end at once.

## [2.72.3] — 2026-10-09 — "web UI polish"

The low findings of the same code review on the web UI side: notes the
editor cannot take, the sign-in, the lists of Settings and Admin, the
command palette, the graph's pickers and the sidebar. Pull the image and
restart, nothing to migrate; the API is unchanged. A note larger than
1 MiB, written by git or an import, now opens read-only in the web UI
instead of failing to open.

### Fixed
- **Notes and the editor**:
  - a note larger than the 1 MiB the web UI can send back opens
    read-only, with a line that says why and Edit disabled: a markdown
    note as its text, without a preview, an HTML note in its frame. Its
    preview failed, and the whole note with it. Edit it with an editor or
    through git;
  - a preview that fails on any other note leaves the note open, with the
    reason where the preview would be, and its editor still works; a
    draft over 1 MiB is refused before it is sent;
  - the window title of an HTML note leaves out `.html` wherever the
    window opens from;
  - a property panel, the row views and a CSV table show the reply to the
    last request only, where a slow reply could land over a newer one.
- **Sign-in and Settings**:
  - the requests that fail together when a session ends send the browser
    to the sign-in once, with the address it was on: the next ones wrapped
    the sign-in's own address, and the deep link was lost after signing in;
  - the sign-in shows the two-factor field, optional, when the server's
    configuration cannot be read: hidden, an account with two factors
    could not sign in;
  - a toggle of Settings that the server refuses shows the saved value
    again, not the one tried;
  - creating an MCP token or an invite takes one click at a time: a second
    click before the reply minted a second token, and the secret of the
    first, shown once, was lost.
- **Lists, Tags and Admin**:
  - the lists of Admin (accounts, tokens, sessions, invites), the tokens of
    Settings and the Projects list stay in place while they reload after
    an action, where they went down and back up and took focus and scroll
    with them; an action's error shows above the list instead of in its
    place;
  - Admin → Teams changes the team it acted on, where every action read
    the teams, the accounts and the projects again; a rename refused keeps
    its form and what was typed;
  - in Tags, an error on a tag's notes no longer takes the place of the
    list for good; both errors have a Try again, and a tag picked later
    wins over a reply that lands late.
- **Palette, graph and sidebar**:
  - the command palette (Ctrl+K) shows the list it has and reads it again
    at each opening, keeping the entry the keyboard is on: it was read
    once, and a note created later never showed until a reload;
  - the pickers of the graph (project, tag, focus) work as a combobox from
    the keyboard: ↓ and ↑ move through the entries, Home and End go to the
    first and last, Enter picks, Esc and Tab close, and a screen reader
    hears the entry;
  - the sidebar's resize handle captures the pointer: over an HTML note's
    frame or outside the page the drag stayed on after the button was
    released;
  - the images an HTML note inlines are kept in one cache for the tab, up
    to 32 MiB, the least used first out: each window kept its images
    without a limit while it was open.
- **Accessibility**: the conflict banner of a note is announced to screen
  readers as an alert, the "changed elsewhere" one as a status.

## [2.72.2] — 2026-10-09 — "server fixes"

The low findings of the same code review on the server side: accounts
and OAuth, the API, the MCP tools, databases and the index, the vault and
the example deployments. Pull the image and restart, nothing to migrate.
A few behaviours change, each described below: `/healthz` without
credentials no longer shows the vault path, the note count or git sync's
last error; `gosidian mirror sync` writes its index to
`<project>/.gosidian-index.md`; an OAuth issuer with a path stops the
server at start; `cache_size = 0` turns the vault cache off; and the
example compose files run the container read-only, with no capability. The
2.72.1 tag was never released: its build stopped at the formatting
check of a test, and 2.72.2 carries the same code.

### Security
- **`/healthz` keeps its details for the owner** — without credentials
  the probe says only the status, the version, the MCP tool count and
  whether git sync is enabled and healthy. The vault path, the note count
  and git sync's last error (git's stderr may carry the remote's URL)
  need an owner's web session, or an MCP token of the owner or of no
  account that no project list limits. The probe counts the notes
  instead of loading them all.
- **A git remote's credentials stay hidden in Settings** — a remote that
  Go does not read as a URL with credentials (a bad escape, a space, a
  `/`, `?` or `#` in the password) showed them to members.
- **A note outside a token's reach answers the same whether it exists or
  not** — `memory_backlinks`, `memory_outlinks` and `memory_snapshot`,
  given a path without its extension, found the `.html` note there and
  named it.
- **A base or a canvas that is a symbolic link is not read**, nor one in
  a linked folder: it reached files outside the vault, or another
  project's under this one's name, though the file tree never listed it.
- **`memory_delete_project` and `memory_rename_project` refuse a project
  hidden from MCP**, as every other tool does.
- **The test LDAP directories listen on the loopback only** — the compose
  files under `deploy/ldap-test` published their ports on every
  interface, with the admin password written in the file.

### Changed
- **`gosidian mirror sync` writes its index to
  `<project>/.gosidian-index.md`** — at `<project>/_index.md` it took the
  place of a real note with that name, which no sync fetched again. The
  next sync removes an old generated index, or downloads the note it
  covered.
- **An OAuth issuer with a path (`https://host/gosidian`) is refused at
  start**, with a message that says why: gosidian is served at the root
  of its host, and the flow broke halfway.
- **The example compose files harden the container** —
  `docs/examples/docker-compose.image.yml` and `deploy/docker-compose.yml`
  run it with a read-only filesystem, a tmpfs on `/tmp`, no capability
  and no new privileges, and the one in `deploy/` binds the loopback, as
  its comment says. `docs/deployment.md` explains both.

### Fixed
- **Accounts and OAuth**:
  - a client metadata document fetch cut short by the request itself is
    no longer remembered as a failure for a minute (a timeout still is),
    and at the cap of 500 cached documents the one closest to expiry
    makes room, where the whole cache was dropped;
  - a request that carries `X-Forwarded-For` while no trusted proxy is
    set logs it once: behind such a proxy every client shares one
    rate-limit bucket (`[webauth] trusted_proxies`);
  - upgrading from a version before 2.30 with `member_scope` unset no
    longer takes write away from a member that had a read membership on a
    project: that row did nothing then, the member wrote anyway, and it
    now becomes a write grant;
  - the access lookups check `projects.json` at most once a second (every
    write still checks first), an OAuth request no longer takes the token
    store's write lock to stamp its use, and an OAuth grant is saved once;
  - `automations.json` moves with the rest of the state when a state
    directory is set;
  - a change to an account in Admin → Users is checked whole before any
    of it is applied: a wrong role answered 400 after the flags sent with
    it were saved.
- **API and web server**:
  - a canvas answers with an ETag of what it shows, the titles and
    excerpts of its cards included, and a 304 when nothing changed; a
    card links only what opens in the web UI (a note, an HTML note, a
    base, a canvas), and an image card only an image under
    `attachments/`;
  - a file changed on disk outside gosidian refreshes the tree of every
    account that sees its project, where only the owner's reloaded;
  - the `[[` autocompletion with nothing typed yet lists the latest notes
    of the projects the account sees: it came back empty for an account
    whose projects were not among the vault's latest edits. As in the
    search, notes at the root of the vault are not among them for a
    member;
  - the hover excerpt of a wikilink reads the frontmatter as the index
    does: a `----` or `--- text` line no longer cuts the excerpt;
  - the file tree walks the disk once for bases and canvases, where it
    walked it twice at every request.
- **MCP tools**:
  - an ingestion takes one place in the write rate limit: an upload by
    ticket counted at the mint, at the upload and at the write, and a
    refusal at the third lost the bytes with the ticket spent; a CSV or
    an image that becomes an attachment and its note counted twice, and a
    refusal at the second left the attachment behind;
  - `memory_audit_tail` accepts the `ingest_package` action it lists, and
    the `automation` source;
  - the access check of a member's MCP token reads the vault's project
    names instead of counting every project's notes, twice a request;
  - `memory_bootstrap` and `memory_pending_handoffs` read off the disk
    only the handoffs of the status asked, picked by the index, where
    they read every handoff of the vault;
  - a panic during a rename, a move or a package import no longer leaves
    the note's lock taken for good.
- **Automations, databases and views**:
  - the automations read every row of a database, a page at a time, up
    to 10,000 per rule: the 501st row never got a handoff, and nothing
    said so. Past 10,000 the run and the dry run of `memory_automations`
    carry a `warning`, and the server log says it once;
  - an automation no longer hands off again, 400 days later, a row still
    past its date: its state forgot the firing by its age. A row's firing
    now stays while the row does;
  - a `memory_automations` dry run at a date (`as_of: 2026-10-25`) covers
    the day to 23:59 on the days the clocks change too, where it was an
    hour off;
  - a view's row link to an HTML note keeps the `.html`: it led to a
    `.md` note of the same name;
  - a view sorted by a rollup orders the rows as a query does: `NaN`,
    `Inf` and hexadecimal values counted as numbers, a date written with
    a space and one with a `T` sorted apart, a list that mixed dates and
    text was read by one of its values, and letters outside ASCII were
    folded where the index keeps them;
  - a note whose name is empty without its extension (`p/.md`) is
    indexed: the index refused it with an SQL error;
  - a frontmatter key with a comma in it is one field of a backlink, not
    two that do not exist.
- **Vault, git sync and the container**:
  - a scan of the vault (the notes, the bases and canvases, the
    attachments, an export) skips a folder or a file removed while it
    runs, where it stopped with an error;
  - the attachment cleanup counts a file as linked however the link
    writes its name: in another case, URL-escaped with either hex case or
    `+` for a space, in either Unicode form (an `é` typed on a Mac). It
    removed a file a note still showed;
  - `gosidian healthcheck` asks the port of `GOSIDIAN_ADDR`: a server
    moved off `:8080` failed the container's healthcheck;
  - `cache_size = 0` (or `GOSIDIAN_VAULT_CACHE_SIZE=0`) turns the vault's
    load cache off, as documented: it was set back to 128;
  - git sync takes a vault whose `.git` is a file (a worktree, a
    submodule) for the repository it is, where it ran `git init` over it
    and added an init commit to its branch.

## [2.72.0] — 2026-10-09 — "web UI in Italian"

The first part of a graphic review of the web UI: the editor follows the
theme, the whole interface is translated into English and Italian,
errors say what happened, and the note and admin windows fit a window
of their default size. Pull the image and restart, nothing to migrate.
German, French and Spanish keep their translations and show English for
the new strings until someone translates them (see CONTRIBUTING.md).

### Added
- **The interface in Italian throughout** — with the language set to
  Italian, login, search, query, trash, projects, access, tags, history,
  graph, settings, tokens, the admin pages, the window titles, the menus
  and the command palette were half in English. Every string is now in
  the catalogues, English and Italian; a unit test checks that every key
  the web UI names exists in both.
- **Errors that say what happened** — a failed request reads as a
  sentence in the user's language ("You do not have access.", "Wrong
  password or code.", "The server is not available: try again in a
  moment."), with the server's own message under it, where 47 places
  showed "Request failed with status code N". The sentence comes from
  the server's error code when there is one, else from the status.
- **A page for a note that does not exist** — a link to a missing note
  opens a page with "Create it here" (for a markdown note, where the
  account may write) and Close, instead of an error under a working
  toolbar.
- **Two token families** in `tokens.css` and `web/design.md`:
  `--color-focus` (the focus rings, the accent unless a preset sets its
  own) and the control heights `--control-h` (32 px) and
  `--control-h-sm` (28 px, window toolbars), with the Tailwind names
  `ring-focus`, `h-control` and `h-control-sm`.

### Changed
- **Dates and sizes as people read them** — dates show in the language
  and time zone of the browser ("9 Oct 2026, 08:42"), the ISO form in the
  tooltip; sizes in KB and MB; a note's etag moved from its metadata line
  to a tooltip.
- **The note window fits a narrow window** — the four editor layouts
  are icons with tooltips, the title gives way first, and in a narrower
  window the secondary actions (print, download, copy, snapshot,
  history) move into a ⋯ menu. A preview beside or under the editor uses
  the smaller type scale.
- **The admin pages fit their window** — their forms lay out by the
  window's width instead of the screen's, and their tables scroll inside
  their box: the users' actions, the token placeholders and the audit's
  Apply no longer fall outside the window.
- **modernc.org/sqlite 1.60.1** (from 1.59.0), with modernc.org/libc
  1.77.1.

### Fixed
- **The editor follows the theme** — CodeMirror took the theme tokens as
  colours, and the fallbacks never applied: its background, gutter,
  cursor, selection, active line and suggestions had no colour of their
  own, and the text read only because it inherited one.

## [2.71.4] — 2026-10-09 — "web UI fixes"

The medium findings of the same code review in the web UI, and the
sign-up form that invite links were missing. Pull the image and restart,
nothing to migrate. A few behaviours change, each described below: the
HTML of a markdown note keeps fewer styles and classes, links in a
preview never leave the page, leaving a page with unsaved edits asks
first, a date typed in a database field saves on Enter or when the field
is left, and an unknown, used or expired invite answers with the new
error code `auth.invite_invalid`.

### Added
- **An invite link leads to a sign-up form** — the link that Admin →
  Invites makes (`/login?invite=…`) opened the plain sign-in page, and the
  invitee had no way to create the account, though `POST /api/v1/signup`
  was there. It now shows a username and a password typed twice, creates
  the member account, and brings the sign-in back with the username
  filled in; it opens in a browser that is signed in already too. A link
  expired or used says so and asks for a new one: the server answers it
  with `auth.invite_invalid` (400), where it used
  `validation.invalid_format`. The account is created and the invite
  consumed in one save: a failure keeps neither, and a failed save
  answers 500 instead of an expired invite, where it left a disabled
  account holding the username.
- **`trash` in `GET /api/v1/me/access`** — whether a delete goes to the
  trash, which the web UI now says before it asks (see Fixed).

### Security
- **A note's HTML can no longer restyle or cover the web UI** — the HTML
  of a markdown note sits in the page itself. `<style>` and forms are now
  dropped (a task list keeps its checkboxes), the `style` attribute keeps
  only the text's color, background color, weight, slant, alignment and
  decoration (no position, size, layer or `url()`), `class` keeps only the
  classes the renderer writes (views, links, tags, callouts, highlighted
  code), not the web UI's own (`fixed inset-0 z-50`), and the preview is
  a containing block of its own. A `<style>` hid the page, and a link
  styled `position: fixed; inset: 0` caught every click, enough to draw a
  fake sign-in over the page.
- **The CSP of an HTML note's sandbox always comes first in its
  document** — a `<header>` was taken for the `<head>` it is put in, and
  the browser ignored the policy in the body.
- **A link card of an Obsidian canvas links a web address only** — a
  `javascript:` one reached the page, stopped only by the page's own CSP.
- **An owner with a single project who authorizes a connector grants
  that project** — the line "all projects, including ones created later"
  showed only with more projects, and the single project ticked became an
  unscoped grant, valid for every project created after. The owner now
  picks the unscoped grant on that line, always shown, and the projects
  below it otherwise.
- **Signing in with another account no longer reopens the previous
  account's windows** — their paths and titles came back in the `next=`
  address of the login page after a session ran out. The windows reopen
  only for the account known to be the last one in this browser.

### Fixed
- **Links in a preview never take the web UI away** — a relative
  markdown link (`[x](design.md)`, `../y.md`) or a `/notes/…` one opens
  the note in a window, an attachment or any other address in a new tab,
  and `mailto:`, `tel:` or an application's own scheme go to the browser
  as before. They navigated the whole page, and the unsaved drafts of
  every window were lost: leaving the page while a window holds unsaved
  edits now asks first. The links of a canvas card start from the canvas,
  and an HTML note's links open notes, attachments and other sites, never
  another address of the web UI.
- **Deleting, saving and creating notes**:
  - the question before a delete says whether the note goes to the trash
    or is gone for good: it always promised the trash, also with the
    trash off. Until the server has answered it promises neither, and the
    tree has no Delete on a folder without the trash, which the server
    refuses;
  - a save that fails (a 500, a lost connection, a note too large) shows
    the server's reason above the editor, which keeps the draft and its
    undo: the error took the editor's place;
  - a note created from the tree writes its title (and an image note its
    media path and tags) as YAML that reads back the same: `Plan: Q3` was
    not valid YAML, `#1 priority` became a comment, and an image note at
    the vault root got `tags: [, type:image]`.
- **The editor and database fields**:
  - a wikilink picked from the editor's suggestions is closed once:
    `[[note]]`, where the brackets typed were closed a second time;
  - a number field that cannot be read (`1,5`) is refused with its
    message instead of removing the field;
  - a date typed in its field saves on Enter or when it is left, not at
    every key (Chromium saved a year typed halfway); picked from the
    calendar, with the mouse or the keyboard, it saves at once;
  - an option or a suggestion clicked in Safari or Firefox is taken,
    where the editor closed before the click.
- **The tree, live updates and slow answers**:
  - the sidebar tree reloads in place on a change, keeping its scroll and
    focus; the answers to a burst of changes count in order, and one that
    lands after a sign-out is dropped;
  - after the event stream was down (a restart, a network change), the
    tree, the access and the open notes reload what they may have missed:
    a clean note takes the new version, an edited one shows the "changed
    elsewhere" banner. The stream also closes at sign-out;
  - search, the graph, the "View as" preview of Admin → Users, HTML notes
    with slow images and the account's access show the answer to what
    was asked last, where a slow older answer could replace it; "View as"
    also follows a change of role or flags.
- **Admin → Users asks before making an account read-only**, which
  revokes all its MCP tokens: an arrow key on the select was enough.

## [2.71.3] — 2026-10-09 — "medium findings"

The medium findings of the same code review: accounts and OAuth, the
web UI's event stream, MCP tickets and package imports, views and
search, git sync and the configuration. Pull the image and restart; the
first start re-indexes the vault (a few seconds per thousand notes),
because tags and code blocks are read differently. A few behaviours
change, each described below: an unknown `totp_mode` now reads
`required` (check the log for a warning after the upgrade), the views of
an Obsidian base include the subfolders of its folder, short lowercase
words such as `#cafe` are tags again, the git branch set from Settings
must be a valid branch name, and an account named like a reserved
project gets no personal project.

### Added
- **`from: folder/**` in a view** — a view reads the notes of a folder
  and of all its subfolders. The translation of an Obsidian base uses it,
  as Obsidian includes the subfolders of a base's folder; a base without
  a folder filter reads the whole project.

### Security
- **Accounts, OAuth and two-factor**:
  - an account named like a project the configuration keeps for itself
    (`insights`, `global`, `global-private`) gets no personal project: it
    would have been admin of everyone's insights, or of a global project
    switched on later. `gosidian user add` applies the same rule;
  - a change made to `auth.json` by a `gosidian user` command while the
    server runs (a password or a two-factor reset) is no longer undone by
    the next change the server saves: every change starts from the file
    on disk;
  - `allowed_redirect_hosts` now holds at every authorization, for
    clients that publish a metadata document (CIMD) and for clients
    registered before the list was set;
  - a refresh token is rotated only once the checks that can fail have
    passed, so a failure on the server's side leaves it good for a retry
    instead of revoking the grant as a reuse; the rotation is atomic, so
    one refresh token presented twice at once is detected as a reuse;
  - open client registration can no longer lock new connectors out: at
    the cap of 1000 clients the one used least recently among those no
    one authorized makes room (a client holding a grant is never evicted;
    with all of them holding one, registration answers 503), a full list
    of pending authorizations drops the oldest of the address that made
    the most, and the rate limits count an IPv6 /64 as one address;
  - resetting an account's password from Admin → Users closes its OAuth
    grants too, as the CLI reset does (`grants_closed` in the response);
  - the owner's own two-factor no longer comes off from Admin → Users
    with the session alone (the reset and the `disabled` policy answer
    403): Settings asks for the password;
  - attachments (`/vault-files/`) are no longer readable with a temporary
    password the account has not changed yet.
- **Event stream, folders, trash and previews**:
  - the web UI's event stream checks the session again every few seconds
    and at each heartbeat: after a logout, a revoked or expired session,
    a password to change or a TOTP to enrol, an open stream no longer
    keeps receiving note paths and project names;
  - an event about a project that is gone (deleted, or renamed away)
    reaches members without its names, and a rename or a move into a
    project the reader cannot see is not delivered: the name of a private
    project went to every member;
  - the zip and the trash of a folder refuse a path that goes through a
    symbolic link (`proj/shared -> /srv/other`): the zip read files
    outside the vault and the delete moved them into the trash;
  - `![[image.png]]` in a preview takes the note's own project first, and
    never an attachment of a project the reader cannot see: it took the
    first file of that name in the whole vault, exposing its path;
  - the legacy `public: false` of `PUT /api/v1/projects/{name}` takes a
    public project down to internal and leaves a private one private: it
    made a private project readable by every member.
- **MCP tickets, package imports and waits**:
  - a single-use download or upload URL is redeemed with its token
    narrowed to the owner's current access: within its five minutes an
    account disabled, or taken off the project, still read or wrote the
    note;
  - a package import that overwrites notes goes through the shrink guard
    of `memory_update` (`allow_shrink` to confirm, nothing written
    otherwise), and each note it writes sends its note event with the new
    ETag: an editor open on a replaced note did not learn it changed;
  - `memory_wait_changes` holds one wait at a time per token for a client
    without an MCP session: each of its messages counted as a new
    session, and parallel waits held as many subscriptions.
- **Git sync and the configuration**:
  - a project switched to git sync off, or a state directory set inside
    the vault, leaves git's index at the next commit: the `.gitignore`
    line alone did not untrack what a commit already held, and it kept
    going to the remote (the files stay on disk; the history keeps what
    was pushed);
  - the push token reaches git in its environment, not on its command
    line, where any process of the host could read it;
  - the git branch set from Settings must be a valid branch name: one
    starting with `-` reached `git push` as an option;
  - a TOTP mode in another case (`Required`) or written `require` is
    understood, and an unknown one reads `required`, with a line in the
    log: both turned two-factor off without a word;
  - `config.toml` keeps its permissions when Settings save it (a new one
    is `0600`, as it may hold the LDAP password), through a temporary
    file of its own, one save at a time. Comments and keys gosidian does
    not know are still not kept by a save;
  - `import-vault` refuses a destination that is the source, inside it or
    around it, and does not copy what a symbolic link points to.

### Fixed
- **Views, search, tags and code blocks**:
  - a rollup over a relation that names a note gone, or one the reader
    cannot see, counts nothing for that link, where it failed the whole
    view;
  - a link to a heading of the same note (`[[#Intro]]`) no longer turns
    into a link to the tag `#Intro`;
  - a search with a word of punctuation alone (the ` — ` of many titles,
    `&`, `-`) no longer comes back empty;
  - a copy of an inline value written back as "3 (`=count(…)`)" is read
    back only where the number starts a word, and never in a code block:
    "v2 (`=count(…)`)" lost its 2;
  - short lowercase words of letters a to f are tags again (`#cafe`,
    `#feed`, `#add`, `#bad`); a digit, a repeated letter, capitals or six
    letters and more still make a color (`#fff`, `#ABC`, `#FAFAFA`,
    `#decade`);
  - `value: 4` in a `{field, op, value}` condition is accepted like
    `value: 4.5`;
  - a rollup looks the schema of its folder up once per table, not once
    per row and rollup;
  - a code fence closes only on a fence of the same character, at least
    as long: a ```` block showing a ``` sample was cut in two, and a
    heading line after the sample split sections and embeds; the same in
    the index, the search text, `memory_todos` and the package import;
  - an inline `=count(…)` of a database counts its rows only (`rows:`),
    as a view and a rollup do.
- **Git commits, the watcher, renames and project names** — two commits
  no longer run at once (a timed one and the one at shutdown met each
  other's lock, and the last changes were left out); a `node_modules` or
  a hidden folder created while the server runs is no longer watched and
  indexed; a folder moved or removed from outside takes its notes out of
  the index at once, not at the next start; renaming `proj/a/Old` no
  longer rewrites `[[proj/b/Old]]`, another note of the same name, and a
  move gives a folder-qualified link the new path; a project made before
  the stricter names (`con`, `Misc.`) can be deleted, renamed and
  restored again, while a new project still cannot take such a name.
- **Events in order, and trash names with `%`** — two writes at once
  could deliver their events out of order, and `memory_wait_changes`,
  which skips what it has seen, then missed one: publishing is now one
  step, sequence number, replay ring and delivery. A note with `%` in its
  name (`My%20Note.md`) came back from the trash under another name, and
  the root note `B%2Fx.md` was taken for a note of project B; `%` is now
  escaped in trash ids (entries trashed before keep the old reading).

## [2.71.2] — 2026-10-08 — "review fixes"

The serious findings of a code review of the server and the web UI:
access checks that let an MCP token read more than its owner may, an
import that could remove the folder it read from, data lost on a full
disk or by a settings save, and git sync excluding the wrong folders.
Pull the image and restart, nothing to migrate. A few behaviours change,
each described below: a second two-factor enrolment is refused until the
first is disabled, a `source_path` inside the vault must be readable by
the token, a trash retention of 0 now keeps the trash, and the vault root
is refused as the state directory. If you set the state directory inside
the vault with git push on, read the first Security entry.

### Security
- **A state directory inside the vault is hidden everywhere** — set under
  a visible name (`<vault>/state`), it was a project like any other:
  listed, open to rename and delete, and pushed by git sync with the
  tokens in it, the push token included. The vault now treats it as a dot
  folder: no path reaches it, no listing, index, tree or zip shows it, no
  project operation moves or removes it or a folder that holds it,
  nothing comes back into it from the trash, and the managed `.gitignore`
  names it. A commit that already held it drops it from the index at the
  next sync; the history keeps it, so rotate the tokens if it was pushed.
  Each start logs that the state directory sits in the vault, and the
  vault root itself is refused as one. Outside the vault (the recommended
  layout, `/data` in Docker) nothing changes.
- **An MCP token reads on `/vault-files/` only what its owner may read** —
  attachments were checked against the token's declared scope alone. A
  token with no project list, which every account may create for itself,
  read the attachments of every project, private ones included, and a
  token kept working after its owner was disabled or lost a grant. The
  gate now narrows the token to the owner's current access, as the MCP
  server does on every call, and refuses projects hidden from MCP. Tokens
  without an owner (CLI, admin) keep their scope.
- **Two-factor cannot be replaced with a session alone** —
  `POST /api/v1/totp/enroll` and `/totp/confirm` overwrote an active
  secret and its recovery codes, so a stolen session could take over the
  account's second factor. With a secret in place they now answer 409;
  disabling it first takes the password, as before.
- **A `source_path` inside the vault needs the token's access** — the
  vault is always an allowed source root, and nothing checked the token
  against the path: a token scoped to one project could import another
  project, private or hidden from MCP, or the trash, into its own and
  read it there. A source inside the vault must now be in the token's
  scope, outside hidden folders, the state directory and the projects
  hidden from MCP, and must not hold the whole vault. The check runs on
  the path with its symbolic links resolved, and that is the file read.
  A bridge dir or an upload root set inside the vault stays a staging
  place any token may import from. Package imports, notes and attachments
  alike.
- **`bridge_filename` cannot name the bridge dir or its parent** — `.`
  and `..` passed as names: a package import with `.` read the whole
  bridge dir and then removed it, and `..` did the same with the folder
  above. Every tool that reads the bridge now refuses them; a whole path
  still counts by its last element.
- **Projects with git sync off stay off the remote, and only they** — the
  managed `.gitignore` wrote `name/` for such a project, which matched a
  folder of that name at any depth: skipping `docs` also left the `docs/`
  of every other project out of the backup. Characters a project name may
  hold changed the line too: `#private/` was a comment and `!x/` a
  negation, so those projects were pushed. The lines are now anchored at
  the vault root and escaped (`/docs/`, `/a\*b/`).

### Fixed
- **A note is saved whole or not at all** — a save truncated the file and
  then wrote it: with a full disk or a crash in between the note stayed
  empty, the index took it so and git sync committed it, and a reader in
  the meantime could get half of it. Notes and attachments are now
  written to a hidden temporary file in the same folder, synced and
  renamed over the old one, which keeps its permissions; the scan at
  startup removes what a crash left of one.
- **Text typed during a save is no longer lost** — the reply of a save
  replaced the editor's text with the stored copy and marked the note
  clean: what was typed while the request was on its way disappeared, and
  the window closed without asking. The stored copy now replaces the
  draft only when nothing changed since the request left; otherwise the
  draft stays, marked unsaved, for the next save.
- **Settings no longer save the server configuration from defaults** —
  the owner's controls that save on change (two-factor policy, default
  visibility, personal projects) were shown before the settings had
  loaded and sent the whole form: with a slow or failed load the server
  saved git sync off, the trash off and no languages, and after a load
  they also saved what was half-typed in the form. They now show once the
  settings are loaded, send their own field alone, and wait for a save
  on its way.
- **A trash retention of 0 keeps the trash** — Settings and the
  configuration describe 0 as "for ever", but a saved 0 became the
  30-day default at the next start, and the prune at startup then deleted
  for good every entry older than that. A 0 now stays 0; the default
  applies only when the key is missing.
- **Attachments over 1 MiB upload again over HTTP** — `POST /mcp/upload`,
  the redemption of an upload ticket and an attachment fetched from a URL
  checked the bytes against the note size limit (1 MiB), and answered 429
  for a 3 MiB image the endpoint declares up to 10 MiB. Attachments now go
  through the write rate only; their own 10 MiB cap is unchanged.
- **List and relation cells keep a comma inside a value** — a cell
  holding `[[people/Rossi, Mario]]`, a link alias with a comma or the
  plain text `Rossi, Mario` was split on every comma when its editor
  closed, even untouched, and the frontmatter got the broken pieces. A
  value left as the editor showed it is not saved, and commas inside a
  `[[…]]` no longer separate items.
- **The vault watcher keeps no timer per path for ever** — its debounce
  map held an entry for every path it had seen; entries now go when they
  fire.

## [2.71.1] — 2026-10-08 — "light themes"

Notes are readable again with the light themes, and code blocks follow
the theme. Pull the image and restart, nothing to migrate.

### Fixed
- **Notes are readable with the light themes** — the note typography was
  always the dark one, so with Catppuccin Latte or Solarized Light
  headings, bold and body text were light on a light page: in the note
  window, in database rows and in the editor preview. It now takes its
  colours from the active theme's tokens, the custom theme included.
- **Code blocks follow the theme** — highlighted code carried a fixed dark
  palette as inline styles with every theme. The server now marks the
  tokens with classes and the web UI colours them from the theme:
  keywords, strings, numbers, names and comments each take one of the
  theme's colours.

### Added
- **`web/design.md`** — the web UI's design system as the code has it:
  tokens, type, controls, motion, and what is not tokenised yet.

## [2.71.0] — 2026-10-08 — "tree menu"

A right-click on the sidebar tree opens gosidian's own menu: download a
note, a folder or a project, or move a note or a folder to the trash. Pull the image and restart, nothing
to migrate. If you set the state directory inside the vault under a
visible name, read the Security entry.

### Added
- **A context menu on the sidebar tree** — a right-click on a note, a
  folder or a project (or the Menu key, or `Shift+F10`, on the focused
  row) opens gosidian's own menu in place of the browser's. A note
  downloads (the same self-contained copy as its window's button) and goes
  to the trash after a confirmation. A folder downloads as a zip and goes
  to the trash as one entry with everything it holds, restored in one go
  by whoever can write in the project. A project downloads its zip; it is
  still deleted from the Projects window, which also handles its access.
  Delete shows only where the account may write, and never on an Obsidian
  base or canvas. Deleting a folder needs the trash: with the trash off
  the server refuses it.
- **Folder endpoints** — `GET /api/v1/folders/{path}/export.zip` (names in
  the archive start at the folder; same rate limit and audit as the
  project export) and `DELETE /api/v1/folders/{path}` (into the trash; 503
  when the trash is off, 400 on a project folder).

### Changed
- **The trash page says why a restore was refused** (a note or a folder
  recreated in the meantime, a project to restore first) instead of
  "Request failed with status code 400".
- **A restore from the trash refreshes the sidebar of every open
  session**, once the restored notes are indexed.

### Security
- **A state directory inside the vault under a visible name no longer
  leaves in a zip** — such a folder shows up as a project, and its zip
  export held the credentials, the configuration and the audit log for
  whoever could read that project. A zip of the state directory, or of a
  folder inside it, now answers 404, and a folder that holds it cannot be
  deleted. Not affected: a state directory outside the vault, as the
  documentation recommends (`GOSIDIAN_STATE_DIR=/data`), and the default
  `<vault>/.gosidian`, which is hidden.

## [2.70.0] — 2026-10-08 — "single port"

The Docker image no longer opens the deprecated standalone MCP port 8765:
MCP is served on the web port only, as the binary already did. If a
client still connects to `http://<host>:8765/sse`, move it to `/mcp` on
the web port before you update, or keep the old listener with the
variable below. Otherwise pull the image and restart, nothing to migrate.

### Changed
- **The image no longer opens the legacy MCP port** — the image set
  `GOSIDIAN_MCP_ADDR=0.0.0.0:8765`, so every container started the
  deprecated standalone SSE listener and logged its warning, although the
  binary leaves it off and serves MCP on the web port (`/mcp`, Streamable
  HTTP, and `/mcp/sse`). The image now leaves the variable unset and
  exposes 8080 only. A client pointed at `http://<host>:8765/sse` stops
  connecting: move it to `http://<host>:8080/mcp` (transport `http`, same
  bearer token). To keep the old listener, set
  `GOSIDIAN_MCP_ADDR: "0.0.0.0:8765"` and map the port. The example
  `deploy/docker-compose.yml` drops the port and the variable too.

## [2.69.1] — 2026-10-07 — "plancia 0.3.2"

The web UI's window manager moves to a newer
[plancia](https://github.com/daniele-chiappa/plancia) release. Nothing
changes in what you see or do. Pull the image and restart, nothing to
migrate.

### Changed
- **plancia 0.3.2** — from 0.3.0. plancia 0.3.1 types the slots of its
  dialog component, which gosidian does not use. 0.3.2 builds the package
  with plancia's updated toolchain (Vite 8, the version gosidian builds
  with), so its code is rebundled and smaller. Windows, tabs, resizing
  and minimising look and behave as before: screenshots of the same steps
  on both versions match.

## [2.69.0] — 2026-10-07 — "skill bundles"

The skill catalogue tells which skills come with reference notes, and
imported content has a documented way to say where it comes from. Pull
the image and restart, nothing to migrate.

### Added
- **The skill catalogue says which skills come with reference notes** —
  a skill imported from a harness-native package is an entry note plus
  a folder of reference notes (`skills/<slug>/` beside
  `skills/<slug>.md`). `memory_skills` and the bootstrap's
  `available_skills` now give such a skill a `bundle` field: how many
  notes, their total size, and how many are larger than `memory_get`
  returns whole. An agent knows before opening it that a skill such as an
  imported design guide has 137 reference notes, 10 of them to read by
  section. Skills without a folder are listed as before.
- **A convention for imported content** — a note copied from a public
  repository records where it comes from: `upstream`,
  `upstream_commit`, `upstream_version` and, as information only,
  `license` on the entry note (`docs/vault/format.md`, "Imported
  content"). The agent directives (v25) ask for it, and tell the agent to
  check whether the original moved on with `git ls-remote` when the user
  asks. gosidian checks none of these fields and makes no network call
  for them: whether the content may be used is up to whoever imports it.

## [2.68.0] — 2026-10-07 — "enabled languages"

`[i18n] enabled_langs` now does what its name says. Pull the image and
restart, nothing to migrate — but check the setting: an instance whose
`config.toml` lists fewer languages (a past Settings save may have
written `["it", "en"]`) will offer only those in the language selector.

### Added
- **`enabled_langs` chooses the languages the web UI offers** — the
  language selector in Settings lists only the enabled languages, and a
  browser whose stored language is no longer enabled falls back to
  `default_lang`. The setting was saved before but nothing read it.
  - **Settings → i18n** has a checkbox per language and a default
    picked among them. A save applies at once, without a restart (the
    default language too, which used to wait for one), and is refused
    for a language without a catalogue, an empty list, or a default
    that is not enabled.
  - **New variable** `GOSIDIAN_I18N_ENABLED_LANGS` (comma-separated).
  - **Unset**, every language with a catalogue is offered, as before. A
    wrong value in `config.toml` or the environment is corrected with a
    warning in the log and never stops the server.

### Fixed
- **Settings errors show the server's message** instead of "Request
  failed with status code 400".

### Changed
- **Docs**: Spanish, French and German are described as they are —
  about three quarters of the web UI translated, the rest in English —
  instead of the early stubs the docs still mentioned.

## [2.67.4] — 2026-10-07 — "dead code"

Code that nothing called is gone. Behavior is unchanged: pull the image
and restart, nothing to migrate.

### Removed
- **Leftovers of earlier rewrites** — the cookie sessions of the old
  web login (the web UI signs in with bearer tokens since 2.0), the
  Go-side translation lookup together with the `mcp.*.json` catalogs
  only it could have read, and a handful of unused helpers. The startup
  log no longer has the `i18n: loaded` line; `/api/v1/i18n` serves the
  `ui` and `errors` catalogs as before.

### Changed
- **Docs: no `Accept-Language` for MCP clients** — the client setup
  guide suggested the header, but MCP replies were never translated and
  it had no effect; a client config that still sends it keeps working.
  The translation guide in `CONTRIBUTING.md` now describes the web UI's
  catalogs and the files to touch for a new language.

## [2.67.3] — 2026-10-07 — "plancia from GitHub"

The window manager library now comes from its GitHub release, and the
web UI's dev server works again. The built web UI is the same as in
2.67.2: pull the image and restart, nothing to migrate.

### Changed
- **plancia comes from its GitHub release, not npm** — the window
  manager ([plancia](https://github.com/daniele-chiappa/plancia)) is
  pinned to the tarball attached to its v0.3.0 GitHub release, the same
  bytes as on npm: the lockfile's integrity did not change and the built
  web UI is identical, file by file. With `PLANCIA_SRC` pointing at the
  `src/` folder of a plancia checkout, `npm run dev` and the unit tests
  use its sources instead, so plancia can change alongside gosidian
  without a release in between; `web/README.md` explains it.

### Fixed
- **`npm run dev`** — the dev server's own base, `/static/dist/`, was
  proxied to the Go server, so even its entry module answered 404. The
  proxy now covers the API and `/vault-files`.

## [2.67.2] — 2026-10-07 — "no server themes"

Dead configuration removed. Pull the image and restart, nothing to
migrate.

### Removed
- **The server-side theme settings** — `[theme]` in `config.toml` and
  the `GOSIDIAN_THEME_*` variables configured the palette of the
  server-rendered UI that the SPA replaced; nothing read them any more.
  `GOSIDIAN_THEME_PRESET` was even checked as a color, so setting it to a
  preset name stopped the server at start. The web UI's theme (Settings →
  Theme preset, kept in the browser) is unchanged. A `config.toml` that
  still has a `[theme]` section loads as before; the section is dropped
  the next time the settings are saved.

## [2.67.1] — 2026-10-07 — "remote corruption"

The git sync says which side to repair when a repository is corrupt.
Pull the image and restart, nothing to migrate.

### Fixed
- **A corrupt git remote is told apart from a corrupt vault** — a push
  the remote rejected because it could not store the objects
  (`[remote rejected] … (missing necessary objects)`, or a `remote:` line
  naming an empty or corrupt object) showed git's raw message in
  `/healthz`. It now says the remote is corrupt and the vault is fine:
  repair the bare repository on the remote side, or recreate it empty
  and the next push fills it with the whole history. The vault's own
  corruption keeps its "run `git fsck --full` in the vault" hint; a hook
  that declines the push and a non-fast-forward push keep git's message.
  The patterns come from git's real output, captured from a push to a
  bare repository whose objects were emptied.

## [2.67.0] — 2026-10-07 — "link words"

Full-text search no longer matches the folder path of a link. Pull the
image and restart: at the first start the index re-reads every note
(about 15 seconds for 1,400 notes), answering "starting" meanwhile.

### Changed
- **Search reads a link as its words, not its path** — the full-text
  index took links as written, `[[project/folder/note|label]]` path
  included, in the body and in the weightier frontmatter column: a
  folder name searched found nearly every note that linked a page under
  it ("services" found 53 of the 57 notes of a project; now 38, the
  notes that say it). A link now reads as its alias, or else the linked
  note's file name and heading (`[[docs/bugs#BUG-065]]` as "bugs
  BUG-065"); links inside code stay as written. To find the notes that
  link a page, use `memory_backlinks`. Backlinks, the graph and link
  resolution are unchanged, and the retrieval benchmark gives the same
  R@1, R@5 and MRR.

## [2.66.0] — 2026-10-07 — "quieter lint"

The opt-in `unlinked-mentions` lint rule leaves out what is noise by
design, and a note can turn any lint rule off for itself. Pull the image
and restart, nothing to migrate.

### Added
- **`lint_disable` in a note's frontmatter** — a note turns
  `memory_lint` rules off for itself, as a list or as names separated by
  commas (`lint_disable: [unlinked-mentions]`,
  `lint_disable: orphan-note, unlinked-mentions`). Its issues for those
  rules are dropped; every other note is checked as before.

### Changed
- **`unlinked-mentions` is less noisy** — on a 57-note project it gave
  159 issues, a third of them noise by design; now 88. Index notes
  (`type: index`: README, `hot.md`, `log.md`) are no longer scanned, a
  title or file name that two or more notes share (`README`) is no
  mention, since no link to propose could be the right one, and a
  database's `template` is neither scanned nor a target.

## [2.65.0] — 2026-10-07 — "tool count"

`/healthz` says how many MCP tools the server registered. Pull the image
and restart, nothing to migrate.

### Added
- **`mcp_tools` in `/healthz`** — the number of tools the MCP server
  registered. After an upgrade it tells whether a new tool is in without
  reconnecting an MCP client, which keeps the tool list it read when it
  connected. The other fields are unchanged.

### Changed
- **The health probe in the docs** — `docs/deployment.md` and
  `docs/getting-started.md` show the JSON `/healthz` answers instead of
  `ok`, and say that a failing git sync shows in `git_sync.healthy`
  without failing the probe.

## [2.64.0] — 2026-10-07 — "shrink guard"

An agent can no longer empty a note by mistake with a whole-note
rewrite: a content much shorter than the note is refused unless the call
says it is meant. Pull the image and restart, nothing to migrate; the
guard is on by default.

### Added
- **A guard against a rewrite that empties a note** — `memory_update`,
  and `memory_ingest` with `overwrite` (an upload ticket and a URL fetch
  too), refuse a content under 10% of a note of 1 KiB or more, which is
  what a placeholder written over a note by mistake looks like. Nothing
  is written and the write rate limit is not charged. The refusal says by
  how much the note would shrink; `allow_shrink: true` confirms a shrink
  that is meant (a note split into others, or reset), and for an upload
  ticket it is given when the ticket is minted. `memory_edit`, a package
  import and the server's own rewrites are not guarded, and neither is
  the web UI, where the user sees what they save.
- **`[mcp] shrink_guard_percent` and `shrink_guard_min_bytes`** (default
  10 and 1024; `GOSIDIAN_MCP_SHRINK_GUARD_PERCENT`,
  `GOSIDIAN_MCP_SHRINK_GUARD_MIN_BYTES`) — the thresholds of the guard. A
  percent of 0 turns it off.

### Notes
- An MCP client keeps the tool schemas it read when it connected: it
  lists `allow_shrink` after it reconnects.

## [2.63.2] — 2026-10-06 — "npm advisories"

Web UI dependencies updated after three npm advisories published on
2026-10-06. Pull the image and restart, nothing to migrate.

### Security
- **`vue` 3.5.43** — fixes the `@vue/server-renderer` XSS
  (GHSA-g2v6-rqmx-r4w6). The web UI renders nothing server-side, so the
  vulnerable code was not in the bundle; the dependency is updated
  anyway.
- **`source-map-js` 1.2.2** — an event-loop denial of service through
  crafted source maps. Used only while building the web UI.
- **`postcss-selector-parser` 7.1.6** — quadratic parsing of flat
  selectors. Used only while building the web UI; `tailwindcss` 3 still
  asks for 6.x, so 7.1.6 is set through an `overrides` in
  `web/package.json`. The generated CSS is byte for byte the same.

### Notes
- Patch releases within the declared ranges came along, among them
  vue-i18n 11.4.13 and postcss 8.5.29.
- `braces` (a build-time dependency of `tailwindcss` 3) still has an
  advisory with no fix upstream.

## [2.63.1] — 2026-10-06 — "CI gates"

CI now checks the formatting of the Go code and the web UI's lint and
unit tests. The binary is the same as 2.63.0 apart from its version
number: no need to update.

### Changed
- **CI checks the formatting and the web UI** — a run fails when
  `gofmt -l` lists a file, as `CONTRIBUTING.md` already promised, and
  when the web UI's `npm run lint` or its unit tests
  (`npm run test:unit`) fail. Before, only the type check inside the
  image build looked at the web UI. `CONTRIBUTING.md` says what a pull
  request must pass.

## [2.63.0] — 2026-10-06 — "tidy vault"

A tool that finds the attachments nothing uses any more, and no more
empty folders left behind by a delete. Pull the image and restart,
nothing to migrate.

### Added
- **`memory_gc_attachments`** — the attachments of a project that no file
  of the vault names any more (a note deleted or edited, an upload never
  linked), older than `min_age_hours` (default 24, so an upload not linked
  yet is left alone). An attachment counts as used when its file name
  appears in a note of any project, a canvas, a base, or a note in the
  trash (a restore must not find its image gone). A dry run, the default,
  lists them with size and age; `dry_run: false` sends them to the trash
  when it is on (restorable from the web UI), else deletes them. Writing
  needs write access to the project. A note that writes an attachment's
  full file name counts as using it.

### Fixed
- **Empty folders after a delete** — deleting, trashing, renaming or
  moving the last note of a folder, or deleting the last attachment of
  one, left the folder on disk, where nothing showed it and nothing
  removed it. The folders it leaves empty now go, up to the project's
  folder, which stays.
- **The tool count in the docs** — the README, the docs and `server.json`
  said 57 or 58 tools while 60 were registered; they now say 61, and a
  test keeps them in line.

## [2.62.0] — 2026-10-06 — "quotas and last use"

An optional upload quota per account, the last use of every MCP token,
and two hardening fixes. Pull the image and restart, nothing to migrate:
the quota is off unless you set it.

### Added
- **An upload quota per account** — cap how many bytes of attachments an
  account uploads in a sliding window: `[uploads] quota_bytes` and
  `quota_window` (default 24h), or `GOSIDIAN_UPLOAD_QUOTA_BYTES` and
  `GOSIDIAN_UPLOAD_QUOTA_WINDOW`. Off by default. An account's MCP tokens
  and its web UI uploads share the quota (a CLI token without an account
  has its own). Every upload path checks it before storing: the MCP tools,
  `/mcp/upload`, the ingest tickets, package imports, and the web UI's
  `/api/v1/upload` and `/api/v1/attach`, which until now passed no limit
  at all. Over it, a tool says how much is used and how long to wait, and
  HTTP answers 429 with `Retry-After`. `memory_bootstrap` reports it in
  `capabilities.attachments`. The count lives in memory, so a restart
  starts it again.
- **When an MCP token was last used** — Admin → Tokens, Settings → My MCP
  tokens and `gosidian token list` show when each token, static or OAuth
  grant, last authenticated a request (`last_used_at`, to five minutes),
  so idle tokens are easy to spot and revoke.

### Security
- **Project names that are not a portable folder name** — a name with a
  NUL or another control character was accepted, and every file operation
  on it then failed, after a rename had already written it to the access
  store; a trailing dot or a Windows device name (`CON`, `NUL`, `COM1`…)
  made a folder that Windows reads as another one, or as a device. They
  are now refused when a project is created or renamed.
- **The contract of the server's HTML** — the code comments said the
  server's markdown rendering was safe on its own and the web UI's
  DOMPurify an extra. A note's raw HTML in fact passes through the
  renderer, and DOMPurify is the barrier; the comments now say so, and it
  was checked in a browser that a note's script, event handler and
  `javascript:` link never reach the page.

## [2.61.0] — 2026-10-06 — "token required"

MCP now always wants a token. Pull the image and restart; an install
that already has MCP tokens is not affected.

**Upgrade note**: until this release, an install with no MCP token at
all (an empty `<state-dir>/tokens.json`) answered every MCP request as
admin. A client that relied on that now gets 401. Create a token —
**Settings → My MCP tokens** in the web UI, or `gosidian token create` —
or, for local use only, set `GOSIDIAN_MCP_OPEN=true`.

### Security
- **MCP always wants a token** — with no MCP token created yet, MCP
  answered every request as admin, for whoever reached the port: read and
  write on the whole vault. Now every MCP request needs a token: `/mcp`,
  `/mcp/sse`, the byte endpoints (`/upload`, `/download`, `/append`,
  `/manifest`) and the legacy standalone listener. The start log says how
  to create the first one.
- **The transport guard is decided at each request** — a server started
  without tokens, which got one later, still let token-less requests
  through to the tools, which then refused them one by one; they are now
  refused with 401 at the transport.

### Added
- **`GOSIDIAN_MCP_OPEN`** (`[mcp] open`) — token-less MCP for local use,
  as admin, while no token exists. The log warns about it at every start,
  and the first token created closes it. Never turn it on for a server
  reachable from other machines.

## [2.60.1] — 2026-10-06 — "first start"

A fresh install now gets its owner at the first start, and the `user`
commands of the CLI work on one account at a time. Pull the image and
restart: an install that already has accounts is not affected. 2.60.0
was not published on its own; its changes are below.

**Upgrade note**: `gosidian user disable` without arguments used to
remove every account. It now refuses: `--username <name>` disables one
account, `--all` removes them all.

### Added
- **The owner of the first start** — a fresh install had a login page
  and no account to sign in with: the only way in was
  `gosidian user setup` at the console. Now, when there is no account at
  all, the server creates the owner `admin` with a random password. It
  shows the password once in the log
  (`docker logs gosidian | grep "owner account created"`) and keeps it in
  `<state-dir>/initial-admin-password` (mode 0600, never in the vault).
  The first sign-in asks for a password of your own, and the file goes
  away once it is chosen, or after `user setup`.
  `GOSIDIAN_AUTO_OWNER=false` (or `[webauth] auto_owner = false`) turns
  this off, and the owner then comes from `user setup`.
- **`gosidian user add`** — creates a member or guest account beside the
  others, with the server running or not. Like an account the owner
  creates from the web UI, it must choose its own password at its first
  sign-in, and a member gets its personal project.
- **`gosidian user list`** — every account, with its role, source (local
  or LDAP), two-factor and state.

### Changed
- **`gosidian user disable` disables one account** — `--username`
  disables it as Admin → Users does: its web sessions end and its MCP
  tokens are revoked. The owner cannot be disabled. Removing every
  account takes `--all`.

### Fixed
- **The sidebar after a forced password change or TOTP enrolment** — the
  sidebar and the windows loaded behind the screen that asks for a new
  password (or a two-factor enrolment), got 403 from the server, and kept
  showing "Request failed with status code 403" after the change until a
  reload. They now load once the screen is gone.
- **The documentation of the first start** — it described a "create
  admin" step in the browser that did not exist.

## [2.59.1] — 2026-10-06 — "one write path"

Every MCP tool that writes a note now goes through one write pipeline,
and a test checks every tool that changes the vault against it. The test
found the gaps fixed below. Pull the image and restart, nothing to
migrate.

### Fixed
- **Project tools and the write rate limit** — `memory_create_project`,
  `memory_rename_project` and `memory_delete_project` did not count
  against the write rate limit, and neither did `memory_automations`
  with `run: true`. Now they all do.
- **A project created from MCP shows at once** — the web UI's sidebar
  did not show it until a reload. It now announces itself to the tree,
  and the project tools also send the sidebar event the web UI's own
  project endpoints send.
- **`memory_project_scaffold`** wrote its notes without the per-path
  lock and without events, so the web UI's tree did not show them until
  a reload.
- **`memory_self_improve`** wrote without the per-path lock, and
  announced the note only to the insights listeners, not to the tree.

### Changed
- **One write pipeline for the MCP tools** — the tools that write a
  note (create, update, edit, append, compact, the handoff tools,
  snapshots, questions, insights, table and media notes, ingest as a
  note, agent promotion, scaffolding, and the automations' writes)
  share one sequence: per-path lock, preconditions, size and rate
  limits, write and index, audit entry, events. A conformance test runs
  every tool that changes the vault with the write budget free (it must
  leave its audit entries and events) and spent (it must be refused and
  change nothing), and fails on any registered tool that is neither
  read-only nor covered. Contributors adding a tool: see "Adding an MCP
  tool that writes" in `docs/development.md`.
- **A panic in an MCP tool answers the call** — the call gets an error
  result that names the tool, and the log the stack trace. Before, the
  connection was dropped and the client got no answer.
- **`memory_compact` with `dry_run`** no longer counts against the write
  rate limit: it writes nothing.

## [2.59.0] — 2026-10-05 — "passwords"

An account can change its password, the owner can reset one, and the
actions a stolen session could abuse ask for the password first. The web
UI's live updates no longer put the session token in a URL. Pull the
image and restart, nothing to migrate. API clients that remove two-factor
or create tokens must now send the account's password (see Security).

### Added
- **Changing a password** — **Settings → Password** changes your own
  with the current one (`POST /api/v1/me/password`, at least 8
  characters and different from the current one), and signs your other
  web sessions out; the one you are using stays open. MCP tokens are
  separate credentials and keep working.
- **The owner resets a password** — **Admin → Users → Reset password**
  sets a temporary password for another local account (`POST
  /api/v1/admin/users/{id}/password`, with the owner's own password) and
  signs that account's web sessions out (its MCP tokens stay: revoke
  them from Admin → Tokens if the account was compromised). The list
  marks the accounts that still have to change it.
- **A first password of one's own** — an account the owner creates, or
  whose password the owner resets, chooses its own password at the next
  login, before anything else: the web UI shows only the change, and the
  API answers every other route with 403 `auth.password_change_required`
  (`GET /api/v1/me` reports `password_change_required`). Accounts created
  before this release, and accounts that sign up from an invite, are
  not asked. LDAP accounts keep the directory's password and change it
  there.

### Security
- **Sensitive actions ask for the password** — a stolen session token
  alone could remove two-factor or create an MCP token that outlives the
  logout. Removing two-factor (`DELETE /api/v1/totp`), changing or
  resetting a password, and creating an MCP token (personal, `POST
  /api/v1/me/tokens`, or from Admin → Tokens, `POST /api/v1/admin/tokens`)
  now need the current password in the request body, `password` (LDAP
  accounts: the directory's). A wrong one answers 403, never 401, and
  counts against the account's limiter like a failed login. **API
  clients that remove two-factor or create tokens must send
  `password`.** The audit log records `password_change` and
  `password_reset`.
- **The session token leaves the URL of the event stream** — the web UI
  opened `/api/v1/events?token=<session>`, and every reverse proxy that
  logs full request lines kept the token. The stream now reads the
  session from an `HttpOnly` cookie, `gosidian_events`, scoped to that
  path only, like the attachments cookie: set at login, re-issued by any
  authenticated call, cleared at logout. The deployment guide adds advice
  on keeping credentials out of access logs.

### Deprecated
- **`?token=` on `/api/v1/events`** — still accepted for one release,
  for tabs opened before the update, with a warning in the log the first
  time it is used; it will be removed.

### Fixed
- **`memory_delete` goes through the trash** — with the trash on, a note
  deleted by an agent was removed from disk, while the same note deleted
  from the web UI went to the trash, so an agent's deletion could not be
  undone. The note now goes to the trash (`trash_id` in the result) and
  is restored from the web UI; without the trash it is removed, as
  before.

## [2.58.0] — 2026-10-05 — "canvases and sorts"

Obsidian's `.canvas` files show read-only, a sort can have several keys,
and a hex color in a note's text is no longer a tag. Pull the image and
restart, nothing to migrate: at the first start the index re-extracts
every note (content version 7), which drops the color tags. A note that
used such a word as a tag on purpose (`#cafe`, `#bad`) keeps it by
writing it in its frontmatter.

### Added
- **Obsidian canvases, read-only** — a `.canvas` file (JSON Canvas 1.0)
  shows in the tree and opens in the web UI as its cards on a plane,
  where the file puts them: text cards rendered as markdown, file cards
  with the start of their note (or the section a `#Heading` subpath
  names) and a title that opens it, images, web links, groups behind the
  cards they hold, and the connections as curves with their arrows,
  colors and labels. The plane moves with a drag of the background and
  zooms with Ctrl + wheel, a pinch or the buttons, which also fit the
  whole canvas. `memory_get` reads a canvas with `kind: "canvas"`: its
  cards as text, in their groups and in reading order, the notes of its
  file cards as wikilinks to those the token may read, its connections
  as `A → B: label` lines, and its JSON in `source` with `raw: true`. No
  tool writes a canvas, and it stays out of the index: the notes it holds
  get no backlink from it. A card of a note the reader may not see shows
  only its path.
- **A sort of several keys** — `sort` takes up to four keys, each
  ordering the ties of the one before and with its own `asc` or `desc`:
  in a view as a list (`sort: [status asc, priority desc]`) or separated
  by commas (`sort: plans desc, id asc`), in `memory_query`, `POST
  /api/v1/query` and the web UI's Query window as the comma form, `order`
  giving the direction of the keys without one. A select field sorts by
  its options in any key. A rollup can be any of the keys: the rows are
  then sorted on all of them, the same way the index sorts. A `.base`
  keeps every sort key that has an equivalent, instead of the first one
  only.

### Changed
- **Directives v23 → v24** — to break the ties of a rollup, a `sort` of
  several keys rather than reordering the result by hand.
- **A hex color is not a tag** — `#AC1F24`, `#fff` or `#c0392b80` in a
  note's text made a tag, listed with the others and rendered as a link.
  A word of 3, 4, 6 or 8 hex digits is now a color, never a tag, also
  when a slash follows it in a list of colors (`#FAFAFA/#EFEFEF`).
  Obsidian makes a tag of such a word when it starts with a letter: see
  the compatibility page.

## [2.57.0] — 2026-10-05 — "bases and automations"

Obsidian's `.base` files show as read-only views, and a database note can
declare automations that act at a time: a handoff when a row's date comes
near, a snapshot or a handoff each week or day. The bootstrap now lists
the handoffs waiting in the project. Version 2.56.0 was not published on
its own; this release includes it. Pull the image and restart, nothing to
migrate; set `automations.timezone` if the server's local zone is not the
one your rules mean (a container usually runs in UTC).

### Added
- **Obsidian bases, read-only** — a `.base` file shows in the tree and
  opens in the web UI as a read-only note, and `memory_get` reads it with
  `kind: "base"` and its YAML in `source`. Each of its views becomes a
  view block under its name, computed with the reader's scope:
  `file.inFolder` gives `from` (inside the base's project),
  `file.hasTag`, `file.hasLink`, `file.hasProperty`, comparisons of a
  property with a literal, `contains` and `isEmpty` give conditions,
  `and`, `or` (of folders, or of one field's values) and `not` combine
  them, `order` gives the columns, the first `sort` key the sort, `limit`
  the limit, `table` and `list` the view. What has no equivalent
  (formulas, summaries, display names, grouping, cards, filters on dates
  relative to now or on the file's name) is a warning above the view,
  never a guess. No tool writes a base: an edit is refused with a message
  that says so.
- **Automations** — a database note can declare rules under
  `automations:` that act at a time, never on a write, so no rule sets
  another off. A `due` rule hands off, once, the rows whose date field
  comes within `before` days (or is past), filtered by `where`, in one
  handoff that lists them with how far each is; it acts again for a row
  only if its date changes. An `every` rule (`monday 09:00`, `day 18:30`)
  freezes a note with a snapshot, or writes a handoff, once per slot,
  from the first slot after the server first saw it. The rules act as the
  server's own identity, `automation`, inside the database's project
  only, and the audit log and `created_by` name it. `memory_automations`
  is their dry run (`as_of` a date: what would fire then, with nothing
  written) and runs them on demand (`run: true`). The server runs them
  every 5 minutes and keeps what they did in `automations.json` in the
  state directory; `database-field-invalid` reports a rule that would not
  run.
- **Pending handoffs in the bootstrap** — `memory_bootstrap` lists the
  project's handoffs waiting to be claimed in `pending_handoffs`, newest
  first, the alerts of the automations among them.
- **Configuration** — `automations.enabled` (default `true`: a rule acts
  only where a database note declares it), `automations.interval`
  (default `5m`) and `automations.timezone` (an IANA zone; default the
  server's local zone), or `GOSIDIAN_AUTOMATIONS_*`.

### Changed
- **Directives v22 → v23** — `due` only for a real deadline, never
  estimated; an automation is written only when the user asks, and tried
  with `memory_automations` first; the pending handoffs of the bootstrap
  come before the rest.
- **A rollup's value is a number** in `memory_query` and `POST
  /api/v1/query`, not text.

### Fixed
- **A section that embeds reads whole** — `memory_get_section` with
  `render_views` on a section holding `![[note#Heading]]` returned the
  embed's opening marker and nothing else when the included section began
  with a heading of the same level, which ended the section; the heading
  is now looked up in the text as written and the section's views and
  embeds computed after. The outline marks a section that embeds with
  `embeds: N`, and the lite outline of `hot.md` in the bootstrap is the
  written text's, without the headings an embed brings in.
- **An embed in `hot.md` counts for `status-incoherent`** — a plan listed
  by a view that `hot.md` embeds was reported as missing from its Active
  plans.
- **A rollup over several folders is refused** — `memory_query` and
  `POST /api/v1/query` over two folders ignored the rollups of their
  databases: a `where` on one gave no row, a `fields` no value, without
  saying why. They now refuse and name the folder to query alone.

## [2.55.0] — 2026-10-05 — "rollups, embeds and snapshots"

A database can compute a field for each row from other notes, every note
knows who created and last modified it, a note can include a section of
another one with its views, and a note can be frozen into a dated snapshot.
Version 2.54.0 was not published on its own; this release includes it.
Pull the image and restart: the index adds a table of the notes' authors
and fills it from the audit log at the first start, nothing to migrate.

### Added
- **Rollups** — a database can declare a field of `type: rollup`,
  computed for each row when it is read and never written: a view spec in
  which `this` is the row (`from: myproject/plans`, `where:
  [implements_imp contains this]`) whose notes it counts (`calc: count`,
  the default) or reduces with `sum`, `min` or `max` over the field named
  by `of`. It shows as a column of a view, in `memory_query` and `POST
  /api/v1/query` over the rows of the database when `fields` or `sort`
  names it, and read-only in the web UI's table and property panel, always
  computed with the reader's scope. A view or a query sorted by a rollup
  computes every row first, up to 500; a `where` or a `group_by` on one is
  refused. A row that writes a rollup is reported by
  `database-field-invalid`, and an edit that sets one is refused.
- **Who created and modified a note** — `created_by` and `modified_by` are
  fields of every note, read off the audit log: the token's name and its
  account for an agent (`claude-cli (admin)`), the username for the web UI;
  `created_at` and `modified_at` give the times, as dates. `memory_query`
  and `POST /api/v1/query` take them in `fields`, `where` and `sort`, views
  show them as columns, and the web UI's property panel says who created
  and last modified a row. The index replays the audit log at every start
  and follows its writes; a rename moves the authors, a delete drops them.
  Only a creation the log holds names the creator: a note older than the
  log has no `created_by`. A frontmatter field of the same name wins (a
  handoff's own `created_by`), and writes outside gosidian (a `git pull`,
  an editor) change no author.
- **Conditions on the note's path** — `path in this.implements_imp` keeps
  the notes a relation of the note holding the view points at, the other
  direction of `implements_imp contains this`; `path = [[note]]` keeps that
  note. In views, `memory_query` and `POST /api/v1/query`.
- **Embeds** — a line made of `![[note#Heading]]` alone includes that
  section of another note, `![[note]]` the whole note, as in Obsidian. The
  views and values it includes are computed with `this` the note that
  embeds them, so a section written once serves as a model. Only a markdown
  note the reader may open is included, one level deep. The web UI shows
  the included text under a head that links to its origin, its tables and
  boards still editing their rows; agents get it with `render_views` and in
  the bootstrap, between `gosidian:embed` markers, and a `hint` otherwise.
- **Snapshots** — `memory_snapshot`, `POST /api/v1/notes/{path}/snapshot`
  and a camera button in the web UI freeze a note as it reads now into a
  dated note beside it, `<name>.snapshots/YYYY-MM-DD.md` (the time is added
  for a second one the same day): its views as their rows, its values as
  numbers with their expression kept as text, its embeds included, so the
  snapshot never recomputes and the vault's history keeps what the views
  showed. It has the note's title with the date, `type: snapshot`,
  `source: [[note]]` and the project's tag only; the note itself does not
  change.

### Changed
- **Directives v21** — a rollup is asked of `memory_query` (in `fields` or
  `sort`) instead of counting backlinks row by row, and never written;
  `created_by` and `modified_by` answer who wrote a note without
  `memory_audit_tail`, and without them the creation is not in the audit
  log: say so, do not guess.
- **Directives v22** — a line of `![[note#Heading]]` embeds a section, its
  views computed for the note that embeds it, and its included text is
  never copied into the file; `memory_snapshot` freezes a note.
- **Index schema 5** — a table of the notes' authors, filled at the first
  start from the audit log.

## [2.53.0] — 2026-10-04 — "rows and tickets"

A database note can keep as rows only the notes with given values, a link
to a heading opens the note at that heading, and two frictions agents met
while moving their backlogs into databases are gone: the write limit now
counts per MCP session, and a large note can be downloaded without handling
the bearer token. Versions 2.51.0 and 2.52.0 were not published on their
own; this release includes them. Pull the image and restart; nothing to
migrate. Read the note on `mcp.write_per_minute` below if you changed it.

### Added
- **Rows narrowed by value** — a database note can declare
  `rows: {type: plan}`: only the notes of the source folder with those
  values (or the matching namespaced tag) are rows. An index or other notes
  in the folder are not checked against the schema, get no property panel
  or row views, and stay out of the views of the database; a new row starts
  with the values, and the bootstrap counts only the rows.
- **Download a note with a single-use URL** — `memory_get` with
  `transfer: "http"` returns, instead of the body, a URL valid for 5
  minutes that serves the note's raw bytes once to a `GET` with no
  `Authorization` header, with its ETag: the read-side twin of the
  `memory_ingest` upload ticket. An agent that cannot read its own bearer
  for `/download` (a cautious client refuses to read it from its
  configuration) still gets a large note onto its disk without spending
  context tokens. The checks of `/download` are made at the mint and again
  at the redemption; a token holds at most 16 pending tickets.

### Changed
- **Write limit per MCP session** — `mcp.write_per_minute` (default 60)
  now caps each MCP session, and all the sessions of a token together get
  five times that. Several agents on one token no longer take each other's
  budget, and a runaway loop is still stopped by its own session's cap.
  Writes with no MCP session (the HTTP byte endpoints, ticket
  redemptions) share one session-sized budget of their token, as before. A
  refusal says which cap it hit and in how many seconds to retry, the HTTP
  endpoints send that as `Retry-After`, and `memory_self_stats` reports
  both levels (`token_max_per_minute`, `token_used`).

### Fixed
- **A link to a heading opens the note there** — in the web UI
  `[[note#Heading]]` opened the other note from the top, and a link to a
  heading of the same note worked only when it matched the heading's id
  exactly. The window now scrolls to the heading, found as
  `memory_get_section` finds it: its text, an ID at its start (`#ADR-010`
  for `## ADR-010 — …`), or its anchor id; a window already open on the
  note scrolls too.
- **`memory_backlinks` and `memory_outlinks` take a path without `.md`** —
  the path as a wikilink writes it, `myproject/docs/bugs/BUG-091`, gave an
  empty list with nothing to say why. It now names the note with that path
  and `.md` (or `.html`).
- **Handoff statuses pass the lint** — `memory_lint` flagged
  `status:claimed` and `status:rejected`, the tags the server itself writes
  when a handoff is claimed or completed, as outside the closed vocabulary.
- **A ticket minted by a token that expired since is refused** — redeeming
  an upload ticket rebound the minting token without checking its expiry.

### Notes
- `mcp.write_per_minute` (`GOSIDIAN_MCP_WRITE_PER_MINUTE`) now means writes
  per minute of one MCP session. Where a token runs one session at a time
  nothing changes; where several agents share a token, they get up to five
  times the setting in total. The window was already rolling (60 seconds),
  not fixed as the docs said.

## [2.50.1] — 2026-10-04 — "relations, counts and packages"

Databases in notes, second round: relations between notes, views that each
row of a database shows, counts in views and in the text, a one-call import
of a whole folder or `.zip`, and one way of reading frontmatter everywhere.
Versions 2.47.0 to 2.50.0 were not published on their own; this release
includes them. Pull the image and restart: the index gains a column and
re-reads every note at the first start, a few seconds, and nothing needs
migrating by hand. Two changes can show on an existing vault: frontmatter is
now read as YAML, so an unquoted ` #` starts a comment (lint and the write
notices point such values out), and wikilinks in frontmatter values now
count as links, so some notes gain backlinks.

### Added
- **Count views and values in the text** — a view with `as:
  count` shows how many notes it selects, and with `group_by` a number per
  value (`**36** notes · priority: high 1 · medium 14 · low 21` for
  agents, a large number in the web UI). Inside a sentence, an inline code
  span `` `=count(<folder> where <condition> and …)` `` stands for the
  number, with the conditions of a view: the web UI shows it, its
  expression on hover; agents get `` 3 (`=count(…)`) ``. Values are computed
  wherever views are (bootstrap, `render_views`, web UI), and reads that
  leave them uncomputed say so in their `hint`. Written between two
  backticks (`` `` `=count(…)` `` ``) the syntax stays text, to show it in
  prose.
- **Import a whole package** — `memory_ingest` with `as:
  "package"` and `dest` imports a folder or a `.zip` in one call: from the
  bridge dir, a server path, base64 data or a `transfer: "http"` upload.
  `.md` and `.html` files become notes keeping their paths, other accepted
  files attachments; relative links between markdown files become
  wikilinks, links to attachments point at the vault file, and a note
  without frontmatter gets a title and the project's tag. All or nothing:
  a path outside the package refuses it, a note already there stops it
  unless `overwrite: true`, a failed write takes back the others, and
  `dry_run: true` shows the plan. One write of the rate limit, capped at
  500 files and 20 MiB unpacked (`GOSIDIAN_MCP_PACKAGE_MAX_FILES`,
  `GOSIDIAN_MCP_PACKAGE_MAX_BYTES`). Audit: an entry per note and an
  `ingest_package` summary.
- **Row views** — a database note can declare `row_views`:
  views that every row shows below its body, in which `this` is the row
  ("Plans that implement it", "Everything that links here"). In the web
  UI they follow the note, one section per view, which folds and is left
  out when it lists nothing; a table or a board edits the rows it lists.
  `memory_get` and `memory_get_section` of a row with `render_views: true`
  append them after the text, between markers; without it the `hint` says
  how many there are. They are not part of the bootstrap. Lint
  (`database-field-invalid`) reports a row view that would not compute.
  New endpoint: `GET /api/v1/notes/<row>/row-views`.
- **Relations in views and queries** — a condition whose value
  is a note matches by link, however the link is written: `related
  contains this` lists the notes whose `related` field links to the note
  holding the view, `related contains [[p/x]]` those that link to `p/x`.
  The pseudo-field `links` covers every link of a note, body and
  frontmatter alike, so `links contains this` is a note's backlinks as a
  view. `memory_query` and `POST /api/v1/query` take the same conditions;
  a link to no note the reader can open is an error. A new row made from
  such a view starts with the link.
- **Frontmatter that is not valid YAML is flagged** — a write
  through the MCP tools says so in `notices`, with the line of the note,
  and the lint rule `frontmatter-invalid-yaml` (warning, on by default)
  lists such notes. The index keeps reading them line by line; the
  database schemas, read with a YAML parser, do not.
- **Lint rule `broken-anchor`** —
  reports a `[[note#Heading]]` or `[[#Heading]]` whose heading is not in
  the note. A heading counts by its text, its anchor id, or an ID alone
  (`ADR-010` for `## ADR-010 — …`), as `memory_get_section` finds it;
  block references (`#^id`) are left out. On a real vault of about 1,250 notes it
  found 39 links out of 286 anchors that name no heading.
- **`template` in the bootstrap's `databases`** — a database
  that names a row template shows it, so agents start a row from the same
  model as the web UI's "New row".
- **`memory_get_section` by ID** — the start of a heading is
  enough when it names only one, such as `T-14` for `## T-14 — …`;
  the response gives the full heading. Among several, the one of the
  highest level wins when it is alone there, so `ADR-026` finds the ADR
  rather than its addenda; otherwise, or when none matches, the error
  lists the candidates instead of a bare "not found". The lint rule
  `broken-anchor` matches headings the same way.
- **`from` in `memory_query` and `POST /api/v1/query`** — a
  folder, or a list, whose notes directly inside are queried: the rows of
  a database, as the `from` of a view. With it `where` may be empty.
- **Views of the bootstrap held to a budget** — the views of
  `hot.md` and the other session files are held to about 8 KiB together;
  a view past its share keeps the rows that fit and ends with the
  `memory_query` that returns them all. `maintenance` adds
  `hot_computed_size`, `hot_computed_oversize` (past 12 KiB) and
  `hot_views_cut`, and asks for attention on them.
- **Select fields sort by their options** — a view of a database,
  and `memory_query` or `POST /api/v1/query` with a `project`, sort a
  `select` field by the order of its options in the schema (`low`,
  `medium`, `high`) instead of alphabetically; values outside the options
  come after them, notes without the field last.

### Changed
- **One frontmatter reader** — a frontmatter that is valid YAML
  is now read as YAML everywhere (index, views, tools, database schemas),
  every value kept as the text written: the schema of a database gives the
  types, so `id: 007` matches the file `007.md`. A frontmatter that is not
  valid YAML falls back to the line reader used until now, so the note
  stays readable. On a real vault of about 1,270 notes only four values read
  differently, all for the reason below. Visible
  changes: a ` #` in an unquoted value starts a YAML comment and cuts it
  (lint and notices report such a value); `memory_get_frontmatter` and
  `memory_search` with `include_frontmatter` return a list field as an
  array instead of its text; an unquoted `[[wikilink]]` reads as the link;
  a list item may hold a comma when written through
  `PATCH …/frontmatter`. The index re-extracts every note at the first
  start (`ContentVersion` 4).
- **Wikilinks in frontmatter values are links** — `related:
  "[[p/x]]"`, a list of them, or `origin: "[[p/y]]"` at the top level of
  the frontmatter now count as links, as link properties do in Obsidian:
  **backlinks and the graph show them**, so notes gain backlinks and fewer
  are orphans; a rename rewrites them; `broken-wikilink` reports one that
  resolves nowhere, naming its field. `memory_backlinks` and `GET
  /api/v1/notes/<path>/backlinks` say in `fields` which frontmatter keys
  a backlink comes from, `memory_outlinks` gives each link's `field`. The
  index adds a column and re-extracts every note at the first start
  (schema 4, `ContentVersion` 5).
- **The automatic lite `hot.md` is judged on the text as written**
  — the bootstrap in mode auto served `hot.md` as an outline
  when its content with the views computed passed 16 KiB, so a growing
  backlog took the tables out of the bootstrap. Only the written text
  counts now; the views have their own budget.
- **Directives v18** — quote a frontmatter value holding `: `, a
  wikilink or a placeholder; start a database row from its `template`;
  `memory_query` with `from` lists a database's rows; narrow the views of
  `hot.md` when `maintenance` says they weigh; `memory_get_section` takes
  an ID alone.
- **Directives v19** — a field that points at a note is a quoted
  wikilink, and counts as a link; `links contains [[note]]` and `related
  contains [[note]]` in `memory_query`; a row read with `render_views`
  shows its database's row views.
- **Directives v20** — several files at once go through `memory_ingest`
  `as: "package"`, with `dry_run` first, instead of a call per file; a
  number is a count view or a `=count(…)` value, whose computed form is
  never copied into the file.

### Fixed
- **Links inside HTML notes** — in the web UI a click on a link
  of an HTML note, even `href="#part"`, navigated its sandboxed frame to
  the app's own address, leaving a blank page or a 404: the frame resolves
  relative links against the app. Now `#part` scrolls within the note, a
  relative link opens the note it names in a window, and a link to an
  attachment or an external site opens in a new tab; an image may name an
  attachment by a relative path. The frame still has no network access
  and no access to the app.
- **Links to a file name showed as broken in the web UI** — a
  wikilink to a note's file name, `[[T-12]]` for
  `docs/tasks/T-12.md` whose title says more, rendered as
  unresolved in the web UI, while backlinks, the graph and lint counted
  it. The preview now resolves links as the index does, within what the
  reader may see.
- **A note with invalid YAML was called a database note** — a
  write whose frontmatter was not valid YAML also got the notice "is a
  database note but its schema does not parse", whatever the note was.
  Such a write now gets the YAML notice only.

### Notes
- Documentation: `docs/vault/views.md` (relations, counts, values in the
  text), `docs/vault/databases.md` (relations, row views),
  `docs/vault/format.md` (how frontmatter is read, links in frontmatter and
  in HTML notes), `docs/mcp/tools.md` (`memory_ingest` packages, link
  conditions in `memory_query`, backlink fields), `docs/configuration.md`
  (package limits).

## [2.46.0] — 2026-10-03 — "boards and new rows"

The second half of database editing in the web UI: kanban boards whose
cards you drag from column to column, and new rows made from a view, from
a template the database names. Pull the image and restart; nothing to
migrate.

### Added
- **Kanban boards in the web UI** — a view with `as: board` shows as
  columns of cards, one per value of its `group_by` field, empty columns
  included. A card you may write moves to another column by drag and drop,
  or with its "Move to…" menu from the keyboard. The move rewrites only
  that field, and a card someone else moved meanwhile is not moved back.
  The column without a value removes the field.
- **New database rows from a view** — under a table view of a database,
  "New row", and in each column of a board, "+", open a form for a reader
  who may write the project. It suggests the row's name from the numbering
  of the rows (`IMP-137` gives `IMP-138`), which you can change, and asks
  for the title and for the required fields nothing else gives. The row
  starts with the values the view's filters ask for and, on a board, with
  the column's value, so it shows where it was made. The new note opens in
  a window.
- **Row templates** — a database note can name a `template` note, with the
  placeholders `{{ID}}`, `{{TITLE}}`, `{{TODAY}}` and `{{PROJECT}}` (quoted
  in the frontmatter). The server fills them field by field, so a title
  with a colon or quotes keeps the YAML valid, and checks the whole row
  against the schema: a row made this way passes lint. A name taken
  meanwhile is not overwritten; the next one is proposed.
- **API** — `GET /api/v1/notes/<database>/new-row` returns the suggested
  name, the schema's columns and the fields the template sets; `POST
  /api/v1/notes/<database>/rows` writes the row (201; 422 with the
  problems; 409 with the next name). The views data of `POST
  /api/v1/preview` gains `defaults` and `creatable`.

### Changed
- **A new frontmatter key goes before `tags`** — `PATCH
  /api/v1/notes/<path>/frontmatter` and new rows write a key the note does
  not have yet just before `tags` when that is the last key, as notes are
  usually written, instead of after it.

### Notes
- Documentation: `docs/vault/databases.md` (templates and new rows),
  `docs/vault/views.md`, `docs/vault/format.md`.

## [2.45.0] — 2026-10-03 — "database editing"

Database rows can now be edited from the web UI, in a view's table or in
a row's own note, one field at a time and without overwriting a change
made meanwhile. Pull the image and restart; at the first start the index
re-reads every note once, which takes a few seconds.

### Added
- **Edit database rows from a table view** — on a row you may write, a
  cell of a field the database's schema declares turns into its editor on
  click or Enter: the options of a select, a date picker, a number,
  checkboxes for a multi-select, a note picker for a relation, text for
  the rest (lists comma-separated). A checkbox toggles at once.
  - Only that field of the row is rewritten. If someone changed the same
    field since the cell opened, nothing is overwritten: the cell shows
    the current value and says so.
  - A value the schema refuses, or a row you may not write, leaves the
    cell as it was, with the reason.
  - The table looks as before, follows changes made elsewhere, and shows
    values holding wikilinks as links.
- **Property panel for database rows** — a note that is a row of a
  database shows its fields above the body, with the same editors: the
  schema's fields first, then the note's other fields, read-only. The
  `id`, which is the file name, is shown but not edited. `GET
  /api/v1/notes/<path>/fields` serves the panel.
- **Board views** — a view can be `as: board` with `group_by:` a select or
  checkbox field. When it lists a database, its columns follow the
  schema's options, empty ones included, then any other value, then the
  notes without one. Agents read a board as one list per column, and so
  does the web UI for now.
- **View data in the preview** — `POST /api/v1/preview` also returns each
  view as data (`views`): columns typed by the database's schema, rows
  with their fields, their links and whether the reader may edit them,
  and a board's columns. Each view's placeholder in the HTML carries its
  index (`data-view`). A database's schema is given only to a reader who
  may open the database note. Tables and lists render for agents as
  before.
- **Edit frontmatter fields over HTTP** — `PATCH
  /api/v1/notes/<path>/frontmatter` sets and removes keys of a markdown
  note and rewrites only their lines, so the rest of the frontmatter and
  the body stay as written.
  - `expect` checks each field against the value the client saw: 409 when
    that field changed, while a change to another field does not get in
    the way. `If-Match` remains the strict check on the whole note (412).
  - On a database row, a value that breaks the schema for the fields
    touched is refused (422, with the problems), as is a value that cannot
    be written so that every reader reads it back. A key whose YAML is too
    complex to edit line by line answers 400.

### Fixed
- **Frontmatter values that end with a quoted phrase** — a value such as
  `title: Sync v1.12 "Agent workflow"` lost its last quote in the note's
  title, the index, the views and every tool that reads fields, because
  any quote at either end was stripped; an escaped quote in a quoted title
  kept its backslash. A value is now unquoted only when it opens and
  closes with the same quote, and a single-quoted one turns a doubled
  quote back into one, as in YAML.

## [2.44.3] — 2026-10-03 — "outline headings"

Outlines now give headings exactly as written, so an agent can read a
section by the heading text it got from the outline. Pull the image and
restart; nothing to migrate.

### Fixed
- **Outlines keep inline code in headings** — a heading such as
  ``## Skill `deploy-lxc` created`` came out of an outline with spaces
  where the code was, and an agent that passed that text to
  `memory_get_section` got "heading not found". A heading made only of
  code was left out of the outline entirely.
  - The text now comes from the line as written, and so does the `id`,
    which matches the anchor of the rendered page again.
  - This affects `memory_get_outline`, a truncated `memory_get`,
    `memory_batch_get` in outline mode, the lite `hot_md` of
    `memory_bootstrap` and `memory_search` with `include_outline`.

## [2.44.2] — 2026-10-03 — "view hints"

Agents now learn when a read returns views without their rows. Pull the
image and restart; nothing to migrate.

### Fixed
- **Reads say when views are not computed** — an agent that bootstrapped
  with `mode: "lite"` and then read a `hot.md` section made of views got
  the view specs and no rows, with nothing telling it so.
  - `memory_get`, `memory_get_section` and `memory_batch_get` (content
    mode) add a `hint` with the number of view blocks left uncomputed and
    how to get their rows (`render_views: true`).
  - Outlines mark each section that holds views with `views: N`. That
    covers `memory_get_outline`, `memory_batch_get` in outline mode, a
    truncated `memory_get` and the lite `hot_md` of `memory_bootstrap`,
    which also carries a `hint`.
  - Directives v17 tell agents to read such sections with
    `render_views: true`, and without it when the note is to be edited.
  - A truncated `memory_get` with `render_views: true` now cuts the body
    with its views computed, not the file as stored.

### Security
- **brace-expansion 5.0.12 in the web UI's build tooling** — a development
  dependency, updated for the advisory on 5.0.9; it is not part of the
  built web UI. Still open, with no fix released: an advisory on `braces`
  3.0.3 (GHSA-vfj7-8cjw-p6xm), which Tailwind's file watcher and glob
  matcher use at build time on the project's own content globs.

## [2.44.1] — 2026-10-03 — "deps"

Two dependency updates in the web UI that clear open security advisories.
Pull the image and restart; nothing to migrate.

### Security
- **axios 1.20.0 and DOMPurify 3.4.16 in the web UI** — axios 1.18.1 had
  advisories for header injection through inherited headers and FormData
  headers, a prototype-pollution gadget in the Node HTTP adapter and
  ignored CIDR-form `NO_PROXY` entries; DOMPurify 3.4.15 one for event
  handlers left armed in subtrees an `afterSanitize` hook removes with
  `IN_PLACE`. The web UI runs axios in the browser (no Node adapter, no
  proxy settings) and DOMPurify without `IN_PLACE` or hooks, so none of
  them applies as used there; the update clears the alerts.

## [2.44.0] — 2026-10-03 — "views"

Notes can show live data: a ```` ```view ```` block lists other notes by
folder and frontmatter, computed every time the note is read. Pull the
image and restart; nothing to migrate.

### Added
- **Views** — a fenced `view` block holds a small YAML spec: `from` (the
  folder whose notes it lists), `where` (`"status in [open, done]"`
  strings or `memory_query`-style maps), `sort`, `columns`, `limit` and
  `as: table | list`, with `this.<field>` for the note's own fields and
  `today±Nd` for relative dates. The note keeps only the spec; the list is
  computed on every read, with the reader's own permissions.
  - The web UI shows the table in place of the block and renders it again
    when other notes change.
  - `memory_bootstrap` returns `hot.md` and the other session files with
    their views computed (the block stays, its result follows between
    `gosidian:view-result` markers) and a `views_etag` to pass in
    `known_etags`; `etag` stays the file's, for `if_match`.
  - `memory_get` and `memory_get_section` return the file as stored, or the
    computed views with `render_views: true`.
  - Directives v16 ask agents to leave sections made of views alone at the
    end of a task.
  See [docs/vault/views.md](docs/vault/views.md).
- **Open notes follow server changes** — a note open in the web UI reloads
  when it changes elsewhere; with unsaved edits it says so and offers a
  reload instead of losing the draft.

### Fixed
- **Full-path links resolve in the web UI** — a wikilink naming a note by
  its full path without extension (`[[folder/sub/note]]`) showed as a
  dangling link in the note view and the editor preview, though the note
  existed.
- **Lint and views** — `status-incoherent` no longer flags in-progress
  plans that `hot.md` lists through a view.

## [2.43.0] — 2026-10-02 — "schemas"

Database notes get a schema that gosidian checks. Pull the image and
restart; nothing to migrate. A database note written for 2.42.0 with
`fields` as a list of prose lines is reported by lint until its `fields`
become a map, see below.

### Added
- **Database schemas are checked** — a `type: database` note declares
  its fields as a map (`fields: {status: {type: select, required: true,
  options: [open, done]}, closed: {type: date}, …}`), with the types text,
  number, date, checkbox, select, multi-select, url, relation and list.
  Its rows, the notes directly inside its `source` folder, are held to it:
  - the new lint rule `database-field-invalid` (on by default) reports a
    row with an undeclared field, a missing required one, a value of the
    wrong type or an `id` that differs from the file name, and a database
    note whose schema does not parse;
  - `memory_create`, `memory_update`, `memory_edit`, `memory_append` and
    `memory_ingest` add a note to their result (`notices`) when the note
    just written breaks its schema, so the agent can fix it at once; the
    write itself is not refused;
  - `memory_bootstrap` lists the project's databases, with their fields
    and row count, in `databases`.
  Directives v15 tell agents about both. In a benchmark, agents closing an
  entry without this sometimes invented field names (`resolved:` for
  `closed:`) that a query on the declared field then missed; with it they
  wrote only the declared fields. See
  [docs/vault/databases.md](docs/vault/databases.md).

## [2.42.0] — 2026-10-02 — "backlogs"

A project's backlog can now be a database: one note per entry, with status,
priority and dates in the frontmatter, instead of one long note with a
section per entry. Pull the image and restart; nothing to migrate. Projects
that keep the old layout work as before.

### Changed
- **Directives v14: backlogs can be databases** — when a project's
  `docs/improvements.md` or `docs/bugs.md` is a note with `type: database`,
  the operational directives tell agents to file a new entry as its own note
  in the folder of the same name (`docs/improvements/IMP-NNN.md`), to read
  what is open with `memory_query` instead of a hand-written list, to keep
  `hot.md` free of such lists, and to write only the fields the database
  note declares. Agents pick the new directives up at their next
  `memory_bootstrap`. On a backlog of about 130 entries, agents asked what is
  still open went from about half of the open entries, copied from a list
  kept by hand, to all of them, with one `memory_query`.

## [2.41.6] — 2026-10-02 — "anchors"

Two fixes. Renaming a note no longer breaks the links that point at one of its
sections, and the web editor shows its conflict banner again when the note
changed elsewhere. Pull the image and restart; nothing to migrate.

### Fixed
- **Renaming a note keeps links to its sections** — a link that cites a
  heading or a block of the renamed note (`[[folder/note#Heading]]`,
  `[[note#^block|alias]]`) was left pointing at the old name, so every such
  link broke. The fragment now follows the note. A link written with `\|`
  inside a markdown table cell keeps that escape instead of splitting the
  cell, and links inside code fences and inline code are left as they are,
  as the index already ignores them.
- **The edit conflict banner shows up** — saving a note that changed
  elsewhere since you opened it should offer *Reload remote* or *Overwrite*,
  but the banner never appeared and an error message replaced the editor
  instead. The banner now appears and the editor keeps your draft.

## [2.41.5] — 2026-10-02 — "origins"

A small hardening patch for the trash. Pull the image and restart:
nothing to migrate.

### Security
- **A trash entry cannot be restored outside the vault** — the place a
  trashed note goes back to is decoded from the entry's name, and it was
  used as is: an entry named with `..%2F` would have been restored
  outside the vault. Entries are made from validated vault paths, so this
  was not reachable through the API; restore now refuses an origin that
  is not a plain vault path (no `..`, no absolute path, no hidden
  folder), and such an entry is listed to the owner only.

### Changed
- **Faster index tests** — the concurrency test of the link index runs
  20 rounds instead of 100: it still catches the old race every time,
  and under the race detector it drops from about 28 to 5 seconds.

## [2.41.4] — 2026-10-02 — "lifecycle"

Deleting, creating and restoring a project now keeps its access and the
MCP token scopes coherent, and a private project restored from the trash
comes back private. Pull the image and restart: nothing to migrate. Two
things to know: deleting a project now revokes the MCP tokens scoped to
it alone (tokens that list other projects just lose it), and a project
trashed before this release is the owner's alone in the trash and comes
back private, with the owner as admin.

### Security
- **A project restored from the trash keeps its access** — deleting a
  project dropped its visibility, member and team grants, so the trash
  brought it back under the default visibility: with the default
  `internal`, a private project restored by the owner became readable by
  every member, and the account that created it could no longer write
  to it nor restore it. The access now travels with the trashed folder
  and comes back with it. The trash also judges a deleted project on
  that saved access: only who could read it sees it, only who
  administered it (or the owner) restores or purges it; before, every
  member saw the name of every deleted project. A trashed note whose
  project is gone waits for the project to be restored, and a note
  trashed from an earlier project with the same name (deleted, or
  renamed away) stays the owner's: a project that takes the name later
  does not see it.
- **Deleting a project takes it out of the MCP token scopes** — a token
  scoped to a deleted project kept naming it, and a project created
  later with that name, maybe by someone else, fell into its scope.
  Deleting a project, from the web UI or `memory_delete_project`, now
  revokes the tokens scoped to it alone (an empty scope would mean every
  project) and removes it from tokens that list others. Creating,
  restoring or renaming a project onto a name that MCP tokens are still
  scoped to is refused.
- **A new project starts from a clean slate** — a project created with
  the name of a deleted one inherited what that one had left in the
  access store (the MCP delete never removed it): its visibility and its
  member grants, which then reached the new project, a personal project
  included. Creating a project now replaces any such leftover. Create,
  rename, delete and restore of projects are also serialized, so a
  creation can no longer slip into a rename half-way.
- **Trash ids are validated** — restore and purge refuse an id that is
  not a single name inside the trash directory.

### Changed
- **`memory_delete_project` uses the trash** — it deleted the project
  from disk at once, while the web UI moved it to the trash. It now
  takes the same path: with the trash on, the result carries the
  `trash_id`, and the project can be restored from the web UI with its
  access. The result also reports `tokens_revoked` and
  `tokens_narrowed`.

## [2.41.3] — 2026-10-02 — "links"

Links no longer look broken right after a write or a project rename, and
`status-incoherent` accepts any wikilink to the plan. Pull the image and
restart: nothing to migrate. `memory_lint` may report new
`status-incoherent` warnings: plans whose status is only a
`status:in-progress` tag are now checked too.

### Fixed
- **No false broken links right after a write** — a note was indexed in
  two steps: its links were stored first, unresolved, and resolved in a
  second transaction. `memory_lint` running in that window (in the same
  parallel call as a `memory_append`, say) reported every link of the
  note as broken, and the bootstrap's `broken_links`, the backlinks and
  the graph could miss them too. The window opened twice per write,
  since the file watcher indexes the note again. A note's links are now
  stored resolved, and the links that now reach it are resolved, in the
  same transaction.
- **Links written before their target resolve in every form** — when a
  note was created, only links naming it exactly (path, title or
  basename) were resolved: `[[plans/<basename>]]`,
  `[[<basename>#heading]]` or the frontmatter title, written in hot.md
  before the plan existed, stayed broken until the next restart. They
  now resolve as if the note had existed first.
- **Renaming a project no longer leaves links broken** — the rename
  indexes each note at its new path and then removes the old one, and
  the removal cleared the links that reached the old path: a link
  between two notes of the renamed project stayed unresolved until the
  next restart. Removing a note now resolves those links again, so they
  reach the note at its new path.
- **`status-incoherent` accepts any wikilink to the plan** — the rule
  looked in `hot.md` for the plan's full vault path, so `[[<basename>]]`
  (the form the templates use) and `[[plans/<basename>]]` were reported
  as missing although they resolve for `broken-wikilink` and the
  backlinks. hot.md's links are now resolved the same way, and the fix
  hint names a link that reaches the plan (the vault path when another
  note answers the bare name). The rule now reads type and status
  exactly as `memory_query` does: a `status:in-progress` tag counts when
  the note has no status field, and case is ignored. Plans whose status
  was only a tag were never checked, so a vault can see new warnings for
  in-progress plans that hot.md does not mention.

## [2.41.2] — 2026-10-01 — "renames"

Renaming a project from an agent now keeps its visibility and grants,
and the MCP tokens scoped to a project follow it when it is renamed.
Also: `gosidian token revoke <id>` works, `memory_search` says when
there are more hits, and notes created by `memory_append` get a
frontmatter. Pull the image and restart: nothing to migrate.

### Added
- **`memory_search` says when there are more hits** — when more notes
  match than `limit`, the result carries `truncated: true`, so an agent
  knows the list is not complete.

### Changed
- **`memory_append` creates notes with a frontmatter** — a markdown
  note created by an append (or by `POST /mcp/append`) had no
  frontmatter and failed lint with `frontmatter-missing`. It now starts
  with its title and its project as tag, unless the appended text
  begins with its own frontmatter.
- **Faster tests for contributors** — the accounts created by the
  `webauth` and `api/v1` tests hash at bcrypt's minimum cost; with the
  race detector those suites drop from 3-9 minutes to under one. Real
  password hashes are unchanged: the lower cost applies only inside a
  test binary.

### Fixed
- **`memory_rename_project` keeps the project's access** — the MCP
  rename moved the folder but not the project's settings, member grants
  and team grants: a private project renamed from an agent took the
  default visibility for projects without settings, and its members
  lost it. The MCP and the web UI rename now share one path: every check
  comes first (valid names, the source exists, the target is free), the
  settings move before the folder and back if the folder does not move,
  and settings left under the target name by a project that is gone are
  replaced rather than merged into the renamed one.
- **`gosidian token revoke <id>` and `GOSIDIAN_VAULT`** — the token id
  given as an argument was ignored (`token "" not found`); it is now
  accepted, anywhere among the flags, as are `--id` and, for `opt-in`,
  `--all`. The `token` and `user` subcommands also read the vault from
  `GOSIDIAN_VAULT` when `--vault` is not given, as the server does:
  inside the container they demanded the flag anyway.

### Security
- **MCP token scopes follow a project rename** — a token scoped to a
  project names it, and renaming the project left the token on the old
  name: it lost its project, and a later project taking that name, maybe
  someone else's, fell into its scope. A rename now rewrites the scope
  of the tokens that name the project, from the web UI and from
  `memory_rename_project` alike, and a rename onto a name that MCP
  tokens are still scoped to is refused. For the same reason, reusing a
  username now moves the old personal project even when MCP tokens are
  scoped to it: they follow it to the archived name.
- **Code scanning** — ranked search sizes its result buffers from the
  candidate pool instead of the requested limit. No change in behaviour.

## [2.41.1] — 2026-09-30 — "notices"

A restart no longer waits five seconds for MCP clients on protocol
2026-07-28, the notes gosidian adds to tool results now reach Claude
Code, and a `limit` above the maximum gets the maximum. Pull the image
and restart: nothing to migrate. The first restart after the upgrade is
still stopped by the old version, so it can be slow one last time.

### Fixed
- **Restarts no longer wait on a Streamable HTTP listen** — a client on
  protocol 2026-07-28 (Claude Code among them) keeps a
  `subscriptions/listen` request open on `/mcp` to receive
  notifications, and the shutdown of 2.40.1 did not end it: every
  restart waited its whole 5-second timeout with the port closed, and
  the log said `shutdown: still busy` on a `POST /mcp`. The listen now
  ends with the other streams, once the listeners are closed, and one
  that arrives after that ends at once; the client opens it again on the
  next process.
- **Notes on tool results reach Claude Code** — the notes gosidian adds
  to a tool result (an unknown argument, `project` merged into
  `projects`, a lowered limit) and the self-improve invitation were sent
  as a separate text block. A client that reads the structured content
  of a JSON result, as Claude Code does, never saw them. They now go
  into a `notices` list in the structured content and in its JSON text;
  a plain-text result still gets a text block.
- **A `limit` above the maximum gets the maximum** — asking
  `memory_search` for 500 results returned 20: a `limit` above the
  maximum fell back to the default, with nothing in the result to say
  so. The same happened in `memory_recent`,
  `memory_notes_by_importance`, `memory_refresh_hot`, `memory_todos`,
  `memory_hubs`, `memory_audit_tail` and `memory_query` (and `max_depth`
  of `memory_path`), and in `GET /api/v1/search`, `/notes`,
  `/note-titles` and `POST /api/v1/query`. Such a value is now lowered
  to the maximum, and the MCP result adds a note saying so.
- **Reusing a username gives the new account its personal project** —
  the new account got none, because the disabled account's personal
  project still held the name, and the old project was left private with
  no members. Now that project moves to the archived account's name
  (`<name>~disabled-<date>`), notes included, and the new account gets a
  fresh one; the audit records the rename as the admin's. The project
  moves only when the audit log shows it was provisioned as that
  account's personal project, with no project of that name renamed or
  deleted since, and nobody else can reach it: no member or team grant
  and no MCP token scoped to it. Otherwise it stays, and the answer to
  the creation says why the new account has none
  (`personal_project_warning`). The answer also names the personal
  project and where the old one went (`personal_project`,
  `archived_personal_project`), and **Admin → Users** shows both.
- **`memory_init_agent` no longer asks for what `user_hints` gave** —
  with every hint passed, the stub came back filled in, but the Claude
  Code prompts still listed all five placeholders with how to ask the
  user for them, and `suggested_questions` still asked for the language,
  the project type and the hot files. The prompts now list only the
  placeholders still open, and say to skip the step when none are; the
  suggested questions leave out those the hints answered.
- **The directives block no longer opens with a garbled comment** — the
  comment at the top of the directives template named its own
  placeholders, which were filled in there too, so every
  `directives_block` began with "parametrico solo su <project> e 13".
  The comment now describes them without naming them. Cosmetic: the
  directives themselves are unchanged, and so is their version.

## [2.41.0] — 2026-09-30 — "wiki"

`memory_lint` now warns about skills too large for `memory_get` to
serve whole, and no longer reports template placeholders as broken
links. The agent patterns gain a section on compiling sources into a
project wiki. Pull the image and restart: nothing to migrate.

### Added
- **`skill-oversize` lint rule** — `memory_lint` warns about a
  `type:skill` note larger than `memory_get` serves whole (24 KiB): an
  agent reading it gets the outline and the first chunk only, and can
  miss the steps that follow. Split such a skill into an entry note plus
  reference notes under `skills/<slug>/`. On by default.
- **Compiled ingestion in the agent patterns** —
  [Agent patterns](docs/mcp/patterns.md#compiled-ingestion-llm-wiki-pattern)
  describes how an agent turns a PDF, a web page, a transcript or a repo
  into a source note with provenance and deduplicated concept pages with
  the existing tools (`memory_query` on `sha256` and `aliases`,
  content-addressed attachments, backlinks and lint to close the loop),
  after Karpathy's LLM-Wiki pattern. Documentation only.

### Fixed
- **Template placeholders are not reported as problems** —
  `memory_lint` flagged every `{{PROJECT}}` in the scaffold templates as
  a broken wikilink or an unknown tag, burying the real issues, and the
  bootstrap counted those links in `maintenance.broken_links`. Targets
  and tags holding a `{{…}}` placeholder are now skipped; a real broken
  link inside a template is still reported.

## [2.40.1] — 2026-09-29 — "shutdown"

A restart now keeps the port closed for about two seconds, down from
about six when clients were connected. Pull the image and restart:
nothing to migrate. The first restart after the upgrade is still
stopped by the old version, so it is slow one last time.

### Fixed
- **Restarts no longer wait on clients that reconnect at once** — 2.40.0
  ended the live-update and MCP HTTP+SSE streams before shutting down,
  while the port was still open. Their clients came straight back to
  the process that was stopping, over a kept-alive connection, and
  opened a new stream or `memory_wait_changes` call; the shutdown then
  waited out its whole 5-second timeout with the port already closed.
  Now both listeners close first, keep-alives stop, and only then are
  the streams, the HTTP+SSE sessions and the `memory_wait_changes` calls
  ended, so their clients reconnect to the new process. A request that
  still holds the shutdown when its timeout ends is cut, and the log
  names it (`shutdown: still busy`).

### Changed
- **Image build retries module downloads** — `go mod download` in the
  Dockerfile tries up to four times, since the Go module proxy
  occasionally drops a download halfway.

## [2.40.0] — 2026-09-29 — "reconnect"

MCP clients on HTTP+SSE and the web UI's live updates now come through a
server restart. The instruction-file stub that `memory_init_agent`
writes moves to version 3, so each project's agent regenerates it once,
on its next `memory_bootstrap`, and the prompts now say how to replace a
stub already in the file. The owner can give the username of a disabled
account to a new one. Pull the image and restart: nothing to migrate.

### Added
- **The username of a disabled account can be reused** — disabling an
  account is final, and it used to keep its username for good: the owner
  could not give the name to a new account short of editing the accounts
  file with the server stopped. Creating an account in **Admin → Users**
  with that username now renames the disabled one to
  `<name>~disabled-<date>` and keeps it for the audit trail (new
  `user_archive` audit entry). The new account starts from nothing: it
  inherits no grant, team, token or personal project, and its
  predecessor's password and second factor still never sign in. The
  invite signup still refuses the name.
- **`memory_init_agent` picks the agent profile from the file name** —
  without `agent_profile`, `filename_hint` decides (`CLAUDE.md` →
  claude, `.cursorrules` or `.cursor/…` → cursor, `CONVENTIONS.md` or
  `.aider*` → aider) instead of always `generic`, and the response says
  which profile it used (`agent_profile`).

### Changed
- **Instruction-file stub v3** — `stub_version` goes from 2 to 3. The
  stub now names the `memory_bootstrap` fields as they are served
  (`hot_md` and `readme` objects, `stats`, `access`): 2.38.0 fixed that
  text without raising the version, so no existing stub picked it up. It
  also no longer quotes its own markers: the quotes inside its leading
  HTML comment closed the comment early, so agents that drop HTML
  comments from the instructions they load (Claude Code does) saw a
  fragment of it and no version marker, and a search for the end marker
  hit a quote first. The directives (v13) say to look for the marker in
  the file on disk. From now on the version rises with any change an
  agent would act on.
- **Tool-argument hints** — the "did you mean" hint for a misnamed
  argument prefers the declared name that differs only in case or
  `-`/`_`, so `Projects` points to `projects` rather than `project`.
  When `memory_search` gets both `project` and `projects`, which it
  merges into one wider filter, the result says so and lists the
  projects it searched.
- **Dependencies** — `github.com/mark3labs/mcp-go` 1.1.1 and
  `modernc.org/sqlite` 1.59.0 with `modernc.org/libc` 1.75.7 (same
  SQLite 3.53.4, faster memory routines on Linux).

### Fixed
- **HTTP+SSE clients survive a restart** — while the server starts it
  answered every request with `503`, the SSE stream too. An EventSource
  stops reconnecting at any answer but a `200`, so an MCP client on
  `/mcp/sse` whose reconnect landed in that window lost its stream for
  good: Claude Code kept showing the server as connected while every
  call failed with `Invalid session ID`, until a manual reconnect.
  During the startup scan a `GET` asking for `text/event-stream` now
  waits, up to 30 s, and gets its stream as soon as the server is
  ready; everything else still gets the `503`. Streamable HTTP clients
  were not affected, and remain the recommended transport.
- **Event streams are ended at shutdown** — the live-update and MCP
  HTTP+SSE streams stayed open until the process exited, and a graceful
  shutdown waited on them for its whole 5-second timeout with the web
  port already closed. They are now closed first. Other open
  connections can still hold the shutdown for up to 5 s.
- **`memory_init_agent` placeholders** — the stub's leading comment
  listed its placeholders by name, so they were filled in there too: a
  line repeating every value, with a multi-line hot-files list split
  inside the comment. The prompts named the same placeholders to say
  which ones the agent still had to fill, and given hints turned those
  names into values. The comment no longer lists them, the prompts keep
  the names and list the ones still open, and placeholders are filled
  in one pass.

### Security
- **Code-scanning findings** — search caps its limit at 500, the size of
  its candidate pool, so no allocation is sized by the caller's value;
  the export log strips newlines from the project name taken from the
  URL; the mirror's lock file and the benchmark's results file report
  their write and close errors. The OAuth error redirect was checked and
  left as is: it only ever goes to a redirect URI registered for the
  client (a loopback one may differ in port, RFC 8252).

## [2.39.0] — 2026-09-28 — "export"

Zip exports are back, and restarts are fast. A project, or the whole
vault, downloads as a zip that opens in Obsidian as the vault itself.
The index now remembers what it has already read, so a restart re-reads
only the notes that changed, and while the server starts it answers
with a retryable `503` instead of refusing connections. Pull the image
and restart: the first start migrates the index and re-reads every note
once (a few seconds on a vault of hundreds of notes); the next ones take
under a second.

### Added
- **Zip export of a project or of the vault** — **Projects → Export**
  downloads every file of a project (notes, attachments, canvases,
  bases, PDFs…), **Admin → Export vault** the whole vault (owner only).
  Hidden files and folders (`.gosidian` with the trash and the default
  state dir, `.git`, `.obsidian`), `node_modules` and symlinks are left
  out. Any signed-in account that can read a project may export it; the
  anonymous guest of open mode may not. The archive is built while it
  downloads, so the server holds one file at a time whatever the vault
  size; each account may export 10 times per 10 minutes, and every
  export is written to the audit log as `export` with the bytes sent.
  Endpoints: `GET /api/v1/projects/{name}/export.zip` and
  `GET /api/v1/admin/export.zip`, with the usual Bearer.

### Changed
- **Fast restarts** — every start re-indexed the whole vault. The index
  now keeps a hash of each note's content, and the startup scan
  re-indexes only the notes that changed since the last run: 0.7 s
  instead of 4.6 s on a 778-note vault in a benchmark, under half a
  second on a production host. The log line `scan complete in …` says
  how many notes were re-indexed. A release that changes how notes are
  indexed makes the first start re-read everything.
- **An answer while the server starts** — the port used to stay closed
  until the scan ended, so a reverse proxy answered `502` and MCP
  clients could give up. It now opens right away and, until the index
  is ready, answers every request with `503` and `Retry-After: 2`:
  `/healthz` reports `{"status":"starting"}`, browsers get a page that
  reloads itself, API and MCP clients the usual JSON error
  (`server.unavailable`). Health checks that require `"ok"` keep
  working; the container's start period covers the scan.

### Fixed
- **Live updates in the web UI survive a restart** — a browser closes
  its event stream for good on any non-`200` answer, such as a proxy's
  `502` during a restart, and the web UI stopped receiving live updates
  until a reload. It now reopens the stream with a growing delay.
- **Same-note links are no longer reported as broken** — a link to a
  heading of the note it sits in (`[[#heading]]`, `[[#^block]]`) works
  in Obsidian and in the web UI, but `memory_lint` flagged it as a
  broken wikilink and the bootstrap counted it in
  `maintenance.broken_links`, asking the agent for a cleanup with
  nothing to fix.
- **`/api/v1/query` has its own metrics label** instead of being counted
  under `/api/v1/other`.

## [2.38.0] — 2026-09-28 — "feedback"

A round of fixes from a real upgrade: an agent moving another instance
to v2.37.0 reported what got in its way, and each report was checked and
fixed here. Startup is several times faster, refused tokens and ignored
arguments now say why, and the settings page shows what the server
actually runs with. Pull the image and restart; nothing to migrate. One
behaviour change to know about: `gosidian user setup` no longer wipes
the accounts (see Changed).

### Added
- **`access` in `memory_self_stats` and `memory_bootstrap`** — every
  project the token reaches with its live level (`read` or `write`), and
  the level on the project being bootstrapped. A write-scoped token can
  still be read-only where its account holds only a read grant; agents
  now learn that before planning writes, not from the first refusal.
- **Unknown tool arguments are reported** — an argument a tool does not
  declare is still ignored, but the result now ends with a note naming
  it and the likely intended one (`Project` → `project`), and the server
  logs it. `memory_search` also accepts `project` as shorthand for
  `projects: [project]`; a misspelled filter no longer passes for an
  applied one.
- **`gosidian version`** (also `--version`) prints the build version.
- **Boot warning for orphaned tokens** — tokens whose owning account is
  missing or disabled are refused on every request; the log now lists
  them at startup.

### Changed
- **`gosidian user setup` resets the owner in place** — run with the
  owner's username (typically after a forgotten password) it sets a new
  password, and a new TOTP secret with `--totp`, keeping the account id,
  every other account and every static MCP token. Before, it replaced
  the whole accounts file with a new owner: member accounts were deleted
  and CLI tokens, which belong to the owner, were refused from then on.
  Any other username on an instance with accounts is refused; the old
  behaviour needs `--replace`.
- **Startup several times faster** — the server does not listen until
  the vault scan ends, and the scan made thousands of small SQLite
  commits, each synced to disk, plus a link resolution that rescanned
  the links table for every note. The index now uses
  `synchronous=NORMAL` (safe in WAL mode for a derived index), batches
  link updates per note and resolves links once after the scan: 30 s to
  4 s on a 773-note vault in a benchmark, 32–42 s to 9 s on a production
  host, and far more on slow disks where it took minutes. MCP clients
  with an open session now reconnect after a restart instead of giving
  up. The scan also drops notes whose file is gone.
- **A refused MCP token says why** — a valid token whose owning account
  was deleted or disabled gets `401` with `error="invalid_token"`, one
  whose account can read no project `403` with
  `error="insufficient_scope"`, each with an `error_description`, on
  `/mcp`, `/mcp/sse` and the byte endpoints; the server logs the cause.
  A wrong or revoked token still gets the plain `401`.
- **`memory_stale` with `exclude_closed`** now defaults to the
  bootstrap digest's 90-day cutoff, so the flag alone lists exactly what
  `maintenance.stale_count` counts; the response reports the cutoff used
  and whether `limit` cut the list.

### Fixed
- **Settings showed the file, not the running config** —
  `/api/v1/settings` ignored the `GOSIDIAN_*` environment, so features
  switched on by env (agent anchors, global projects, the git author…)
  showed as off, and the Projects page warned that `use_anchors` /
  `use_globals` had no effect when they did. It now returns the
  effective values plus `env_overrides`; the settings page shows those
  fields read-only, and a change to one is refused instead of being
  undone at the next start. Git push can be enabled when the remote
  comes from the environment.
- **Token lists** — `gosidian token list` and Admin → Tokens labelled
  every token without a project list `(admin)`, including the *inherit*
  tokens of restricted accounts. `(admin)` is now reserved to CLI and
  owner tokens, others read `(inherit)`; both lists show the owning
  account, and Admin → Tokens lists the projects of multi-project tokens
  (shown as `—` before).
- **`/.well-known/*`** paths gosidian does not serve returned the web UI
  page with `200`; with OAuth off that included the OAuth discovery
  documents, so MCP clients hit a parse error. They now return `404`.
- **MCP handshake version** — `serverInfo.version` was a fixed `0.1.0`;
  it is now the build version, as on `/healthz`.
- **Docs** — the shell example in the client setup page opens a session
  before calling `tools/list` (it got `404 Invalid session ID`); the
  bootstrap fields, the grant management rights of project admins and
  the scoped-token behaviour of 22 tool descriptions (an out-of-scope
  project is refused, not replaced) now match the server.

### Security
- **Owner-only projects through the v2.30 access-model upgrade** —
  upgrading from before v2.30 with member accounts made the private
  global project and the self-improvement project `internal`, with a
  write grant for every member. The migration now keeps them private
  without member grants, and the self-improvement project is made
  private at boot when it has no visibility yet. **Already on v2.30 or
  later with member accounts?** Open both projects' settings, set them
  to private and remove the grants you did not mean to give.
- **Owner password reset ends sessions** — `user setup` on the owner
  ends its web sessions and OAuth grants, since the old password may
  have leaked; static MCP tokens keep working.
- **Settings for members** — members see the git remote without the
  credentials a URL may carry.
- **Two-factor policy** — saving unrelated settings no longer pushes the
  file's two-factor policy live over one set by the environment.

## [2.37.0] — 2026-09-26 — "query"

Notes can be selected by their frontmatter — status, type, dates,
importance, any field — with one call from an agent or one window in the
web UI. Everything stays deterministic: no model, no new dependency.
Pull the image and restart; the search index gains a table at boot and
the startup scan fills it, nothing to migrate by hand (an older binary
started on the new index keeps working and ignores the table).

### Added
- **`memory_query`** (MCP) — a Dataview-like filter for agents: `where`
  lists conditions `{field, op, value}` (`eq`, `ne`, `in`, `exists`,
  `lt`, `lte`, `gt`, `gte`, `contains`), all required. ISO dates and
  numbers compare as such, text ignores case, a list field matches
  element by element, and a namespaced tag counts as a field when the
  note has none — `status:draft` answers `status = draft`, which matters
  on vaults that state status or type only as tags. `sort` by a field or
  by path, title or modification time, `fields` to return (default: the
  ones filtered and sorted on), `total` and `truncated`; the same scope
  and hidden-project rules as the other read tools, and part of the
  `core` profile. The frontmatter is read with gosidian's forgiving
  parser, so notes that strict YAML rejects (an unquoted colon in a
  description) still answer. 58 tools.
- **Query window** in the web UI — Menu → Query (or `/query`): one row
  per condition, optional project, sort and fields, results as a table
  whose titles open the notes. The whole query lives in the URL, so it
  survives a reload and can be shared as a link. Backed by
  `POST /api/v1/query`, scoped to the projects the account can read.

### Changed
- **`memory_plans` and `memory_notes_by_importance` answer from the
  index** instead of loading every note. `memory_plans` also finds and
  reports a status stated only as a `status:` tag, and points to
  `memory_query` for other filters: in a test with a real agent, the
  full list of 87 closed plans (36 KB) made it miss three of the seven
  it was asked for, while one `memory_query` call returned exactly
  those seven.
- **Directives v12** — frontmatter questions go to one `memory_query`
  call instead of listing notes by tag, reading their frontmatter and
  filtering by hand.
- **Docs** — semantic search stays deferred: the retrieval benchmark
  found no answer it would fix, since agents recover the paraphrases
  lexical search misses (FAQ roadmap); the README no longer lists a
  published benchmark among the gaps.

## [2.36.1] — 2026-09-26 — "hygiene"

`hot.md` goes back to being a short cache of the current state, and the
Claude Code hook stops sending it twice. Nothing is taken out of the
memory: the change is about what an agent pays for the same text. Pull
the image and restart; nothing to migrate. Agents pick up the new
directives at their next `memory_bootstrap`.

### Changed
- **Directives v11: `hot.md` is rewritten, not appended to** — at the end
  of a task an agent rewrites the sections of `<project>/hot.md` (focus,
  closed plans, recent decisions) as the cache of the current state: a
  Current focus of a few lines, the chronicle in `log.md`. On a real vault
  6 of 11 projects had let `hot.md` grow into a release history, up to
  20 KiB, paid again in every bootstrap.
- **Earlier grooming signal** — the `hot-oversize` lint rule and the
  bootstrap's `maintenance.hot_oversize` now fire past 8 KiB instead of
  16 KiB. The bootstrap still serves `hot.md` whole up to 16 KiB, as
  before, so the earlier signal asks for grooming without taking content
  out of the payload. `[lint] hot_oversize_bytes` still overrides it.
- **The Claude Code hook no longer sends `hot.md` twice** — at
  `SessionStart` a `hot.md` that fits `GOSIDIAN_HOOK_FOCUS_BYTES` (6000)
  is injected whole instead of its Current focus alone, and the
  `memory_bootstrap` reminder carries its etag in `known_etags`, so the
  bootstrap answers `unchanged: true` instead of repeating it. A larger
  `hot.md` is injected as its focus excerpt, as before.

## [2.36.0] — 2026-09-26 — "mirror"

A local, read-only copy of one project next to an agent, kept in sync
by the `gosidian` binary and the Claude Code hooks, and the benchmark
runs that measured what it saves. The mirror is off until a project
admin turns it on. Pull the image and restart; nothing to migrate.

### Added
- **Local read-only mirror, opt-in per project** —
  [guide](docs/mcp/mirror.md). A project admin turns on the new
  `allow_local_mirror` flag (Projects → `mirror`, off by default); then
  `GET /mcp/manifest?project=` lists the notes a token can read in that
  project (path, ETag, size, modification time, title) under the same
  rules as the MCP tools — token scope, the owner account's live access,
  hidden files and projects hidden from MCP left out — and every listing
  is audited (`mirror_sync`). A copy of the notes lives on another
  machine: a revoked token cannot delete it.
- **`gosidian mirror sync | status | purge`** — keeps that copy in
  `.gosidian/mirror/<project>/` under the working directory: read-only
  files with the server's modification time, only changed notes
  downloaded, removed notes deleted, a lock against concurrent syncs,
  `MIRROR.md` (what the folder is, how to write) and `<project>/_index.md`
  (every note from the most recent, with title, path and tags).
  Configuration from flags, the environment or `.claude/gosidian.env`;
  the token is never written to disk; a warning when the folder is not
  git-ignored.
- **The Claude Code hooks keep the mirror** — with `GOSIDIAN_MIRROR=1`,
  `SessionStart` starts `gosidian mirror sync` in the background (the
  session does not wait) and tells the agent where the copy is, when it
  was last synced and how to read it (start from `hot.md`, `README.md`
  and `_index.md`, prefer the newer of two notes, never edit the files,
  write through MCP); a new `PostToolUse` hook on the gosidian write
  tools syncs again so the agent's own writes show up.
- **What the mirror saves, measured** — reads from the mirror cost about
  what reads through MCP cost; gosidian's extra cost is fixed per
  session (the bootstrap and the tool schemas). An agent that reads the
  mirror without the gosidian MCP server avoids it: $0.085 against $0.141
  per five-question session in the benchmark, without losing accuracy. An
  agent that also has the MCP server and bootstraps first, as the
  CLAUDE.md stub asks, costs about the same with or without the mirror.
- **Benchmark: larger vaults, other vaults, whole sessions** —
  `go run ./bench/scale` builds a copy of the benchmark vault seven times
  larger (files plus orientation cost 23% more there, gosidian 3%: the
  gap narrows from 2.9× to 2.4×); the level-A harness runs on any vault
  (`-vault`, `-questions`, `-project`, `-projects`), and the report adds
  aggregate figures from a private real vault of 678 notes (gap 1.9×,
  accuracy comparable); `mirror`, `mirror-mcp` and `hooks-mcp` run the
  mirror and the hooks with the real binary and hook script;
  `-per-session N` asks several questions per session, as a working
  session does; sessions record their tool calls. See
  [docs/benchmark.md](docs/benchmark.md).

### Fixed
- **`/mcp/download` served notes of projects hidden from MCP** to tokens
  that could otherwise read them: a project with `hidden_from_mcp` is now
  `404` there too, as in the MCP tools.

## [2.35.0] — 2026-09-26 — "benchmark"

A public, reproducible benchmark of how well agents find things in a
gosidian vault, and the search changes it led to. The default keeps
serving the full memory; the one setting that saves tokens by leaving
context out is an opt-in per project. Pull the image and restart; nothing
to migrate.

### Added
- **Retrieval benchmark** — [`bench/`](bench/README.md) and
  [`docs/benchmark.md`](docs/benchmark.md): a vault of 87 notes of a
  fictional team (some notes in Italian), 50 questions in seven
  categories with the notes that hold each answer, and two levels.
  **Level R** (`go run ./bench/retrieval`, no model, seconds) indexes the
  vault with the server's own code and reports where `memory_search`
  ranks the right notes: R@5 0.69 text only, 0.71 ranked, 0.93 with
  `any_of` phrasings; the queries were written by an agent that saw only
  the questions. **Level A** (`go run ./bench/agents`) runs isolated
  headless Claude Code sessions that answer the questions with the files
  only or with gosidian over MCP: 97% against 100%, the difference being
  paraphrases the filesystem agent gives up on, at about three times the
  tokens per session. Results are published by configuration, including
  the unfavourable ones; consistency tests run with `go test ./...`.
- **`lean_read_bootstrap` project flag** (off by default; Projects →
  `lean-read`) — tokens that cannot write to the project get only the
  reading sections of the directives (`directives_scope: "read"`) and
  only the download path among the attachment capabilities: about 1,750
  tokens less per bootstrap, 28% less per session in the benchmark. It
  leaves out context about how the memory is organized, so it stays off
  unless a project chooses it; write tokens always get the full payload.

### Changed
- **Query stemming** — every search word also matches the indexed words
  that share its English Porter stem ("retry" finds "retries" and
  "retried", never "retrieval"; "naming" finds "named"), on top of what
  the word alone matches, so no search loses a result. The stems come
  from SQLite's own FTS5 porter tokenizer; no new dependency, no reindex.
- **Longer search snippets** — 24 tokens around the match instead of 12
  in `memory_search` and the web search, and the tool description asks
  agents to read the note before reporting a number, a date or a list:
  the only wrong gosidian answers in the benchmark came from a snippet
  that stopped halfway through the fact.

## [2.34.0] — 2026-09-25 — "search"

`memory_search` ranks better and no longer misses notes that a project
filter should have found. Everything stays lexical and deterministic: no
model, no external service. Pull the image and restart; the search index
upgrades itself at boot (the startup scan refills it, a few seconds).

### Added
- **Ranking with explained scores.** The index splits each note into
  title, frontmatter and body. Hits are ranked by weighted BM25, a title
  factor (up to ×1.5 by the share of query words found in the title) and
  small bounded structural factors: backlinks, `importance`, recent
  edits and the `pinned` tag push up, `status:archived` pushes down. The
  structural factors stay gentle on purpose, so hub notes such as a log
  that every template links do not outrank a specific note. Every MCP
  hit carries `score` (relative to the best hit of the response,
  1 = best) and `why`, the signals behind it.
- **`any_of` on `memory_search`** — up to 8 alternative phrasings
  (synonyms, translations, other forms) searched alongside `query` and
  fused by reciprocal rank; `why` shows which phrasings matched. The
  search stays lexical: the agent, which already knows that "secrets"
  and "credentials" are related, supplies the vocabulary in one call.
- **`gosidian_search_queries_total{surface, result}`** — a Prometheus
  counter of searches that returned hits or nothing, for the MCP tool and
  the web search. Counts only, never the query text.

### Fixed
- **Filtered searches lost matches that exist.** Project and access
  filters ran after the index had cut the vault-wide ranking, so a small
  project's notes vanished whenever larger projects outranked them — a
  query could return nothing for a word present in the project. The
  filter now runs inside the index query for `memory_search` (token
  scope, `projects`, hidden projects), the web search and the wikilink
  autocomplete. It affected every non-owner account and every
  project-scoped token.

## [2.33.0] — 2026-09-25 — "hooks"

The two things an agent forgets most — reading `hot.md` at the start of
a session and leaving a trace at the end — no longer depend on
discipline: a Claude Code hooks package does both over HTTP, and the
server gained the append endpoint it needs. Pull the image and restart;
nothing to migrate.

### Added
- **`POST /mcp/append?path=`** — append-only write to a note for callers
  that hold a bearer token but no MCP session. It runs the very same
  pipeline as `memory_append` (per-note lock, `If-Match` → 412,
  separator-aware merge, size and rate limits → 413/429, index, audit,
  live events), now shared by both; write scope required, 404 outside
  the token's projects, 403 without write access on the project, body
  capped at the note size limit. The bootstrap advertises it as
  `capabilities.attachments.append_endpoint_hint`.
- **Claude Code hooks** — [`contrib/claude-code/`](contrib/claude-code/README.md):
  one script plus a `settings.json.example`. At `SessionStart` it injects
  the **Current focus** of `<project>/hot.md` into the context (and this
  session's checkpoint after a resume or a compaction) and reminds the
  agent to run `memory_bootstrap`; at `PreCompact` and `SessionEnd` it
  appends a digest built without any LLM — first prompt, turns, tools,
  files touched, last assistant message — to
  `<project>/sessions/<date>-<id>.md`; `Stop` and a one-line pointer in
  `log.md` are opt-in. Tolerant of malformed transcript lines, never
  blocks Claude Code, ships with a fake-server test harness. Requires
  bash, curl and jq.

### Changed
- README, docs index and FAQ roadmap aligned with the access model,
  teams, restricted accounts, self-service tokens and the hooks; the
  [agent patterns](docs/mcp/patterns.md), [client setup](docs/mcp/client-setup.md),
  [tools](docs/mcp/tools.md) and [upload flow](docs/mcp/upload.md) pages
  document the hooks and the append endpoint.

## [2.32.0] — 2026-09-25 — "accounts"

New accounts start with nothing but their own project, every account
mints its own MCP tokens, and the web UI calls roles Admin, User and
Read-only. Pull the image and restart; nothing to migrate — accounts that
already exist are not restricted.

### Added
- **Restricted accounts** — an account created from now on (Admin → Users,
  invite, LDAP) starts *restricted*: it ignores project visibility and
  sees only what it is granted, directly or through a team. The owner
  lifts the flag from Admin → Users (*restricted* / *open*); the
  creation form has the checkbox, checked by default.
- **Personal project** — unless switched off in Settings → Project
  access, a new User account gets a private project named after it where
  it is admin, so it can work and point an MCP client at it from the
  first login. The owner can provision one by hand (*+ personal*).
- **Project-creation capability** — per account (*creates* /
  *no create*), withdrawn from Admin → Users; `POST /api/v1/projects`
  honours it.
- **Self-service MCP tokens** — every account mints its own from
  Settings → My MCP tokens: *inherit* follows the account's live access,
  later grants included; *custom* pins a subset of the projects visible
  now; read-only accounts mint read tokens only; every token is narrowed
  on each request to what the account may read and write. OAuth logins
  are listed there too and can be revoked. Endpoints:
  `GET`/`POST /api/v1/me/tokens`, `DELETE /api/v1/me/tokens/{id}`.
- **API** — `restricted`, `can_create_projects` and `personal_project`
  on the users list and on `/api/v1/me/access`;
  `PATCH /api/v1/admin/users/{id}` accepts `restricted` and
  `can_create_projects`, creation accepts both;
  `POST /api/v1/admin/users/{id}/personal-project`; `personal_projects`
  in `/api/v1/settings`.

### Changed
- Roles read **Admin** (owner), **User** (member) and **Read-only**
  (guest) throughout the web UI; the stored values are unchanged.
- An OAuth consent given without picking projects is an *inherit* grant
  for every account, narrowed live, instead of a snapshot of the projects
  visible at consent time.
- Docs: [authentication & roles](docs/web-ui/authentication.md),
  [settings](docs/web-ui/settings.md) and
  [MCP authentication](docs/mcp/authentication.md) cover restricted
  accounts, personal projects and self-service tokens.

### Fixed
- Signing out and back in as a different account in the same tab no
  longer shows the previous account's tree, recently viewed notes and
  window layout while the new account's requests are in flight: the
  per-account client state is dropped on sign-out and when the account
  differs from the last one seen in that browser.

## [2.31.0] — 2026-09-25 — "teams"

Grants can now go to teams, and the accounts that administer a project
manage who can use it. Pull the image and restart; nothing to migrate.

### Added
- **Teams** — a team groups accounts so one grant per project covers all
  of them; an account's effective level is the highest of its direct
  grant and its teams' grants, capped by the role. **Admin → Teams**
  (owner) creates teams, adds accounts and grants projects at
  read/write/admin. Renaming a team follows through everywhere,
  deleting it drops its grants and leaves the accounts untouched,
  disabling an account removes it from every team, and renaming or
  deleting a project keeps the team grants in step.
- **Delegated access management** — besides the owner, any account
  holding the admin level on a project changes its account and team
  grants from the new **Access** window (Projects → the "accounts · teams"
  counter). Anyone who can read the project may open it to see who has
  access; only admins see the candidates and the controls. Making a
  project public stays the owner's alone.
- **API** — `GET /api/v1/projects/{name}/access` (grants of accounts and
  teams, with the candidates for admins), `PUT`/`DELETE
  /api/v1/projects/{name}/teams[/{team_id}]`, the existing `/members`
  routes now open to project admins,
  `/api/v1/admin/teams[/{id}[/users[/{user_id}]|/grants[/{project}]]]`
  (owner). Access views report team-derived levels as
  `team:<name>:<level>`; project payloads carry `teams_count`; audit
  actions `team_*` and `project_team_*`.

### Changed
- Admin → Users → **View** labels levels inherited from a team as
  `team <name> (<level>)`.
- Docs: [authentication & roles](docs/web-ui/authentication.md) covers
  teams, delegation and the access endpoints.

## [2.30.0] — 2026-09-25 — "project access"

Who may do what on a project is now decided on the project itself, and
the web UI shows it. Every project has a **visibility** that says who may
*read* it; per-account **grants** say who may *edit* it or change its
settings. The global *member scope* switch is gone. Existing
installations are converted once at the first start and nobody loses
access they had. Pull the image and restart.

### Added
- **Visibility per project** — `private` (only accounts holding a grant,
  plus the owner), `internal` (every member account) or `public` (every
  signed-in account, guests included). Visibility grants reading only.
- **Grants at three levels** — `read` opens a project whatever its
  visibility, `write` also creates, edits and deletes notes and
  attachments, `admin` also changes the project's settings, renames and
  deletes it. Writing always takes a grant; the role stays the ceiling
  (guests read at most, the owner is admin everywhere) and the account
  that creates a project becomes its admin. Making a project public is
  the owner's alone.
- **Web UI cues** — a lock (private) or globe (public) next to project
  roots in the sidebar and in **Projects**, your own level on every
  project row, a visibility selector for project admins, a counter of
  the accounts holding a grant, levels read/write/admin in **Members**
  with a note on what the visibility already gives, an **Access** column
  in **Admin → Users** with a **View** button listing which projects an
  account sees, at which level and why, a `member` badge in the top bar
  with the account's reach, and the "new note" button only where you may
  write. **Settings → Project access** holds the default visibility for
  projects created from now on.
- **API** — `GET /api/v1/me/access` (the caller's effective access with
  the reasons) and `GET /api/v1/admin/users/{id}/access` (the same for
  any account, owner-only); project payloads carry `visibility`, `access`
  (the caller's level) and `members_count`; `PUT /api/v1/projects/{name}`
  accepts `visibility`; `GET /api/v1/admin/users` reports how many
  projects each account can read and write; `default_visibility` in
  `/api/v1/settings`. `memory_list_projects` reports the visibility and
  `memory_create_project` pins the default on the new project.

### Changed
- Changing a project's settings, renaming or deleting it requires the
  `admin` level on that project (a write grant no longer suffices).
- The `public` project field stays as an alias (`true` → public, `false`
  → internal) for older clients; new code reads `visibility`.
- Docs: [authentication & roles](docs/web-ui/authentication.md) rewritten
  around visibility and grants, with the upgrade notes;
  [settings](docs/web-ui/settings.md) and [MCP authentication](docs/mcp/authentication.md)
  updated.

### Removed
- The global `member_scope` setting (Settings → Member scope and the
  `member_scope` field of `/api/v1/settings`). It is read once by the
  migration below and then dropped from `projects.json`.

### Notes
- **Upgrade**: at the first start `projects.json` is converted once —
  `public` projects stay public; the others become internal (or private
  when member scope was on); memberships become grants with the same
  level; when member scope was off, every member account receives a
  write grant on every existing project, so nobody loses access. New
  projects default to internal on an upgraded installation and to
  private on a fresh one; writing a project created *after* the upgrade
  takes a grant. Nothing else to migrate.

## [2.29.1] — 2026-09-25 — "access scoping"

Security patch. The centralized read predicate that gates every REST
read did not cover two surfaces derived from it: the Server-Sent Events
stream and the MCP tokens owned by member and guest accounts. Both are
now bound to what the account may currently see. A small web UI fix
rides along. Pull the image and restart; nothing to migrate.

### Security
- **SSE stream scoped to the account** — `GET /api/v1/events` forwarded
  every published event to every authenticated subscriber, so a guest, or
  a member outside a project under `member_scope = members`, learned the
  paths of private notes and the names of private projects from the
  `note`, `tree` and `sidebar` frames about them. Each frame is now gated
  by the same read predicate as the REST API on the project it names
  (frames naming none go to the owner only); the account is re-resolved
  per frame, so a demotion applies at the next event and a disabled
  account ends the stream.
- **MCP tokens narrowed to their owner's live access** — a static token
  or OAuth grant recorded the projects and scopes granted at creation and
  nothing revisited them afterwards: a membership removed or downgraded
  to read, or `member_scope` switched to `members`, left the grant
  intact, and a consent given under `member_scope = all` had enumerated
  every project. Every request now intersects the token's projects with
  what the owning account may read, drops the write scope when it may
  write none of them and narrows it per project when it may write only
  some; an account that no longer resolves fails closed, and an account
  with no readable project left is refused. Tokens owned by the owner
  account or minted from the CLI are unchanged.

### Fixed
- **Menu windows have a title** — Search, Graph, Projects, Tags, Trash,
  Settings and Admin opened from the sidebar, the top bar or the command
  palette carried no window title, so the tabs view showed them as blank
  tabs; the menu label is now the window title.

### Changed
- Docs: [authentication](docs/mcp/authentication.md) states that static
  tokens are owner-only (members and guests connect through OAuth grants)
  and describes the live intersection above.

## [2.29.0] — 2026-09-25 — "OAuth 2.1"

gosidian can now be added as a custom connector on claude.ai and Claude
Desktop, as a ChatGPT connector, and to Claude Code without pasting a
bearer token: an opt-in OAuth 2.1 authorization server built into the
binary runs the MCP authorization flow end to end and turns every consent
into an ordinary, revocable MCP token. Off by default — nothing changes
for existing bearer tokens. The README now says where gosidian is listed
and how it compares with neighbouring projects.

### Added
- **OAuth 2.1 authorization server** — with `[oauth] enabled = true` and
  `issuer = "https://…"` (env `GOSIDIAN_OAUTH_ENABLED`,
  `GOSIDIAN_OAUTH_ISSUER`) gosidian publishes the discovery documents
  (`/.well-known/oauth-authorization-server`,
  `/.well-known/oauth-protected-resource[/mcp]`), every `401` from the MCP
  endpoints carries `resource_metadata` and `scope`, and clients identify
  themselves with a Client ID Metadata Document (claude.ai, Claude Code)
  or through Dynamic Client Registration (`/oauth/register`; public
  clients only, PKCE S256 mandatory, redirects HTTPS or loopback, optional
  `oauth.allowed_redirect_hosts`). `/oauth/authorize` sends the browser to
  a consent screen in the web UI (`/oauth/consent`, behind the normal
  login and second factor) where the user picks the projects and whether
  the client may write; guests can grant read only. A consent becomes an
  MCP token record (`<client> · oauth`) listed and revocable in
  Admin → Tokens and swept by the user-disable cascade; access tokens
  (`gsa_…`, 1 h) live in memory and resolve to that grant, refresh tokens
  (`gsr_…`, 30 days) rotate on every use and a replayed one revokes the
  grant. `/oauth/revoke` (RFC 7009), per-IP rate limits on the
  unauthenticated endpoints, audit actions `oauth_client_register` /
  `oauth_grant` / `oauth_refresh` / `oauth_revoke`, registered clients in
  `oauth_clients.json` in the state dir, metadata documents fetched behind
  an SSRF guard. Verified end to end against a claude.ai custom connector
  and `claude mcp login`.

### Changed
- README: a "Listed on" line (MCP Registry entry, Glama score badge,
  mcpservers.org badge) and a "Compared to similar projects" section that
  places gosidian against Obsidian MCP bridges, markdown memory servers,
  client-side wiki skills, agent memory services and note apps with
  community MCP servers, gaps included.
- Docs: [authentication](docs/mcp/authentication.md) gains the OAuth
  section, [client setup](docs/mcp/client-setup.md) describes the
  claude.ai custom connector and `claude mcp add … --transport http`
  without a header, [configuration](docs/configuration.md) and
  [deployment](docs/deployment.md) cover `[oauth]` and the public issuer
  behind a reverse proxy. The MCP tool count reads 57 everywhere.

### Notes
- Upgrade: pull the image and restart; nothing to migrate. OAuth stays
  off until you set `[oauth] enabled = true` **and** an `issuer` — the
  exact public HTTPS URL clients will use (the MCP URL to enter in
  claude.ai is `<issuer>/mcp`). Loopback and plain-HTTP deployments keep
  using bearer tokens.
- A restart invalidates the in-memory access tokens; clients refresh
  transparently on the next `401`. Grants survive restarts in the state
  dir.
- Claude Code: `claude mcp add gosidian https://<issuer>/mcp --transport http`
  (no `--header`), then `/mcp` or `claude mcp login gosidian` to log in
  through the browser; `--no-browser` prints the URL on headless hosts.

## [2.28.0] — 2026-09-21 — "streamable HTTP"

The MCP server now speaks the current MCP transport: `POST /mcp` on the
web port, next to the legacy HTTP+SSE endpoint at `/mcp/sse`, which stays
as it is with no removal date. Same bearer tokens, same tools, same
project scoping — point Claude Code at `/mcp` with `--transport http` and
nothing else changes. gosidian is also listed in the official MCP
Registry from this release. No migration: existing SSE clients keep
working unchanged.

### Added
- **Streamable HTTP transport** — `POST /mcp` serves JSON-RPC over the
  current MCP transport (protocol revisions 2024-11-05 through
  2026-07-28). The standalone `GET /mcp` stream answers `405` because
  gosidian sends nothing server→client — change events travel inside
  `memory_wait_changes` — so no long-lived connection sits behind a
  reverse proxy. Wire Claude Code with
  `claude mcp add gosidian http://<host>:8080/mcp --transport http --header "Authorization: Bearer …"`;
  a `.mcp.json` entry takes `"type": "http"`. `/mcp/sse` and the legacy
  standalone SSE listener (`GOSIDIAN_MCP_ADDR`) are unchanged.
- **Listed in the official MCP Registry** — the repository ships a
  `server.json` describing gosidian as an OCI package on GHCR with the
  Streamable HTTP transport, the image carries the
  `io.modelcontextprotocol.server.name` label the registry uses to verify
  ownership, and every release tag publishes
  `io.github.daniele-chiappa/gosidian` from CI (GitHub OIDC, no stored
  secret). The entry is for discovery: gosidian is a server you run (vault
  volume, token from the web UI), so registry clients still follow the
  [client setup](docs/mcp/client-setup.md). A `glama.json` claims the
  Glama listing.
- **`mcp.disable_dns_rebinding_protection`** (env
  `GOSIDIAN_MCP_DISABLE_DNS_REBINDING_PROTECTION`, default `false`) — both
  MCP endpoints refuse with `403` a request that arrived on a
  loopback-bound connection with a `Host` header that is not a localhost
  value (the transport library's DNS-rebinding guard, on `/mcp/sse` since
  v2.24.0 and now documented). Containers and LAN listeners never trip
  it; a same-host reverse proxy forwarding over `127.0.0.1` with the
  public `Host` does — send `Host: localhost` or set the flag.

### Fixed
- **MCP correlation id is per session again** — both transports run the
  context hook once per JSON-RPC message, so the id meant to tag one
  session's mutations in the audit log and in git auto-commits was minted
  per call, and the two guards keyed on it — the `memory_wait_changes`
  one-waiter rule and the self-improve nudge budget — never applied. The
  id is now derived (hashed) from the transport session id: stable for an
  SSE connection or a Streamable HTTP `Mcp-Session-Id`; sessionless
  messages keep a fresh id.
- **MCP responses opt out of proxy buffering** — `/mcp` and `/mcp/sse`
  send `X-Accel-Buffering: no`, so an nginx-style proxy with
  `proxy_buffering on` no longer holds the SSE stream (only
  `/api/v1/events` had it).

### Changed
- Tool hints describe `/upload`, `/download` and the ingest ticket
  relative to the MCP base URL ("drop a trailing `/sse`") instead of
  "your /sse URL"; `gosidian token create` prints the `--transport http`
  command; the boot log names both endpoints.
- Docs: [client setup](docs/mcp/client-setup.md) rewritten around
  `--transport http` (Claude Code, Zed, Cursor/Continue, stdio through a
  bridge, registry), [deployment](docs/deployment.md) notes for same-host
  proxies and buffering, [development](docs/development.md) → Releasing
  describes the registry publish step.

### Notes
- Upgrade: pull the image and restart; nothing to migrate. Clients on
  `/mcp/sse` need no change. To switch a Claude Code client:
  `claude mcp remove gosidian`, then the `claude mcp add … --transport http`
  command above.
- `GET /mcp` returning `405` is by design, not a misconfiguration.

## [2.27.0] — 2026-09-20 — "two-factor recovery"

A lost authenticator is no longer a dead end: TOTP enrolment now hands out
single-use recovery codes, the owner can reset any user's second factor
from the admin page, and a CLI command does the same for every account —
the owner included — while the server keeps running. Also in this
release: the `memory_stale` MCP tool finally agrees with the bootstrap
maintenance digest. No migration; the accounts file gains a per-user
`recovery_codes` list the first time a code set is minted.

### Added
- **Two-factor recovery codes** — confirming a TOTP enrolment
  (`POST /api/v1/totp/confirm`, now `200` with the codes instead of `204`)
  issues **8 single-use codes** (`xxxxx-xxxxx`, bcrypt-hashed at rest),
  accepted in the login's second-factor field in place of a TOTP and
  consumed on use. The login response flags `recovery_code_used` and
  `user.recovery_codes_remaining` (also on `/api/v1/me`); the web UI shows
  a banner after such a login and lets the user regenerate the set from
  Settings by entering a current TOTP (`POST /api/v1/totp/recovery-codes`).
- **Two-factor reset for a lost authenticator** — the owner clears a
  user's secret and recovery codes from Admin → Users
  (`DELETE /api/v1/admin/users/{id}/totp`, audited as `totp_reset`); the
  per-user policy and the sessions are untouched, so under a `required`
  policy the user simply re-enrols at the next login. The new
  `gosidian user totp-reset --username <u>` command does the same for any
  account, the owner included, with the server running (in Docker:
  `docker exec <container> /gosidian user totp-reset --vault /vault --username <u>`).
  `gosidian user setup --totp` prints the owner's recovery codes after
  the QR.
- **Audit actions** `totp_enroll`, `totp_disenroll`, `totp_recovery_used`,
  `totp_recovery_regen`, `totp_reset`.
- **`memory_stale` agrees with the maintenance digest** — the tool
  returns a `closed` flag per note (tagged `status:done` /
  `status:archived`) and accepts `exclude_closed: true`, which lists
  exactly the notes that `memory_bootstrap`'s `maintenance.stale_count`
  counts (closed plans age by design and were never counted there, but
  the tool listed them). Default output is unchanged apart from the new
  field; both queries now share one SQL definition of "closed".

### Security
- **Per-account second-factor limiter** — besides the per-IP login
  limiter, wrong TOTP/recovery codes for an account (right password,
  wrong code) now close that account for the window under the same
  `login_max_failures` / `login_window` knobs, regardless of the client
  IP, capping distributed guesses at the 6-digit code. Wrong passwords
  never feed this bucket, so a stranger cannot lock a victim out; a wrong
  TOTP on the recovery-code regeneration counts too.

### Notes
- Accounts enrolled before this release have no recovery codes yet:
  Settings → Two-factor shows *0 remaining* until the user regenerates a
  set (a current TOTP code is required). Nothing else changes for them.
- The TOTP secret stays in clear in the accounts file by decision: the
  server needs it to validate, the file lives in the state dir with mode
  `0600` and is unreachable through the product; the recovery codes next
  to it are bcrypt hashes.
- The OpenAPI spec now documents the `/api/v1/totp/*` endpoints and the
  new login fields.

## [2.26.1] — 2026-09-16 — "ultrareview roundup: security & bounds"

Twenty fixes from a three-slice external code review of v2.26.0 (MCP core,
MCP workflow tools, authentication/vault surface). No new features, no
migration. One configuration surface is new and matters to deployments
behind a reverse proxy — see the upgrade note under *Security*.

### Security
- **Login rate limiter keyed on the peer address** (GHSA pending, CWE-307).
  `X-Forwarded-For` is honoured only when the connecting peer is listed in
  `webauth.trusted_proxies` (`GOSIDIAN_TRUSTED_PROXIES`, IPs or CIDRs), and
  the chain is walked from the right to the first untrusted hop. Rotating
  the header no longer buys a fresh failed-login bucket per attempt, and
  the limiter stops creating map entries for requests that never reach
  authentication. **Upgrade note**: if gosidian sits behind a reverse
  proxy (nginx, NPM, Caddy, Cloudflare Tunnel…), list that proxy in
  `webauth.trusted_proxies` — otherwise every client behind it shares one
  failed-login bucket. Direct deployments need nothing.
- **`memory_ingest` URL allowlist matched structurally.** Scheme, host,
  effective port and path segment are compared after parsing; URLs and
  redirect hops that merely *start with* an allowlist string
  (`https://api.example.com@evil/…`, `https://api.example.com.evil/…`)
  are rejected, and a malformed entry fails startup instead of being
  ignored. Default (empty allowlist, channel off) was never exposed.
- **Multipart uploads capped before parsing.** `POST /mcp/upload`, ingest
  ticket redemption and `POST /api/v1/upload` wrap the body in
  `http.MaxBytesReader`, so an oversized upload is refused with 413
  instead of being spooled to disk first.
- **Write rate limiter covers every mutation.** Delete, rename, move,
  delete-attachment, bridge/source_path uploads, the HTTP upload and
  ticket endpoints and ticket minting now consult the per-token budget; a
  token may hold at most 16 unredeemed ingest tickets.
- **Token store reloads before mutating.** A token revoked by the CLI while
  the server runs is no longer resurrected by the next write from the web
  UI.
- **Bounded metrics labels.** `/api/v1/*` paths collapse to a fixed set of
  route families; unknown paths no longer mint Prometheus series.
- **LDAP provisioning collision.** After a same-username local account
  appears mid-login, the LDAP bind no longer opens that local session.

### Fixed
- `memory_compact` with `keep_last_n: 0` archives everything instead of
  panicking.
- `memory_refresh_hot` and `memory_project_scaffold` accept project-scoped
  tokens again (the scope check ran on an empty path).
- MCP mutations publish on the event hub: `memory_edit`, rename, move,
  rename/delete project, `memory_ask`, `memory_compact` and
  `memory_refresh_hot` now wake the SPA and `memory_wait_changes`;
  `memory_append` announces `create` when it creates the note.
- `memory_audit_tail` with a single-project token also lists the
  project-level rows (create/rename/delete project, flags).
- Media, table and promoted-agent note creation hold the per-path lock, so
  concurrent creates of the same note cannot silently overwrite each other.
- Media/table note titles are YAML-quoted; the frontmatter parser decodes
  double-quoted scalars.
- Wikilink resolution by basename escapes `_` and `%` and orders ties.
- `ExtractSection` (`memory_get_section`, skill triggers, handoff
  summaries) ignores headings inside code fences.
- `memory_ask` only bootstraps `open-questions.md` when the file is
  missing; other read errors abort instead of overwriting it.
- `memory_promote_agent` accepts YAML inline `tools: [a, b]` lists and
  never inserts a second `harness:` key.
- Agent anchors derive the slug from `.html` notes too.
- Project create/rename report projects-store failures instead of returning
  success with orphaned flags or a locked-out creator.
- `memory_upload_resource` reports `original_filename` when it was derived
  from `source_path` / `bridge_filename`.

### Changed
- Typed constants replace string literals for the owner-role check and the
  user-admin audit actions; hand-rolled `contains`/`bytesEqual` helpers
  replaced by the standard library.

## [2.26.0] — 2026-09-15 — "MCP note download"

### Added
- **`GET /mcp/download?path=<note>` — a note's raw bytes for the MCP bearer
  token.** The read-side twin of `POST /mcp/upload` and of the
  `memory_ingest` upload ticket: your MCP `/sse` URL with `/sse` replaced by
  `/download` returns the note as-is (`text/markdown` or `text/html`),
  authenticated by the MCP token with the `read` scope and confined to its
  project scope (404 outside it, the same fail-closed shape as
  `/vault-files/`). The response carries an RFC 7232 quoted `ETag` with the
  same stamp `memory_get` returns, and every `if_match` (`memory_update`,
  `memory_edit`, `memory_append`, `memory_ingest overwrite`) now accepts
  that quoted form verbatim — so a large self-contained `.html` report can
  be fetched to disk, edited locally and re-ingested with CAS, without a
  byte crossing the model context. Notes only: attachments keep
  `/vault-files/` (same bearer), and the `400` on an attachment path says
  so. Served inert like `/vault-files/` (sandbox CSP, `nosniff`,
  `Content-Disposition: attachment`). Reads are not audited, consistently
  with the MCP read tools.
- `memory_bootstrap` advertises the endpoint in
  `capabilities.attachments.download_endpoint_hint`, and a truncated
  `memory_get` points to it in its `hint`. Documented in
  `docs/mcp/upload.md` (section "HTTP download endpoint").

### Changed
- The inert-response headers `/vault-files/` sets moved to the shared
  `internal/attach.SetInertHeaders` helper, now used by both endpoints. No
  behaviour change.

### Notes
- Upgrade in place; nothing to do. Existing MCP tokens with the `read` scope
  can use the endpoint immediately. Agents see the new bootstrap hint on
  their next fresh session.

## [2.25.2] — 2026-09-15 — "deps"

### Changed
- `golang.org/x/crypto` 0.56.0 → 0.57.0, `golang.org/x/term` 0.45.0 →
  0.46.0 (with `x/sys` 0.48.0 and `x/text` 0.42.0 indirect). Routine
  Dependabot bumps, no advisories attached.

### Notes
- Upgrade in place; nothing to do.

## [2.25.1] — 2026-09-15 — "hygiene: CodeQL"

### Fixed
- CodeQL `go/unhandled-writable-file-close` in the state-dir migration
  (`internal/statedir`): the two error branches of the cross-filesystem
  copy closed the partially written target without looking at `Close`'s
  result. The partial file is removed right after, so the result is
  irrelevant there — the discard is now explicit. No behaviour change.

### Notes
- Upgrade in place; nothing to do.

## [2.25.0] — 2026-09-10 — "state directory"

### Added
- **`--state-dir` / `GOSIDIAN_STATE_DIR`: keep credentials, config and the
  index out of the vault root.** The machine-owned files — `auth.json`
  (accounts, TOTP secrets, invites), `tokens.json` and `spa_tokens.json`
  (hashed tokens), `gitsync.json`, `config.toml`, `projects.json`,
  `audit.jsonl` and the SQLite index — lived in `<vault>/.gosidian/`:
  reachable by any path that resolves inside the vault (the class closed in
  v2.23.1 and v2.24.1) and kept out of the vault's git repository only by
  the managed `.gitignore` block. With a state dir configured they live
  elsewhere by construction. **Default unchanged** (`<vault>/.gosidian/`).
  The first start with a custom directory migrates the known files once
  (rename, or copy+remove across filesystems, permissions preserved),
  leaves files already present in the destination untouched (logged), and
  writes a `STATE-MOVED-TO` marker in the old location. `templates/` and
  `trash/` are vault content and stay under `<vault>/.gosidian/`. The
  `user` and `token` subcommands honour the same setting. Docker: mount a
  volume on `/data` and set `GOSIDIAN_STATE_DIR=/data` — the image creates
  `/data` but deliberately declares no volume and no default, so the choice
  stays explicit. See `docs/configuration.md` (*State directory*) and the
  compose examples.

### Changed
- `--db` / `GOSIDIAN_DB` now relocates the index alone. Previously every
  state file silently followed the index's directory; if you relied on
  that, point `--state-dir` at the same directory.
- Docs: the backup section is written around the state dir; the
  authentication and settings pages refer to `<state-dir>/…`.

### Notes
- Nothing to do to upgrade in place. To adopt the recommended layout: stop,
  add the volume and `GOSIDIAN_STATE_DIR`, start — the migration is
  automatic and idempotent. To revert: stop and move the files from the
  state dir back into `<vault>/.gosidian/`.

## [2.24.4] — 2026-09-09 — "hygiene: note-only reads"

### Changed
- **Reads through the vault layer are note-only.** `Vault.Load` — behind
  `GET /api/v1/notes/{path}` (and its `excerpt`/`backlinks`/`history`
  sub-routes) and the MCP read tools (`memory_get`, `memory_get_section`,
  `memory_get_outline`, `memory_get_frontmatter`, `memory_batch_get`) —
  used to return any file inside a project as note content, so an
  attachment path handed to `memory_get` dumped binary into the agent's
  context and a CSV came back as a "note". It now refuses paths that are
  not note files (`.md`, or `.html` when HTML notes are enabled): the HTTP
  API answers 400 with the same message the write guards use, and the MCP
  tools answer with a hint pointing at `memory_attachment_info` and
  `/vault-files/` (`memory_batch_get` marks the entry `not a note`;
  `memory_update`/`memory_edit` on such a path point at `memory_ingest` /
  `memory_upload_attachment`). Attachments, table notes and media notes are
  unaffected — they never read bytes through the note path. Completes the
  read side of v2.24.2's note-only rule.

### Fixed
- `npm run lint` reported 7 `no-undef` errors in `web/scripts/record-demo.mjs`
  (`process` in a Node script): the ESLint flat config now declares the
  Node globals for `scripts/**/*.mjs`. Style warnings are unchanged.

### Notes
- No configuration change or migration needed — upgrade in place. Agents
  that used `memory_get` to fetch attachment bytes should use
  `memory_attachment_info` and the served URL instead.

## [2.24.3] — 2026-09-09 — "attachments behind authentication"

### Security
- **`/vault-files/` now requires authentication (GHSA-6fwv-7wrp-f3wm,
  medium, CVSS 5.9).** The endpoint the web UI uses to display and download
  attachments accepted anonymous requests: anyone holding an attachment URL
  could fetch the file from any project, regardless of roles,
  `member_scope`, project visibility or open-mode. Filenames are content
  hashes (not enumerable), but URLs sit in note bodies, browser history,
  referrers and reverse-proxy logs. Attachments now share the notes API's
  authentication: the SPA login sets an `HttpOnly`, `SameSite=Lax` cookie
  scoped to `/vault-files/` (re-issued by any authenticated API call,
  cleared at logout), so images, downloads and the note renderers keep
  working with no front-end change; any other client sends
  `Authorization: Bearer` with a session token or an MCP token whose `read`
  scope covers the path. Open-mode guests reach public projects only.
  Requests without a credential get 401, a principal that cannot see the
  project gets 404, and responses are `Cache-Control: private`. The server
  fails closed: without the authorizer wired, `/vault-files/` answers 401.

### Notes
- No configuration change needed. Sessions established before the upgrade
  obtain the cookie on their first API call — if an image does not load,
  reload the page. Attachment URLs pasted into external tools now need a
  Bearer token (see `docs/mcp/upload.md`).

## [2.24.2] — 2026-09-09 — "inert attachments, note-only writes"

### Security
- **SVG attachments could run script in the app origin
  (GHSA-xx3w-73fv-6qmh, high, CVSS 8.0).** `/vault-files/` served
  attachments with their real MIME type and no security headers, and the
  upload check accepts any text payload for `.svg`, so an SVG carrying
  `<script>` opened directly — a link in a note, a shared URL — executed in
  the application origin, where the SPA keeps its bearer token in
  `localStorage`. Anyone who can upload (a member, a write-scoped MCP token)
  could plant one; the victim is whoever opens the link. Every
  `/vault-files/` response now carries `Content-Security-Policy:
  default-src 'none'; script-src 'none'; style-src 'none'; sandbox`,
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`;
  non-image attachments (PDF, CSV, JSON, TXT, ZIP, DOCX, XLSX) are served
  with `Content-Disposition: attachment`. `<img>` embedding, media notes and
  table notes are unaffected.
- **The vault layer now mutates only note files.** `PUT` and `DELETE
  /api/v1/notes/{path}` (only `POST` checked the extension) and every MCP
  write tool could create, overwrite, delete or rename arbitrary non-note
  files inside projects, existing attachments included. `Save`, `Delete` and
  `RenameNote` now refuse anything that is not a `.md` (or `.html` when HTML
  notes are enabled); attachment bytes go through a dedicated API confined
  to `attachments/` and the extension allowlist, used by the upload paths
  and by `memory_delete_attachment`. An MCP caller writing to a non-note
  path gets an error pointing at `memory_ingest` /
  `memory_upload_attachment`.

### Fixed
- `memory_rename_note` reported a `.md` canonical path even for `.html`
  notes; the target extension is now resolved (defaulting to the source's)
  before the rename, and a non-note target is refused.

### Notes
- No configuration change or migration needed — upgrade in place. Clicking
  a PDF/CSV attachment now downloads it instead of opening it inline.
  Existing attachments are not modified by the upgrade: if untrusted
  members or write-scoped MCP tokens have existed on the instance, review
  the stored `.svg` attachments for script content.

## [2.24.1] — 2026-09-09 — "hidden vault paths unreachable"

### Security
- **Hidden directories under the vault root are no longer addressable
  through the vault layer (GHSA-q96r-f95c-459v, high, CVSS 8.8).** The path
  helper `Vault.Rel` only rejected `..`, so every consumer built on it — the
  notes HTTP API, `/vault-files/`, the MCP tools and resources — could reach
  files inside `<vault>/.gosidian/` (the credential store: account bcrypt
  hashes, **plaintext TOTP secrets**, invite tokens, the git push token, MCP
  token hashes) and `<vault>/.git/`. Verified on v2.24.0: a **member** under
  the default `member_scope = all` could `GET` and `DELETE`
  `/api/v1/notes/.gosidian/auth.json` and `GET` `.git/config`; an **MCP token
  without a project scope** could `memory_get` the same files and, with the
  write scope, rewrite `auth.json` (hot-reloaded, so an immediate web
  takeover), create `.git/config` (a `core.hooksPath` / `credential.helper`
  entry runs on the next git-sync operation) or delete the store. Same class
  as GHSA-45w4-74p9-cj5j — v2.23.1 had closed only the `?inline` vector.
  Fixed structurally: `Rel` now rejects any path segment starting with `.`,
  at any depth, with the same generic error as `..`; the scanner and the
  attachment listing skip hidden files too, so "addressable" now coincides
  with "indexed". Project-scoped MCP tokens were never affected. Regression
  tests cover the HTTP API (member and owner), the MCP tools (unscoped read
  and write tokens) and the path helper.

### Notes
- No configuration change or migration needed — upgrade in place. Hidden
  files and folders inside projects (names starting with `.`) were already
  invisible to the index and are now also unreachable by path, for every
  role.
- If a member account or an unscoped MCP token has ever existed on the
  instance, rotate account passwords and TOTP enrolments, outstanding invite
  tokens, the git push token and MCP tokens. The audit log records
  mutations, not reads, so a read-only disclosure leaves no trace.

## [2.24.0] — 2026-09-09 — "Go 1.27 + dependency roundup"

### Security
- **Toolchain moved to Go 1.27.** Go 1.25 has left upstream support (only the
  1.27 and 1.26 lines receive fixes), so the Docker build stage, CI, the
  precompiled release binaries, the devcontainer and the contributor docs now
  use Go 1.27. **Building from source now requires Go 1.27 or newer.** The
  container image is unaffected beyond being rebuilt on the new toolchain.
- `golang.org/x/crypto` 0.54.0 → 0.56.0 (bcrypt), unblocked by the Go bump.
- npm devDependencies (never shipped in the binary or the SPA bundle):
  `js-yaml` 4.3.2 (GHSA-5p4m-2wfm-xmqj), `browserslist` 4.28.9
  (GHSA-73wf-gq98-2v4g), `baseline-browser-mapping` 2.11.21
  (GHSA-w5vr-8v7q-w6rv), `vitest` + `@vitest/mocker` 4.1.11
  (GHSA-82fw-gwwq-j7x9), `postcss-selector-parser` 6.1.4
  (GHSA-w9m9-85wc-3x92), and the `brace-expansion` override raised to
  `^5.0.9` (GHSA-rgw5-rvv9-x895). `npm audit` reports 0 vulnerabilities with
  devDependencies included.

### Changed
- **MCP server library `mark3labs/mcp-go` 0.57.0 → 1.0.0.** The server can
  now speak the MCP **2026-07-28** specification (stateless request/response,
  `server/discover`), negotiated per request — clients that use the
  `initialize` handshake over SSE, i.e. every client that works today, get the
  exact same wire behaviour as before. The bump also brings SSE transport
  fixes (no panic on a duplicate `endpoint` event, no spurious connection-lost
  callback on an intentional close).
- `modernc.org/sqlite` 1.54.0 → 1.58.0, `yuin/goldmark` 1.8.4 → 1.8.6.

### Fixed
- Flaky `TestSync_DebounceCoalesces` (`internal/gitsync`) on slow CI runners:
  the test now waits for the debounced commit with a deadline instead of a
  fixed sleep, and no longer races the temp-dir cleanup against an in-flight
  `git commit`.

### Notes
- No configuration change or migration needed — upgrade in place. Source
  builds: install Go 1.27 (the devcontainer definition is already bumped).

## [2.23.1] — 2026-09-08 — "inline authz fix"

### Security
- **Vault credential store is no longer readable through `?inline`
  (GHSA-45w4-74p9-cj5j, high, CVSS 7.1).** `GET /api/v1/notes/{path}?inline`
  — and the note **Download** button, which uses it — rewrites a note's image
  references into `data:` URIs so the download is self-contained. The helper
  doing the read took no principal and applied no extension filter, so a
  **member** (the lowest write-capable role) could put
  `![](/vault-files/.gosidian/auth.json)` in a note they own and read the
  response back with the whole credential store base64-inlined: the owner
  bcrypt hash, the **plaintext TOTP secret**, invite tokens, and — where
  git-sync is enabled — the plaintext git push token. The sibling
  `![[wikilink]]` resolver already ran the caller's authorization check; the
  `/vault-files/…` branch did not. Fixed on three axes: the inline helper now
  confines to `attachments/` subpaths (like the file handler that serves the
  same URLs), inlines only real images, and applies the same per-note
  authorization gate every other read funnels through. `attach.DataURI` now
  fails closed (returns nothing for an extension outside the allowlist) so the
  same mistake cannot recur at another call site. Legitimate image inlining is
  unchanged. Affected v2.9.0–v2.23.0. Reported by dipakpanchal05.
- `dompurify` 3.4.12 → 3.4.15 (clears GHSA-55q2-fjhq-7xh7 / Dependabot alert
  #33, moderate).
- npm `overrides` pin `nanoid ^3.3.18` (clears GHSA-2v37-7h3g-55p8 / alert #36,
  high — a transitive dependency via vue → postcss). `npm audit --omit=dev`
  reports 0 vulnerabilities.

### Notes
- No configuration change or migration needed — upgrade in place. If you run
  with git-sync enabled and a member account has existed on the instance,
  rotating the git push token and any outstanding invite tokens after
  upgrading is prudent.

## [2.23.0] — 2026-07-29 — "per-project tag vocabulary"

### Added
- **Per-project lint tag vocabulary.** A project can extend the closed tag
  vocabulary checked by `memory_lint` by declaring `tag_vocabulary:` in the
  frontmatter of its `memory/conventions.md` — exact tags (`anagrafica`) or
  namespace wildcards (`cm:*`), capped at 64 entries. The declaration is
  gated by the new per-project `use_tag_vocabulary` flag (toggle in the
  Projects view, `use_tag_vocabulary` on `PUT /api/v1/projects/{name}`,
  persisted in `.gosidian/projects.json`); off by default, the declaration
  is inert. Agents maintain the vocabulary with regular note edits — no new
  tool, auditable through the vault's git history.
- `memory_bootstrap` surfaces the effective declaration in a
  `tag_vocabulary` block (`{enabled, note, extra}`), so a project's
  extended vocabulary stays visible at session start instead of acting
  silently. Operational directives bumped to **v10** documenting the
  mechanism ("for living domain taxonomies, not for dodging a typo").

### Changed
- The `topic:` namespace is now **open**: any well-formed `topic:<area>`
  value (non-empty, no whitespace, no extra colon) passes the
  `frontmatter-tag-unknown` rule, aligning the linter with the directives
  contract. `type:` and `status:` stay closed — they are lifecycle
  vocabularies the tooling depends on.
- The instance-wide `[lint.frontmatter_tag_vocabulary] extra_allowed`
  config now accepts `ns:*` namespace wildcards too, and the rule's fix
  hint teaches the per-project mechanism.
- Dependency maintenance: `mark3labs/mcp-go` 0.56.0→0.57.0,
  `prometheus/client_golang` 1.23.2→1.24.1.

### Security
- `dompurify` 3.4.11→3.4.12 (clears the open npm advisory, low severity).
- npm override `brace-expansion ^5.0.8` clears GHSA-mh99-v99m-4gvg across
  the dev-only eslint chain without the breaking `eslint@10` upgrade —
  `npm audit` now reports 0 vulnerabilities including devDependencies.

### Notes
- No migration needed: the feature is opt-in per project; without the
  `use_tag_vocabulary` flag lint behaviour is unchanged (except the now
  open `topic:` namespace, which only removes warnings).

## [2.22.0] — 2026-07-21 — "graph filters in URL + semantic 3D z"

### Added
- **Graph filters survive reloads**: the graph window URL token grows a
  compact param form (project/tag/focus/depth/min-degree/limit) next to
  the legacy bare ego-focus path, and the view pushes filter changes
  back into the window so the URL always reflects what you see. Window
  titles follow the project filter (`Graph · <project>`). Existing ego
  ("direct links") URLs are unchanged.
- **3D z-axis modes**: in 3D, a `Z: free | groups | recency` selector
  pins the third dimension to one plane per color group or to note
  recency (newer floats up), or leaves it to the simulation (default).
  Powered by a new additive `mtime` field on `/api/v1/graph` nodes.
- **2D level-of-detail for dense graphs**: weight-1 links outside the
  hovered neighbourhood hide below 0.5x zoom, and high-degree nodes get
  an earlier label fade-in so hubs are readable at mid zoom.

### Notes
- `mtime` is additive (omitted on synthesized cross-project endpoints);
  no API breaking changes and no migration.
- A WebGPU renderer spike was evaluated and closed as no-go for now:
  the `three.webgpu` build alone is ~1.8x the classic three size and
  `3d-force-graph` pins the classic WebGLRenderer, for no measurable
  gain at typical vault scale.

## [2.21.1] — 2026-07-21 — "dev lockfile hygiene"

### Security
- Dev-toolchain lockfile bumps flagged by Dependabot right after the
  2.21.0 scan: `js-yaml` 4.2.0→4.3.0 (GHSA-52cp-r559-cp3m, quadratic
  CPU via YAML merge-key chains) and the remaining `brace-expansion`
  instances. `npm audit` is back to zero vulnerabilities.

### Notes
- Lockfile-only: no runtime dependency or code changes, no migration.
  The published image is identical in behavior to 2.21.0.

## [2.21.0] — 2026-07-21 — "graph 2D/3D"

### Added
- **Optional 3D graph mode**: every graph window now has a `2D | 3D`
  toggle. The 3D renderer (three.js WebGL + d3-force-3d) mirrors the 2D
  feature set — click-to-open, hover lights up the 1-hop neighbourhood,
  node size by degree and colors by group — with an orbit camera and
  tooltip titles. 2D stays the default; the choice persists per browser
  profile. The three.js runtime ships as a separate lazy chunk loaded
  only on the first switch to 3D.

### Changed
- **2D graph rebuilt on a live force simulation** (`force-graph`,
  replacing Cytoscape + fcose static layouts): nodes are draggable and
  collision-separated, labels fade in with zoom instead of stacking into
  a wall of text, node colors group by project (or by top-level folder
  inside a single project), and refetches reuse previous positions so
  tweaking a filter no longer re-scrambles the layout.
- Dependency maintenance: `axios` 1.16→1.18.1, `go-ldap` 3.4.13→3.4.14,
  `modernc.org/sqlite` 1.53→1.54 (pulls `modernc.org/libc` 1.74.1).

### Security
- `axios` 1.18.1 resolves one high and four medium npm advisories
  (Node HTTP adapter proxy inheritance, form serializer `maxDepth`
  bypass, HTTP/2 `maxBodyLength` bypass, `NO_PROXY` 0.0.0.0 bypass,
  prototype-pollution auth injection).
- The api/v1 slow-handler log now also strips newlines from the escaped
  request path — redundant at runtime on top of `EscapedPath()`, but it
  is the sanitizer CodeQL's `go/log-injection` taint model recognizes,
  closing the remaining code-scanning alert.

### Removed
- `cytoscape` and `cytoscape-fcose` (superseded by `force-graph`).

### Notes
- No migration. Open Dependabot PRs for axios/go-ldap/sqlite auto-close
  on the next dependency rescan.

## [2.20.1] — 2026-07-15 — "hygiene"

### Security
- **Log injection hardening** (CodeQL `go/log-injection`): the api/v1
  slow-handler warning now logs `r.URL.EscapedPath()` instead of the
  decoded path — a client-chosen `%0A` stays percent-encoded instead of
  forging log lines in the text log format. The JSON production format
  was already escaping; this closes the text-format gap flagged by code
  scanning.

### Changed
- Dependency maintenance: `mark3labs/mcp-go` 0.55→0.56 (avoids full
  tool-filter scans on call hot paths — the API behind the core/full
  token profiles), `yuin/goldmark` 1.7.4→1.8.4, `golang.org/x/crypto`
  0.53→0.54, `golang.org/x/term` 0.44→0.45, `boombuler/barcode`
  →1.1.0, plus transitive `x/sys` 0.47 and `x/text` 0.40.

### Notes
- No functional changes and no migration. This release supersedes the
  open Dependabot PRs, which auto-close on the next dependency rescan.

## [2.20.0] — 2026-07-13 — "maintenance digest"

### Added
- **Maintenance digest at bootstrap**: `memory_bootstrap` now serves a
  per-project `maintenance` block — `hot_size` / `hot_oversize` (vs the
  lint hot-oversize threshold) / `hot_age_days`, `log_size`,
  `broken_links` (unresolved wikilinks leaving the project's notes) and
  `stale_count` (notes untouched for 90+ days, excluding
  `status:done` / `status:archived`), plus an `attention` flag that
  fires on the two failure modes that actually happen in the wild: a
  hot file growing unbounded and broken wikilinks accumulating
  silently. Numbers only, computed live from indexed queries and two
  file stats — never a content scan; `memory_lint` stays on-demand and
  the digest tells the agent *when* to run it. Best-effort: a lookup
  error degrades to an absent block, never a failed bootstrap.
- Operational directives bumped to **v9**: the end-of-task workflow
  gains step 0 — when the bootstrap served `maintenance.attention:
  true`, propose the relevant grooming (compact the hot file, repair
  the reported links) before closing. `stale_count` is context, not an
  obligation.

### Fixed
- **Attachment embeds are no longer "broken wikilinks"**: the
  broken-wikilink lint rule now resolves `![[<file>.<ext>]]` targets
  through the same attachment resolution the renderer uses, so working
  image embeds stop being flagged (a real vault reported ~138 phantom
  entries); a genuinely missing embed is still reported, with
  attachment-specific wording. The maintenance digest's `broken_links`
  counter excludes attachment-extension targets for the same reason.

### Notes
- No migration required and nothing to configure: the digest reuses the
  existing lint hot-oversize threshold (default 16 KiB,
  `[lint] hot_oversize_bytes` to override); the 90-day stale cutoff is
  fixed until real-world soak says otherwise.

## [2.19.0] — 2026-07-12 — "one-door ingestion"

### Added
- **`memory_ingest` — the single front door for saving files** (57th MCP
  tool). One call routes any file by extension: `.csv` → table note,
  image → media note, `.md`/`.html` → the note itself (body read
  server-side, no tokens through the model context), anything else →
  plain attachment. Sources, cheapest first: `bridge_filename` (staged in
  the bridge dir), `source_path` (inside an allowed upload root), `url`,
  an already-uploaded `attachment`, or base64 `data` as the last resort.
  Force a kind with `as`; note ingestion supports `overwrite:true` with
  `if_match` CAS. In auto mode a table/media route whose vault flag is
  off degrades to a plain attachment with a teaching warning.
- **Single-use upload tickets** (`transfer: "http"`): the tool response
  carries a one-time upload URL (TTL 5 min, no bearer needed — the
  unguessable ticket is the credential, bound to the minting token so
  scope, audit and limits apply unchanged). POST the file there
  (multipart, field `file`) and the server executes the parked intent
  and answers like the tool would. Any redemption attempt consumes the
  ticket. Remote agents save a file with one tool call plus one `curl`.
- **Fetch-by-URL ingestion**: `memory_ingest` can download the file
  itself (CI artifacts, internal services). Gated by the new
  `mcp.ingest_url_allowlist` / `GOSIDIAN_INGEST_URL_ALLOWLIST` prefix
  allowlist — the SSRF boundary: it gates the initial URL and every
  redirect hop, empty means disabled. 10 MiB cap, 20 s timeout.
- Bootstrap `capabilities.attachments` now surfaces `bridge_dir`,
  `allowed_upload_roots` and `ingest_url_enabled`, so a co-located agent
  learns the cheap staging path up front instead of after a wasteful
  base64 upload.

### Changed
- **`core` tool profile**: `memory_ingest` replaces the legacy upload
  matrix (`memory_upload_attachment`, `memory_upload_resource` and the
  dynamic media/table-creator admissions) — workers see one file door;
  the dedicated tools remain in the `full` profile for explicit
  stage-then-attach workflows.
- **Errors now teach the way out**: the `source_path` rejection explains
  the allowed-roots model and the full channel hierarchy (a rejection
  never meant "filesystem not shared"); the no-source error mentions the
  HTTP and ticket channels; "… notes are disabled" points at the live
  per-project toggle UI; the note-size cap error routes to table/media
  notes and `memory_ingest`. `memory_create`/`update`/`append` declare
  the 1 MiB cap in their descriptions.
- Operational directives bumped to **v8**: file-saving guidance now
  leads with `memory_ingest` (sources cheapest-first, bridge dir from
  capabilities, url + ticket channels).
- Docs: `docs/mcp/upload.md` rewritten around the one-line decision tree
  ("to save a file, call `memory_ingest`"), with the ticket flow and
  redemption status codes documented.

### Notes
- No migration required. Existing tokens keep their profile; `full`
  tokens see the legacy tools unchanged. The `url` source ships disabled
  until an allowlist is configured.

## [2.18.0] — 2026-07-07 — "Anchors round 2: harness overrides + bootstrap delta"

MINOR release rounding off the agent-anchors feature (v2.13.0) with the
four sharp edges found while adopting it at scale. All changes are additive
and backward compatible: existing anchors keep their `meta_version`
byte-for-byte (guarded by a pinned golden test), so **no anchor file is
rewritten** after upgrading. No migration required.

### Added
- **`harness.tools: all`** on a `type:agent` note renders its anchor
  *without* a `tools:` line, which the CLI interprets as "inherit the full
  default toolset" — no more enumerating (and drifting) 15+ tool names per
  role. The explicit list form and the least-privilege default preset are
  unchanged.
- **`harness.materialize: false`** keeps a role vault-only: the note stays
  canonical and listable (e.g. an orchestrator that must not be spawnable
  as a subagent) but is excluded from the bootstrap anchors set; an
  already-materialised anchor becomes an orphan and the normal reconcile
  flow removes it.
- **`known_anchor_metas` on `memory_bootstrap`.** Repeat bootstraps of an
  anchor-enabled project no longer pay the full anchors block: pass the
  `canonical → meta_version` map from the previous round and matching items
  come back as `{path, canonical, meta_version, unchanged: true}` with no
  content — the anchors counterpart of `known_etags`. Operational
  directives bumped to **v7** to document it.
- **`adopt_into_existing` on `memory_promote_agent`.** Promoting a foreign
  local agent file whose canonical `type:agent` note already exists (a role
  created before anchors) no longer dead-ends: the existing body is never
  touched, a `harness:` block is inserted only if missing, and the foreign
  body comes back in `foreign_body_for_review` with a fold-check
  instruction. Without the flag, the exists-error now explains exactly
  this.

### Changed
- The anchors reconcile directive covers the two new cases: `unchanged`
  items ("leave the file as is; re-bootstrap without the param if it went
  missing") and foreign files whose canonical already exists (suggesting
  `adopt_into_existing`).
- `docs/mcp/agent-anchors.md` documents the `harness:` frontmatter block,
  the bootstrap delta and the adopt flow.

## [2.17.1] — 2026-07-06 — "Fragment wikilinks join the graph"

PATCH release. One index-level fix with a visible payoff on any vault that
uses `[[note#heading]]` cross-references. No migration required — the
startup rescan re-resolves existing links automatically.

### Fixed
- **`[[note#heading]]` wikilinks now resolve in the index.** The link
  resolver never stripped the `#fragment`, so every fragment link stayed
  unresolved: invisible to **backlinks, graph, hubs and path** queries, and
  flagged as a broken wikilink by `memory_lint` (in the reference vault,
  230 of 249 "broken" warnings were this false positive). The web UI
  renderer was unaffected — it strips the fragment independently — which is
  why the links worked in preview and the bug stayed latent. Fragments are
  presentation-level (Obsidian semantics): the path part resolves to the
  note, and a pure `[[#heading]]` self-link records no cross-note edge.
  After upgrading, the first startup scan repairs the index and the graph
  gains the previously-missing edges.

## [2.17.0] — 2026-07-06 — "Token economy: read guard + tool profiles"

MINOR release focused on the token cost of agent sessions: an oversize guard
on the most-called read tool, an opt-in worker tool profile that cuts the
per-session schema surface by ~60%, slimmer tool descriptions and a
lighter bootstrap. All changes are additive and backward compatible; every
existing token and client keeps its current behaviour.

### Added
- **Per-token tool profiles.** A token created with `--tool-profile core`
  (CLI) or `tool_profile: "core"` (`POST /api/v1/admin/tokens`) sees only
  the worker subset of the MCP catalogue — session start, note CRUD,
  targeted reads, search/list basics, both upload tools, the full handoff
  lifecycle and `memory_wait_changes` (~21 tools instead of 56, cutting a
  sub-agent's per-session schema cost by ~60%). The media/table note
  creators are admitted dynamically only when their vault flag is on, and
  `memory_self_improve` only for opted-in tokens. The profile is an
  **access-control boundary**: a tool outside it is absent from
  `tools/list` *and* answers `tool not found` when called by name.
  Default is `full` — existing tokens are untouched. Profile shown in
  `gosidian token list` and `memory_self_stats`.
- **`memory_get` oversize guard.** A note body over 24 KiB now comes back
  truncated — frontmatter + heading outline (capped at 80 headings:
  first 20 + the most recent) + the first 4 KiB chunk, with
  `truncated: true`, the full `size` and a hint pointing at
  `memory_get_section`. `raw: true` bypasses the guard; `max_bytes` caps
  explicitly even below the threshold. The `etag` always stamps the full
  note, so `if_match` optimistic locking is unchanged. Rationale: an
  append-only log can reach hundreds of KiB — one unguarded read of a
  431 KiB file used to cost ~110k tokens; it now returns ~12 KiB.

### Changed
- **Bootstrap `mode` defaults to auto**: an oversize `hot.md` is served in
  lite shape (frontmatter + outline, flagged `auto_lite: true`); explicit
  `full`/`lite` behave as before. The `anchors` block no longer ships its
  reconcile directive when the desired set is empty.
- **Operational directives v6**: full prose tightening (−24%, same rules);
  the token-economy section documents the read guard and auto-lite.
- **Slimmer tool descriptions** on the six heaviest schemas (bootstrap,
  media/table note creators, init_agent, both upload tools) — 40-50%
  shorter, with details moved to the docs.

### Notes
- No migration required. `tool_profile` is empty (= `full`) on every
  existing token; assign `core` deliberately to sub-agent tokens.
- Agents that read large notes through `memory_get` should follow the
  truncated response's hint (`memory_get_section`, or `raw: true` when the
  whole body is really needed).

## [2.16.0] — 2026-07-06 — "CSV table notes + capability discovery"

MINOR release. Two discoverability-first features: long tabular data (audit
reports, exports) becomes a first-class **CSV table note** rendered as a
paginated table in the web UI, and agents now learn the instance's content
formats at session start from a new **`capabilities` block** served by
`memory_bootstrap`. Everything stays a plain markdown note; all changes are
additive and backward compatible, new features are off by default with no
migration required. 56 MCP tools total.

### Added
- **CSV table notes** (ADR-016, opt-in via `[vault] table_notes` /
  `GOSIDIAN_VAULT_TABLE_NOTES`, default off). A table note is a normal `.md`
  whose frontmatter declares `type: table` + a `media:` pointer to a `.csv`
  attachment — it participates in tags, links, backlinks, graph and full-text
  search like any note, and the SPA renders the CSV as a **paginated table**
  (500 rows/page, text-only cells, download link, comma/semicolon/tab
  delimiter auto-detection). Column headers and the row count are inlined
  into the body so they land in search; cell values are intentionally not
  indexed — the caption is the retrievable text. A broken pointer degrades to
  a placeholder, never an error.
- **`memory_create_table_note`** MCP tool (56th): uploads (or references) the
  CSV and creates the pointing note in one atomic call; rejects unparsable
  CSV before writing the note; accepts `attachment` (already-uploaded path,
  cheapest), `bridge_filename`, `source_path` or base64 `data`.
- **`capabilities` block in `memory_bootstrap`**: reports whether
  `html_notes`, `media_notes` and `table_notes` are enabled on this instance,
  plus the attachment surface (size cap, allowed extensions, the HTTP
  `/upload` endpoint hint and the upload tool names) — so agents discover
  content formats at session start instead of inside individual tool schemas.
- **Per-project flag toggles in the projects admin UI**: `use_anchors` and
  `use_globals` can now be flipped from the web UI (owner/admin only)
  instead of editing `.gosidian/projects.json`.

### Changed
- **Operational directives v5** (served by `memory_bootstrap`): new «note
  formats & attachments» section — markdown stays the declared default,
  `.html` is reserved for intrinsically-HTML content, binaries go through
  the upload tools (never base64 for large files), long tabular data goes to
  a linked table note; the ingest table routes each artifact type
  accordingly, cross-referencing the live `capabilities` block.
- `memory_create` now documents native `.html` notes in its description
  (gated by `html_notes`); `memory_bootstrap`'s description documents the
  `capabilities` block.
- Lint frontmatter vocabulary gains `type:table`.

### Fixed
- Trashing a project now collects notes of **every** recognised extension
  for index cleanup — previously `.html` notes in a trashed project left
  stale entries in search/graph/backlinks.
- The markdown-preview wikilink resolver now resolves extension-less links
  against every note extension, so `[[links]]` to `.html` notes render as
  live links instead of dangling ones.

### Notes
- `table_notes` is **off by default**; enabling it requires no migration.
  With the flag off, a `.md` carrying `type: table` renders as ordinary
  markdown and API responses carry no `kind`/`media` overlay.
- Clients connected via MCP must **reconnect** to see the new
  `memory_create_table_note` tool (tool lists are snapshotted at session
  start).

## [2.15.0] — 2026-07-06 — "Agent orchestration bus"

MINOR release. gosidian can now serve as the coordination bus between an
orchestrator agent and its sub-agents: handoffs gained a real lifecycle with an
atomic claim, tokens can span multiple projects, and a long-poll change feed
replaces poll loops. Everything stays a plain markdown note — no queues, no
message tables — and every change is additive and backward compatible.
55 MCP tools total.

### Added
- **Handoff lifecycle** (`pending → claimed → done | rejected`).
  `memory_claim_handoff` atomically takes a pending handoff in charge under a
  per-note lock — when several agents race for the same handoff exactly one
  wins, the others get an "already claimed by …" error, so work is never done
  twice. `memory_complete_handoff` closes it as `done` or `rejected` (claiming
  token or an admin only) with an optional `## Outcome` section.
  `memory_pending_handoffs` gains a `status` filter (`pending` default,
  `claimed`/`done`/`rejected`/`all`), an optional `for_agent`, and exposes the
  lifecycle fields per entry.
- **Server-stamped identity on handoffs.** `created_by`, `claimed_by` and
  `completed_by` carry the calling token's identity (`name@id`), stamped
  server-side — they are not tool parameters and cannot be forged.
  `from_agent`/`to_agent` stay declarative role slugs: declaration and identity
  live side by side.
- **Multi-project tokens.** `gosidian token create --project a,b` scopes one
  token to several projects — the natural shape for an orchestrator
  coordinating N agent projects without an over-privileged admin token. The
  REST API accepts `projects: [...]` on `POST /api/v1/admin/tokens`;
  `memory_self_stats` reports the list. Where a single-project token is
  silently defaulted, a multi-project token must name the project explicitly —
  an omitted argument never widens a query.
- **`memory_wait_changes` long-poll change feed.** Park one call (up to 55s)
  and wake as soon as a note changes inside the token's scope, instead of
  burning tokens polling `memory_recent`/`memory_pending_handoffs`. A short
  replay ring bridges the gap between two consecutive calls via the returned
  `cursor`; `resync: true` signals the cursor fell out of the window (reconcile
  with `memory_recent`). One wait per MCP session.
- **Slim repeat bootstraps.** `memory_bootstrap` accepts
  `known_directives_version` (matching version omits the directives block),
  `known_etags` (unchanged hot/README/instruction files come back
  `unchanged: true` with no body) and `mode: "lite"` (hot.md body replaced by
  frontmatter + heading outline). A respawned sub-agent pays a few hundred
  bytes instead of the full payload when nothing changed.
- **Bounded bulk reads.** `memory_batch_get` gains `mode=outline|frontmatter`
  (skip bodies entirely) and `max_bytes_per_note` (truncate long ones, flagged
  `truncated: true`); every entry now carries its `etag`.
- **`hot-oversize` lint rule** (default on, warning): a `hot.md` past 16 KiB is
  inlined into every bootstrap payload and dominates session-start cost.
  Threshold configurable via `[lint] hot_oversize_bytes`.
- **Agent anchors documentation.** The v2.13.0 anchors feature gets a real page
  ([docs/mcp/agent-anchors.md](docs/mcp/agent-anchors.md)): the model, the
  three gating switches, the reconcile flow and `memory_promote_agent` — it was
  previously only mentioned in this changelog.

### Fixed
- **`if_match` is now a true compare-and-swap.** The load → check → write
  sequence in every MCP and HTTP note handler runs under a per-note lock; two
  concurrent writers passing the etag check in the same window can no longer
  clobber each other (TOCTOU). Also serializes concurrent `memory_ask` calls
  (no duplicate OQ ids) and same-second handoff creations (suffix probing
  instead of overwriting).
- **Project-scoped tokens can create handoffs.** `memory_create_handoff`
  authorized against an empty path, which always rejected scoped tokens — only
  admin tokens could ever hand off. Latent since the tool shipped.
- **`memory_append` and the handoff tools now publish change events** on the
  internal hub (note/tree topics), so SPA subscribers and `memory_wait_changes`
  waiters wake on them like they already did for create/update/delete.

### Changed
- Operational directives bumped to **v3**: handoff vocabulary and the
  claim-before-work rule, plus the token-economy guidance (slim bootstraps,
  bounded bulk reads, hot-oversize grooming). Served fresh by
  `memory_bootstrap` — projects pick it up automatically.
- Docs refreshed throughout: orchestration tool group, handoff + change-feed
  patterns, multi-project token semantics, configuration reference
  (`GOSIDIAN_ANCHORS_ENABLED`, `lint.hot_oversize_bytes`).

### Notes
- Fully backward compatible: existing `tokens.json` files load unchanged
  (legacy single-project records keep working; new multi-project tokens store
  the first project in the legacy field, so older binaries see a narrower —
  never wider — scope). Single-project tokens behave exactly as before.
- After upgrading, MCP clients connected during the restart should reconnect
  to refresh their tool catalog (3 new tools).

## [2.14.0] — 2026-07-01 — "Plancia view mode: strip ↔ tabs"

MINOR release. The window manager (plancia) can now switch, at runtime, between
the niri-style horizontal **strip** and a **tabs** layout: a horizontally
scrollable tab bar — each tab showing the window title and a direct close
button — over a single full-width pane that mounts only the focused window (kept
alive), so many open windows stay cheap. The toggle lives in the top bar and the
choice is remembered across reloads. Strip mode is unchanged and stays the
default, so existing sessions are unaffected until a user opts in.

### Added
- **Tabs view mode.** A segmented toggle in the top bar switches the plancia
  between `strip` (the tiling strip) and `tabs` (a scrollable tab bar over one
  focused pane). In tabs mode each tab shows its window's title and a close
  button that closes the window directly — no need to minimise it first — and the
  tab bar scrolls horizontally when there are many windows, keeping the active
  tab in view. The chosen mode is persisted (`localStorage` `gosidian.ui`).
- New `plancia.viewStrip` / `plancia.viewTabs` / `plancia.viewToggle` UI strings
  across all five locale catalogs.

### Changed
- **plancia dependency bumped to `0.3.0`**, which adds the `v-model:view-mode`
  layout, a scrollable closable tab bar, and `KeepAlive`-bounded mounting for the
  tabs pane (only the focused window is mounted). In tabs mode, hosting many
  windows goes from O(N) mounted subtrees to O(1) — the key lever for large
  workspaces.

### Notes
- Additive and backward-compatible: the default view mode is `strip`, so the UI
  looks and behaves exactly as before until a user switches to tabs. No migration.

## [2.13.0] — 2026-06-30 — "Agent anchors: referenced agents from the vault"

MINOR release. A new opt-in subsystem lets your vault `type:agent` notes become
spawnable CLI subagents without copying them: at session bootstrap gosidian
returns a set of thin local "anchors" (e.g. `.claude/agents/<slug>.md`) whose
body simply pulls the canonical role from the vault at spawn time via
`memory_get`. One source of truth, no duplication. Fully additive and
**off by default** — with the master switch unset, bootstrap behaves exactly as
before, so existing deployments need no migration.

### Added
- **Agent anchors (referenced agents).** `memory_bootstrap` accepts an optional
  `profile` (default `claude`) and, when enabled, returns an `anchors` block: the
  desired set of local anchor files (each with its content, a `meta_version`
  fingerprint, and the canonical vault path it pulls from) plus a `reconcile`
  directive. The server never writes outside the vault — it computes the desired
  set; the agent materialises and reconciles the files in its own working
  directory using each file's `gosidian:anchor` marker. `memory_init_agent` gains
  the same `anchors` output.
- **`memory_promote_agent` tool.** Adopts a foreign, hand-written local agent
  file (one without a `gosidian:anchor` marker) into a canonical vault
  `type:agent` note — preserving its body and capturing its name/tools into a
  `harness:` frontmatter block — and returns the anchor to replace it with. A
  one-shot migration path for pre-existing subagent files.
- **Per-project `use_anchors` flag** (off by default) and the
  **`GOSIDIAN_ANCHORS_ENABLED`** master switch (off by default): two-axis opt-in
  gating that mirrors the shared global-projects feature.

### Notes
- Off by default on every axis (master switch AND per-project `use_anchors` AND
  profile support). With the master switch unset the bootstrap payload is
  unchanged — no migration, no behaviour change.
- Anchors are a local projection of the vault (the single source of truth); treat
  them as generated files (e.g. gitignore `.claude/agents/`).

## [2.12.0] — 2026-06-25 — "Auth/admin hardening + plancia window-manager library"

MINOR release. Three authentication and administration features — TOTP QR
enrolment with server-side enforcement, direct user creation from the web UI,
and per-project sharing — land alongside an internal refactor: the tiling
window-manager is now the standalone open-source
[`plancia`](https://github.com/daniele-chiappa/plancia) library, consumed from
npm. Additive and non-breaking — the new sharing model is opt-in (default
unchanged) and the global TOTP policy is untouched, so existing deployments
need no migration.

### Added
- **TOTP enrolment QR code + server-side enforcement.** The enrolment screen now
  renders a real scannable QR (inline pure-Go SVG; the CLI prints an ASCII QR)
  instead of a bare secret/URI. When the global TOTP policy is `required`,
  enrolment is now enforced server-side: requests from a non-enrolled account are
  gated (`403 auth.enrollment_required`) and the web UI shows a forced enrolment
  interstitial — even mid-session.
- **Admin: create a user directly from the web UI.** Owners can create a member
  or guest from Admin → Users (`POST /admin/users`) with a client-side password
  generator (Web Crypto); duplicate usernames return `409`. The initial TOTP
  policy for the new user is selectable.
- **Per-project membership ACL (opt-in sharing).** A new per-user, per-project
  membership list (`read` / `write`) lets owners share individual private
  projects without making them public. The role stays the ceiling — a guest never
  writes, even with a `write` membership; membership only narrows scope. Gated by
  a global `member_scope` toggle (`all` | `members`) that **defaults to `all`**,
  so behaviour is unchanged until you opt in. Member management is owner-only.

### Changed
- **The tiling window-manager is now the external `plancia` library.** The
  in-tree window-manager has been extracted into a standalone, zero-runtime-deps
  npm package (`plancia`) and is consumed as a normal dependency — same UI,
  cleaner boundary. `plancia@0.2.0` adds window drag-resize (draggable right edge,
  double-click resets) and percentage width presets.

### Security
- **dompurify 3.4.11** (was 3.4.10) — fixes GHSA-cmwh-pvxp-8882 (permanent
  `ALLOWED_ATTR` pollution via `setConfig()`), on the HTML-note sanitisation
  path.
- Dependency maintenance: `mark3labs/mcp-go` 0.55.0, `modernc.org/sqlite` 1.53.0.

### Notes
- Non-breaking by default: `member_scope` defaults to `all` (no per-project
  gating until you enable it) and the global TOTP mode is unchanged. No data
  migration is required.

## [2.11.0] — 2026-06-17 — "Read-only anonymous access (open mode)"

MINOR release. An opt-in read-only mode lets you serve a gosidian instance to
anonymous visitors — a public showcase or read-only wiki — without giving up
authentication for editing. Off by default; existing deployments are unchanged.

### Added
- **`GOSIDIAN_OPEN_MODE=readonly`.** When set, token-less web requests are
  served as an anonymous guest instead of being rejected: read-only, and limited
  to projects you have marked **public** (private projects stay hidden). The
  existing role model does the enforcing — guests cannot write, admin routes stay
  owner-only, and the MCP API is unaffected (still token-only). The web UI
  detects the mode and renders the read-only guest view with a **Login** button
  (so an owner can still sign in and edit) instead of forcing the login page.
  Live updates (SSE) stay token-only, so anonymous sessions never receive events.
  Anyone who can reach the server can read public projects, so enable it
  deliberately.

### Fixed
- The CLI (`gosidian user disable`) and the internal docs no longer claim a web
  UI "open mode" that the v2 SPA did not actually implement. With no users and
  the default config the UI requires `gosidian user setup` to provision an owner
  (or the new `GOSIDIAN_OPEN_MODE=readonly`).

## [2.10.0] — 2026-06-17 — "Try it in Codespaces + interactive HTML notes"

MINOR release. A one-click GitHub Codespaces demo so anyone can try gosidian in
the browser with zero setup, plus a fix that finally lets HTML notes run their
own inline JavaScript. Additive — existing deployments need no migration.

### Added
- **One-click demo in GitHub Codespaces.** An "Open in GitHub Codespaces" badge
  in the README launches a private, throwaway instance that builds gosidian from
  source, seeds a small English demo vault (backlinks, graph view, full-text
  search, an `.html` note and a media note), and opens the web UI on port 8080.
  A `demo` / `gosidian-demo` account is provisioned automatically so the UI is
  usable immediately. Lives under `.devcontainer/` and is excluded from the
  Docker image build context.

### Fixed
- **HTML-note inline scripts now run under the strict CSP.** HTML notes render
  in a sandboxed `srcdoc` iframe, which inherits the SPA shell's
  `script-src 'self'` — that intersected away the iframe's own `'unsafe-inline'`,
  so a note's inline `<script>` was silently blocked and the "JavaScript runs"
  promise of HTML notes did not hold. The shell now emits a per-request CSP
  nonce (`script-src 'self' 'nonce-…'`) and exposes it via a
  `<meta name="csp-nonce">` tag; the SPA stamps that nonce onto the note's
  `<script>` tags so they execute. Notes still run in an opaque origin
  (`sandbox="allow-scripts"`, no `allow-same-origin`) with the iframe's own
  `default-src 'none'` blocking the network, so the shell's execution surface is
  unchanged — interactivity is restored without weakening isolation.

### Security
- The SPA shell CSP is now per-request: a fresh 128-bit base64url nonce on every
  `index.html` response (already `Cache-Control: no-store`), generated from the
  system CSPRNG and fail-closed on error. The nonce is consumed only by the
  sandboxed HTML-note iframe; the shell itself ships no inline scripts.

## [2.9.1] — 2026-06-16 — "i18n fix for the v2.9.0 UI"

PATCH release. The UI components added in v2.9.0 shipped with hardcoded strings
instead of going through the i18n catalogs, so the note-creation form, the
media-note placeholder, the tree `+` button and the note-header icon buttons
ignored the active locale (an English UI showed Italian, and an Italian
operator saw stray English). No behaviour or API change; no migration.

### Fixed
- **Localized the v2.9.0 UI strings.** `NoteCreateView`, `MediaPreview`, the
  tree folder `+` button and the `NoteView` header icons (Print / Download /
  Copy / History) now read from the i18n catalogs (new `note`, `note_create`,
  `media` namespaces + `tree.new_note_here`) via `t()` instead of hardcoded
  text. Strings ship for `it`/`en`; other locales fall back to `en` through the
  catalog's normal fallback chain.

### Changed
- Refreshed the README demo GIF (now rendered entirely in English) and
  consolidated the recording storyboard into `web/scripts/record-demo.mjs`,
  parametrized via `DEMO_LOCALE` / `DEMO_PRESET`.

## [2.9.0] — 2026-06-16 — "Image media notes, manual creation & cheap asset ingestion"

MINOR release. Images become first-class, addressable notes; the web UI gets
back manual note creation; and getting images into a vault no longer means
pushing base64 through an agent's context. Everything new is off-by-default or
additive — existing deployments need no migration.

Design principle throughout: **the stored note (and what an LLM reads over MCP)
keeps a lightweight image *reference*** — `type: image` + `media:`, or
`![[image]]` — so agents read text, not bytes (token savings). Base64 lives
only in the web-UI presentation layer (HTML render, downloads).

### Added
- **Image media notes (ADR-013).** A markdown note whose frontmatter declares
  `type: image` + `media: <attachment>` is resolved as a first-class image
  note: the body is the searchable caption/transcript, while the read paths
  (REST `GET /notes` and MCP `memory_get`) expose a structured `kind` + `media`
  overlay. The note stays plain `.md`, so tags, links, backlinks, graph and FTS
  all work unchanged. Off by default — enable with `[vault] media_notes`
  (`GOSIDIAN_VAULT_MEDIA_NOTES`). New MCP tool `memory_create_media_note`
  (upload + note in one call), and a dedicated image render in the web UI.
- **Manual note creation in the web UI.** A `+` on each tree folder opens a
  unified creation form — Markdown or Image — restoring manual creation that
  was never ported in the v2.0 SPA migration.
- **Cheap image/asset ingestion** (so illustrated docs are authorable without
  base64-through-context):
  - **`POST /mcp/upload`** — a multipart HTTP upload authenticated by the same
    MCP bearer token as the SSE stream (path mirrors your `/sse` URL with
    `/sse`→`/upload`). Bytes travel over HTTP, never the model context; returns
    `{path, url, mime, kind, size}`.
  - **Bridge directory** — set `[mcp] bridge_dir` (`GOSIDIAN_MCP_BRIDGE_DIR`)
    to a shared staging dir; agents stage a file and pass `bridge_filename`,
    the server reads and consumes it. For co-located deployments.
  - `memory_create_media_note` and the upload tools gain an `attachment` /
    `bridge_filename` path so a previously-uploaded image is referenced, not
    re-sent.
- **Obsidian image embeds.** `![[image]]` (and `![[image|alt]]`) now render as
  inline images in markdown notes, resolving an attachment or a media note's
  image.
- **Images render in HTML notes.** A single-file HTML note that references
  vault images by URL now shows them: the images are fetched and inlined as
  `data:` URIs at render time (cached immutably), within the existing
  sandboxed-iframe CSP — the stored note is untouched.
- **Self-contained download.** `GET /notes/<path>?inline` returns the note with
  its image references embedded as `data:` URIs (markdown `![[...]]` / `![](...)`
  and HTML `<img>`), so a downloaded `.md`/`.html` is portable. The stored note
  keeps the reference.

### Changed
- Upload tool descriptions now lead with the cheap ingestion paths; a base64
  upload over ~128 KiB returns a `hint` redirecting to the HTTP/bridge path.

### Fixed
- HTML notes authored with a bare markdown `--- … ---` frontmatter block
  (instead of the HTML-comment-wrapped form) are now tolerated: their
  title/tags are indexed and the block no longer renders as visible text.

### Notes
- `media_notes`, `bridge_dir` and the `?inline` overlays are all
  off/lightweight by default; no migration. MCP reads and stored notes always
  keep the lightweight image reference.

## [2.8.0] — 2026-06-16 — "Vite 8 + Vue toolchain upgrade"

MINOR release. A full build-toolchain upgrade with no behaviour change for end
users — the SPA looks and works the same. Existing deployments need no
migration.

### Changed
- **Build toolchain upgraded to Vite 8** (bundler is now Rolldown), together
  with `@vitejs/plugin-vue` 5→6, Vitest 3→4, TypeScript 5.5→5.9, vue-tsc 2→3,
  `@vue/tsconfig` 0.5→0.9, `@intlify/unplugin-vue-i18n` 4→11 and **vue-i18n
  9→11**. The i18n catalogs are still AOT-precompiled, so the SPA keeps running
  under the strict `script-src 'self'` CSP with no runtime `eval`.
- `rollupOptions.output.manualChunks` migrated to the function form (Rolldown
  no longer accepts the object form); the graph/editor code-split is unchanged.
- Bundle output is marginally smaller with Rolldown.

### Security
- `npm audit` is clean (0 vulnerabilities): patched pre-existing DOMPurify,
  `form-data` (high-severity CRLF injection) and `js-yaml` advisories, and the
  esbuild advisory (`GHSA-gv7w-rqvm-qjhr`) stays pinned out via an `overrides`
  entry (esbuild is now only a build-time transitive of the i18n plugin).

### Internal
- The browser canary now also boots the **authenticated** app shell under the
  production CSP (via an injected auth state, no seeded user), not just the
  login page — closing the gap that let a vue-i18n runtime-compiler regression
  reach a real browser during this upgrade.

## [2.7.2] — 2026-06-15 — "dependency maintenance"

PATCH release. Routine dependency maintenance and a transitive security fix.
No behaviour changes; existing deployments need no migration.

### Security
- **esbuild pinned to `^0.28.1`** via an npm `overrides` entry, resolving
  `GHSA-gv7w-rqvm-qjhr` (missing binary integrity verification). The project
  uses esbuild only as a build-time tool (via Vite) and does not ship it in the
  runtime image, so real-world exposure was low — patched as hygiene. The fix
  stays on Vite 6; the Vite 6→8 major upgrade is intentionally deferred.

### Changed
- Bumped `golang.org/x/crypto` 0.52→0.53 and `golang.org/x/term` 0.43→0.44
  (plus transitive `x/sys`, `x/text`, `x/net`).
- Updated the Alpine runtime base image from 3.20 to 3.24.

## [2.7.1] — 2026-06-15 — "git-sync backup health + note download"

PATCH release. A degraded git-sync backup no longer marks the container
unhealthy, and a Download button is added to the note header. Purely additive
plus a health-reporting fix; existing deployments need no migration.

### Added
- **Download original file** — a Download button in the note header saves the
  note's raw source file (`.md` or `.html`) as-is, fully client-side (no server
  round-trip).

### Fixed
- **A degraded git-sync backup no longer fails container health.** When the
  git-sync backup is degraded — for example a push blocked by remote divergence
  or local repository corruption — the container is no longer reported
  `unhealthy`: `/healthz` readiness is now gated on the index (core) alone,
  while backup degradation stays observable in the `git_sync.healthy` field and
  the Prometheus gauge `gosidian_gitsync_status`. git-sync additionally
  classifies local repository corruption (`bad object` / empty object file) and
  surfaces an actionable error in place of a raw git message.

## [2.7.0] — 2026-06-13 — "print to PDF + unified frontmatter detection"

MINOR release. Adds a Print / Save-as-PDF action for Markdown notes in the web
UI, and unifies frontmatter detection across the indexer, linter and MCP tools
so they can no longer disagree on a note — fixing cases where MCP tools ignored
the frontmatter of `.html` notes. Purely additive; existing deployments need no
migration.

### Added

- **Print / Save as PDF for Markdown notes.** A Print button in the note header
  (view mode) prints just that note through the browser's native print /
  Save-as-PDF dialog. A scoped `@media print` stylesheet shows only the rendered
  note — hiding the rest of the plancia and the browser's own header/footer
  chrome — so a single, clean page reaches the printout. HTML notes are not
  printable yet (the browser clips the sandboxed iframe to a single page).

### Fixed

- **Frontmatter detection unified across subsystems.** A single path-aware
  parser primitive now backs the indexer, the linter and every MCP tool, so they
  can never disagree on whether a note has frontmatter or what its tags are. This
  fixes several MCP tools (`memory_todos`, `memory_importance`,
  `memory_refresh_hot`, `memory_handoff`, and the discovery tools) that
  previously read no frontmatter from `.html` notes — silently skipping their
  tags, status, and plan metadata. A cross-subsystem consistency test guards
  against the two detection paths drifting again.

## [2.6.0] — 2026-06-12 — "graph analytics + HTML notes"

MINOR release. Two additive feature tracks: graph-analytics MCP tools over the
wiki-link graph gosidian already maintains, and support for single-file `.html`
documents as first-class notes rendered in a sandboxed iframe (opt-in, off by
default). Purely additive; existing deployments need no migration.

### Added

- **Graph analytics MCP tools.** `memory_hubs` ranks the most-connected notes by
  undirected wiki-link degree (the inverse of orphan notes — where the graph
  concentrates). `memory_path` returns the shortest path between two notes over
  the wiki-link graph. Both scope to a single project or run vault-wide.
- **`unlinked-mentions` lint rule (opt-in).** Flags prose that names another
  note's title or basename without linking it, surfacing missing
  `[[wiki-links]]`. It is advisory and higher-noise on a dense vault, so it is
  excluded from the default lint run — name it explicitly in `rules` to enable it.
- **First-class single-file HTML notes (opt-in, off by default).** With
  `[vault] html_notes` enabled (env `GOSIDIAN_VAULT_HTML_NOTES`), a `.html` file
  (HTML + inline CSS/JS) is indexed like a markdown note: frontmatter (a
  `--- YAML ---` block wrapped in a leading HTML comment), tags, wiki-links and a
  full-text body all participate in the graph, backlinks and search. The web UI
  renders such notes in a sandboxed `<iframe sandbox="allow-scripts">` with no
  same-origin access and an injected `Content-Security-Policy: default-src 'none'`,
  so author-supplied scripts run but cannot reach the viewer's session, the API,
  or the network.

### Fixed

- **Lint frontmatter rules now understand HTML notes.** The `frontmatter-missing`
  and `frontmatter-tag-unknown` checks read an HTML note's comment-wrapped
  frontmatter (dispatching on file type the same way the indexer does), so a
  well-formed `.html` note is no longer reported as missing its frontmatter.
- **`memory_lint` reports the rules it actually ran.** The response `rules` field
  now reflects the requested rule set (e.g. an explicit opt-in rule) instead of
  always echoing the default list.

### Notes

- All changes are additive and backward-compatible. HTML notes are **off by
  default**: enable `html_notes` consciously after reviewing the sandbox/CSP
  security model, since it lets one user author markup that another user renders.
  No migration is required.

## [2.5.0] — 2026-06-10 — "self-improve opt-in toggle"

MINOR release. Operators can now toggle a token's self-improvement opt-in
after the token was created — from the CLI, the admin API, or the admin SPA —
instead of recreating the token or hand-editing the store. Bootstrap also stops
flagging the agent instruction file as missing when it correctly lives outside
the vault. Purely additive; existing deployments need no migration.

### Added

- **Toggle self-improve opt-in on existing tokens.** A new `gosidian token
  opt-in --id <id> [--off]` CLI subcommand (with `--all`), a
  `PATCH /api/v1/admin/tokens/{id}` endpoint, and a "Self-improve" toggle in the
  admin Tokens view let owners enrol or withdraw an already-issued MCP token
  from the self-improvement loop. Previously the flag could only be set at
  token-creation time. The token API view now includes `self_improve_opt_in`,
  and token updates are recorded with a new `token_update` audit action.

### Changed

- **`memory_bootstrap` no longer reports the instruction file as missing.** In
  the stub model the agent instruction file lives in the agent's working
  directory, outside the vault, so its vault-absence is expected. Bootstrap now
  sets `agent_md.expected_external` instead of listing `AGENTS.md` in `missing`
  (which is reserved for genuinely absent vault scaffold such as `hot.md` /
  `README.md`). This supersedes the v2.4.0 behavior where `AGENTS.md` was always
  added to `missing`.

### Notes

- All changes are additive and backward-compatible: existing tokens keep their
  current opt-in state, and the new API / bootstrap fields are additive — a
  client that ignored them keeps working. No migration is needed.

## [2.4.0] — 2026-06-10 — "directives versioning"

MINOR release. The agent-facing memory protocol gains versioned operational
directives served at session start, a thin versioned instruction-file stub,
and agent-agnostic instruction-file detection. Purely additive — existing
deployments need no migration; the new response fields are additive and the
self-healing directives upgrade older projects automatically.

### Added

- **Bootstrap-served directives.** `memory_bootstrap` now returns
  `directives_block` (the full operational directives — vault folder map,
  ingest rules, plan/skill conventions, end-of-task workflow, tag vocabulary)
  plus `directives_version`. Projects read the rules fresh every session
  instead of duplicating them in their instruction file, so they can no longer
  drift out of date.
- **Versioned instruction-file stub.** `memory_init_agent` now emits a thin
  stub (session-bootstrap rule + local-specifics) carrying a
  `<!-- gosidian:stub v=N -->` marker, and `memory_bootstrap` reports
  `stub_version` so an agent knows when its (rarely changing) stub should be
  regenerated. The full directives live in `directives_block`, not in the file.
- **Self-healing of pre-stub projects.** The served directives instruct a
  project whose instruction file predates the stub system to convert itself
  once at bootstrap — existing projects upgrade with no manual rollout.

### Changed

- **Agent-agnostic instruction-file detection.** Bootstrap no longer assumes
  `CLAUDE.md`: it probes `AGENTS.md`, `CLAUDE.md`, `.cursor/rules.mdc`,
  `CONVENTIONS.md` and reports the detected file as `agent_md` (replacing the
  former `CLAUDE.md`-specific `claude_md` field). `missing` lists `AGENTS.md`
  when none is present.
- **Single source of truth for conventions.** The scaffold templates
  (`karpathy-wiki` prompt + index READMEs) and the non-Claude init prompts
  (Cursor / Codex / Aider / generic) no longer restate the tag vocabulary,
  plan format, or ingest rules — they point at the bootstrap `directives_block`.

### Notes

- New MCP response fields are additive; a client that ignored them keeps
  working. The `claude_md` → `agent_md` rename only affects callers that read
  that informational field directly.

## [2.3.2] — 2026-06-09 — "security patch follow-up"

PATCH release. Completes the note-titles allocation hardening started in
v2.3.1. No user-facing or API changes; existing deployments need no
migration.

### Security

- **CodeQL `go/uncontrolled-allocation-size` (HIGH), second occurrence.**
  v2.3.1 capped the first of the two result-slice allocations in the
  note-titles autocomplete endpoint to a constant, but the second one (on
  the search branch) was left request-derived, so the alert stayed open.
  Both allocations now use the constant cap; neither depends on the
  request-supplied `limit`. As before, the value was already clamped to
  `[1, 50]`, so there was no practical exploit.

## [2.3.1] — 2026-06-09 — "security patch"

PATCH release. Dependency and static-analysis security fixes, a dev-tooling
upgrade, and dead-code / release-notes housekeeping. No user-facing or API
changes; existing deployments need no migration.

### Security

- **CodeQL `go/uncontrolled-allocation-size` (HIGH).** The note-titles
  autocomplete endpoint pre-allocated its result slice with a
  request-supplied `limit`. The value was already clamped to `[1, 50]`, so
  there was no real exploit, but the allocation now uses a constant cap so
  its size never depends on unvalidated input.
- **`go-ntlmssp` 0.1.0 → 0.1.1.** Closes a medium advisory (NTLM challenges
  could panic on malformed payloads); indirect dependency of the LDAP
  client.

### Changed

- **Dev tooling: Vite 5 → 6, Vitest 2 → 3.** Closes the critical Vitest
  advisory (UI-server arbitrary file read/exec) and the dev-only
  Vite/esbuild advisories — `npm audit` is now clean. No bundle behaviour
  change for end users; the runtime SPA stack (Vue 3.5, vue-i18n 9 AOT,
  Tailwind 3.4) is unchanged.

### Removed

- Dead code: three unbundled leftover SPA views from the plancia refactor
  (`HomeView`, `PlaceholderView`, `ConflictDialog`) and two unused Go
  test/router helpers.
- The per-version `RELEASE_NOTES_*.md` files — release notes are now
  consolidated into this single CHANGELOG (see the note above).

## [2.3.0] — 2026-06-08 — "plancia"

MINOR release. The web UI becomes a tiling window manager, and two
opt-in features land — all backward compatible and off by default.

### Added

- **Plancia window manager.** A niri-style scrollable tiling workspace:
  notes, the graph, search, and config forms open as resizable windows
  side by side instead of one page at a time. Windows resize in steps
  (small / medium / full), minimize to a scrollable footer, and a
  per-window "direct links" button opens the one-hop ego-graph of a note.
  Open windows + focus are encoded in the URL (shareable, reload-safe),
  with a `localStorage` fallback. The app menu moved into a collapsible
  sidebar section; the command palette (⌘K) and wikilinks open windows.
- **Global projects** (opt-in, off by default). Shared `global` (public)
  and `global-private` projects whose skills, agents, and scaffold
  templates any project can reuse, with local-overrides-global merge.
  Gated by `GOSIDIAN_GLOBAL_ENABLED` and a per-project `use_globals`
  flag. See `docs/vault/global-projects.md`.
- **Self-improvement loop** (experimental, off by default). Agents record
  structured usage-friction insights via the `memory_self_improve` MCP
  tool, kept in a private `insights` project for the owner to triage.
  Opt-in per token. See `docs/mcp/self-improvement.md`.
- Two new MCP tools — `memory_self_improve` and `memory_global_check`
  (48 tools total).

### Changed

- A note now opens as a **single window with an in-place View/Edit
  toggle** — editing no longer navigates to a separate page. The editor
  (CodeMirror) mounts lazily and is hidden for read-only users.
- **Documentation corrected**: the web UI has been a Vue 3 SPA since
  v2.0; the README, web-UI overview, FAQ, and architecture pages that
  still described the old HTMX stack are now accurate.
- `modernc.org/sqlite` updated to 1.52.0.

### Notes

- Fully backward compatible. Global projects and the self-improvement
  loop are **off by default**; existing deployments need no migration.
  Deep-link routes (`/notes/<path>`, `/graph`, …) still work — they open
  the matching window in the plancia.

## [2.2.0] — 2026-06-08 — "auth & roles"

MINOR release. Adds role-based access control, two-factor (TOTP), and
LDAP / Active Directory login on top of the existing multi-user web
login. Fully backward compatible: TOTP defaults to `off` and LDAP to
disabled, so existing single-owner / member setups are unaffected and
need no migration.

### Added

- **Role-based access control.** Three roles — **owner**, **member**,
  **guest** — enforced by a centralized, fail-closed authorization layer
  (`internal/authz`). A read the role may not perform returns **404**
  (the resource's existence is hidden); a forbidden write returns
  **403**. An unrecognized role degrades to public-read only.
- **Public / private projects.** Each project carries a `public` flag
  (default **private**). Public projects are readable by guests; private
  ones are visible only to owners and members. Guests are filtered
  consistently across the sidebar, search, tags, note titles, and the
  graph.
- **TOTP two-factor authentication.** A global mode — `off` /
  `optional` / `required` — plus a per-user override (inherit / enabled
  / disabled). Self-service enrolment with confirm-before-activate;
  `off` is a lockout-proof master switch. Configurable via
  `webauth.totp_mode` / `GOSIDIAN_TOTP_MODE`.
- **LDAP / Active Directory login.** Search-then-bind against an
  external directory; the first successful login auto-provisions a local
  **guest** account (no password stored). A local username always
  shadows LDAP. LDAPS and StartTLS are supported, with a configurable
  user filter (OpenLDAP `(uid=%s)`, Active Directory
  `(sAMAccountName=%s)`). New `[ldap]` config block and `GOSIDIAN_LDAP_*`
  environment variables.
- **Docs**: a new [Authentication & roles](docs/web-ui/authentication.md)
  page, plus a disposable LDAP test harness under `deploy/ldap-test/`.

### Changed

- **Graph view** now honours per-role visibility and opens on the most
  recently edited project the user can see, instead of rendering the
  entire vault at once.
- **`modernc.org/sqlite`** 1.51.0 → 1.52.0.

### Security

- Guests can never hold MCP tokens — token creation is owner/member-only
  and demoting a user to guest cascade-revokes their tokens — so the
  read-only boundary holds across both the web UI and MCP, with no
  MCP-layer changes required.

### Notes

- LDAP is validated end-to-end against OpenLDAP over plain LDAP, LDAPS,
  and StartTLS. The Active Directory path is configuration-only on the
  same code; validate it against your domain controller.

## [2.1.2] — 2026-06-08 — "security bundle"

PATCH bundle. Closes six open Dependabot PRs (#23–#28) and resolves
six Dependabot security alerts. The only runtime-facing fix is axios
in the SPA bundle; the Go bumps are routine hygiene; the dev-only
vitest critical is deferred (see below).

### Security

- **`axios`** 1.15.2 → 1.16.0 — runtime dependency, ships in the SPA
  bundle. Patches three advisories: ReDoS via cookie-name injection
  (high), allocation of resources without limits / DoS (high), and a
  proxy-authorization header injection via prototype pollution (low).
  Closes #25.
- **`js-cookie`** 3.0.5 → 3.0.8 — transitive, dev-only (via
  `js-beautify`). Patches per-instance prototype hijack in `assign()`
  (high). Closes #23.

### Changed

- **`github.com/mark3labs/mcp-go`** 0.52.0 → 0.54.1 (closes #28).
- **`modernc.org/sqlite`** 1.50.0 → 1.51.0 (closes #27).
- **`golang.org/x/crypto`** 0.51.0 → 0.52.0 (closes #24).
- Transitive via `go mod tidy`: `golang.org/x/sys` 0.44 → 0.45,
  `modernc.org/libc` 1.72.0 → 1.72.3.

### Deferred

- **`vitest`** 2.1.9 → 4.1.0 (#26) is *not* merged. The advisory
  (Vitest UI server arbitrary file read/exec, **critical**) is patched
  only in 4.1.0, which requires `vite ^6 || ^7 || ^8` — pulling in the
  full Vite 5 → 8 major upgrade already tracked for the v2.2.x cycle
  (incremental 5 → 6 → 7 → 8 with runtime SPA validation per step).
  vitest is a **dev-only** test runner; the vulnerable surface
  (`vitest --ui`) is never built into the image nor exposed in
  production. The alert remains `dismissed: tolerable_risk` until the
  Vite upgrade lands. #26 is closed without merging.

### Notes

- Unlike v2.1.0 / v2.1.1, the SPA `dist/` **is** rebuilt here to pick
  up axios 1.16.0 — this is a security release, not a Go-only PATCH.
  Vitest 16/16 green, `npm audit --omit=dev` = 0 vulnerabilities
  (runtime), `go test -race ./...` green across all packages.

## [2.1.1] — 2026-05-11 — "deps cleanup #2"

PATCH bundle. Closes 4 open Dependabot Go-module PRs and overrides
the Node 22 → 26 (Current) proposal with Node 22 → 24 (LTS) for
stability long-term. No runtime behaviour change — the SPA bundle is
unaffected (only Go deps + Docker base modified).

### Changed

- **`github.com/fsnotify/fsnotify`** 1.10.0 → 1.10.1 (closes #17).
- **`golang.org/x/term`** 0.42.0 → 0.43.0 (closes #18).
- **`golang.org/x/crypto`** 0.50.0 → 0.51.0 (closes #19).
- **`github.com/mark3labs/mcp-go`** 0.50.0 → 0.52.0 (closes #20).
  Includes upstream fix mark3labs/mcp-go#830
  *"setTools may resulted in an empty tools"* (v0.51.0) — defensive
  improvement to the pattern gosidian uses in `internal/mcp/tools.go`.
- **`Dockerfile`** builder stage: `node:22-alpine` → `node:24-alpine`
  (overrides Dependabot PR #16 which proposed `node:26-alpine`).
  Node 24 is the current LTS line (support through October 2027),
  Node 26 is the Current release with a shorter support window. The
  override prioritises stability over latest.
- Transitive bumps via `go mod tidy`: `golang.org/x/sys` 0.43 → 0.44,
  `golang.org/x/text` 0.36 → 0.37.

### Deferred

- **PR #15 vite 5.4.21 → 8.0.11 + esbuild removal + vitest major**
  is closed without merging. The jump spans 3 major versions of
  Vite (5 → 6 → 7 → 8) and removes esbuild as a direct dependency.
  CI build is green but the runtime SPA behaviour under strict CSP +
  plugin compatibility (@vitejs/plugin-vue, @intlify/unplugin-vue-i18n,
  Tailwind 3.4) was not validated. A dedicated upgrade plan with
  incremental 5 → 6 → 7 → 8 steps and runtime testing per step is
  tracked for the v2.2.x cycle. The two related Dependabot alerts
  (vite GHSA-4w7w-66w2-5vf9 medium, esbuild GHSA-67mh-4wv8-2f99
  medium) remain `dismissed: tolerable_risk` — dev-only attack
  surface, GitHub-hosted CI runner is the only consumer of `vite
  dev`.

### Notes

- **No behaviour change for end users**. The SPA `dist/` bundle is
  not rebuilt by this PATCH — the embedded assets match v2.1.0
  byte-for-byte. Only the Go binary and the builder image base
  change.
- `go vet ./...`, `go test ./...` 16/16 packages green
- `npm audit --omit=dev` = 0 vulnerabilities (unchanged from v2.0.1)
- Vitest 16/16 green

## [2.1.0] — 2026-05-08 — "lint vocabulary extension"

MINOR. Extends the `frontmatter-tag-unknown` lint rule with a
config-driven allow-list, so vaults can document their structural
tag patterns without weakening the rule for everyone. No behaviour
change for vaults that do not configure it.

### Added

- **`[lint.frontmatter_tag_vocabulary] extra_allowed`** in
  `<vault>/.gosidian/config.toml` — additive allow-list for the
  closed vocabulary checked by the `frontmatter-tag-unknown` rule.
  Format: `<namespace>:<value>` or bare token. Built-in namespaces
  (type/topic/status/pinned/project-name) are always honoured;
  the extension is purely additive — a vault never weakens its own
  discipline by setting this. Malformed entries (empty,
  leading/trailing colon, internal whitespace, double colon) are
  skipped silently at load time so a typo in the config does not
  crash the lint. See `docs/configuration.md#lint-vocabulary-extension`.
- New chainable setter `Linter.WithExtraAllowedTags(extra)` in the
  `internal/lint` package; `isKnownTag` is now a method so each
  Linter instance carries its own per-vault vocabulary extension.
- New `Server.SetLintExtraAllowedTags()` setter in the MCP package;
  `memory_lint` wires the per-vault config into each run.
- Three new unit tests covering the extension behaviour: extras
  silence configured tags, malformed entries are skipped silently,
  extras don't mask other unknowns.

### Changed

- `cmd/gosidian/main.go` reads `cfg.Lint.FrontmatterTagVocabulary.ExtraAllowed`
  at startup and passes it to the MCP server. Vaults without a
  `[lint]` section get the same behaviour as before.

### Notes

- **Backward-compatible**. Vaults without `[lint.frontmatter_tag_vocabulary]`
  see the built-in vocabulary unchanged. No migration, no schema
  delta, no runtime impact for existing deploys.
- Use case: a vault that legitimately uses tags outside the built-in
  namespaces (e.g. `status:reference` for reference notes that
  aren't snapshot/draft/done/archived, `topic:agent-template` for
  template-folder index notes) can document those tags in
  `.gosidian/config.toml` instead of accumulating warnings on every
  `memory_lint` run.

## [2.0.1] — 2026-05-08 — "deps cleanup"

PATCH bundle. Closes the two open Dependabot Go-module PRs and three
high+critical Dependabot npm advisories on dev dependencies. No
runtime behaviour change — the SPA bundle output is byte-identical
to v2.0.0.

### Changed

- **`github.com/mark3labs/mcp-go`** 0.47.1 → 0.50.0. Closes #12.
- **`github.com/fsnotify/fsnotify`** 1.7.0 → 1.10.0. Closes #13.
- **`web/` devDependencies**:
  - `happy-dom` 15.0.0 → 20.9.0 — closes GHSA-37j7-fg3j-429f
    (critical, VM Context Escape RCE), GHSA-w4gp-fjgq-3q4g (high,
    fetch credentials sourced from page origin), GHSA-6q6h-j7hj-3r64
    (high, ECMAScript module compiler unsanitised export names).
  - `playwright` + `@playwright/test` 1.47.0 → 1.59.1 — closes
    GHSA-7mvr-c777-76hp (high, browsers downloaded without integrity
    verification).
- **Go toolchain directive** auto-bumped 1.25.0 → 1.25.5 (side-effect
  of `go get`). Build target still pinned to `golang:1.25-alpine` in
  `Dockerfile`.

### Notes

- **Vite 5 → 6** (GHSA-4w7w-66w2-5vf9 medium, path traversal in dev
  server `.map` handling) and **esbuild 0.21 → 0.25**
  (GHSA-67mh-4wv8-2f99 medium, dev-server CSRF) **deliberately
  deferred**: dev-only attack paths (production build pipeline never
  exposes either dev server), GitHub-hosted CI runner is the only
  consumer, and Vite 6 is a major upgrade with a cascading plugin
  refresh cost (Vue plugin, intlify, Tailwind). Tracked for the v2.1
  cycle when the broader bundle modernisation lands.
- `vite build` produces a byte-identical SPA `dist/` post-bump — the
  upgraded dev tooling does not change the bundle. End users see no
  behavioural delta vs v2.0.0.
- Vitest unit suite 16/16 green with happy-dom 20. `go test ./...`
  green across all 16 packages. `npm audit --omit=dev` =
  0 vulnerabilities.

## [2.0.0] — 2026-05-08 — "SPA cutover + REST API v1"

**MAJOR.** The HTMX-rendered web UI is gone; gosidian now ships a
Vue 3 single-page application backed by a versioned REST API at
`/api/v1/*`. End-user URLs (`/notes/<path>`, `/projects/<slug>`,
`/graph`, `/search`, ...) keep working unchanged thanks to
Vue Router history mode + the SPA shell catch-all. The MCP transport
at `/mcp/sse` and the file upload pipeline are unchanged.

This is breaking for callers that hit legacy HTMX endpoints
directly. See `docs/migration-v2.md` and the **Migration from v1.x**
section below.

### Added

- **Vue 3 SPA** (`web/`) — production-grade single-page application
  served as `go:embed all:dist` from the Go binary. Stack: Vue 3.5 +
  TypeScript 5.5 (strict) + Vite 5 + Pinia 2 + vue-router 4 +
  Tailwind 3.4. AppShell + TopBar + sidebar tree, 4-mode editor
  (preview / split / stacked / edit-only) on CodeMirror 6, optimistic
  locking with conflict dialog (ETag + `If-Match` → 412),
  DOMPurify-sanitised markdown, axios + EventSource SSE, Pinia state
  with `pinia-plugin-persistedstate`. Lighthouse 100/100/100 on
  Login / Note / Graph.
- **REST API v1** at `/api/v1/*` — versioned, stable, fully
  documented. New `internal/api/v1/` package replaces the per-page
  Go handlers under `internal/server/handlers_*`. Endpoints cover
  the full v1.x surface plus the SPA-specific shapes (see
  `docs/migration-v2.md` for the full v1.x → v2.0 route mapping).
  Bearer-token authentication, rate-limited, JSON error envelope.
- **Strict Content-Security-Policy** attached to the SPA shell:
  `default-src 'self'`, `script-src 'self'` (no `unsafe-eval`,
  no `unsafe-inline`), `frame-ancestors 'none'`, `object-src 'none'`.
  Defence in depth: `X-Content-Type-Options nosniff`,
  `X-Frame-Options DENY`,
  `Referrer-Policy strict-origin-when-cross-origin`, minimal
  `Permissions-Policy`.
- **Theme presets** (4) — Catppuccin Mocha (default dark),
  Catppuccin Latte (light), Tokyo Night (dark blue),
  Solarized Light. Switchable at runtime via `/settings`. Each
  theme uses semantic CSS variable tokens; the Cytoscape graph
  resolves them to comma-form `rgb()`.
- **i18n** (5 languages: IT, EN, ES, FR, DE) — AOT-precompiled at
  build time via `@intlify/unplugin-vue-i18n` so vue-i18n's
  runtime message compiler never reaches `new Function()`. The
  SPA honours the server's `default_lang` from
  `GET /api/v1/version` on first boot.
- **Graph view** rewrite — Cytoscape 3.30 + fcose layout, three
  searchable comboboxes (Project / Tag / Focus) with sensible
  default sort orders (mtime desc, count desc, recent edits desc).
  Hover bring-forward highlights the focused node and dims the
  complement; full title shown on hover.
- **Playwright canary** (chromium + firefox) — regression guard
  for the runtime-eval / CSP-blocked-script class of incidents.
- **`docs/migration-v2.md`** — single source of truth for the
  upgrade path from v1.x, including the full v1.x → v2.0 route
  mapping table.

### Changed

- **Frontend bundle** is now `go:embed`ed from the SPA Vite build
  (`internal/server/web/dist/*`). Single binary, no separate static
  asset deployment. SPA shell catch-all serves `/notes/<path>`-style
  URLs to the Vue Router.
- **Login flow** — JWT-style bearer token (`gsp_<base64url>`)
  returned by `POST /api/v1/login`, persisted in the SPA under
  `localStorage["gosidian.auth"]` via Pinia persistedstate. The old
  cookie-session HTMX flow is gone.
- **Graph endpoint** payload includes server-side `tag`, `focus`,
  `depth`, `min_degree`, `limit` filters; the client now sends
  these as query params instead of computing on the fly.

### Removed

- **HTMX UI**: 21 Go HTML templates under
  `internal/server/templates/`, the per-page Go handlers
  (`internal/server/handlers_*.go`, `internal/server/render.go`),
  and the ~1 KLOC of custom JS / icons / CSS under
  `internal/server/static/{js,css,icons}/`. The new SPA + REST
  equivalent at `/api/v1/*` covers the same surface.
- **`gosidian_session` cookie auth** — replaced by Bearer tokens.
- **`GOSIDIAN_SPA_MODE` env var** — was a feature flag during the
  v2-spa development branch. With the cutover complete, the SPA is
  the only frontend and the flag is gone. Operators who set it
  explicitly can drop it from their env files.

### Fixed

- **Cytoscape theme rendering** — Cytoscape doesn't accept the
  `rgb(R G B)` space-separated form some Tailwind builds emit.
  The theme resolver now emits comma-form `rgb(R, G, B)` for graph
  styling. Fixes the blank/black graph nodes some users saw on
  initial paint after a theme switch.
- **i18n CSP failure** — vue-i18n's default runtime compiler used
  `new Function()`, which strict CSP blocks. Switched to AOT
  precompile via `@intlify/unplugin-vue-i18n`; the runtime carries
  no eval surface.
- **UI store hydration race** — `pinia-plugin-persistedstate`
  re-hydrated after `main.ts` had already read the store, causing
  themes to flash to the default on first paint. Hydration now
  happens inside `App.vue setup`.

### Security

- **`script-src 'self'`** strictly enforced. No `unsafe-eval`,
  no `unsafe-inline`. Verified end-to-end via Playwright canary
  in chromium + firefox at every CI run.
- **CSP defence in depth**: 4 additional headers
  (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`,
  `Permissions-Policy`).
- **Bearer-token rotation** on every login; server-side validation
  on every `/api/v1/*` request.

### Migration from v1.x

If you were on v1.1.0 or earlier:

1. **End-user URLs** keep working. Bookmarks survive.
2. **Legacy HTMX endpoints** (`/api/preview`, `/api/render`,
   `/api/tree`, `/api/backlinks`, `/api/note-excerpt`,
   `/api/command-palette`, `/api/attach`, `/api/upload`,
   `/api/i18n`) are gone (404). Migrate clients to the
   namespaced equivalents under `/api/v1/*`. See
   `docs/migration-v2.md` for the full mapping.
3. **Login flow** is JWT REST POST instead of cookie session.
   Bookmarklets / scripts that POSTed to `/login` should target
   `POST /api/v1/login` and use the returned `token` as
   `Authorization: Bearer <token>`.
4. **`GOSIDIAN_SPA_MODE`** — drop from env / compose. Removed.
5. **Database / vault format** — no migration. SQLite vault
   format is unchanged.
6. **MCP transport at `/mcp/sse`** — unchanged. MCP clients keep
   working without reconfiguration.
7. **Containers** — pull `ghcr.io/daniele-chiappa/gosidian:v2.0.0`,
   recreate the container, no volume changes.

### Notes

- Internal release counterpart: aggregates private `v2.0.0-beta`
  (Phase 0–8 cutover, 2026-05-01) plus 10 post-beta commits
  stabilising the SPA in production. Production deployment date:
  2026-05-05. Soak: 7 days on the beta tag, 3 days on prod, zero
  incident reports.
- New `docs/demo.gif` recorded against the v2.0 SPA via Playwright
  on a synthetic vault, replacing the v1.0 capture.

## [1.1.0] — 2026-04-29 — "Agent workflow + single-port"

Two-bundle MINOR. MCP transport now co-locates with the web UI on a
single port; two new MCP tools land for agent adoption and decoupled
file staging; the upload pipeline gets magic-bytes verification.

### Added

- **`memory_init_agent` MCP tool** — replaces `/init`-style scaffolding
  for Claude Code, Cursor, Codex, Aider, generic. Two modes
  (augment / from-scratch) selected by `existing_content`. New
  package `internal/initprompt/` with renderer + per-profile
  prompts + a single shared `gosidian_block.tmpl.md`.
- **`memory_upload_resource` MCP tool** — pre-uploader twin of
  `memory_upload_attachment`. Same storage and validation, returns
  the resource handle (path, url, mime, kind, size, hash) without
  an embed markdown — agents stage files first, attach later.
- **MCP single-port mode**: SSE transport mounted on the web port at
  `/mcp/sse`. A single SSH tunnel forwarding port 8080 reaches both
  web UI and MCP transport. New client URL:
  `http://<host>:8080/mcp/sse`. The legacy standalone listener
  (`--mcp-addr` / `GOSIDIAN_MCP_ADDR`) is now opt-in (deprecated).
- **`docs/mcp/upload.md`** — single reference for the three
  equivalent upload paths: REST `POST /api/upload`, MCP
  `memory_upload_attachment`, MCP `memory_upload_resource`. Decision
  tree, request/response contracts, MIME tolerance per extension,
  unified error catalogue mapping the same validation failures to
  REST status codes and MCP error results.
- **`docs/examples/docker-compose.image.yml`** — annotated template
  for pull-from-GHCR deploys (no Go toolchain, no `docker login`
  required for the public image, single-port mode by default).

### Changed

- **`/api/upload` co-located with MCP** on the web port. Agents
  behind an SSH tunnel forwarding only 8080 can now reach both the
  REST upload endpoint and the MCP transport through the same
  forward, removing a class of remote-deployment confusion.
- **SQLite engine bumped to 3.53.0** via `modernc.org/sqlite`
  1.32.0 → 1.50.0. Pure correctness margin from upstream fixes
  (64-bit RowID ABI, `Deserialize` memory leak,
  `commitHookTrampoline` signature) — gosidian doesn't use the
  affected APIs but the pull-through is still net-positive.
  Includes new `ColumnInfo` API and sqlite-vec v0.1.9.

### Fixed

- **MCP `/mcp/sse` returned `500 Streaming unsupported`** when
  reached via the shared web mux. Root cause: the metrics middleware
  wrapped the response writer in a struct that did not propagate
  `Flush()` through Go's interface promotion; the SSE handler's
  `w.(http.Flusher)` assertion failed and the stream never opened.
  Fix: the wrapper now forwards `Flush()` and exposes `Unwrap()`
  for `http.NewResponseController` compatibility.
- **`source_path` upload errors hint at the `data` parameter for
  remote setups**. Users running gosidian behind an SSH tunnel hit
  a cryptic "not inside any allowed upload root" — `source_path`
  is resolved server-side, so a client-side path will never match
  the allow-list. Both that error and the file-not-found branch
  now point the caller at base64 `data` as the correct alternative
  for cross-host uploads. Same hint added to the MCP tool
  descriptions so callers see it in the schema.

### Security

- **Magic-bytes verification on uploads** rejects MIME-spoofed
  payloads. `attach.VerifyMIME` inspects the first 512 bytes with
  `http.DetectContentType` and confirms the detected MIME family
  matches the declared extension, with per-extension tolerance
  (SVG/text, DOCX/XLSX as zip containers, PDF/ZIP exact). Catches
  the classic "JS-as-PNG", "HTML-as-PDF", "plain-text-as-ZIP"
  spoof shapes the extension allowlist alone could not stop.

### Deprecated

- `--mcp-addr` flag and `GOSIDIAN_MCP_ADDR` env var. Will be removed
  in a future major release once `/mcp/sse` has been the default
  for at least two minor versions. Existing deployments that keep
  the env var set continue to work and expose both endpoints; new
  deployments should drop the env var and migrate clients to
  `/mcp/sse`.

## [1.0.1] — 2026-04-25 — "Security hardening"

Bundle of security findings raised by the first CodeQL run on the
public repo. No behaviour change for callers using the documented
APIs; only inputs that would have escaped the intended root via
traversal, absolute paths, or null bytes are now rejected up-front.

### Security

- **`internal/trash`**: every public entry point (`DiscardNote`,
  `DiscardProject`, `Restore`, `Purge`) now calls a new `validateName`
  helper before any `filepath.Join`. The guard rejects empty input,
  null bytes, absolute paths (`/foo`, `\foo`), and any `..` component
  on either separator. Defends against path traversal via user-supplied
  ids/names reaching the trash directory or vault root. Closes 10
  CodeQL `go/path-injection` alerts (CWE-22).
- **`internal/server/handlers_login.go`** (`safeNext`): redirect
  validation now also rejects `?next=/\evil.com` (backslash
  protocol-relative URL), in addition to the already-existing reject
  for `?next=//evil.com`. Closes `go/bad-redirect-check` alert.
- **`internal/server/handlers_i18n.go`**: `lang` cookie now sets
  `Secure: true` when the request is over TLS (matches the pattern
  already used by the webauth session cookie). Closes
  `go/cookie-secure-not-set` alert.
- **`internal/audit/audit.go`** (`Log.Write`): `f.Close()` is now
  observed via a deferred closure that promotes a close-time error
  to the function's return value (named return). Prevents silent
  data loss on a failed flush. Closes
  `go/unhandled-writable-file-close` alert.

### Internal

- New regression test `TestBin_RejectsPathTraversal` in
  `internal/trash/trash_test.go` covers eight bad-input shapes
  (empty, `..`, `../etc/passwd`, `foo/../../etc`, absolute
  Linux/Windows paths, `..\windows`, null byte) across all four
  trash entry points.
- `validateName` is intentionally strict: callers that need looser
  semantics (e.g. allowing forward-slash separators in legitimate
  rel paths) sanitize before reaching the trash module.

### Notes

- Zero schema changes, zero breaking changes for third-party users.
- 8 additional CodeQL alerts on `internal/vault/vault.go` were
  dismissed as false positives (path-injection guarded by the
  existing `sanitizeProjectName` helper, which CodeQL does not
  recognize as a sanitizer).

## [1.0.0] — 2026-04-25 — "Initial public release"

First public release of gosidian: a self-hosted, Obsidian-compatible
markdown vault with a first-class MCP server so AI agents get the same
memory you do. Nine internal iterations (v1.0.0 → v1.10.0, ~1 week of
intensive work) stabilised the surface; this release opens the doors.

### Highlights

- **44 MCP tools** covering the full read / write / search /
  discovery / workflow surface — every tool honours ETag optimistic
  locking and token-scoped project filtering.
- **HTMX web UI** (editor, full-text search, graph view, command
  palette, settings, admin) running on the same binary as the MCP
  server.
- **Multi-project vault layout**: `<project>/<note>.md`, with
  cross-project wiki-links, scoped tokens, and a single SQLite FTS5
  index across the whole tree.
- **Agent-first design**: `memory_bootstrap(project)` returns the
  session-start context in one call; ingest patterns (ADR, plan,
  skill, agent, docs) are pre-baked conventions, not free-form.

### Features

**MCP server (44 tools)**

- Core CRUD: `memory_get`, `memory_get_section`, `memory_get_outline`,
  `memory_get_frontmatter`, `memory_create`, `memory_update`,
  `memory_edit`, `memory_append`, `memory_delete`, `memory_batch_get`
- Search & discovery: `memory_search` (cross-project filter),
  `memory_list_notes`, `memory_list_projects`, `memory_list_tags`,
  `memory_notes_by_tag`, `memory_notes_by_importance`, `memory_recent`,
  `memory_backlinks`, `memory_outlinks` (cross-project flag),
  `memory_stale`, `memory_pinned`, `memory_plans`, `memory_skills`
- Workflow: `memory_bootstrap`, `memory_create_handoff`,
  `memory_pending_handoffs`, `memory_compact` (dry-run), `memory_self_stats`,
  `memory_refresh_hot`, `memory_todos`, `memory_lint`, `memory_ask`
- Scaffold: `memory_project_scaffold` (multi-template),
  `memory_list_bootstrap_templates`, `memory_create_project`,
  `memory_delete_project`, `memory_rename_project`, `memory_rename_note`,
  `memory_move_note`
- Attachments: `memory_upload_attachment`, `memory_list_attachments`,
  `memory_delete_attachment`, `memory_attachment_info`
- Audit: `memory_audit_tail`

**Web UI (HTMX)**

- Editor with live preview, full-text search, graph view (Cytoscape
  vendored — no CDN), command palette, theme editor, multi-project
  navigation, settings page.
- Three admin-level theme presets: Midnight Luxury (default), Light
  Clean, High Contrast WCAG-AAA. Custom 5-colour palette supported.
- Language selector in the topbar: IT (complete), EN (reference),
  ES / FR / DE (scaffolding stubs with EN fallback).
- 22 Lucide SVG icons inline, theme-aware via `currentColor`.

**Vault**

- Obsidian-compatible: YAML frontmatter, wiki-links (`[[note]]`,
  `[[project/note|alias]]`), cross-project links.
- Closed tag vocabulary: `type:*`, `status:*`, `topic:*`, `pinned`,
  plus numeric `importance: 1..5`.
- LRU cache for hot-file reads, ETag optimistic locking on all writes,
  synchronous index update after every write.
- Attachments: 6 image types + 7 document types; upload via HTTP or
  MCP base64 / source-path modes.

**Auth & multi-user**

- Web login with `owner` / `member` roles, invite-only signup,
  configurable session TTL + rate-limit window + failure cap.
- MCP bearer tokens scoped by project + scope (`read` / `write` /
  `admin`); token management via web `/admin/tokens`.
- Single-account files auto-migrate to multi-user schema on first
  start.

**Git sync**

- Auto-commit / push of the vault to a Gitea / GitHub remote.
- Graceful fail at boot: if git is unreachable, gosidian starts in
  local-only mode and logs a warning (never fatal).
- Configurable debounce, branch, author, token via env vars.

**Bootstrap templates**

- Three presets ship embedded and are seeded into
  `<vault>/.gosidian/templates/` on first start:
  `karpathy-wiki` (full layout, default), `minimal`, `team`.
- User-editable after seeding; `cp -r` a template, edit, use
  immediately — no rebuild.
- `_template.toml` meta with `name`, `description`, `prompt`,
  `[[variables]]` (required / default / auto=date / auto=project).

**Observability**

- Prometheus metrics on `/metrics` (request counter, latency
  histogram, payload bytes).
- Structured `slog` middleware for MCP calls + HTTP handlers.
- Append-only audit log with per-user filter
  (`memory_audit_tail` tool, `/audit` web page).
- `/healthz` returns `{status, version, vault, notes, git_sync}`.

**Docs**

- `docs/` tree with 19 reference files organised in four areas
  (`mcp/`, `web-ui/`, `vault/`, plus top-level getting-started,
  configuration, deployment, architecture, development, faq).
- 125-line landing README with tagline, 3-command quick start,
  audience blurbs, and a documentation index.
- `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`,
  `PROJECT-STORY.md`, `LICENSE` (MIT).

### Internal

- Single Go binary, multi-stage Docker image (`alpine:3.20` with
  `git` + `ca-certificates`, ~45 MB compressed).
- SQLite via `modernc.org/sqlite` — pure-Go, CGO-disabled, works
  out of the box on Alpine.
- Embedded HTML / CSS / JS + 22 SVG icons via `//go:embed`.
- Full test suite with `-race` detector; tests ship inside the
  repo with `testdata/` fixtures.
- CI pipeline: `go vet` + `go test -race -count=1` + `go build` +
  build & push Docker image to `ghcr.io/daniele-chiappa/gosidian`.

### Notes

- **Public versioning is independent from prior internal versioning.**
  See "Prior internal development" below. v1.0.0 public = snapshot of
  v1.10.0 internal, rebased as "first public release".
- Initial distribution: binary / Docker image on GHCR + source. Docker
  Hub mirroring is reactive (added if concrete demand emerges).
- Zero breaking changes on the MCP tool schemas across the 44 tools —
  SemVer applies from v1.0.0 forward for public consumers.

---

## Prior internal development

gosidian was developed as an internal tool through nine versions before
being published. The internal CHANGELOG is retained below for context
on how the codebase evolved. **Public versioning restarts at v1.0.0**;
the internal `v1.x` line is not part of the public release stream and
does not map onto future public releases one-to-one.

- **v1.10.0** (2026-04-23) — UI polish bundle: Lucide icon set (22
  SVG), three theme presets (Midnight Luxury / Light Clean / High
  Contrast), language selector (IT + EN complete; ES/FR/DE stubs),
  docs split (README 587 → 125 lines, 19 files under `docs/`), removal
  of the "Today" daily-note handler.
- **v1.9.0** (2026-04-22) — Four new MCP tools for agent workflow:
  `memory_todos` (GFM checkbox extraction with plan-status
  enrichment), `memory_lint` (5 baseline rules: broken-wikilink,
  orphan-note, frontmatter-missing, frontmatter-tag-unknown,
  status-incoherent), `memory_ask` (structured OQ-NNN append),
  `memory_search` gained `projects[]` cross-project filter.
- **v1.8.0** (2026-04-22) — Bootstrap templates system.
  `memory_project_scaffold` reads from
  `<vault>/.gosidian/templates/<name>/`; three presets ship embedded
  (`karpathy-wiki`, `minimal`, `team`) and are seeded idempotently.
  New tool `memory_list_bootstrap_templates`; scaffold extended with
  `template` + `variables` parameters.
- **v1.7.2** (2026-04-22) — `SECURITY.md` pointed to a platform-level
  vulnerability reporting flow (GitHub Security Advisories in the
  public version).
- **v1.7.1** (2026-04-22) — Full README rewrite in English with
  installation, configuration, CLI, MCP client wiring, vault layout,
  i18n, development, backup/DR sections. Added `CONTRIBUTING.md`,
  `SECURITY.md`, `CHANGELOG.md`.
- **v1.7.0** (2026-04-22) — Environment-variable coverage extended
  (trash / theme / webauth / vault cache / i18n default). Per-project
  tag filtering. `internal/i18n` package with embedded JSON
  catalogues; `Accept-Language` for MCP clients. `PROJECT-STORY.md`,
  MIT `LICENSE` added.
- **v1.6.0** (2026-04-22) — `memory_project_scaffold` (first
  iteration), `memory_refresh_hot`, `/api/graph?include_cross_project`.
  `auth.Store` hot-reloads `tokens.json` via mtime check — no server
  restart needed after a CLI `token create`. Cytoscape + layout libs
  vendored.
- **v1.5.0** (2026-04-22) — Agent-to-agent handoffs
  (`memory_create_handoff` + `memory_pending_handoffs`).
  `memory_compact` with dry-run. `memory_self_stats` for
  auto-throttling. `memory_outlinks` cross-project flag.
- **v1.4.0** (2026-04-22) — Multi-user web login with owner / member
  roles, invite-only signup, session eviction on user disable.
  `auth.Token.OwnerUserID` with cascade revoke. Per-user `audit.Entry`.
  `auth.json` schema migration v1 → v2 on load.
- **v1.3.0** (2026-04-22) — Frontmatter `importance: 1..5` +
  dedicated `memory_notes_by_importance`. `memory_search` gained
  `include_outline` + `include_frontmatter` flags.
- **v1.2.0** (2026-04-22) — `memory_bootstrap` (single-call
  session-start aggregate). Structured discovery: `memory_plans`,
  `memory_skills`, `memory_pinned`, `memory_stale`. `pinned` tag
  convention.
- **v1.1.0** (2026-04-21) — `/admin/tokens` web page for creating,
  listing, revoking MCP tokens without dropping to the shell.
- **v1.0.0** (internal, 2026-04-21) — First internal tagged release.
  HTTP web UI with HTMX sidebar / editor / search / graph /
  themes; MCP server with 17 tools; ETag optimistic locking; LRU
  vault cache; attachments; audit log; Prometheus metrics;
  structured slog; gitsync with graceful fail; multi-project vault
  layout. SQLite FTS5 as primary datastore.

[1.0.0]: #

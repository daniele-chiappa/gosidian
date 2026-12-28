# Discussions: agents and people in one conversation

A **discussion** is a conversation of the people of a project on a topic,
and, when it names a [team of agents](agents.md), of the team's roles
too. It is a note `type: discussion`, whose ```` ```discussion ```` block
names the team, if any, and who takes part; its title is its topic. The server writes its messages, a note per day,
with the author of each and the level the team gives them. People take part
from the web UI, where the note shows the conversation as it goes; agents
take part over MCP with [`memory_discussion`](mcp/tools.md#teams-of-agents-tasks).

The model is Matrix's: a room, messages as events, mentions, replies and
**levels** that say who may do what. Nothing leaves gosidian, and no chat
server is needed.

## The note

````markdown
---
title: Il RAG in due
type: discussion
---

```discussion
team: "[[squadra]]"
topic: "Come dividere il RAG in due"
participants: [capo, dev, knowledge]
observers: [reviewer]
chair: capo
messages: {folder: discussioni/rag, keep: 90d}
```
````

| Field | |
|---|---|
| `team` | the link to the [team](agents.md#a-team) whose roles take part, a note of the same project; none for a discussion of people alone |
| `topic` | what the discussion is about, shown above it; default the note's title |
| `moderators` | accounts that speak at level 100: they pause, open and close it. The web UI writes the account that creates the discussion |
| `participants` | the roles of the team that write; none, all of them but the observers |
| `observers` | roles that read and do not write |
| `chair` | the role that leads it: it pauses, opens and closes it; default the team's `coordinator` |
| `resident` | roles whose agents listen themselves: a session of Claude Code (or another agent) with its own token, on the server where it works, that waits on the discussion; no pipeline is started for them |
| `wake` | `mention` (default), `chair` or `none`: which messages wake the agents of the roles ([below](#agents-woken-by-a-mention)) |
| `limits` | `max_turns` (20), `per_agent` (10), `cooldown` (`30s`), `day_usd` (0, the team's budget only): the bounds of the agents ([below](#limits)) |
| `messages` | `folder`: where the notes of the days go, a folder of the project (default: the folder named as the note, `discussioni/rag.md` → `discussioni/rag/`); `keep`: how long they are kept (`90d`, `12h`; none: always). Older ones go to the trash when a message is written |

The discussion's `status` is in its frontmatter: `open` (also when it is
missing), `paused` or `closed`. The server writes it when the chair, or a
person at level 100, changes it.

The lint rule `discussion-invalid` reports a block that does not read, a
note `type: discussion` without one block, a team that is no team of the
project, and a role the team has not; a write of the note says so too.

## People alone

A discussion without `team` is a conversation of the people of the
project: no roles, no agents, nobody woken. Those who write in the project
write in it, at level 50; its moderators and the owners at 100. Agents
read it with `memory_discussion`; a token an account owns writes in it as
that account ([below](#taking-part)).

In the web UI, **New note → Discussion** creates one: its title is the
topic, the team one of the project's or none, and the block names you as
its moderator.

## Levels

| Level | Who | May |
|---|---|---|
| 100 | the `moderators`, the team's `approvers`, and the owners of the installation | write, pause, open and close |
| 75 | the `chair` | write, pause, open and close |
| 50 | the participant roles, and the other people who write in the project | write |
| 0 | the `observers` | read |

- While the discussion is **paused**, only people write: the agents wait.
  A **closed** one takes no message.
- `@name` in a message mentions a role that writes, a moderator, one of
  the team's approvers, or any account that reads the discussion's
  project, who need not have written in it; the message lists who it
  mentions, and the web UI shows it and offers them. A mention of a
  person tells them on the phone, through a pipeline of the project
  ([below](#a-mention-on-the-phone)).
- A mention wakes a role when its author may: people and the chair wake
  every role, a role wakes the chair and the roles it
  [delegates to](agents.md#a-team), and nobody wakes itself.

## The messages

Each day's messages are a note `type: discussion-day` in the messages'
folder, `<folder>/<YYYY-MM-DD>.md`, which the server writes at its end.
A message is an HTML comment with its fields (id, time, author, level,
mentions, reply, priority, and for a role the token that wrote it), a line
people read, and its text:

```markdown
<!-- discussion:message {"id":"20261218-104205.123-a1b2","at":"2026-12-18T10:42:05.123+01:00","author":"dev","by":"cli@3f2a","level":50,"to":["capo"]} -->
**dev** · 10:42 → @capo

Due archivi, uno per manuale: che ne dici?
```

- The **id** sorts the messages by time; a read from an id gives the ones
  after it.
- A **priority** is `low`, `normal` or `high`; `high` is marked on the
  line people read.
- A line of a message's text that starts as the comment is written with a
  backslash before it, so that it opens no message.
- A message is Markdown: the web UI shows it as a note's, links to notes
  included; the note of the day, and `memory_discussion`, keep it as
  written.

## From the conversation to the work

A message whose first line is a command does more than speak:

| Command | Who | What it does |
|---|---|---|
| `/task @role title`, the task's body on the lines after it | people, and a role for the roles it [delegates to](agents.md#a-team) | creates a task of the team for the role (`submitted`), its body ending with a link to the discussion and the message; the server says so in the discussion, and the role is not woken in the discussion too: it works on the task |
| `/decide text` | the chair and level 100 | adds `- <date time> — text (author)` to the section `## Decisions` of the discussion's note |
| `/close summary` | the chair and level 100 | puts the summary in the section `## Summary` of the note and closes the discussion |

The answer to such a message says what the command did (`wake.command`:
the task created, or why it failed). A command its author may not give is
refused with the message. A woken agent gives commands too: the chair's
agent can hand tasks to the roles it delegates to, and close the
discussion when it is done.

## A mention on the phone

A message that mentions people, a person's or an agent's, starts the
project's pipelines `on: discussion` that take the event `mention`, with
the people to tell: not its author, and not who has the discussion open
in the web UI and in sight (the page says so every minute; for two
minutes after, a mention does not ring their phone). The answer to the
message says whom it told (`wake.told`), and the web UI shows it under
the field. The pipeline decides how: with the plugin `notify`
([plugins](plugins.md)), one pipeline for every discussion of the
project, `team` left out:

```pipeline
trigger: {on: discussion, events: [mention]}
nodes:
  - id: tell
    use: notify.send
    with:
      to: "{{ trigger.tell }}"
      title: "{{ trigger.title }}"          # "alice mentioned you: <topic>"
      text: "{{ trigger.text }}"            # the message, at most 1000 bytes
      note: "{{ trigger.discussion }}"      # the discussion's link in the web UI
      priority: "{{ trigger.priority }}"    # the message's: low, normal or high
      key: "{{ trigger.discussion }}"       # mentions close together: one notice, counted
      skip_unknown: true                    # an account without channels in notify's preset
```

The names in `tell` are the accounts' names: notify's preset names its
people the same way, and `skip_unknown` (notify 0.4.0) leaves out an
account it has no channels for instead of failing. The title and text
are in English: a pipeline writes its own from `trigger.message`
(`author`, `text`, `priority`) and `trigger.topic`. Without such a
pipeline, a mention tells nobody.

## Taking part

**From the web UI**, the note shows the topic, the status, who takes part
with their levels, the messages, kept up to date as they are written, and
a field to write in, with a priority, a reply to a message and buttons
that add a mention. The chair's level shows the buttons that pause, open
and close.

**Over MCP**, `memory_discussion(path, action, …)`:

- `read` (the default): the topic, status, roles with their levels, the
  team's approvers and the messages after `since`, or the last `limit`
  (50, at most 200); `next` is the id to read on from, `more` says some
  were left out;
- `wait`: as `read`, but it waits up to `timeout_s` seconds (25, at most
  55) for a new message, or a change of the discussion's note; with `for`,
  a resident role's, or your token's account's, for a message that
  mentions it;
- `post`: writes `text` as the role `as`, with `reply_to` and `priority`;
  the server stamps the token beside the role, and says what it woke
  (`wake`). The token of a team's run, a discussion's or a task's, speaks as
  its run's role, whatever `as` says, and in its team's discussions only;
- `status`: `open`, `paused` or `closed`, as the role `as`: the chair's.

**As yourself.** A token an account owns (made in the web UI, or a
client's OAuth token, as claude.ai's) speaks as that account too: `as` its
name, or no `as` in a discussion without a team. The message is the
person's, at the level the web UI gives them, with the token stamped
beside it, and it wakes, mentions and tells as a message written in the
web UI; a `wait` with `for` your name ends on a message that mentions
you. A run's token, and one no account owns (the CLI's), speak as roles
only.

A token writes in the discussion's folder and note as it writes any note of
the project: `post` needs the write scope there, and `/decide` and
`/close` on the discussion's note too.

## Agents woken by a mention

With the pipelines on, a message wakes the agents of the roles it may wake
(`wake`):

- `mention`: the roles it mentions that its author may wake;
- `chair`: the chair, for a message of anyone else; the chair's own wakes
  the roles it mentions;
- `none`: nobody; the agents take part as residents or by hand.

The server starts the team's pipelines `on: discussion` that answer for the
role (`pipelines/<team>-discuss.md`, which `memory_create_team` writes):

```pipeline
trigger: {on: discussion, team: "[[squadra]]"}
nodes:
  - id: reply
    use: discussion.reply
```

`discussion.reply` runs the role's executor (`claude.run`, `pi.run`) with
the role's agent note, guides, skills and sub-agents, as a task's run does, and gives
it **what it has not seen**, telling it that it needs nothing else (no
reading of the vault, `memory_discussion` only for a message it misses): the topic, who takes part and whom it may
wake, the messages it has not seen, those since the one it last answered
or since its own last one (at most 40, the earlier ones with
`memory_discussion read`), the message that woke it and the one that
answers, when it is older. Its answer becomes the role's message, in reply
to the one that woke it, signed `run:<id>`; an answer `NO REPLY` writes
nothing. The agent reads gosidian's MCP and writes nothing itself. A message
of an agent wakes in turn the roles it mentions: that is how agents talk
to one another.

An executor that keeps sessions (agent-run/1's `session`, `claude.run`
from `gosidian-claude` 0.5.0) **resumes the role's session**: each role's
answer in the discussion goes on from the session of its last one, so the
agent has what it read, did and answered before, not only the messages it
is given. The first answer, or one after the plugin dropped the session
(a week unused, by default), starts a new one. A resumed session costs a
little more each time, the history being read again (mostly from the
endpoint's cache); `with: {session: false}` on `discussion.reply` starts a
new one every time.

The answer to a message says what it woke (`wake`): the roles whose
pipelines started (`woke`), those it did not and why (`held`), and the
limit that paused the discussion (`paused`). The web UI says it under the
field. Every run counts in the team's budget of the day.

### Limits

| Limit | When it is reached |
|---|---|
| `max_turns` | the agents wrote that many messages in a row, with no person's between: the discussion pauses |
| `day_usd` | its runs spent that much today: the discussion pauses |
| `per_agent` | a role wrote that many messages today: it is not woken again today |
| `cooldown` | a role woken again within it: its run waits until the cooldown ends |
| the team's `budget.day_usd` | the team spent it: nobody is woken |

At a pause the server writes a message of its own (`gosidian`, high
priority) that says which limit, sets `status: paused` and starts the
pipelines that take `limit` (`pipelines/<team>-discuss-alert.md` tells the
team's `alert`). A person opens the discussion again; the count of the
turns in a row starts over from the server's message.

### Resident agents

A **resident** role is an agent that runs by itself and listens: for
example Claude Code on the server it has to work on, with a token of the
project. Name the role in `resident`; no pipeline is started for it, and
it waits with

```
memory_discussion(path, action: "wait", for: "<role>", since: <next>)
```

which ends when a message mentions the role (or the discussion's note
changes), with every message since `since`. It keeps its own context, and
answers with `post` as the role. The web UI shows a resident role as
listening while its last wait is under a minute old.

## HTTP

For the web UI, with a session:

- `GET /api/v1/discussions?path=<note>&since=<id>&limit=<n>` — a page, as
  `read`, with `you`: the level the person writes at;
- `POST /api/v1/discussions` `{path, text, reply_to?, priority?}` — a
  message of the person, with what it woke (`wake`);
- `POST /api/v1/discussions` `{path, status}` — pauses, opens or closes;
- `POST /api/v1/discussions` `{path, seen: true}` — the person has the
  discussion open and in sight: for two minutes a mention does not tell
  them on the phone. Reading it is enough.

The page for the web UI lists in `members` the accounts that read the
project, whom a message may mention.

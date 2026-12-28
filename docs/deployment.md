# Deployment

Options for running gosidian in production: Docker Compose as the
recommended starting point, reverse proxy for TLS, backup strategy
for disaster recovery.

## Docker Compose

Two shapes, depending on whether you build the image yourself or pull
a published one from GHCR:

- **Build from source** (development host, fork with custom patches) —
  see the `docker-compose.yml` at the repository root, which uses
  `build: { context: ./src }` to compile from the local checkout.
- **Pull from registry** (staging, production, second machine) — use
  the [examples/docker-compose.image.yml](examples/docker-compose.image.yml)
  template: anonymous pull from
  `ghcr.io/daniele-chiappa/gosidian`, no `docker login` needed for
  public images, no Go toolchain required on the host.

The minimal compose for the pull-from-registry case:

```yaml
services:
  gosidian:
    image: ghcr.io/daniele-chiappa/gosidian:latest
    restart: unless-stopped
    volumes:
      - ./vault:/vault
    environment:
      GOSIDIAN_VAULT: /vault
      GOSIDIAN_ADDR: ":8080"
      # MCP is mounted on the web port: /mcp (Streamable HTTP) and
      # /mcp/sse (legacy HTTP+SSE). Enable a legacy standalone SSE
      # listener only for clients pinned to the old separate port:
      # GOSIDIAN_MCP_ADDR: "0.0.0.0:8765"
      # optional: git sync
      # GOSIDIAN_GIT_ENABLED: "true"
      # GOSIDIAN_GIT_REMOTE: "https://your.git.host/you/vault.git"
      # GOSIDIAN_GIT_PUSH: "true"
      # GOSIDIAN_GIT_TOKEN_ENV: "GIT_TOKEN"
      # GIT_TOKEN: "${GIT_TOKEN}"
      # optional: i18n default language
      # GOSIDIAN_I18N_DEFAULT_LANG: "en"
    ports:
      - "8080:8080"
      # Map the legacy MCP port only if GOSIDIAN_MCP_ADDR is set:
      # - "8765:8765"
```

The example files also harden the container: `read_only: true` with a
`tmpfs` on `/tmp`, `cap_drop: [ALL]` and `no-new-privileges`. The image
runs as uid 65532 and writes only to `/vault`, `/data` and `/tmp`, so
nothing else needs to be writable.

Pin a specific version (`:vX.Y.Z`) for production rather than
`:latest` to make rollbacks deterministic. Available tags:
[ghcr.io/daniele-chiappa/gosidian](https://github.com/daniele-chiappa/gosidian/pkgs/container/gosidian).

### Bring-up commands

```bash
mkdir -p ./vault
docker compose -f docker-compose.image.yml pull
docker compose -f docker-compose.image.yml up -d
docker compose -f docker-compose.image.yml logs -f gosidian
```

Smoke test once it's up:

```bash
curl -s   http://localhost:8080/healthz                 # → ok
curl -sI  http://localhost:8080/mcp/sse | head -1        # → 401 (auth required, route mounted)
curl -s -o /dev/null -w "%{http_code}\n" -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" -d '{}'         # → 401 (Streamable HTTP mounted)
```

The first start creates the owner `admin` with a random password, shown
once in the log (`docker compose logs gosidian | grep "owner account
created"`) and kept in `<state-dir>/initial-admin-password`. Open
`http://localhost:8080`, sign in with it and choose your own (see
[Authentication](mcp/authentication.md#web-ui-login)); the file goes away
then. Then create an MCP token from `/admin/tokens` and wire your client —
[Client setup](mcp/client-setup.md) covers Claude Code, Zed, Cursor.

## Presets

[`deploy/presets/`](../deploy/presets/) holds compose files that start
gosidian ready for a purpose, configured from one `.env`: a base file,
and a file per purpose added with `-f`.

| File | What it adds |
|---|---|
| `docker-compose.yml` | gosidian alone, from its image, with the state dir out of the vault and the container hardened |
| `docker-compose.rag.yml` | answers from a project's documents: docling (documents to markdown), images, the database plugin on Qdrant (the paragraphs and their embeddings), chat (the bots), the pipelines and git sync on (without a remote) |
| `docker-compose.storage.yml` | the storage plugin: Nextcloud and other WebDAV servers, S3, Google Drive and local folders as sources of the IN folders |
| `docker-compose.agents.yml` | [teams of agents](agents.md): pi runs the agents on the models of your choice, exec a role's checks on the agent's branch, preview publishes its build, notify asks a person before a merge |

```bash
cd deploy/presets
./init.sh            # .env from .env.example, with the keys and tokens filled in
$EDITOR .env         # the models: LLM_URL, LLM_MODEL, EMBED_URL, EMBED_MODEL, EMBED_DIMS
sudo chown -R 65532:65532 vault state secrets   # the image's user, once
docker compose -f docker-compose.yml -f docker-compose.rag.yml up -d
docker compose exec gosidian /gosidian plugin accept --pending
```

- **The models are yours**: no default. `.env.example` has examples by
  hardware (CPU only, a GPU of 16 GB as in [RAG
  benchmarks](rag-benchmarks.md), OpenRouter). The endpoints are
  OpenAI-compatible, up to `/v1`; a model server on the host is
  `http://host.docker.internal:<port>/v1`.
- **The plugins are accepted** as follows: docling, images and chat serve
  a manifest that does not depend on the install, so the preset pins its
  SHA (`GOSIDIAN_PLUGIN_<NAME>_ACCEPT`) and the server accepts it by
  itself. The database's manifest names the hosts of your `.env`, and
  storage's the sources of your `storage.yaml`: `plugin accept --pending`
  prints what each reads and calls, then accepts it ([plugins](plugins.md#registering-a-plugin)).
- **A project for the documents**: `memory_project_scaffold` with
  `template: rag` brings the pipelines and a bot; turn its pipelines on in its settings, which also
  gives it its IN folder. Its README tells the flow: a file in IN becomes
  a note, git sync commits it, the cut stores its paragraphs, a question
  is answered from them with its sources.
- **Versions**: the images are pinned, and a release of gosidian moves
  them with the manifests they serve; the CI checks that the presets pin
  the release's own image. Pull and restart after you update the files.
- **Teams of agents** (`docker-compose.agents.yml`): copy
  `pi.yaml.example`, `exec.yaml.example` and `notify.yaml.example` to
  `pi.yaml`, `exec.yaml` and `notify.yaml` before the first `up` (a
  missing file becomes a folder): the models and the repositories, the
  repositories the checks read, the people who approve and their channel.
  The deploy keys and the git token go in `keys/`, root's with mode 600;
  the channels' credentials in `notify-secrets/`, uid 1000's. The four
  manifests name what your files name, so `plugin accept --pending`
  accepts them. Then `memory_create_team` writes a team and its
  pipelines. **Agents at once**: `AGENTS_AT_ONCE` sets pi's workers and
  `[agents] max_running`; each agent's step also holds one of the
  server's pipeline workers while it works, so `PIPELINES_WORKERS` is
  the agents and two more for every other step. Raise them together, and
  pi's memory with them ([limits](agents.md#limits)). The screenshot of a
  preview needs a Playwright server, `PREVIEW_PLAYWRIGHT_WS`; without one
  a role with `preview` goes back.
- **The smoke test**, `deploy/presets/test/smoke.py`, runs the whole rag
  chain on a fake model endpoint, in a temporary copy (your `.env` stays
  untouched): `SMOKE_GOSIDIAN_IMAGE=<image> python3 test/smoke.py`.

Everything the presets set is an ordinary setting: a `config.toml` or
your own compose file can say the same ([configuration](configuration.md)).

## Reverse proxy + TLS

gosidian itself speaks plaintext HTTP. For anything beyond localhost,
put a reverse proxy (Caddy, Traefik, nginx) in front and let it
terminate TLS.

Minimal Caddyfile example:

```
notes.example.com {
    reverse_proxy gosidian:8080
}
```

Both the web UI and the MCP transports (`/mcp`, `/mcp/sse`) are served
from port 8080, so a single virtual host suffices. Two proxy details
matter for MCP:

- **Same-host proxy over loopback.** Both MCP endpoints refuse a
  request that arrived on a loopback-bound connection with a `Host`
  header that is not `localhost`/`127.0.0.1` (DNS-rebinding guard,
  403). Containers and LAN bind addresses never trip it. If your
  proxy runs on the same machine and forwards to `127.0.0.1:8080` with
  `proxy_set_header Host $host`, either make it send `Host: localhost`
  or set `mcp.disable_dns_rebinding_protection = true`
  (`GOSIDIAN_MCP_DISABLE_DNS_REBINDING_PROTECTION=true`).
- **OAuth issuer.** With `[oauth]` enabled, `oauth.issuer` must be the
  public HTTPS origin of this virtual host (`https://notes.example.com`):
  the discovery documents under `/.well-known/` and `/oauth/*` are served
  from it, and hosted clients refuse a plain-HTTP authorization server.
- **Buffering.** gosidian answers `/mcp` and `/mcp/sse` with
  `X-Accel-Buffering: no`, so nginx-style proxies pass the SSE stream
  through even with `proxy_buffering on`. Keep `proxy_read_timeout` at
  60 s or more: `memory_wait_changes` may hold a request for up to 55 s.
- **Credentials and access logs.** The web UI never puts its session
  token in a URL: the live-update stream `/api/v1/events` reads it from
  an `HttpOnly` cookie scoped to that path. Clients from before v2.59
  still send it as `?token=`, accepted for one release. If your proxy
  logs full request lines (nginx's default `$request`, Nginx Proxy
  Manager's `proxy` format), keep the access logs private, or log the
  path without the query string. If you have the legacy
standalone listener enabled (`GOSIDIAN_MCP_ADDR` set), you can
optionally publish it under a separate hostname:

```
mcp-legacy.example.com {
    reverse_proxy gosidian:8765
}
```

## Backup & disaster recovery

Back up the **vault directory** and the **state dir** (`--state-dir` / `GOSIDIAN_STATE_DIR`, default `<vault>/.gosidian/`; see [Configuration → State directory](configuration.md#state-directory)):

- The SQLite index (`<state-dir>/index.db`) is **safe to drop** — it
  rebuilds from the markdown files at the next start.
- `<state-dir>/tokens.json`, `spa_tokens.json`, `auth.json`,
  `oauth_clients.json`, `gitsync.json`, `projects.json`, `audit.jsonl`
  and `config.toml` are
  the only stateful files outside the vault proper. Include them in
  backups — `auth.json` and `gitsync.json` hold secrets, keep the
  archive private.

Git sync (when enabled) adds a second copy of the vault on a remote
git host. It does **not** back up the state dir (by design — tokens
and auth live only on the server; with `--state-dir` they are outside
the repository altogether).

Recommended cadence: nightly tarball of `./vault` and of the state dir
(one archive when the default `<vault>/.gosidian/` is in use) with
14-day retention. If git sync is enabled, the remote already holds a
second copy of the notes themselves.

## Stopping

At the first `SIGTERM` or `Ctrl-C` the server ends the open requests (at
most 5 seconds), puts down the steps of the pipelines that are running, which
the next start takes back, and then makes the last git commit and its push,
which may take as long as `git.push_timeout`. A second signal ends the
process at once, with exit code 1 and a line in the log that says what it
did not wait for: nothing is lost that was written to the vault, and the
next commit takes along what that one left. `docker stop` sends one
`SIGTERM`, and a `SIGKILL` 10 seconds later: with a slow remote, give it
more with `stop_grace_period` in the compose file.

## A folder the server cannot read

A folder or a note of the vault whose permissions do not let the server's
user (uid 65532 in the image) read it, often after a copy made as another
user, does not stop the start. The server skips it and says so in its log:

```
scan: acme/private cannot be read, skipped (open /vault/acme/private: permission denied): the index keeps the 12 note(s) it had there, as they were; give it to the server's user and restart
```

Its notes stay in the search and in the lists as they were last indexed, but
opening one gives an error, and nothing that changes in there is seen. Git
sync leaves the folder's files as they were last committed. Give the folder
to the server's user (`chown -R 65532:65532`), or its group, and restart:
the scan reads it again. A vault whose own folder cannot be read is still an
error at the start.

## Health probe

```bash
curl -sS http://127.0.0.1:8080/healthz
# → {"status":"ok","version":"v2.72.1","mcp_tools":61,
#    "git_sync":{"enabled":true,"healthy":true}}
curl -sS -H "Authorization: Bearer $OWNER_TOKEN" http://127.0.0.1:8080/healthz
# → {…,"vault":"/vault","notes":1406,
#    "git_sync":{"enabled":true,"healthy":false,"last_error":"…","last_error_at":"…"}}
```

Without credentials the probe says only the status, the version, the
MCP tool count and whether git sync is healthy. The vault path, the
note count and git sync's last error and times (git's stderr may carry
the remote's URL) need a credential of the owner: an owner web session
or an MCP token of the owner or of no account (`gosidian token create`)
that no project list limits.

Suitable for Kubernetes liveness/readiness, Docker healthcheck (already
baked into the image: `gosidian healthcheck` asks the port of
`GOSIDIAN_ADDR`, on the loopback for a wildcard address), or external
uptime monitors. The probe passes on
`"status":"ok"` (HTTP 200); a failing git sync shows in
`git_sync.healthy` and never fails it. `mcp_tools` is how many MCP tools
the server registered: after an upgrade it tells whether a new tool is
there, without reconnecting an MCP client, which keeps the tool list it
read when it connected.

At startup the port opens before the vault scan brings the index up to
date. Until the scan ends every request gets a `503` with
`Retry-After: 2`: `/healthz` answers `{"status":"starting"}`, a browser
gets a page that reloads itself, and API and MCP clients get the usual
JSON error with code `server.unavailable`. Event streams are the
exception: a `GET` asking for `text/event-stream` (MCP over HTTP+SSE,
the web UI's live updates) waits, up to 30 s, and gets its stream as
soon as the server is ready, because an EventSource stops reconnecting
at any answer but a 200. The scan re-indexes only the
notes whose content changed since the last run, so a restart takes
under a second on a vault of a few hundred notes. The first start of a
new release that changes how notes are indexed re-reads every note
(the log line `scan complete in …` says how many were re-indexed).

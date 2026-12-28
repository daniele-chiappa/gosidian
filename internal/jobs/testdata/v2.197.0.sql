CREATE TABLE runs (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	ref TEXT NOT NULL,
	project TEXT NOT NULL,
	trigger TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	input TEXT NOT NULL DEFAULT '',
	spec TEXT NOT NULL DEFAULT '',
	idem_key TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT '',
	callback_url TEXT NOT NULL DEFAULT '',
	resume_key TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL,
	started INTEGER NOT NULL DEFAULT 0,
	finished INTEGER NOT NULL DEFAULT 0,
	priority INTEGER NOT NULL DEFAULT 0
, category TEXT NOT NULL DEFAULT '', task TEXT NOT NULL DEFAULT '', team TEXT NOT NULL DEFAULT '');
CREATE INDEX runs_ref ON runs(ref, created);
CREATE INDEX runs_project ON runs(project, created);
CREATE INDEX runs_status ON runs(status);
CREATE UNIQUE INDEX runs_idem ON runs(ref, idem_key) WHERE idem_key != '';
CREATE INDEX runs_idem_key ON runs(idem_key) WHERE idem_key != '';
CREATE TABLE steps (
	run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	pos INTEGER NOT NULL,
	deps TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	attempt INTEGER NOT NULL DEFAULT 0,
	output TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	started INTEGER NOT NULL DEFAULT 0,
	finished INTEGER NOT NULL DEFAULT 0,
	not_before INTEGER NOT NULL DEFAULT 0,
	lease_until INTEGER NOT NULL DEFAULT 0,
	wait_until INTEGER NOT NULL DEFAULT 0, resources TEXT NOT NULL DEFAULT '', queued_at INTEGER NOT NULL DEFAULT 0, cost_usd REAL NOT NULL DEFAULT 0, tokens INTEGER NOT NULL DEFAULT 0, holds INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (run_id, name)
);
CREATE INDEX steps_ready ON steps(status, not_before);
CREATE TABLE tokens (
	id TEXT PRIMARY KEY,
	ref TEXT NOT NULL,
	hash TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	last_used INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX runs_team ON runs(project, team, finished) WHERE team != '';
CREATE INDEX runs_queue ON runs(id, priority, project, created);
CREATE INDEX runs_category ON runs(category, status);
INSERT INTO runs (id, kind, ref, project, trigger, status, input, spec, idem_key, actor, callback_url, resume_key, error, created, started, finished, priority, category, task, team) VALUES ('00000000000000d1', 'pipeline', 'p/ok.md', 'p', 'manual', 'done', 'null', '{"trigger":{"on":"manual"},"nodes":[{"id":"ok","use":"starlark"}]}', '', 'alice', 'http://127.0.0.1:1/done', '', '', 1798219833874, 1798219833894, 1798219833931, 0, '', '', '');
INSERT INTO runs (id, kind, ref, project, trigger, status, input, spec, idem_key, actor, callback_url, resume_key, error, created, started, finished, priority, category, task, team) VALUES ('00000000000000f1', 'pipeline', 'p/fail.md', 'p', 'manual', 'failed', 'null', '{"trigger":{"on":"manual"},"nodes":[{"id":"fail","use":"starlark"}]}', '', 'alice', 'http://127.0.0.1:1/failed', '', 'fail: boom', 1798219833888, 1798219833894, 1798219833943, 0, '', '', '');
INSERT INTO runs (id, kind, ref, project, trigger, status, input, spec, idem_key, actor, callback_url, resume_key, error, created, started, finished, priority, category, task, team) VALUES ('00000000000000c1', 'pipeline', 'p/hold.md', 'p', 'manual', 'canceled', 'null', '{"trigger":{"on":"manual"},"nodes":[{"id":"hold","use":"starlark"}]}', '', 'alice', 'http://127.0.0.1:1/canceled', '', 'canceled', 1798219833906, 1798219833950, 1798219834487, 0, '', '', '');
INSERT INTO runs (id, kind, ref, project, trigger, status, input, spec, idem_key, actor, callback_url, resume_key, error, created, started, finished, priority, category, task, team) VALUES ('00000000000000a1', 'pipeline', 'p/hold.md', 'p', 'manual', 'waiting', 'null', '{"trigger":{"on":"manual"},"nodes":[{"id":"hold","use":"starlark"}]}', '', 'alice', '', '', '', 1798219833931, 1798219833961, 0, 0, '', '', '');
INSERT INTO runs (id, kind, ref, project, trigger, status, input, spec, idem_key, actor, callback_url, resume_key, error, created, started, finished, priority, category, task, team) VALUES ('00000000000000b1', 'pipeline', 'p/long.md', 'p', 'manual', 'running', 'null', '{"trigger":{"on":"manual"},"nodes":[{"id":"long","use":"starlark"}]}', '', 'alice', '', '', '', 1798219833961, 1798219833995, 0, 0, '', '', '');
INSERT INTO steps (run_id, name, pos, deps, status, attempt, output, error, started, finished, not_before, lease_until, wait_until, resources, queued_at, cost_usd, tokens, holds) VALUES ('00000000000000d1', 'ok', 0, '', 'done', 1, '1', '', 1798219833894, 1798219833914, 0, 0, 0, '', 1798219833883, 0, 0, 0);
INSERT INTO steps (run_id, name, pos, deps, status, attempt, output, error, started, finished, not_before, lease_until, wait_until, resources, queued_at, cost_usd, tokens, holds) VALUES ('00000000000000f1', 'fail', 0, '', 'failed', 1, '', 'boom', 1798219833894, 1798219833914, 0, 0, 0, '', 1798219833894, 0, 0, 0);
INSERT INTO steps (run_id, name, pos, deps, status, attempt, output, error, started, finished, not_before, lease_until, wait_until, resources, queued_at, cost_usd, tokens, holds) VALUES ('00000000000000c1', 'hold', 0, '', 'canceled', 1, '', 'canceled', 1798219833950, 1798219834487, 0, 0, 0, '', 1798219833914, 0, 0, 0);
INSERT INTO steps (run_id, name, pos, deps, status, attempt, output, error, started, finished, not_before, lease_until, wait_until, resources, queued_at, cost_usd, tokens, holds) VALUES ('00000000000000a1', 'hold', 0, '', 'waiting', 1, '', '', 1798219833961, 0, 0, 0, 2113579833986, '', 1798219833950, 0, 0, 0);
INSERT INTO steps (run_id, name, pos, deps, status, attempt, output, error, started, finished, not_before, lease_until, wait_until, resources, queued_at, cost_usd, tokens, holds) VALUES ('00000000000000b1', 'long', 0, '', 'running', 1, '', '', 1798219833995, 0, 0, 1798220733995, 0, '', 1798219833975, 0, 0, 0);

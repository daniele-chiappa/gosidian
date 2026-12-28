CREATE TABLE files (
	project    TEXT NOT NULL,
	path       TEXT NOT NULL,
	dir        TEXT NOT NULL,
	size       INTEGER NOT NULL,
	mtime      INTEGER NOT NULL,
	sha256     TEXT NOT NULL DEFAULT '',
	status     TEXT NOT NULL DEFAULT 'new',
	run        TEXT NOT NULL DEFAULT '',
	source     TEXT NOT NULL DEFAULT 'local',
	batch      TEXT NOT NULL DEFAULT '',
	first_seen INTEGER NOT NULL,
	updated    INTEGER NOT NULL, etag TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (project, path)
);
CREATE INDEX files_dir ON files(project, dir);
CREATE INDEX files_run ON files(run) WHERE run != '';
CREATE INDEX files_batch ON files(batch) WHERE batch != '';
CREATE TABLE batches (
	id          TEXT PRIMARY KEY,
	project     TEXT NOT NULL,
	dir         TEXT NOT NULL,
	opened      INTEGER NOT NULL,
	last_change INTEGER NOT NULL,
	closed      INTEGER NOT NULL DEFAULT 0,
	files       INTEGER NOT NULL DEFAULT 0,
	bytes       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX batches_open ON batches(project, dir) WHERE closed = 0;
CREATE TABLE sources (
	project TEXT NOT NULL,
	folder  TEXT NOT NULL,
	source  TEXT NOT NULL,
	cursor  TEXT NOT NULL DEFAULT '',
	checked INTEGER NOT NULL DEFAULT 0,
	listed  INTEGER NOT NULL DEFAULT 0,
	error   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (project, folder)
);
CREATE TABLE uploads (
	id          TEXT PRIMARY KEY,
	project     TEXT NOT NULL,
	dir         TEXT NOT NULL,
	policy      TEXT NOT NULL,
	owner       TEXT NOT NULL,
	owner_id    TEXT NOT NULL,
	channel     TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	state       TEXT NOT NULL DEFAULT 'open',
	created     INTEGER NOT NULL,
	updated     INTEGER NOT NULL,
	error       TEXT NOT NULL DEFAULT '',
	batches     TEXT NOT NULL DEFAULT ''
, ticket_hash TEXT NOT NULL DEFAULT '', ticket_token TEXT NOT NULL DEFAULT '');
CREATE INDEX uploads_project ON uploads(project, owner_id);
CREATE TABLE upload_files (
	upload   TEXT NOT NULL,
	n        INTEGER NOT NULL,
	path     TEXT NOT NULL,
	size     INTEGER NOT NULL,
	unzip    INTEGER NOT NULL DEFAULT 0,
	modified INTEGER NOT NULL DEFAULT 0,
	received INTEGER NOT NULL DEFAULT 0,
	hash     BLOB,
	sha256   TEXT NOT NULL DEFAULT '',
	dropped  INTEGER NOT NULL DEFAULT 0,
	result   TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (upload, n)
);
INSERT INTO files (project, path, dir, size, mtime, sha256, status, run, source, batch, first_seen, updated, etag) VALUES ('p', 'p/IN/a/old.pdf', 'a', 3, 1797757200000000000, 'cba06b5736faf67e54b07b561eae94395e774c517a7d910a54369e1263ccfbd4', 'new', '', 'local', 'fbdda71841e9bfc8', 1797760800000000000, 1797760800000000000, '');
INSERT INTO files (project, path, dir, size, mtime, sha256, status, run, source, batch, first_seen, updated, etag) VALUES ('p', 'p/IN/b/open.pdf', 'b', 4, 1797757200000000000, '2348f998744212575d85959674f9607ab26f67708a917157472832386337c904', 'new', '', 'local', 'df87e6246172cf36', 1797760920000000000, 1797760920000000000, '');
INSERT INTO batches (id, project, dir, opened, last_change, closed, files, bytes) VALUES ('fbdda71841e9bfc8', 'p', 'a', 1797760800000000000, 1797760800000000000, 1797760920000000000, 1, 3);
INSERT INTO batches (id, project, dir, opened, last_change, closed, files, bytes) VALUES ('df87e6246172cf36', 'p', 'b', 1797760920000000000, 1797760920000000000, 0, 0, 0);

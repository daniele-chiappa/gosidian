CREATE TABLE IF NOT EXISTS notes (
    id         INTEGER PRIMARY KEY,
    path       TEXT NOT NULL UNIQUE,
    name       TEXT, -- file name in lower case (v6), indexed after the migration (index.go)
    title      TEXT NOT NULL,
    mtime      INTEGER NOT NULL,
    size       INTEGER NOT NULL,
    importance INTEGER NOT NULL DEFAULT 3, -- frontmatter importance, 1..5 (v1)
    hash       TEXT  -- ContentHash of what was indexed (v3); NULL = re-index at the next scan
);
-- Link resolution matches a target to a title case-insensitively.
CREATE INDEX IF NOT EXISTS notes_title_lower ON notes(lower(title));
-- A path LIKE ignores case, so only an index in NOCASE order serves it: a
-- project or a folder (path LIKE 'p/%') reads its own notes, not all of them.
CREATE INDEX IF NOT EXISTS notes_path_nocase ON notes(path COLLATE NOCASE);

-- Index-wide settings (v3): content_version is the ContentVersion the rows
-- were extracted with, authors_replay what the audit log gave the authors
-- up to a point (authors.go).
CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS links (
    src_id      INTEGER NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    target      TEXT NOT NULL,           -- raw target text from [[...]]
    target_key  TEXT,                    -- target without #fragment, in lower case (v6, index.go)
    target_path TEXT,                    -- resolved vault-relative path (nullable)
    alias       TEXT,
    field       TEXT                     -- frontmatter key of the link (v4); NULL in the body
);
CREATE INDEX IF NOT EXISTS links_src ON links(src_id);
CREATE INDEX IF NOT EXISTS links_target_path ON links(target_path);

-- What a link reaches for a reader who may not learn of its target_path
-- (BUG-183): the notes that answer the target after it, in the order of
-- resolveTarget, the first of each project, up to the project of the note
-- that holds the link. They depend on that project and on the target, so the
-- links that share both share the rows. Only a link that leaves its project
-- can have any: few do. Filled by the writes and by the ResolveAll of every
-- start, so the table needed no new version, nor a re-index.
CREATE TABLE IF NOT EXISTS link_alts (
    target_key  TEXT NOT NULL,           -- links.target_key and target
    target      TEXT NOT NULL,
    folder      TEXT NOT NULL,           -- the project of the linking note, with its slash
    rank        INTEGER NOT NULL,
    target_path TEXT NOT NULL,
    PRIMARY KEY (target_key, target, folder, rank)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS link_alts_target_path ON link_alts(target_path);

CREATE TABLE IF NOT EXISTS tags (
    note_id INTEGER NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    tag     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tags_tag ON tags(tag);
CREATE INDEX IF NOT EXISTS tags_note ON tags(note_id);

-- Columns are weighted by search.go (bm25): title, meta = the raw
-- frontmatter (tags, description, aliases…), body = the text without it.
-- Every search word is a prefix query, and a short one (di, con, a) is the
-- prefix of thousands of indexed words, whose lists FTS5 merges at each
-- search unless the prefix is indexed too: prefix='1 2 3' keeps those of one
-- to three characters. The full-text lists take about two and a half times
-- the space; on a vault of 30,000 notes the index file grows by a quarter.
CREATE VIRTUAL TABLE IF NOT EXISTS notes_fts USING fts5(
    title,
    meta,
    body,
    tokenize='unicode61 remove_diacritics 2',
    prefix='1 2 3'
);

-- The indexed words, one row per distinct term: query-side stemming picks
-- the inflections of a search word from here (stem.go).
CREATE VIRTUAL TABLE IF NOT EXISTS notes_vocab USING fts5vocab(notes_fts, 'row');

-- Frontmatter as queryable fields (v2, memory_query): one row per scalar,
-- one per list element, plus the namespaced tags (status:done → status) of
-- a note that has no field of that name. value is the text as written; num
-- and date are filled when the text reads as a number or an ISO date.
CREATE TABLE IF NOT EXISTS note_fields (
    note_id INTEGER NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    key     TEXT NOT NULL,
    value   TEXT NOT NULL,
    num     REAL,
    date    TEXT,
    source  TEXT NOT NULL  -- field | list | tag
);
-- A field's value without case (IMP-185): a condition field = value (eq,
-- in) starts from here, the notes that have it, instead of asking every note
-- of the scope. It replaces note_fields_key (key, value), whose order has
-- case: the conditions compare without it, so none could use it for value.
CREATE INDEX IF NOT EXISTS note_fields_value_ci ON note_fields(key, value COLLATE NOCASE);
DROP INDEX IF EXISTS note_fields_key;
-- A note's field (BUG-135): the subqueries of a sort ask for note_id and key
-- together. With note_id alone indexed, SQLite answered MAX(value) from
-- note_fields_key, walking down the key's values until one was the note's:
-- half the key's rows for each note, so a sort grew with the square of the
-- notes. Here the note's highest and lowest value is one step away, and the
-- index serves what note_id alone did.
CREATE INDEX IF NOT EXISTS note_fields_note_key ON note_fields(note_id, key, value);
DROP INDEX IF EXISTS note_fields_note;

-- Who created and last modified each note through gosidian (v5, IMP-127
-- iteration 3): made of the audit log, checked at every start and kept
-- current by its writes. The values reach queries as note_fields rows of source
-- audit (created_by, modified_by) on the notes whose frontmatter has no such
-- field.
CREATE TABLE IF NOT EXISTS authors (
    path        TEXT PRIMARY KEY,
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT '',
    modified_by TEXT NOT NULL DEFAULT '',
    modified_at TEXT NOT NULL DEFAULT ''
);

package index

import (
	"database/sql"
	"sync"
)

// stmtCache keeps the statements of the index's writes prepared, one per
// text, on each connection that runs them. An Upsert runs some thirty, and
// SQLite parsing each again at every run was close to a third of a write's
// CPU (IMP-185); a search's own reads, the vocabulary and the structure of
// its candidates, a tenth of a search. Only texts from a bounded set come
// here: the constants of the writes, of link resolution and of those reads
// (the snippets of a search's long hits among them), and the few shapes
// built from them (inboundQuery for a number of keys, syncAuthorFields for a
// path or all, a search's pool for a number of projects in or out), never
// the text of a user's query, which would grow it without end.
type stmtCache struct {
	db *sql.DB
	mu sync.Mutex
	m  map[string]*sql.Stmt
}

func newStmtCache(db *sql.DB) *stmtCache {
	return &stmtCache{db: db, m: map[string]*sql.Stmt{}}
}

func (c *stmtCache) get(query string) (*sql.Stmt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.m[query]; ok {
		return s, nil
	}
	s, err := c.db.Prepare(query)
	if err != nil {
		return nil, err
	}
	c.m[query] = s
	return s, nil
}

func (c *stmtCache) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for q, s := range c.m {
		s.Close()
		delete(c.m, q)
	}
}

// prepTx runs the statements of a transaction prepared. database/sql binds
// a cached statement to the transaction's connection, preparing it there
// only the first time that connection runs it.
type prepTx struct {
	tx *sql.Tx
	c  *stmtCache
	// bound keeps each statement as bound to tx: binding it again at every
	// run made a new statement and grew the transaction's list of them, some
	// 7,700 in a batch of the boot scan.
	bound map[*sql.Stmt]*sql.Stmt
}

func newPrepTx(tx *sql.Tx, c *stmtCache) prepTx {
	return prepTx{tx: tx, c: c, bound: map[*sql.Stmt]*sql.Stmt{}}
}

// stmt is the statement of query, prepared and bound to the transaction.
func (p prepTx) stmt(query string) (*sql.Stmt, error) {
	s, err := p.c.get(query)
	if err != nil {
		return nil, err
	}
	b, ok := p.bound[s]
	if !ok {
		b = p.tx.Stmt(s)
		p.bound[s] = b
	}
	return b, nil
}

func (p prepTx) Exec(query string, args ...any) (sql.Result, error) {
	s, err := p.stmt(query)
	if err != nil {
		return nil, err
	}
	return s.Exec(args...)
}

func (p prepTx) Query(query string, args ...any) (*sql.Rows, error) {
	s, err := p.stmt(query)
	if err != nil {
		return nil, err
	}
	return s.Query(args...)
}

func (p prepTx) QueryRow(query string, args ...any) *sql.Row {
	s, err := p.stmt(query)
	if err != nil {
		// The same error, from a Row that carries it.
		return p.tx.QueryRow(query, args...)
	}
	return s.QueryRow(args...)
}

// prepDB is prepTx outside a transaction: the reads of link resolution and
// of the search (its vocabulary, its ranked matches) through the cached
// statements.
type prepDB struct{ c *stmtCache }

func (p prepDB) QueryRow(query string, args ...any) *sql.Row {
	s, err := p.c.get(query)
	if err != nil {
		return p.c.db.QueryRow(query, args...)
	}
	return s.QueryRow(args...)
}

func (p prepDB) Query(query string, args ...any) (*sql.Rows, error) {
	s, err := p.c.get(query)
	if err != nil {
		return nil, err
	}
	return s.Query(args...)
}

package index

import "sync"

// The index's generation: a count of its writes, and what a reader derives
// from the index alone, kept until the next write (IMP-248).

// changed counts a write. The writers defer it after their lock, so it runs
// once their transaction is committed: a reader that took the generation
// before it read sees data as new as that generation, or newer.
func (i *Index) changed() { i.gen.Add(1) }

// Generation changes after every write of the notes, their links, fields,
// tags and authors: of what a query reads. A new writer defers changed()
// as the others do, and joins TestGeneration_EveryWriterChangesIt. The
// full-text index's merges (Compact, BulkLoad) leave it as it is.
func (i *Index) Generation() uint64 { return i.gen.Load() }

// maxMemo caps the keys Remember keeps; past it they are dropped together.
const maxMemo = 256

// maxPlans caps the choices of query plans kept (commonValue), apart from
// Remember's keys: a table's rollups ask one for each value of their rows,
// and in Remember they would push out what is costly to compute again.
const maxPlans = 4096

type memoEntry struct {
	gen uint64
	val any
}

// memoCache is what a reader derived from the index, by key, with the
// generation it was derived at; past max keys, they are dropped together.
type memoCache struct {
	mu  sync.Mutex
	max int
	m   map[string]memoEntry
}

// remember returns what compute gave for key at generation g, computing it
// when the cache has none of that generation. An error is returned and not
// kept.
func (c *memoCache) remember(g uint64, key string, compute func() (any, error)) (any, error) {
	c.mu.Lock()
	e, ok := c.m[key]
	c.mu.Unlock()
	if ok && e.gen == g {
		return e.val, nil
	}
	v, err := compute()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.m == nil || len(c.m) >= c.max {
		c.m = map[string]memoEntry{}
	}
	c.m[key] = memoEntry{gen: g, val: v}
	c.mu.Unlock()
	return v, nil
}

// Remember returns what compute gave for key while the index has not been
// written since, and computes it again otherwise. compute must read the
// index alone: a file the index has not seen yet would leave its value
// stale. An error is returned and not kept; callers that race on a key
// may both compute it.
func (i *Index) Remember(key string, compute func() (any, error)) (any, error) {
	return i.memo.remember(i.gen.Load(), key, compute)
}

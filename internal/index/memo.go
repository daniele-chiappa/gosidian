package index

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

type memoEntry struct {
	gen uint64
	val any
}

// Remember returns what compute gave for key while the index has not been
// written since, and computes it again otherwise. compute must read the
// index alone: a file the index has not seen yet would leave its value
// stale. An error is returned and not kept; callers that race on a key
// may both compute it.
func (i *Index) Remember(key string, compute func() (any, error)) (any, error) {
	g := i.gen.Load()
	i.memoMu.Lock()
	e, ok := i.memo[key]
	i.memoMu.Unlock()
	if ok && e.gen == g {
		return e.val, nil
	}
	v, err := compute()
	if err != nil {
		return nil, err
	}
	i.memoMu.Lock()
	if i.memo == nil || len(i.memo) >= maxMemo {
		i.memo = map[string]memoEntry{}
	}
	i.memo[key] = memoEntry{gen: g, val: v}
	i.memoMu.Unlock()
	return v, nil
}

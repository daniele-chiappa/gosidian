package index

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// Query and AuthorOf read a snapshot: neither waits for the writer that
// holds the lock, nor makes it wait.
func TestQuery_DoesNotWaitForAWrite(t *testing.T) {
	idx := openTest(t)
	upsert(t, idx, "p/a.md", "", "---\nstatus: open\n---\n")
	idx.mu.Lock()
	defer idx.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, total, err := idx.Query(QueryOptions{Where: []FieldCond{{Field: "status", Op: OpEq, Values: []string{"open"}}}})
		if err == nil && total != 1 {
			err = fmt.Errorf("%d notes, want 1", total)
		}
		if err == nil {
			_, _, err = idx.AuthorOf("p/a.md")
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("a query waits for the lock of the writes")
	}
}

// Queries among writes that move a note between two values: each one sees
// the count, the notes and their fields of one moment. They are more than
// the connections, since one that held a connection while it asked for
// another would stop them all.
func TestQuery_OneMomentAmongWrites(t *testing.T) {
	idx := openTest(t)
	note := func(k int, status string) Extracted {
		return Extract(NoteDoc{Path: fmt.Sprintf("p/n%d.md", k), Body: "---\nstatus: " + status + "\nrelated: \"[[p/n0]]\"\n---\n"})
	}
	batch := func(status string) []Extracted {
		var out []Extracted
		for k := range 5 {
			out = append(out, note(k, status))
		}
		return out
	}
	open, closed := batch("open"), batch("closed")
	if err := idx.UpsertMany(open); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 * maxOpenConns {
		wg.Go(func() {
			for range 10 {
				hits, total, err := idx.Query(QueryOptions{Fields: []string{"status"},
					Where: []FieldCond{{Field: "status", Op: OpEq, Values: []string{"open"}}}, View: readsAllBut("q")})
				if err != nil {
					t.Error(err)
					return
				}
				if len(hits) != total || total != 0 && total != 5 {
					t.Errorf("%d notes of %d, want all five or none", len(hits), total)
				}
				for _, h := range hits {
					if len(h.Fields["status"]) != 1 || h.Fields["status"][0] != "open" {
						t.Errorf("%s: status %v among the open ones", h.Path, h.Fields["status"])
					}
				}
			}
		})
	}
	for k := range 40 {
		if err := idx.UpsertMany([][]Extracted{closed, open}[k%2]); err != nil {
			t.Error(err)
		}
	}
	wg.Wait()
}

func readsAllBut(project string) *View {
	in := func(p string) bool { return topLevel(p) != project }
	return &View{Reads: in, Knows: in}
}

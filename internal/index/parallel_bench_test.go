package index

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// BenchmarkReads_Parallel runs the queries of BenchmarkQueryByValue (but the
// rollups) and AuthorOf from four goroutines a CPU, as the panels of a page
// and several agents ask them; and Light, one quick query every 2 ms (its
// time/op has the pause). Each alone; while a note is written every 10 ms;
// while batches of 256 are, as a scan does. p50-ms and p95-ms are of the
// single reads, writes/s what the writer managed meanwhile.
func BenchmarkReads_Parallel(b *testing.B) {
	idx := commonValueIndex(b)
	if err := idx.RecordAuthor(AuthorEvent{TS: time.Unix(1, 0), Action: AuthorCreate, Path: "p0/n000000.md", By: "ana"}); err != nil {
		b.Fatal(err)
	}
	batch := make([]Extracted, 256)
	for k := range batch {
		body := fmt.Sprintf("---\ntitle: B%d\ntype: doc\nstatus: open\n---\n# B%d\n", k, k)
		batch[k] = Extract(NoteDoc{Path: fmt.Sprintf("p9/batch/n%03d.md", k), Body: body, ModTime: 1, Size: int64(len(body))})
	}
	reads := map[string]func(k int) error{
		"Query": func(k int) error {
			_, _, err := idx.Query(commonValueQueries[k%len(commonValueQueries)].opts)
			return err
		},
		"Light": func(int) error {
			_, _, err := idx.Query(commonValueQueries[3].opts)
			return err
		},
		"AuthorOf": func(int) error {
			_, _, err := idx.AuthorOf("p0/n000000.md")
			return err
		},
	}
	writers := map[string]func() error{
		"alone": nil,
		"notes": func() error {
			defer time.Sleep(10 * time.Millisecond)
			return idx.upsertLocked(batch[0], true)
		},
		"batches": func() error {
			defer time.Sleep(10 * time.Millisecond)
			return idx.UpsertMany(batch)
		},
	}
	for _, read := range []string{"Query", "Light", "AuthorOf"} {
		for _, writer := range []string{"alone", "notes", "batches"} {
			b.Run(read+"/"+writer, func(b *testing.B) {
				stop, stopped := make(chan struct{}), make(chan int)
				go func() {
					n := 0
					defer func() { stopped <- n }()
					for write := writers[writer]; write != nil; n++ {
						select {
						case <-stop:
							return
						default:
						}
						if err := write(); err != nil {
							b.Error(err)
							return
						}
					}
				}()
				var mu sync.Mutex
				var took []time.Duration
				var next atomic.Int64
				b.SetParallelism(4)
				b.ResetTimer()
				one := func(pb interface{ Next() bool }) {
					var own []time.Duration
					for pb.Next() {
						t0 := time.Now()
						if err := reads[read](int(next.Add(1))); err != nil {
							b.Error(err)
							return
						}
						own = append(own, time.Since(t0))
						if read == "Light" {
							time.Sleep(2 * time.Millisecond)
						}
					}
					mu.Lock()
					took = append(took, own...)
					mu.Unlock()
				}
				if read == "Light" {
					one(&countdown{b.N})
				} else {
					b.RunParallel(func(pb *testing.PB) { one(pb) })
				}
				b.StopTimer()
				close(stop)
				writes := <-stopped
				slices.Sort(took)
				b.ReportMetric(float64(took[len(took)/2].Microseconds())/1000, "p50-ms")
				b.ReportMetric(float64(took[(len(took)*95+99)/100-1].Microseconds())/1000, "p95-ms")
				b.ReportMetric(float64(writes)/b.Elapsed().Seconds(), "writes/s")
			})
		}
	}
}

// countdown is a testing.PB for one goroutine.
type countdown struct{ n int }

func (c *countdown) Next() bool { c.n--; return c.n >= 0 }

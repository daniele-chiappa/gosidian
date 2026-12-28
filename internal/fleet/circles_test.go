package fleet

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func dep(name string, on ...string) Task { return Task{Path: name, Status: Submitted, DependsOn: on} }

func TestCircles(t *testing.T) {
	closed := dep("k2", "k1")
	closed.Status = Completed
	for name, c := range map[string]struct {
		tasks []Task
		want  string
	}{
		"none":              {[]Task{dep("a", "b"), dep("b", "c", "d"), dep("c", "d"), dep("d")}, ""},
		"itself":            {[]Task{dep("a", "a", "b"), dep("b")}, "a"},
		"two apart":         {[]Task{dep("d", "c"), dep("b", "a"), dep("c", "d"), dep("a", "b")}, "a>b | c>d"},
		"a way in and out":  {[]Task{dep("in", "a"), dep("a", "b"), dep("b", "a", "out"), dep("out")}, "a>b"},
		"in the order":      {[]Task{dep("a", "c"), dep("b", "a"), dep("c", "b")}, "a>c>b"},
		"two that cross":    {[]Task{dep("a", "b"), dep("b", "a", "c"), dep("c", "d"), dep("d", "b")}, "a>b +c,d"},
		"a closed task":     {[]Task{dep("k1", "k2"), closed}, ""},
		"a missing task":    {[]Task{dep("a", "gone"), dep("b", "a")}, ""},
		"a dependency said": {[]Task{dep("a", "b", "b"), dep("b", "a", "a")}, "a>b"},
	} {
		var got []string
		for _, y := range Circles(c.tasks) {
			s := strings.Join(y.Loop, ">")
			if len(y.Rest) > 0 {
				s += " +" + strings.Join(y.Rest, ",")
			}
			got = append(got, s)
		}
		if s := strings.Join(got, " | "); s != c.want {
			t.Errorf("%s: %q, want %q", name, s, c.want)
		}
	}
}

// The time grows with the tasks, whatever their shape: one chain, one ring,
// each task behind the fifty before it. A quadratic walk of these takes
// minutes.
func TestCircles_ManyTasks(t *testing.T) {
	const n = 200_000
	chain, ring, dense := make([]Task, n), make([]Task, n), make([]Task, n/50)
	at := func(i int) string { return fmt.Sprintf("%06d", i) }
	for i := range n {
		chain[i], ring[i] = dep(at(i), at(i+1)), dep(at(i), at((i+1)%n))
	}
	for i := range dense {
		dense[i] = dep(at(i))
		for j := max(0, i-50); j < i; j++ {
			dense[i].DependsOn = append(dense[i].DependsOn, at(j))
		}
	}
	start := time.Now()
	if got := Circles(chain); len(got) != 0 {
		t.Fatalf("a chain: %d circles", len(got))
	}
	if got := Circles(ring); len(got) != 1 || len(got[0].Loop) != n || len(got[0].Rest) != 0 {
		t.Fatalf("a ring: %d circles", len(got))
	}
	if got := Circles(dense); len(got) != 0 {
		t.Fatalf("dense: %d circles", len(got))
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("%s for %d tasks", d, 2*n+len(dense))
	}
}

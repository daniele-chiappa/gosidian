package automation

import (
	"fmt"
	"testing"
	"time"
)

// The rows of a due rule at the cap, all in its window, in no order: what
// a tick sorts for every due rule.
func BenchmarkComeIn(b *testing.B) {
	rome, _ := time.LoadLocation("Europe/Rome")
	e := &Engine{loc: rome}
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, rome)
	rows := make([]Row, MaxRows)
	for i := range rows {
		d := now.AddDate(0, 0, -(i*7919)%400)
		rows[i] = Row{Path: fmt.Sprintf("p/t/%05d.md", i), Due: d.Format("2006-01-02") + fmt.Sprintf("T%02d:%02d", i%24, i%60)}
	}
	r := Rule{Name: "remind", Before: 3}
	b.ReportAllocs()
	for b.Loop() {
		if got := e.comeIn(r, rows, now); len(got) != len(rows) {
			b.Fatalf("%d rows came in", len(got))
		}
	}
}

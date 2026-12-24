package mcp

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Of many who redeem a ticket at once one does, and the tickets a token
// mints at once stay within its cap.
func TestTickets_Concurrent(t *testing.T) {
	var ts tickets[string]
	id, _, ok := ts.mint("a", time.Minute, "x")
	if !ok {
		t.Fatal("mint")
	}
	var wg sync.WaitGroup
	var taken, minted atomic.Int32
	for range 40 {
		wg.Go(func() {
			if tk, _ := ts.take(id); tk != nil && tk.what == "x" {
				taken.Add(1)
			}
		})
		wg.Go(func() {
			if _, _, ok := ts.mint("b", time.Minute, "y"); ok {
				minted.Add(1)
			}
		})
	}
	wg.Wait()
	if taken.Load() != 1 || minted.Load() != maxTicketsPerToken {
		t.Errorf("taken %d times, want 1; minted %d, want %d", taken.Load(), minted.Load(), maxTicketsPerToken)
	}
	// An expired ticket is gone, and leaves its place.
	if _, _, ok := ts.mint("c", -time.Second, "z"); !ok {
		t.Fatal("mint c")
	}
	for range maxTicketsPerToken {
		if _, _, ok := ts.mint("c", time.Minute, "z"); !ok {
			t.Fatal("an expired ticket holds a place")
		}
	}
}

func TestTicketID(t *testing.T) {
	for in, want := range map[string]string{"/ingest/ab": "ab", "/mcp/ingest/ab": "ab", "/ingest/": "", "/ingest/a/b": "", "/other/ab": ""} {
		if got := ticketID(in, "/ingest/"); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

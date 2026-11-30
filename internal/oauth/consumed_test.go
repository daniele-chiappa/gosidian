package oauth

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

// The refresh tokens rotated away stay under their bound: at the bound the
// expired ones go first and, when none has, the eighth closest to expiry;
// the tokens just rotated are kept, and a reuse still revokes the grant
// (IMP-250).
func TestConsumedStaysUnderItsBound(t *testing.T) {
	s, tokens := newTestServer(t)
	h := s.Handler()
	clientID, refresh := grantWithRefresh(t, s, h)
	now := time.Now()
	filler := func(i int) string { return fmt.Sprintf("filler-%05d", i) }
	s.mu.Lock()
	s.consumed["expired"] = tokenRef{tokenID: "x", exp: now.Add(-time.Minute)}
	for i := len(s.consumed); i < maxConsumedEntries; i++ {
		s.consumed[filler(i)] = tokenRef{tokenID: "x", exp: now.Add(time.Hour + time.Duration(i)*time.Second)}
	}
	s.mu.Unlock()
	has := func(k string) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, ok := s.consumed[k]
		return ok
	}
	size := func() int {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.consumed)
	}
	form := func(r string) url.Values {
		return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {r}, "client_id": {clientID}}
	}

	// Full, with an expired entry: that one makes the room.
	status, body := tokenRequest(t, h, form(refresh))
	if status != 200 {
		t.Fatalf("refresh at the bound: %d %v", status, body)
	}
	refresh2, _ := body["refresh_token"].(string)
	if n := size(); n != maxConsumedEntries || has("expired") || !has(filler(1)) || !has(hashHex(refresh)) {
		t.Errorf("after the first rotation: %d entries, expired %v, closest %v, rotated %v", n, has("expired"), has(filler(1)), has(hashHex(refresh)))
	}

	// Full, nothing expired: the eighth closest to expiry goes.
	if status, body := tokenRequest(t, h, form(refresh2)); status != 200 {
		t.Fatalf("second refresh at the bound: %d %v", status, body)
	}
	if n := size(); n > maxConsumedEntries-maxConsumedEntries/8+1 {
		t.Errorf("%d entries after the eviction, bound %d", n, maxConsumedEntries)
	}
	if has(filler(1)) || has(filler(maxConsumedEntries/8-1)) || !has(filler(maxConsumedEntries-1)) || !has(hashHex(refresh)) || !has(hashHex(refresh2)) {
		t.Errorf("closest %v, eighth %v, farthest %v, rotated %v %v", has(filler(1)), has(filler(maxConsumedEntries/8-1)), has(filler(maxConsumedEntries-1)), has(hashHex(refresh)), has(hashHex(refresh2)))
	}
	if status, _ := tokenRequest(t, h, form(refresh)); status != 400 {
		t.Errorf("reuse after the eviction: %d", status)
	}
	if len(tokens.List()) != 0 {
		t.Error("the reuse did not revoke the grant")
	}
}

// A grant with no refresh expiry (made before refresh tokens had one) gives
// its rotated-away token the new token's expiry, and the sweep takes it
// then: with none, it stayed for good.
func TestConsumedOfAGrantWithNoRefreshExpiry(t *testing.T) {
	s, tokens := newTestServer(t)
	h := s.Handler()
	clientID, refresh := grantWithRefresh(t, s, h)
	grant := tokens.List()[0]
	if err := tokens.SetRefresh(grant.ID, hashHex(refresh), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if status, body := tokenRequest(t, h, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}}); status != 200 {
		t.Fatalf("refresh: %d %v", status, body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.consumed[hashHex(refresh)]
	if !ok || c.exp.IsZero() {
		t.Fatalf("consumed entry %+v, %v: want one with an expiry", c, ok)
	}
	s.sweepAccessLocked(c.exp)
	if _, ok := s.consumed[hashHex(refresh)]; ok {
		t.Error("the sweep kept the entry past its expiry")
	}
}

// Entries that all expire together, as one grant's do: the eviction takes
// them all, and keeps the token just rotated.
func TestConsumedEvictionWithTies(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.Handler()
	clientID, refresh := grantWithRefresh(t, s, h)
	exp := time.Now().Add(time.Hour)
	s.mu.Lock()
	for i := len(s.consumed); i < maxConsumedEntries; i++ {
		s.consumed[fmt.Sprintf("tied-%05d", i)] = tokenRef{tokenID: "x", exp: exp}
	}
	s.mu.Unlock()
	if status, body := tokenRequest(t, h, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}}); status != 200 {
		t.Fatalf("refresh: %d %v", status, body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.consumed[hashHex(refresh)]; len(s.consumed) != 1 || !ok {
		t.Errorf("%d entries, the rotated one kept %v: want it alone", len(s.consumed), ok)
	}
}

package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// ticketTTL bounds how long a minted ticket stays redeemable. Short by
// design: a ticket's URL carries no bearer, so its window of validity is
// its whole security budget.
const ticketTTL = 5 * time.Minute

// maxTicketsPerToken caps the unredeemed tickets of a kind one token may
// hold: they live in memory until redeemed or expired, so a token minting in
// a loop would grow the map at whatever rate the transport allows.
const maxTicketsPerToken = 16

// ticket is a single-use URL's permission to do one thing, what, as the
// token that minted it.
type ticket[T any] struct {
	what    T
	tokenID string
	expires time.Time
}

// tickets are the pending tickets of one endpoint, by id. In memory: a
// restart invalidates them, which is fine at their TTL.
type tickets[T any] struct {
	mu      sync.Mutex
	pending map[string]*ticket[T]
}

// mint parks what under an unguessable id; ok is false when the token holds
// too many already.
func (ts *tickets[T]) mint(tokenID string, ttl time.Duration, what T) (id string, expires time.Time, ok bool) {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf) // never fails (crypto/rand)
	id = hex.EncodeToString(buf)
	now := time.Now()
	expires = now.Add(ttl)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	held := 0
	for k, t := range ts.pending {
		if now.After(t.expires) {
			delete(ts.pending, k)
		} else if t.tokenID == tokenID {
			held++
		}
	}
	if held >= maxTicketsPerToken {
		return "", time.Time{}, false
	}
	if ts.pending == nil {
		ts.pending = map[string]*ticket[T]{}
	}
	ts.pending[id] = &ticket[T]{what: what, tokenID: tokenID, expires: expires}
	return id, expires, true
}

// take consumes a ticket. existed says whether the id was there; a nil
// ticket with existed that it had expired. Either way the id is gone
// afterwards: single use counts the attempts that fail, or come late.
func (ts *tickets[T]) take(id string) (t *ticket[T], existed bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t, existed = ts.pending[id]
	delete(ts.pending, id)
	if !existed || time.Now().After(t.expires) {
		return nil, existed
	}
	return t, true
}

// ticketID is the id a request to endpoint ("/ingest/") names, "" for none.
func ticketID(urlPath, endpoint string) string {
	i := strings.LastIndex(urlPath, endpoint)
	if i < 0 {
		return ""
	}
	if id := urlPath[i+len(endpoint):]; !strings.Contains(id, "/") {
		return id
	}
	return ""
}

package auth

import (
	"path/filepath"
	"slices"
	"testing"
)

// names lists the names of the store's tokens, sorted.
func names(s *Store) []string {
	var out []string
	for _, t := range s.List() {
		out = append(out, t.Name)
	}
	slices.Sort(out)
	return out
}

// RevokeByOwner removes every token the account owns, and only those; an
// empty owner removes nothing. RevokeOAuthByOwner removes the account's
// OAuth grants and leaves its static tokens.
func TestStore_RevokeByOwnerAndOAuth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	s, _ := Open(path)
	for _, c := range []struct{ name, owner string }{{"a1", "u1"}, {"a2", "u1"}, {"b1", "u2"}, {"none", ""}} {
		if _, _, err := s.Create(c.name, nil, []string{ScopeRead}, 0, c.owner); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, owner string }{{"g1", "u1"}, {"g2", "u2"}} {
		if _, err := s.CreateGrant(c.name, nil, []string{ScopeRead}, 0, c.owner, "client"); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.RevokeOAuthByOwner(""); n != 0 {
		t.Errorf("RevokeOAuthByOwner(\"\") = %d", n)
	}
	if n := s.RevokeOAuthByOwner("u1"); n != 1 {
		t.Errorf("RevokeOAuthByOwner(u1) = %d, want 1", n)
	}
	if got, want := names(s), []string{"a1", "a2", "b1", "g2", "none"}; !slices.Equal(got, want) {
		t.Errorf("after the grants of u1: %v, want %v", got, want)
	}
	if n := s.RevokeByOwner(""); n != 0 {
		t.Errorf("RevokeByOwner(\"\") = %d", n)
	}
	if n := s.RevokeByOwner("u1"); n != 2 {
		t.Errorf("RevokeByOwner(u1) = %d, want 2", n)
	}
	if n := s.RevokeByOwner("u9"); n != 0 {
		t.Errorf("RevokeByOwner(u9) = %d", n)
	}
	if got, want := names(s), []string{"b1", "g2", "none"}; !slices.Equal(got, want) {
		t.Errorf("after u1: %v, want %v", got, want)
	}
	again, _ := Open(path)
	if got := names(again); !slices.Equal(got, []string{"b1", "g2", "none"}) {
		t.Errorf("on disk: %v", got)
	}
	if err := s.Revoke("nope"); err == nil {
		t.Error("revoking an unknown id succeeded")
	}
}

// RevokeByUserExcept ends the other sessions of the account and keeps the
// one given and the other accounts'; RevokeByHash ends one.
func TestSpaTokens_RevokeByUserExceptAndHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spa_tokens.json")
	s, _ := OpenSpaTokens(path)
	keep, _, _ := s.Create("u1", "a")
	other, _, _ := s.Create("u1", "b")
	_, _, _ = s.Create("u1", "c")
	stranger, st, _ := s.Create("u2", "d")
	if n := s.RevokeByUserExcept("u1", keep); n != 2 {
		t.Errorf("RevokeByUserExcept = %d, want 2", n)
	}
	for _, c := range []struct {
		plain string
		ok    bool
	}{{keep, true}, {other, false}, {stranger, true}} {
		if _, err := s.Validate(c.plain); (err == nil) != c.ok {
			t.Errorf("after RevokeByUserExcept: valid %v, want %v", err == nil, c.ok)
		}
	}
	if err := s.RevokeByHash(st.Hash); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(stranger); err == nil {
		t.Error("revoked by hash and still valid")
	}
	if err := s.RevokeByHash("unknown"); err != nil {
		t.Errorf("an unknown hash: %v", err)
	}
	again, _ := OpenSpaTokens(path)
	if _, err := again.Validate(keep); err != nil {
		t.Errorf("on disk the kept session is gone: %v", err)
	}
	if _, err := again.Validate(other); err == nil {
		t.Error("on disk a revoked session is back")
	}
}

// Revoke removes the first token with the id, as it did: two tokens may
// share the 8 hex of an id, and revoking one must not revoke the other.
func TestStore_RevokeOneOfTwoWithTheID(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "tokens.json"))
	for _, n := range []string{"a", "b"} {
		if _, _, err := s.Create(n, nil, []string{ScopeRead}, 0, ""); err != nil {
			t.Fatal(err)
		}
	}
	s.mu.Lock()
	s.tokens[1].ID = s.tokens[0].ID
	id := s.tokens[0].ID
	s.mu.Unlock()
	if err := s.Revoke(id); err != nil {
		t.Fatal(err)
	}
	if got := names(s); !slices.Equal(got, []string{"b"}) {
		t.Errorf("after revoking one of two with the id: %v, want [b]", got)
	}
}

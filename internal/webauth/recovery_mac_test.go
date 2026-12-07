package webauth

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// A code of a recovery code's shape costs no bcrypt comparison beyond the
// password's, right or wrong, so the time of a refused sign-in does not
// tell that the password was right (IMP-250).
func TestRecoveryCodes_NoBcryptBeyondThePassword(t *testing.T) {
	s := newStore(t)
	_, _, codes := enrolWithCodes(t, s)
	calls := 0
	compareHash = func(hash, password []byte) error {
		calls++
		return bcrypt.CompareHashAndPassword(hash, password)
	}
	t.Cleanup(func() { compareHash = bcrypt.CompareHashAndPassword })

	for _, c := range []struct {
		name, password, code string
		want                 error
	}{
		{"the right password, a wrong code", "ownerpass1", "ZZZZZ-ZZZZZ", ErrInvalidSecondFactor},
		{"a wrong password, a wrong code", "wrongpass1", "ZZZZZ-ZZZZZ", ErrInvalidCredentials},
		{"the right password, a code", "ownerpass1", codes[RecoveryCodeCount-1], nil},
	} {
		calls = 0
		_, err := s.Authenticate("owner", c.password, c.code, nil)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if calls != 1 {
			t.Errorf("%s: %d bcrypt comparisons, want 1", c.name, calls)
		}
	}
}

// The codes minted before IMP-250 keep their bcrypt hash and still sign in
// once each; a renewal mints HMACs.
func TestRecoveryCodes_OlderBcryptOnes(t *testing.T) {
	s := newStore(t)
	id, _, _ := enrolWithCodes(t, s)
	old := []string{"ABCDE-FGHJK", "MNPQR-STVWX"}
	s.mu.Lock()
	for i := range s.file.Users {
		if s.file.Users[i].ID != id {
			continue
		}
		s.file.Users[i].RecoveryCodes = nil
		for _, c := range old {
			h, err := bcrypt.GenerateFromPassword([]byte(normalizeRecoveryCode(c)), bcrypt.MinCost)
			if err != nil {
				t.Fatal(err)
			}
			s.file.Users[i].RecoveryCodes = append(s.file.Users[i].RecoveryCodes, RecoveryCode{Hash: string(h)})
		}
	}
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// The account is told it still has older codes (IMP-250): nothing said
	// so, not /me, not the web UI, not user list.
	if u, _ := s.UserByID(id); !u.RecoveryCodesOlder() {
		t.Error("RecoveryCodesOlder is false with a set of bcrypt codes")
	}

	// The older codes are what the counter of the test above sees: with the
	// right password, a wrong code costs one bcrypt per unused code.
	calls := 0
	compareHash = func(hash, password []byte) error {
		calls++
		return bcrypt.CompareHashAndPassword(hash, password)
	}
	t.Cleanup(func() { compareHash = bcrypt.CompareHashAndPassword })
	if _, err := s.Authenticate("owner", "ownerpass1", "ZZZZZ-ZZZZZ", nil); !errors.Is(err, ErrInvalidSecondFactor) {
		t.Errorf("a wrong code: err = %v, want ErrInvalidSecondFactor", err)
	}
	if calls != 1+len(old) {
		t.Errorf("a wrong code with %d older codes: %d bcrypt comparisons, want %d", len(old), calls, 1+len(old))
	}

	res, err := s.Authenticate("owner", "ownerpass1", old[1], nil)
	if err != nil || !res.RecoveryCodeUsed {
		t.Fatalf("an older code: err=%v used=%v", err, res.RecoveryCodeUsed)
	}
	if got := res.User.RecoveryCodesRemaining(); got != 1 {
		t.Errorf("remaining = %d, want 1", got)
	}
	if _, err := s.Authenticate("owner", "ownerpass1", old[1], nil); !errors.Is(err, ErrInvalidSecondFactor) {
		t.Errorf("an older code again: err = %v, want ErrInvalidSecondFactor", err)
	}

	if u, _ := s.UserByID(id); !u.RecoveryCodesOlder() {
		t.Error("RecoveryCodesOlder is false with an older code still unused")
	}

	fresh, err := s.GenerateRecoveryCodes(id)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := s.UserByID(id)
	if u.RecoveryCodesOlder() {
		t.Error("RecoveryCodesOlder is true after the renewal")
	}
	for i, rc := range u.RecoveryCodes {
		if !strings.HasPrefix(rc.Hash, recoveryMACPrefix) {
			t.Errorf("renewed code %d: hash %.7q…, want an HMAC", i, rc.Hash)
		}
	}
	if _, err := s.Authenticate("owner", "ownerpass1", old[0], nil); !errors.Is(err, ErrInvalidSecondFactor) {
		t.Errorf("an older code after the renewal: err = %v", err)
	}
	if _, err := s.Authenticate("owner", "ownerpass1", fresh[0], nil); err != nil {
		t.Errorf("a renewed code: %v", err)
	}
}

// A code's hash is bound to the account's TOTP secret.
func TestRecoveryCodes_BoundToTheSecret(t *testing.T) {
	const a, b, code = "JBSWY3DPEHPK3PXP", "KRSXG5CTMVRXEZLU", "ABCDEFGHJK"
	h := recoveryMAC(a, code)
	if !recoveryCodeMatches(h, a, code) {
		t.Error("the code under its secret is refused")
	}
	if recoveryCodeMatches(h, b, code) {
		t.Error("the code under another secret is accepted")
	}
	if recoveryCodeMatches(h, a, "ABCDEFGHJM") {
		t.Error("another code is accepted")
	}
	if recoveryMAC(a, code) == recoveryMAC(b, code) {
		t.Error("two secrets give the same hash")
	}
}

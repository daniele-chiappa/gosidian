package webauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Recovery codes are the offline fallback for a lost authenticator: a short
// set of single-use secrets minted when TOTP is enrolled (and on demand from
// Settings), accepted in place of a TOTP code at login and consumed on first
// use.
//
// They are stored as an HMAC-SHA256 keyed with the account's TOTP secret
// (IMP-250). The accounts file holds that secret in clear, so whoever reads
// the file can make TOTP codes already, and a slow hash of the recovery
// codes protected nothing more. It cost instead: a wrong code of a recovery
// code's shape took up to eight bcrypt comparisons, which only a right
// password reaches, so the time of a refused sign-in told that the password
// was right. Codes minted before keep their bcrypt hash, and its time, until
// the set is renewed.
//
// The key binds a set to its secret: every path that sets a secret mints a
// new set or clears it (EnrollTOTP, ResetTOTP, the owner's setup, whose CLI
// mints one next).
const (
	// RecoveryCodeCount is how many codes one set holds.
	RecoveryCodeCount = 8
	// recoveryCodeLen is the number of alphabet symbols per code. Displayed
	// as two dash-separated groups of five.
	recoveryCodeLen = 10
	// recoveryAlphabet is Crockford base32 minus 0 and 1: no character that
	// can be mistaken for another (0/O, 1/I/L, U/V), so a code read off paper
	// survives transcription. 30 symbols → ~4.9 bits each.
	recoveryAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
	// recoveryMACPrefix marks a code's hash as an HMAC; a hash without it
	// is an older code's bcrypt.
	recoveryMACPrefix = "hmac-sha256:"
	// recoveryMACContext sets the MAC apart from the TOTP codes the same
	// secret keys.
	recoveryMACContext = "gosidian recovery code\x00"
)

// ErrTOTPNotEnrolled is returned when a recovery-code operation targets an
// account without a TOTP secret: codes only make sense as a fallback for one.
var ErrTOTPNotEnrolled = errors.New("two-factor is not enrolled")

// ErrTOTPAlreadyEnrolled is returned when an enrolment targets an account
// that has a TOTP secret already: replacing it takes the password, through
// disabling it first (BUG-101).
var ErrTOTPAlreadyEnrolled = errors.New("two-factor is already enrolled: disable it first, with the password")

// RecoveryCode is one stored recovery code. The plaintext is shown to the
// user exactly once, at generation.
type RecoveryCode struct {
	Hash   string     `json:"hash"`              // recoveryMAC of the normalised code; bcrypt for a code minted before IMP-250
	UsedAt *time.Time `json:"used_at,omitempty"` // set once consumed; never reused
}

// recoveryMAC is the stored hash of the normalised code norm under the
// account's TOTP secret. The key is the secret's string as stored, while
// the TOTP check tolerates its case and padding: a change to how secrets
// are stored must renew every set, or the codes stop matching.
func recoveryMAC(secret, norm string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(recoveryMACContext))
	m.Write([]byte(norm))
	return recoveryMACPrefix + hex.EncodeToString(m.Sum(nil))
}

// recoveryCodeMatches reports whether hash, a stored code's, is the hash of
// norm under secret: an HMAC, or an older code's bcrypt.
func recoveryCodeMatches(hash, secret, norm string) bool {
	if strings.HasPrefix(hash, recoveryMACPrefix) {
		return hmac.Equal([]byte(hash), []byte(recoveryMAC(secret, norm)))
	}
	return compareHash([]byte(hash), []byte(norm)) == nil
}

// RecoveryCodesRemaining reports how many unused recovery codes u holds.
func (u *User) RecoveryCodesRemaining() int {
	if u == nil {
		return 0
	}
	n := 0
	for _, rc := range u.RecoveryCodes {
		if rc.UsedAt == nil {
			n++
		}
	}
	return n
}

// RecoveryCodesOlder reports whether u has unused recovery codes of a set
// made before v2.178.12, hashed with bcrypt rather than with the HMAC: a
// wrong code of their shape costs a bcrypt each, so the time of a login
// tells a right password apart, until the set is renewed. /me, the web UI
// and `user list` say so (IMP-250).
func (u *User) RecoveryCodesOlder() bool {
	if u == nil {
		return false
	}
	for _, rc := range u.RecoveryCodes {
		if rc.UsedAt == nil && !strings.HasPrefix(rc.Hash, recoveryMACPrefix) {
			return true
		}
	}
	return false
}

// normalizeRecoveryCode uppercases and strips separators so a code typed with
// or without the dash, or pasted with spaces, still matches its hash.
func normalizeRecoveryCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r == '-' || r == ' ' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// looksLikeRecoveryCode reports whether a normalised second-factor input has
// the shape of a recovery code rather than a 6-digit TOTP: exactly
// recoveryCodeLen symbols, all from the alphabet. Anything else is rejected
// before the stored codes are compared.
func looksLikeRecoveryCode(norm string) bool {
	if len(norm) != recoveryCodeLen {
		return false
	}
	for i := 0; i < len(norm); i++ {
		if !strings.ContainsRune(recoveryAlphabet, rune(norm[i])) {
			return false
		}
	}
	return true
}

// formatRecoveryCode inserts the display dash: "ABCDEFGHJK" → "ABCDE-FGHJK".
func formatRecoveryCode(raw string) string {
	return raw[:recoveryCodeLen/2] + "-" + raw[recoveryCodeLen/2:]
}

// newRecoveryCodes mints a fresh set for the TOTP secret: display plaintexts
// plus the hashed records to persist. Symbols are drawn with rejection
// sampling so the distribution stays uniform over the 30-symbol alphabet.
func newRecoveryCodes(secret string) (plain []string, stored []RecoveryCode, err error) {
	const limit = byte(len(recoveryAlphabet) * (256 / len(recoveryAlphabet))) // 240: largest multiple of 30 below 256
	plain = make([]string, 0, RecoveryCodeCount)
	stored = make([]RecoveryCode, 0, RecoveryCodeCount)
	buf := make([]byte, 1)
	for len(plain) < RecoveryCodeCount {
		var raw strings.Builder
		for raw.Len() < recoveryCodeLen {
			if _, err := rand.Read(buf); err != nil {
				return nil, nil, fmt.Errorf("recovery codes: %w", err)
			}
			if buf[0] >= limit {
				continue
			}
			raw.WriteByte(recoveryAlphabet[int(buf[0])%len(recoveryAlphabet)])
		}
		plain = append(plain, formatRecoveryCode(raw.String()))
		stored = append(stored, RecoveryCode{Hash: recoveryMAC(secret, raw.String())})
	}
	return plain, stored, nil
}

// EnrollTOTP activates secret for userID and mints the account's first set of
// recovery codes in the same save, so an enrolled account never exists without
// its fallback. Returns the plaintext codes (shown once). An account with a
// secret already gets ErrTOTPAlreadyEnrolled: a session alone, maybe a stolen
// one, must not swap the second factor for one of its choosing.
func (s *Store) EnrollTOTP(userID, secret string) ([]string, error) {
	if secret == "" {
		return nil, errors.New("totp secret required")
	}
	plain, stored, err := newRecoveryCodes(secret)
	if err != nil {
		return nil, err
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for i := range s.file.Users {
		if s.file.Users[i].ID == userID {
			if s.file.Users[i].TOTPSec != "" {
				return nil, ErrTOTPAlreadyEnrolled
			}
			s.file.Users[i].TOTPSec = secret
			s.file.Users[i].RecoveryCodes = stored
			if err := s.saveLocked(); err != nil {
				// The memory stays as the file is (IMP-250).
				s.file.Users[i].TOTPSec, s.file.Users[i].RecoveryCodes = "", nil
				return nil, err
			}
			return plain, nil
		}
	}
	return nil, fmt.Errorf("user %q not found", userID)
}

// GenerateRecoveryCodes replaces userID's recovery codes with a fresh set and
// returns the plaintexts (shown once). Every previous code, used or not, stops
// working. Requires an enrolled secret (ErrTOTPNotEnrolled otherwise).
func (s *Store) GenerateRecoveryCodes(userID string) ([]string, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	for i := range s.file.Users {
		if s.file.Users[i].ID != userID {
			continue
		}
		if s.file.Users[i].TOTPSec == "" {
			return nil, ErrTOTPNotEnrolled
		}
		plain, stored, err := newRecoveryCodes(s.file.Users[i].TOTPSec)
		if err != nil {
			return nil, err
		}
		old := s.file.Users[i].RecoveryCodes
		s.file.Users[i].RecoveryCodes = stored
		if err := s.saveLocked(); err != nil {
			// The old set keeps working: the new one was never shown
			// (IMP-250).
			s.file.Users[i].RecoveryCodes = old
			return nil, err
		}
		return plain, nil
	}
	return nil, fmt.Errorf("user %q not found", userID)
}

// ResetTOTP removes userID's TOTP secret and recovery codes in one save: the
// lockout escape hatch for the owner (admin API) and the operator (CLI). The
// per-user policy is untouched, so an account that must have TOTP meets the
// enrolment interstitial at its next login and re-enrols on its own; sessions
// are untouched too — a lost device is not a compromised account.
func (s *Store) ResetTOTP(userID string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	for i := range s.file.Users {
		if s.file.Users[i].ID == userID {
			u := &s.file.Users[i]
			sec, codes := u.TOTPSec, u.RecoveryCodes
			u.TOTPSec, u.RecoveryCodes = "", nil
			if err := s.saveLocked(); err != nil {
				u.TOTPSec, u.RecoveryCodes = sec, codes // as the file is (IMP-250)
				return err
			}
			return nil
		}
	}
	return fmt.Errorf("user %q not found", userID)
}

// consumeRecoveryCode marks the first unused code of userID matching norm as
// used and persists it. Returns false when no unused code matches. The
// comparisons run outside the lock against a snapshot — an older code's
// bcrypt is slow and must not stall writers — and the write lock re-checks
// that the matched entry is still the same unused code of the same secret,
// so a concurrent regeneration or a double submit of the same code cannot
// both succeed.
func (s *Store) consumeRecoveryCode(userID, norm string) (bool, error) {
	s.mu.RLock()
	var hashes []string
	var secret string
	for i := range s.file.Users {
		if s.file.Users[i].ID != userID {
			continue
		}
		secret = s.file.Users[i].TOTPSec
		for _, rc := range s.file.Users[i].RecoveryCodes {
			if rc.UsedAt == nil {
				hashes = append(hashes, rc.Hash)
			} else {
				hashes = append(hashes, "")
			}
		}
	}
	s.mu.RUnlock()

	match := -1
	for i, h := range hashes {
		if h != "" && recoveryCodeMatches(h, secret, norm) {
			match = i
			break
		}
	}
	if match < 0 {
		return false, nil
	}

	unlock, err := s.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	for i := range s.file.Users {
		u := &s.file.Users[i]
		if u.ID != userID {
			continue
		}
		if u.TOTPSec != secret || match >= len(u.RecoveryCodes) || u.RecoveryCodes[match].UsedAt != nil || u.RecoveryCodes[match].Hash != hashes[match] {
			return false, nil
		}
		now := time.Now().UTC()
		u.RecoveryCodes[match].UsedAt = &now
		if err := s.saveLocked(); err != nil {
			u.RecoveryCodes[match].UsedAt = nil
			return false, err
		}
		return true, nil
	}
	return false, nil
}

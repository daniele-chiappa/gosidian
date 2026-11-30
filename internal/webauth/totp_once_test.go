package webauth

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

// A TOTP code opens one session: presented again within its 90 seconds, it
// is refused (IMP-250).
func TestTOTP_ACodeLogsInOnce(t *testing.T) {
	s := newStore(t)
	_, secret, _ := enrolWithCodes(t, s)
	code, _ := totp.GenerateCode(secret, time.Now())
	if _, err := s.Authenticate("owner", "ownerpass1", code, nil); err != nil {
		t.Fatalf("first login: %v", err)
	}
	if _, err := s.Authenticate("owner", "ownerpass1", code, nil); !errors.Is(err, ErrInvalidSecondFactor) {
		t.Errorf("the same code again: err = %v, want ErrInvalidSecondFactor", err)
	}
}

// Of the three steps a code may be of (the one before, now, the one after),
// only a step later than the last one used counts; the next code works.
func TestTOTP_OnlyALaterStep(t *testing.T) {
	s := newStore(t)
	id, secret, _ := enrolWithCodes(t, s)
	now := time.Unix(1_800_000_015, 0) // the middle of a step
	s.now = func() time.Time { return now }
	at := func(d time.Duration) string {
		c, _ := totp.GenerateCode(secret, now.Add(d))
		return c
	}
	if !s.UseTOTPCode(id, secret, at(0)) {
		t.Fatal("the current code is refused")
	}
	if s.UseTOTPCode(id, secret, at(-30*time.Second)) {
		t.Error("the step before the one used is accepted")
	}
	if !s.UseTOTPCode(id, secret, at(30*time.Second)) {
		t.Error("the step after is refused")
	}
	if s.UseTOTPCode(id, secret, at(0)) {
		t.Error("the current code is accepted after the next one")
	}
	if s.UseTOTPCode(id, secret, at(60*time.Second)) {
		t.Error("a code two steps ahead is accepted")
	}
	now = now.Add(60 * time.Second)
	if !s.UseTOTPCode(id, secret, at(0)) {
		t.Error("a minute later, the new code is refused")
	}
	// Steps are per account.
	if !s.UseTOTPCode("other", secret, at(0)) {
		t.Error("another account's step blocks this one")
	}
}

// A code that two neighbouring steps share is good once too: it counts as
// the later step. For this secret, steps 60202684 and 60202685 both give
// 010312.
func TestTOTP_ACodeOfTwoSteps(t *testing.T) {
	s := &Store{}
	const secret, code = "JBSWY3DPEHPK3PXP", "010312"
	s.now = func() time.Time { return time.Unix(60202685*totpPeriod+15, 0) }
	if !s.UseTOTPCode("u", secret, code) {
		t.Fatal("the code is refused")
	}
	if s.UseTOTPCode("u", secret, code) {
		t.Error("the code of two steps is accepted twice")
	}
}

// A clock that ran ahead and came back does not lock the account out until
// it gets back to the step used.
func TestTOTP_ClockBack(t *testing.T) {
	s := &Store{}
	const secret = "JBSWY3DPEHPK3PXP"
	real := time.Unix(1_800_000_015, 0)
	ahead := real.Add(10 * time.Minute)
	s.now = func() time.Time { return ahead }
	if c, _ := totp.GenerateCode(secret, ahead); !s.UseTOTPCode("u", secret, c) {
		t.Fatal("the code of the clock ahead is refused")
	}
	s.now = func() time.Time { return real }
	if c, _ := totp.GenerateCode(secret, real); !s.UseTOTPCode("u", secret, c) {
		t.Error("after the clock came back, the current code is refused")
	}
}

// Several logins with one code at once: one opens a session.
func TestTOTP_ConcurrentLoginsWithOneCode(t *testing.T) {
	s := newStore(t)
	_, secret, _ := enrolWithCodes(t, s)
	code, _ := totp.GenerateCode(secret, time.Now())
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := s.Authenticate("owner", "ownerpass1", code, nil); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok != 1 {
		t.Errorf("%d logins with one code succeeded, want 1", ok)
	}
}

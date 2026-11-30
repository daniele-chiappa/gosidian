package webauth

import "testing"

// Whether the second factor applies (totpActive) and whether the account
// must keep it (TOTPRequired), in every case: the global mode, the
// account's policy, a secret enrolled or not. "A" active, "R" required. An
// unknown mode is off, an unknown policy follows the mode as inherit, and
// off is a master switch.
func TestTOTP_EveryCase(t *testing.T) {
	want := map[string]string{
		"":           "-- -- -- -- -- -- -- --",
		TOTPOff:      "-- -- -- -- -- -- -- --",
		"bogus":      "-- -- -- -- -- -- -- --",
		TOTPOptional: "-- A- AR AR -- -- -- A-",
		TOTPRequired: "AR AR AR AR -- -- AR AR",
	}
	for mode, row := range want {
		got := ""
		for _, pol := range []string{TOTPInherit, TOTPEnabled, TOTPDisabled, "weird"} {
			for _, sec := range []string{"", "SECRET"} {
				s := &Store{totpMode: mode}
				u := &User{TOTPPolicy: pol, TOTPSec: sec}
				a, r := "-", "-"
				if totpActive(mode, u) {
					a = "A"
				}
				if s.TOTPRequired(u) {
					r = "R"
				}
				if got != "" {
					got += " "
				}
				got += a + r
			}
		}
		if got != row {
			t.Errorf("mode %q: %s, want %s (inherit, enabled, disabled, unknown; each without and with a secret)", mode, got, row)
		}
	}
	if (&Store{totpMode: TOTPRequired}).TOTPRequired(nil) {
		t.Error("a nil account is required")
	}
}

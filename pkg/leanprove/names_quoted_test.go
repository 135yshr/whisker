package leanprove

import (
	"strings"
	"testing"
)

// A name the export writes with a number after a #, as Go's reader names a
// second switch, is one a proof may name too, and so is a variable called
// stop, written «stop». A # command and the tactic stay refused.
func TestAProofNamesWhatTheExportNames(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"theorem a («switch#1» : Nat) : «switch#1» = «switch#1» := by\n  generalize «switch#1» = n\n  rfl",
		"theorem a : lib.f «continue#12».length = 0 := by\n  sorry_free",
		"theorem a («stop» : Nat) : «stop» = «stop» := by rfl",
	} {
		if err := lemmasRefused(text); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
	for text, why := range map[string]string{
		"theorem a : p := by\n  stop simp":              `uses "stop"`,
		"theorem a (stop : Nat) : p := by rfl":          "is written «stop»",
		"theorem a : p := by\n  «x#eval» 1":             "runs a # command",
		"theorem a : p := by\n  «#eval» 1":              "runs a # command",
		"theorem a : p := by\n  «x#1eval» 1":            "does not start a name",
		"theorem a : p := by\n  exact «x#1».y\n#eval 1": "runs a # command",
	} {
		if err := lemmasRefused(text); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v, want %q", text, err, why)
		}
	}
}

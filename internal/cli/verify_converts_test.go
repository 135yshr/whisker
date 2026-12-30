package cli

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// A contract that translates something newly was skipped before it was
// translated, so one that is not decided still is. Every other answer stands.
func TestWhatIsNewlyTranslatedAndUnknownIsSkipped(t *testing.T) {
	t.Parallel()
	of := func(newly bool, status verify.Status) *outcome {
		return &outcome{newly: newly, rep: verify.Report{Status: status, Detail: "why"}}
	}
	outcomes := map[string]*outcome{
		"unknown":        of(true, verify.Unknown),
		"proved":         of(true, verify.Proved),
		"counterexample": of(true, verify.Counterexample),
		"other":          of(false, verify.Unknown),
		"undecided":      of(true, verify.Undecided),
	}
	skipNewlyUnknown(outcomes)
	for name, o := range outcomes {
		want := ""
		if name == "unknown" || name == "undecided" {
			want = "why"
		}
		if o.skipped != want {
			t.Errorf("%s: skipped %q, want %q", name, o.skipped, want)
		}
	}
}

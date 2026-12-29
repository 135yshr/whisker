package cli

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// What translates a conversion is skipped where it is not decided, but not
// where its model differs from Go: that stays unknown, and fails the run.
func TestAModelThatDiffersIsNotSkippedAsAConversion(t *testing.T) {
	t.Parallel()
	undecided := func(differs ...string) *outcome {
		return &outcome{converts: true, differs: differs, rep: verify.Report{Status: verify.Unknown, Detail: "why"}}
	}
	outcomes := map[string]*outcome{"agrees": undecided(), "differs": undecided("lib.F on n = 0")}
	skipUnknownConversions(outcomes)
	if got := outcomes["agrees"].skipped; got != "why" {
		t.Errorf("agrees: skipped %q, want why", got)
	}
	if got := outcomes["differs"].skipped; got != "" {
		t.Errorf("differs: skipped %q, want it left unknown", got)
	}
}

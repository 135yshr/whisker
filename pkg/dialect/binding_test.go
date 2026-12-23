package dialect_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

// Whisker binds with :=. let stays reserved, so that it can be refused with a
// pointer to :=.
func TestWhiskerBindsWithColonEquals(t *testing.T) {
	t.Parallel()
	if got := dialect.Whisker.Lookup("let"); got != token.LET {
		t.Errorf("let lexes to %v, want LET: it stays reserved", got)
	}
	if got := dialect.Whisker.TokenName(token.DEFINE); got != ":=" {
		t.Errorf("an error names := as %q", got)
	}
}

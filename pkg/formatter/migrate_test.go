package formatter

import (
	"testing"
)

type migrateCase struct {
	in, want string // want is empty when nothing should change
}

// A source that does not parse is not touched beyond formatting.
func TestFormatLeavesASourceThatDoesNotParse(t *testing.T) {
	t.Parallel()
	in := "fn f( {\n  fail(\"x\")\n}\n"
	got := plain(in, "t")
	if want := "fn f({\n  fail(\"x\")\n}\n"; got != want {
		t.Errorf("formatted %q, want %q", got, want)
	}
}

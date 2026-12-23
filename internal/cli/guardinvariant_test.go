package cli

import (
	"slices"
	"testing"
)

func TestGuardReportsAnInvariantRemovedOrChanged(t *testing.T) {
	t.Parallel()
	head := "import go \"example.com/m/lib\"\n\n"
	inv := func(at, cond string) string { return "invariant lib.sum at \"" + at + "\"\n  " + cond + "\n\n" }
	base := head + inv("lib/lib.go:5", "s >= 0 && i <= len(xs)")
	for _, c := range []struct {
		name, new string
		want      []string
	}{
		{"unchanged", base, nil},
		{"spaced otherwise", head + inv("lib/lib.go:5", "s>=0 &&  i <= len(xs)"), nil},
		{"another added", base + inv("lib/lib.go:9", "n > 0"), nil},
		{"removed", head, []string{`f.wsk: invariant lib.sum at "lib/lib.go:5" removed: s >= 0 && i <= len(xs)`}},
		{"changed", head + inv("lib/lib.go:5", "s >= 0"), []string{`f.wsk: invariant lib.sum at "lib/lib.go:5" changed: s >= 0 && i <= len(xs), now s >= 0`}},
		{"moved with its loop", head + inv("lib/lib.go:6", "s >= 0 && i <= len(xs)"), []string{`f.wsk: invariant lib.sum at "lib/lib.go:5" removed: s >= 0 && i <= len(xs)`}},
	} {
		got := guardCompare("f.wsk", parseGuard(t, base), parseGuard(t, c.new))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

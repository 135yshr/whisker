package checker_test

import (
	"strings"
	"testing"
)

// A top-level destructuring binding introduces names like `x := ...` does,
// so a name it takes from an imported package is the same collision.
func TestTopLevelDestructuringNameShadowingAnImportIsRefused(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"first":  "import go \"time\"\n(time, b) := (1, 2)\n",
		"second": "import go \"time\"\n(a, time) := (1, 2)\n",
		"nested": "import go \"time\"\n(a, (b, time)) := (1, (2, 3))\n",
		"go":     "import go \"strings\"\n(strings, b) := (1, 2)\n",
		"alias":  "import go f \"time\"\n(f, b) := (1, 2)\n",
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, errs := check(t, src)
			found := false
			for _, e := range errs {
				if strings.Contains(e.Message, "shadows imported package") {
					found = true
				}
			}
			if !found {
				t.Errorf("want a 'shadows imported package' error, got %v", errs)
			}
		})
	}
}

func TestTopLevelDestructuringWithoutACollisionIsAccepted(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"plain":  "import go \"time\"\n(a, b) := (1, 2)\n",
		"tagged": "import go f \"time\"\n(time, b) := (1, 2)\n",
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, errs := check(t, src); len(errs) > 0 {
				t.Errorf("unexpected errors: %v", errs)
			}
		})
	}
}

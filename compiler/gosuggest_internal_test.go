package compiler

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
)

// A Go function that never returns ends at the steps a run has, and its
// claims are said not to have been tried. A run the limit on time stops leaves
// the rest of the claims of that function unrun.
// Not parallel: shortens runTime, which every run of the package reads.
func TestTrySuggestionsStopsAFunctionThatHangs(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": "package lib\n\nfunc Spin(n int) int {\n\tfor {\n\t}\n}\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := []byte("import go \"example.com/app/lib\"\n\n" +
		"fn spins(n Int) Int\n  ensures result == n\n{\n  lib.spin(n)\n}\n\n" +
		"fn spinsAgain(n Int) Int\n  ensures result == n\n{\n  lib.spin(n)\n}\n")
	try := func() *ContractTrials {
		t.Helper()
		got, err := New(nil).TrySuggestions(filepath.Join(dir, "s.wsk"), src, [][]string{{"spins", "spinsAgain"}}, 1, 200)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if trial := try().Trials["spins"]; trial.Cases != 0 || trial.Slow == 0 {
		t.Errorf("by the steps: %+v", trial)
	}

	old := runTime
	runTime = time.Millisecond
	defer func() { runTime = old }()
	got := try()
	if got.Interrupted["spins"] == nil || got.Interrupted["spinsAgain"] != got.Interrupted["spins"] {
		t.Errorf("by the time limit: interrupted %v, trials %v", got.Interrupted, got.Trials)
	}
}

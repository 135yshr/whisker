package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// killedOn puts first on the PATH a z3 that is the real one but for a script
// that has word, at which something ends it, as a system short of memory does.
func killedOn(t *testing.T, word string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *-in*) ;; *) exec '" + z3 + "' \"$@\" ;; esac\n" +
		"script=$(cat; echo .)\nscript=${script%.}\n" +
		"case \"$script\" in *'" + word + "'*) kill -9 $$ ;; esac\n" +
		"printf %s \"$script\" | '" + z3 + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "z3"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// A function z3 was interrupted at is neither proved nor said to have failed:
// it is undecided, nothing is tried of it, and what relies on it says so. The
// other functions are reported as they are.
func TestVerifySaysWhatZ3WasInterruptedAt(t *testing.T) {
	// Not parallel: it sets the PATH.
	killedOn(t, "bv9999 ")
	src := "fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  if x == 9999 { 1 } else { x }\n}\n" +
		"\nfn g(x Int) Int\n  requires x > 0 && x < 10\n  ensures result > 0\n{\n  f(x)\n}\n" +
		"\nfn h(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  x\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src, "-seed", "7")
	for _, want := range []string{
		"undecided: f (z3 was ended before it had answered (signal: killed), so nothing was decided: run it again, on a machine less busy or with a longer -timeout)\n",
		"unknown: g (it relies on the contract of f, which is undecided)\n",
		"proved: h\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "each branch of f") {
		t.Errorf("the branches of f were asked about:\n%s", out)
	}
	if code != 1 || strings.Contains(out, "proved: f") || strings.Contains(out, "unknown: f") || strings.Contains(out, "proved: g") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

// A proof stands where z3 was interrupted only at whether a branch is reached,
// but verify says that is not known and does not pass.
func TestVerifySaysWhichBranchesZ3WasInterruptedAt(t *testing.T) {
	// Not parallel: it sets the PATH.
	killedOn(t, "branch")
	src := "fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  if x == 9999 { 1 } else { x }\n}\n"
	out, code := verifyFile(t, dialect.Whisker, src)
	for _, want := range []string{"proved: f\n", "error: whether an input reaches each branch of f is not known: z3 was ended"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, out)
	}
}

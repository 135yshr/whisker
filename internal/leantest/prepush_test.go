package leantest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// .githooks/pre-push asks for Lean when the push changes what the tests with
// Lean test, and stops before make test when there is none it can use; any
// other push goes on without one. z3, go and make are stand-ins: go fails as
// the tests of pkg/leanprove do without a Lean, and make says it ran, and
// whether Lean was required.
func TestThePrePushHookAsksForLeanOnlyWhereItIsTested(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook is a shell script")
	}
	hook, err := filepath.Abs(filepath.Join("..", "..", ".githooks", "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		changed, goExit string
		stops           bool
		want            string
	}{
		"a Lean change with no Lean":      {"pkg/leanexport/a.go", "1", true, "Install elan"},
		"a Lean change with a Lean":       {"pkg/leanexport/a.go", "0", false, "make ran, required=1\n"},
		"a change to prove":               {"internal/cli/prove_a.go", "1", true, "Install elan"},
		"a change that is not about Lean": {"internal/cli/fmt.go", "1", false, "make ran, required=\n"},
		"a change to a document":          {"docs/spec.md", "1", false, "make ran, required=\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			for tool, script := range map[string]string{
				"z3":   "echo 'Z3 version 4.13.3 - 64 bit'",
				"go":   "exit " + c.goExit,
				"make": `echo "make ran, required=$WHISKER_REQUIRE_LEAN"`,
			} {
				writeFile(t, filepath.Join(bin, tool), "#!/bin/sh\n"+script+"\n", 0o755)
			}
			env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "WHISKER_REQUIRE_LEAN=")
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
				cmd.Dir, cmd.Env = dir, env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			// A commit the remote has, which changes Lean files, and one it
			// does not: only the second is pushed.
			git("init", "-q")
			writeFile(t, filepath.Join(dir, "lean", "old.lean"), "old\n", 0o644)
			git("add", "lean")
			git("commit", "-q", "-m", "old")
			git("update-ref", "refs/remotes/origin/main", "HEAD")
			writeFile(t, filepath.Join(dir, filepath.FromSlash(c.changed)), "new\n", 0o644)
			git("add", c.changed)
			git("commit", "-q", "-m", "new")

			cmd := exec.Command("sh", hook, "origin", "url")
			cmd.Dir, cmd.Env = dir, env
			out, err := cmd.CombinedOutput()
			if stopped := err != nil; stopped != c.stops || !strings.Contains(string(out), c.want) {
				t.Errorf("stopped: %v, want %v and %q in:\n%s", stopped, c.stops, c.want, out)
			}
			if c.stops && strings.Contains(string(out), "make ran") {
				t.Errorf("make ran:\n%s", out)
			}
		})
	}
}

func writeFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

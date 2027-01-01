package leantest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/exectest"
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
			r := hookRepo(t, c.goExit)
			// A commit the remote has, which changes Lean files, and one it
			// does not: only the second is pushed.
			r.commit("lean/old.lean", "old\n")
			r.git("update-ref", "refs/remotes/origin/main", "HEAD")
			r.commit(c.changed, "new\n")

			out, err := r.push()
			if stopped := err != nil; stopped != c.stops || !strings.Contains(out, c.want) {
				t.Errorf("stopped: %v, want %v and %q in:\n%s", stopped, c.stops, c.want, out)
			}
			if c.stops && strings.Contains(out, "make ran") {
				t.Errorf("make ran:\n%s", out)
			}
		})
	}
}

// hook is a repository that .githooks/pre-push runs in, with stand-ins for the
// programs it calls.
type hook struct {
	t    *testing.T
	path string
	dir  string
	env  []string
}

// hookRepo makes an empty repository. go exits with goExit in it.
func hookRepo(t *testing.T, goExit string) hook {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", ".githooks", "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for tool, script := range map[string]string{
		"z3":   "echo 'Z3 version 4.13.3 - 64 bit'",
		"go":   "exit " + goExit,
		"make": `echo "make ran, required=$WHISKER_REQUIRE_LEAN"`,
	} {
		exectest.Write(t, filepath.Join(bin, tool), "#!/bin/sh\n"+script+"\n")
	}
	r := hook{t: t, path: path, dir: t.TempDir(),
		env: append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "WHISKER_REQUIRE_LEAN=")}
	r.git("init", "-q")
	return r
}

// git runs a git command in the repository.
func (r hook) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir, cmd.Env = r.dir, r.env
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// commit writes text to the file name and commits it.
func (r hook) commit(name, text string) {
	r.t.Helper()
	writeFile(r.t, filepath.Join(r.dir, filepath.FromSlash(name)), text, 0o644)
	r.git("add", name)
	r.git("commit", "-q", "-m", name)
}

// push runs the hook, and answers what it said.
func (r hook) push() (string, error) {
	cmd := exec.Command("sh", r.path, "origin", "url")
	cmd.Dir, cmd.Env = r.dir, r.env
	out, err := cmd.CombinedOutput()
	return string(out), err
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

// A merge that resolves a conflict in what the tests with Lean test changes
// it, though the remote has both sides; a merge that only joins the sides does
// not.
func TestThePrePushHookReadsWhatAMergeChanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook is a shell script")
	}
	for name, c := range map[string]struct {
		main, side, merged string
		want               string
	}{
		"a conflict resolved in a Lean file": {"lean/a.lean", "lean/a.lean", "lean/a.lean", "make ran, required=1\n"},
		"a merge of two sides":               {"lean/a.lean", "lean/b.lean", "", "make ran, required=\n"},
	} {
		t.Run(name, func(t *testing.T) {
			r := hookRepo(t, "0")
			r.commit("docs/a.md", "old\n")
			r.git("branch", "side")
			r.commit(c.main, "main\n")
			r.git("update-ref", "refs/remotes/origin/main", "HEAD")
			r.git("checkout", "-q", "side")
			r.commit(c.side, "side\n")
			r.git("update-ref", "refs/remotes/origin/side", "HEAD")
			r.git("merge", "-q", "--no-commit", "-s", "ours", "origin/main")
			if c.merged == "" {
				r.git("checkout", "origin/main", "--", c.main)
			} else {
				writeFile(t, filepath.Join(r.dir, filepath.FromSlash(c.merged)), "both\n", 0o644)
				r.git("add", c.merged)
			}
			r.git("commit", "-q", "-m", "merge")
			if out, err := r.push(); err != nil || !strings.Contains(out, c.want) {
				t.Errorf("%v, want %q in:\n%s", err, c.want, out)
			}
		})
	}
}

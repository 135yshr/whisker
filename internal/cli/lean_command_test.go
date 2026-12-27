package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// asToolVariable is the variable that makes the test binary run the command
// line instead of the tests (asToolEnv in fmt_gofields_test.go, which is in the
// external test package and cannot be named here).
const asToolVariable = "WHISKER_CLI_TEST_AS_TOOL"

// runLeanTool runs whisker in a process of its own, with env as its
// environment: the test binary answers as the whisker binary does (see
// TestMain), so the dispatch of `lean` in cli.Main is what runs.
func runLeanTool(t *testing.T, env []string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(slices.Clone(env), asToolVariable+"=whisker")
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

// envWithout is the environment of the tests with PATH set to path, and
// without LEAN_PATH, for a tool that must find its lean on path alone.
func envWithout(path string) []string {
	env := []string{"PATH=" + path}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PATH=") && !strings.HasPrefix(kv, "LEAN_PATH=") {
			env = append(env, kv)
		}
	}
	return env
}

// [AC1] The folder `lean path` prints is the one lean elaborates an exported
// file in: with LEAN_PATH set to it alone, the file that imports the library
// is taken.
func TestLeanPathPrintsTheFolderLeanElaboratesAnExportIn(t *testing.T) {
	t.Parallel()
	lean, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	for _, args := range [][]string{{"path"}, {"path", "-lean", lean}} {
		var stdout, stderr bytes.Buffer
		if code := runLean(args, &stdout, &stderr); code != 0 {
			t.Fatalf("%q: code %d:\n%s", args, code, stderr.String())
		}
		lib, ok := strings.CutSuffix(stdout.String(), "\n")
		if !ok || strings.Contains(lib, "\n") || !filepath.IsAbs(lib) {
			t.Fatalf("%q: stdout is %q, want one absolute path and a newline", args, stdout.String())
		}
		dest := filepath.Join(t.TempDir(), "Abs.lean")
		if _, errOut, code := exportFile(t, absWhisker, "-o", dest); code != 0 {
			t.Fatalf("export: code %d:\n%s", code, errOut)
		}
		cmd := exec.Command(lean, dest)
		cmd.Env = append(envWithout(os.Getenv("PATH")), "LEAN_PATH="+lib)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%q: lean does not elaborate the export with LEAN_PATH=%s: %v\n%s", args, lib, err, out)
		}
	}
}

// [AC2] With no lean on the PATH, `lean path` exits 1 and says which
// versions of Lean are supported, and it prints nothing to standard output.
func TestLeanPathSaysWhenNoLeanIsOnThePath(t *testing.T) {
	t.Parallel()
	stdout, stderr, err := runLeanTool(t, envWithout(t.TempDir()), "lean", "path")
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != 1 {
		t.Fatalf("want exit status 1, got %v", err)
	}
	if stdout != "" || !strings.Contains(stderr, "lean is not installed") || !strings.Contains(stderr, leanprove.SupportedRange()) {
		t.Errorf("stdout %q, stderr:\n%s", stdout, stderr)
	}
}

// [AC2] A lean outside the range the library supports, whether named by
// -lean or given as -lean=, makes `lean path` exit 1 naming the range and the
// version it found; nothing is built for it.
func TestLeanPathRefusesALeanOutsideTheRange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake lean is a shell script")
	}
	// Not parallel: replaces leanCache, where every test finds the library.
	bin := filepath.Join(t.TempDir(), "lean")
	writeGuardFile(t, filepath.Dir(bin), "lean", "#!/bin/sh\necho 'Lean (version 4.36.0, x86_64-unknown-linux-gnu, commit 0, Release)'\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	saved := leanCache
	t.Cleanup(func() { leanCache = saved })
	leanCache = t.TempDir()
	for _, args := range [][]string{{"path", "-lean", bin}, {"path", "-lean=" + bin}} {
		var stdout, stderr bytes.Buffer
		code := runLean(args, &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), leanprove.SupportedRange()) || !strings.Contains(stderr.String(), "4.36.0") {
			t.Errorf("%q: code %d, stdout %q:\n%s", args, code, stdout.String(), stderr.String())
		}
	}
	if entries, _ := os.ReadDir(leanCache); len(entries) != 0 {
		t.Errorf("something was built for a Lean outside the range: %v", entries)
	}
}

// [AC2] Wrong arguments exit 1 with an error on standard error, and print
// nothing to standard output. None of them gets as far as a lean.
func TestLeanPathTurnsAwayWrongArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{},
		{"frob"},
		{"path", "abs.wsk"},
		{"path", "-frob"},
		{"path", "-lean"},
		{"path", "-lean="},
		{"path", "-lean", "lean", "extra"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runLean(args, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "error: ") {
			t.Errorf("%q: code %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

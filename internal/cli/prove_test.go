package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// sumToWhisker has a recursive function, whose proof needs a termination
// clause and lemmas of its own.
const sumToWhisker = `fn sumTo(n UInt) UInt
  requires n <= 1000000u
  ensures result * 2u == n * (n + 1u)
{
  if n == 0u { 0u } else { n + sumTo(n - 1u) }
}
`

// markedSimp is the proof simp of sumTo_ensures_1 as prove writes it, between
// its markers.
var markedSimp = regexp.MustCompile(`:= by\n  -- whisker: proof sumTo_ensures_1 sha256:[0-9a-f]{16}\n  simp\n  -- whisker: end\n`)

// withProvers puts ai and lean in place of the real ones for one test.
func withProvers(t *testing.T, ai leanprove.AI, lean leanprove.Lean) (aiCommand *string) {
	t.Helper()
	savedAI, savedLean, savedCompare, savedSearch := proveAI, proveLean, proveCompare, proveSearch
	t.Cleanup(func() { proveAI, proveLean, proveCompare, proveSearch = savedAI, savedLean, savedCompare, savedSearch })
	// A Lean that only answers #print axioms cannot evaluate the model: the
	// comparison with Go is left to the tests that have Lean. The search for
	// a counterexample, which builds and runs the program, is left to the
	// tests of its own (prove_search_test.go).
	proveCompare = func(model, io.Writer) bool { return true }
	proveSearch = func(search, io.Writer) (searched, bool) { return searched{}, true }
	var cmd string
	proveAI = func(command, _ string) (leanprove.AI, error) {
		cmd = command
		return ai, nil
	}
	proveLean = func(string, string, io.Writer) (leanSetup, error) {
		return leanSetup{check: lean, version: "Lean (version 4.22.0)"}, nil
	}
	return &cmd
}

func proveFile(t *testing.T, src string, extra ...string) (stdout, stderr string, code int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f"+dialect.Whisker.Ext)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code = runProve(append([]string{path}, extra...), &out, &errOut)
	return out.String(), errOut.String(), code
}

// leanTaking answers as Lean does when it takes every declaration.
func leanTaking(_ context.Context, src string) (leanprove.Run, error) {
	var b strings.Builder
	for line := range strings.SplitSeq(src, "\n") {
		if name, ok := strings.CutPrefix(line, "#print axioms "); ok {
			b.WriteString("'" + name + "' does not depend on any axioms\n")
		}
	}
	return leanprove.Run{Output: b.String()}, nil
}

func TestProveWritesTheFileOnceLeanTakesIt(t *testing.T) {
	ai := func(context.Context, string) (string, error) {
		return "### termination sumTo\ndecreasing_by omega\n### proof sumTo_ensures_1\nsimp\n", nil
	}
	cmd := withProvers(t, ai, leanTaking)
	out, errOut, code := proveFile(t, sumToWhisker)
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	if *cmd != "claude -p" {
		t.Errorf("the AI asked by default is %q", *cmd)
	}
	if !strings.Contains(out, "decreasing_by omega\n") || !markedSimp.MatchString(out) || strings.Contains(out, "sorry\n") {
		t.Errorf("stdout:\n%s", out)
	}
	if !strings.Contains(errOut, "proved: sumTo_ensures_1") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

func TestProveWritesToTheFileOfMinusO(t *testing.T) {
	ai := func(context.Context, string) (string, error) { return "### proof sumTo_ensures_1\nsimp\n", nil }
	cmd := withProvers(t, ai, leanTaking)
	dest := filepath.Join(t.TempDir(), "SumTo.lean")
	out, errOut, code := proveFile(t, sumToWhisker, "-o", dest, "-ai", "my-llm --big", "-tries=2")
	if code != 0 || out != "" {
		t.Fatalf("code %d, stdout %q:\n%s", code, out, errOut)
	}
	if *cmd != "my-llm --big" {
		t.Errorf("the AI asked is %q", *cmd)
	}
	if data, err := os.ReadFile(dest); err != nil || !markedSimp.Match(data) {
		t.Errorf("file: %v\n%s", err, data)
	}
}

func TestProveFailsAndWritesNothingWhenTheTriesRunOut(t *testing.T) {
	calls := 0
	ai := func(context.Context, string) (string, error) {
		calls++
		return "### proof sumTo_ensures_1\nsorry\n", nil
	}
	withProvers(t, ai, leanTaking)
	dest := filepath.Join(t.TempDir(), "SumTo.lean")
	_, errOut, code := proveFile(t, sumToWhisker, "-o", dest, "-tries", "3")
	if code != 1 || calls != 3 {
		t.Errorf("code %d after %d calls:\n%s", code, calls, errOut)
	}
	if !strings.Contains(errOut, "Lean did not take the proofs after 3 tries") || !strings.Contains(errOut, `"sorry"`) {
		t.Errorf("stderr:\n%s", errOut)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file was written: %v", err)
	}
}

func TestProveKeepsTheFileOfMinusOWhenTheWriteFails(t *testing.T) {
	ai := func(context.Context, string) (string, error) { return "### proof sumTo_ensures_1\nsimp\n", nil }
	withProvers(t, ai, leanTaking)
	saved := renameFile
	t.Cleanup(func() { renameFile = saved })
	renameFile = func(string, string) error { return errors.New("disk full") }
	dir := t.TempDir()
	dest := filepath.Join(dir, "SumTo.lean")
	if err := os.WriteFile(dest, []byte("the proof from before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := proveFile(t, sumToWhisker, "-o", dest)
	if code != 1 || !strings.Contains(errOut, "Cannot write") || strings.Contains(errOut, "proved:") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
	if data, _ := os.ReadFile(dest); string(data) != "the proof from before\n" {
		t.Errorf("the file from before was lost: %q", data)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a temporary file was left: %v", entries)
	}
}

// TestProveKeepsThePermissionsOfTheFileOfMinusO replaces a private file with
// one as private.
func TestProveKeepsThePermissionsOfTheFileOfMinusO(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps no Unix permissions")
	}
	ai := func(context.Context, string) (string, error) { return "### proof sumTo_ensures_1\nsimp\n", nil }
	withProvers(t, ai, leanTaking)
	dest := filepath.Join(t.TempDir(), "SumTo.lean")
	if err := os.WriteFile(dest, []byte("the proof from before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := proveFile(t, sumToWhisker, "-o", dest); code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, not -rw-------", info.Mode().Perm())
	}
}

func TestProveNeedsATheorem(t *testing.T) {
	withProvers(t, nil, nil)
	_, errOut, code := proveFile(t, "fn inc(n Int) Int {\n  n + 1\n}\n")
	if code != 1 || !strings.Contains(errOut, "No theorems to prove") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

func TestProveTurnsAwayBadFlags(t *testing.T) {
	withProvers(t, nil, nil)
	for _, args := range [][]string{{"-tries", "0"}, {"-tries=x"}, {"-frobnicate"}, {"-ai"}} {
		_, errOut, code := proveFile(t, sumToWhisker, args...)
		if code != 1 || !strings.HasPrefix(errOut, "error: ") {
			t.Errorf("%v: code %d:\n%s", args, code, errOut)
		}
	}
}

func TestProveSaysWhenLeanIsMissing(t *testing.T) {
	var errOut bytes.Buffer
	path := filepath.Join(t.TempDir(), "f"+dialect.Whisker.Ext)
	if err := os.WriteFile(path, []byte(sumToWhisker), 0o644); err != nil {
		t.Fatal(err)
	}
	code := runProve([]string{path, "-lean", filepath.Join(t.TempDir(), "no-lean-here")}, &bytes.Buffer{}, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "lean is not installed") {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}

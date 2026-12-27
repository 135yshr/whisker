package cli

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// absProof is an answer that the Lean of withProvers takes for abs.
const absProof = "### proof abs_ensures_1\nomega\n"

// withLean has check find lean on the PATH, or not, for one test.
func withLean(t *testing.T, found bool) {
	t.Helper()
	setEnv(t).lookLean = func() error {
		if found {
			return nil
		}
		return exec.ErrNotFound
	}
}

// proveBeside has prove write the proofs of the program at path to its proof
// file, the AI answering reply.
func proveBeside(t *testing.T, path, reply string) {
	t.Helper()
	withProvers(t, func(context.Context, string) (string, error) { return reply, nil }, leanTaking)
	var errOut bytes.Buffer
	if code := runProve(envOf(t), []string{path, "-o", proofFile(path)}, io.Discard, &errOut); code != 0 {
		t.Fatalf("prove -o: code %d:\n%s", code, errOut.String())
	}
}

// leanNotRun is a Lean that fails the test when it is run.
func leanNotRun(t *testing.T) leanprove.Lean {
	return func(context.Context, string, string) (leanprove.Run, error) {
		t.Error("Lean was run")
		return leanprove.Run{}, nil
	}
}

// [AC1] The proof file beside a file, with its base name, is checked by
// prove -check, and check fails when that does.
func TestCheckChecksTheProofFileBesideTheFile(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "abs.wsk")
	writeGuardFile(t, filepath.Dir(path), "abs.wsk", absWhisker)
	proveBeside(t, path, absProof)
	withLean(t, true)

	runs := 0
	withProvers(t, noAI(t), func(ctx context.Context, src, _ string) (leanprove.Run, error) {
		runs++
		return leanTaking(ctx, src, src)
	})
	out, errs, code := checkIn(t, path)
	if code != 0 || runs != 1 || !strings.Contains(out, "proved: abs") || !strings.Contains(out, "All checks passed") ||
		!strings.Contains(errs, "proved by "+filepath.Join(filepath.Dir(path), "abs.lean")+": abs_ensures_1\n") {
		t.Fatalf("code %d, Lean run %d times\nstdout:\n%s\nstderr:\n%s", code, runs, out, errs)
	}

	withProvers(t, noAI(t), func(context.Context, string, string) (leanprove.Run, error) {
		return leanprove.Run{Output: "Proof1.lean:1:1: error: unsolved goals\n", Status: 1}, nil
	})
	out, errs, code = checkIn(t, path)
	if code != 1 || !strings.Contains(errs, "error: Lean did not take the proofs of "+proofFile(path)+":\n") ||
		!strings.Contains(errs, "check refused this change") || strings.Contains(out, "All checks passed") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// [AC2] A file with no proof file is checked as before: Lean is neither
// looked for nor run.
func TestCheckWithNoProofFileLeavesLeanAlone(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "abs.wsk")
	writeGuardFile(t, filepath.Dir(path), "abs.wsk", absWhisker)
	withLean(t, false)
	withProvers(t, noAI(t), leanNotRun(t))
	out, errs, code := checkIn(t, path)
	if code != 0 || out != "proved: abs\nAll checks passed\n" || errs != "" {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// [AC4] A theorem the file states now that the proof file has no proof of, as
// of an ensures added, fails check, which names it.
func TestCheckNamesATheoremWithNoProof(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "abs.wsk")
	writeGuardFile(t, filepath.Dir(path), "abs.wsk", absWhisker)
	proveBeside(t, path, absProof)
	writeGuardFile(t, filepath.Dir(path), "abs.wsk", strings.Replace(absWhisker, "  ensures result >= 0\n", "  ensures result >= 0\n  ensures result > 0 - 1\n", 1))
	withLean(t, true)
	withProvers(t, noAI(t), leanNotRun(t))
	out, errs, code := checkIn(t, path)
	if code != 1 || !strings.Contains(errs, "error: "+proofFile(path)+" has no proof of abs_ensures_2\n") ||
		!strings.Contains(errs, "check refused this change") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// [AC5] With no lean on the PATH, a proof file fails check, which says Lean
// is needed; -no-lean skips the Lean proofs, and says so on stdout.
func TestCheckNeedsLeanForAProofFileUnlessNoLean(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "abs.wsk")
	writeGuardFile(t, filepath.Dir(path), "abs.wsk", absWhisker)
	proveBeside(t, path, absProof)
	withLean(t, false)
	withProvers(t, noAI(t), leanNotRun(t))

	out, errs, code := checkIn(t, path)
	if code != 1 || !strings.Contains(errs, "error: Lean is needed to check the proofs of "+proofFile(path)+", and lean was not found on the PATH: install Lean 4, or give -no-lean to skip the Lean proofs\n") ||
		!strings.Contains(errs, "check refused this change") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}

	out, errs, code = checkIn(t, "-no-lean", path)
	if code != 0 || !strings.Contains(out, "skipped: the Lean proofs of "+path+" in "+proofFile(path)+" (-no-lean)\n") ||
		!strings.Contains(out, "All checks passed") || errs != "" {
		t.Errorf("-no-lean: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// clampLib is a Go package with a function the theorem of clamp reads.
const clampLib = "package lib\n\nfunc Clamp(x, lo, hi int32) int32 {\n\tif x < lo {\n\t\treturn lo\n\t}\n\tif x > hi {\n\t\treturn hi\n\t}\n\treturn x\n}\n"

// clampWhisker has one theorem that reads Go, and one that does not.
const clampWhisker = "import go \"example.com/app/lib\"\n\nfn clamp(x Int) Int\n  requires x >= 0 && x < 1000\n  ensures result >= 10 && result <= 20\n{\n  lib.clamp(x, 10, 20)\n}\n\n" +
	"fn next(x Int) Int\n  requires x >= 0 && x < 1000\n  ensures result > x\n{\n  x + 1\n}\n"

// [AC3] After a commit that changes only the Go a theorem reads, check -since
// checks the proof file again, and names the theorem and the Go it reads that
// changed; a theorem that reads none of it is not named.
func TestCheckSinceNamesATheoremWhoseGoChanged(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": clampLib,
		"main.wsk":   clampWhisker,
	})
	path := filepath.Join(dir, "main.wsk")
	proveBeside(t, path, "### proof clamp_ensures_1\nomega\n### proof next_ensures_1\nomega\n")
	gitRun(t, dir, "add", "main.lean")
	gitRun(t, dir, "commit", "-q", "-m", "proofs")
	withLean(t, true)

	// Nothing changed since: nothing is named.
	var out, errs bytes.Buffer
	if code := checkLean(envOf(t), []string{path}, "HEAD", true, &out, &errs); code != 0 || strings.Contains(out.String(), " reads ") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
	}

	// The Go changes, and does the same.
	writeGuardFile(t, dir, "lib/lib.go", strings.Replace(clampLib, "x > hi", "hi < x", 1))
	runs := 0
	withProvers(t, noAI(t), func(ctx context.Context, src, _ string) (leanprove.Run, error) {
		runs++
		return leanTaking(ctx, src, src)
	})
	o, e, code := checkIn(t, "-since", "HEAD", path)
	lean := proofFile(path)
	if code != 0 || runs != 1 || !strings.Contains(o, lean+": clamp_ensures_1 reads Go lib.Clamp, which changed since HEAD\n") ||
		strings.Contains(o, "next_ensures_1") || !strings.Contains(e, "proved by "+lean+": clamp_ensures_1, next_ensures_1\n") {
		t.Fatalf("code %d, Lean run %d times\nstdout:\n%s\nstderr:\n%s", code, runs, o, e)
	}

	// A Whisker definition that changed is named too, by its name.
	writeGuardFile(t, dir, "main.wsk", strings.Replace(clampWhisker, "x + 1\n", "x + 2\n", 1))
	out.Reset()
	errs.Reset()
	if code := checkLean(envOf(t), []string{path}, "HEAD", true, &out, &errs); code != 0 ||
		!strings.Contains(out.String(), lean+": next_ensures_1 reads next, which changed since HEAD\n") ||
		!strings.Contains(out.String(), lean+": clamp_ensures_1 reads Go lib.Clamp, which changed since HEAD\n") ||
		strings.Contains(out.String(), "next_ensures_1 reads Go") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
	}
}

// The theorem of a property reads the file its test file tests, so a change to
// that file alone names it.
func TestCheckSinceNamesAPropertyWhoseFileUnderTestChanged(t *testing.T) {
	t.Parallel()
	dir := guardRepo(t, map[string]string{
		"clamp.wsk":       clampedWhisker,
		"clamp_test.wsk":  clampedTestWhisker,
		"clamp_test.lean": "-- the proofs, which are not read here\n",
	})
	path := filepath.Join(dir, "clamp_test.wsk")
	named := proofFile(path) + ": propClampInRange_holds reads clamp, which changed since HEAD\n"
	for _, changed := range []bool{false, true} {
		if changed {
			writeGuardFile(t, dir, "clamp.wsk", strings.Replace(clampedWhisker, "x > hi", "hi < x", 1))
		}
		var out, errs bytes.Buffer
		code := checkLean(envOf(t), []string{path}, "HEAD", true, &out, &errs)
		if code != 0 || strings.Contains(out.String(), named) != changed {
			t.Errorf("changed %v: code %d\nstdout:\n%s\nstderr:\n%s", changed, code, out.String(), errs.String())
		}
	}
}

// printableLib is a Go package whose function is a loop: export lean writes
// the loop as a definition of its own, lib.Printable.loop1.
const printableLib = "package lib\n\nfunc Printable(s string) bool {\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] < 0x21 || s[i] > 0x7e {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}\n"

// [AC3] A change to the loop of a Go function alone, which is in the
// definition of the loop and not in the function's, still names the theorem
// that reads the function.
func TestCheckSinceNamesATheoremWhoseGoLoopChanged(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": printableLib,
		"main.wsk":   "import go \"example.com/app/lib\"\n\nfn printable(s String) Bool\n  ensures result || !result\n{\n  lib.printable(s)\n}\n",
	})
	path := filepath.Join(dir, "main.wsk")
	proveBeside(t, path, "### proof printable_ensures_1\nsimp\n")
	gitRun(t, dir, "add", "main.lean")
	gitRun(t, dir, "commit", "-q", "-m", "proofs")

	writeGuardFile(t, dir, "lib/lib.go", strings.Replace(printableLib, "s[i] > 0x7e", "0x7e < s[i]", 1))
	var out, errs bytes.Buffer
	if code := checkLean(envOf(t), []string{path}, "HEAD", true, &out, &errs); code != 0 ||
		!strings.Contains(out.String(), proofFile(path)+": printable_ensures_1 reads Go lib.Printable, which changed since HEAD\n") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
	}
}

// leanReads follows the definitions a statement names through the ones they
// name, and a name with a field after it names its definition.
func TestLeanReadsFollowsTheDefinitionsNamed(t *testing.T) {
	t.Parallel()
	src := "def lib.Twice (x : Int32) : Int32 := x * 2\n\ndef lib.Clamp (x : Int32) : Int32 :=\n  lib.Twice x\n\ndef clamp (x : Int) : Int :=\n  (lib.Clamp (Int32.ofInt x)).toInt\n\ndef «end» (x : Int) : Int := x\n\ndef other (x : Int) : Int := «end» x\n"
	bodies := defBodies(src)
	if len(bodies) != 5 || bodies["lib.Clamp"] != "def lib.Clamp (x : Int32) : Int32 :=\n  lib.Twice x" {
		t.Fatalf("bodies: %q", bodies)
	}
	for statement, want := range map[string][]string{
		"theorem clamp_ensures_1 (x : Int) : clamp x >= 10 := by sorry": {"clamp", "lib.Clamp", "lib.Twice"},
		"theorem t (x : Int) : other x == x := by sorry":                {"other", "«end»"},
		"theorem u (x : Int32) : lib.Clamp.foo x := by sorry":           {"lib.Clamp", "lib.Twice"},
	} {
		read := leanReads(statement, bodies)
		if len(read) != len(want) {
			t.Errorf("%s: read %v", statement, read)
		}
		for _, w := range want {
			if !read[w] {
				t.Errorf("%s: %s not read: %v", statement, w, read)
			}
		}
	}
}

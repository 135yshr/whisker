package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// goGuardRepo is a repository with a module whose Go a theorem reads, the
// first version committed: Double is pure and reaches no other package.
func goGuardRepo(t *testing.T) string {
	t.Helper()
	return guardRepo(t, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return n * 2 }\n",
		"main.wsk":     "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n",
	})
}

// commitGo writes the Go file and commits it.
func commitGo(t *testing.T, dir, src string) {
	t.Helper()
	writeGuardFile(t, dir, "calc/calc.go", src)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "change the Go")
}

// A commit that makes a Go function a theorem reads impure is reported, with
// why, though no .wsk file changed: the file is compared because its module's
// Go did.
func TestGuardReportsAGoFunctionThatIsNoLongerPure(t *testing.T) {
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nvar calls int\n\n// Double is twice n, and counts its calls.\nfunc Double(n int) int {\n\tcalls++\n\treturn n * 2\n}\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	for _, w := range []string{
		"main.wsk: Go calc.Double, which the proofs read, was pure at HEAD~1 and is not now: ",
		"main.wsk: compared because the Go of its module changed since HEAD~1 (calc/calc.go)",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
		}
	}
	if code != 1 || !strings.Contains(errs, "loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	// Named, the file is compared the same way.
	if out, errs, code := guardIn(t, dir, "-since", "HEAD~1", "main.wsk"); code != 1 || !strings.Contains(out, "was pure at HEAD~1 and is not now") {
		t.Errorf("named: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A commit after which a Go function a theorem reads depends on a Go package
// it did not is reported as an import go added would be.
func TestGuardReportsAGoFunctionThatDependsOnANewPackage(t *testing.T) {
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nimport \"strings\"\n\n// Double is twice n.\nfunc Double(n int) int { return n*2 + strings.Count(\"\", \"x\") }\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	want := "main.wsk: Go calc.Double, which the proofs read, depends on the Go package \"strings\" now, and did not at HEAD~1 (as a Go import added)"
	if code != 1 || !strings.Contains(out, want) {
		t.Errorf("missing %q; code %d\nstdout:\n%s\nstderr:\n%s", want, code, out, errs)
	}
}

// A change of the Go that keeps it pure, and reaching no other package, is
// left to verify: guard passes.
func TestGuardPassesAGoChangeThatKeepsItPure(t *testing.T) {
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return n + n }\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") || strings.Contains(out, "is not now") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A commit that changes only a .go file a theorem reads makes check -since
// prove the theorem again, against the Go as it is: here it no longer holds.
func TestCheckSinceProvesATheoremAgainWhenOnlyItsGoChanged(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	dir := goGuardRepo(t)
	main := filepath.Join(dir, "main.wsk")
	if out, errs, code := checkIn(t, "-since", "HEAD", main); code != 0 || !strings.Contains(out, "proved: twice") {
		t.Fatalf("before: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	commitGo(t, dir, "package calc\n\n// Double is three times n.\nfunc Double(n int) int { return n * 3 }\n")
	out, errs, code := checkIn(t, "-since", "HEAD~1", main)
	for _, w := range []string{"counterexample: twice", "  confirmed by a run: "} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
		}
	}
	if code != 1 || strings.Contains(out, "proved: twice") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

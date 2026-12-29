package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const loopGo = "package loop\n\nfunc Sum(n int) int {\n\ttotal, i := 0, 1\nagain:\n\tif i <= n {\n\t\ttotal, i = total+i, i+1\n\t\tgoto again\n\t}\n\treturn total\n}\n"

// pureGoApp is goApp with a package that has a loop beside password.
func pureGoApp(t *testing.T, mainWsk string) string {
	t.Helper()
	path := goApp(t, mainWsk)
	writeGuardFile(t, filepath.Dir(path), "loop/loop.go", loopGo)
	return path
}

// snapshot is every file under dir, by path, with its contents.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		snap[p] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

const pureCallsReadGo = "import go \"example.com/app/password\"\n\nfn twice(n Int) Int {\n  password.double(n)\n}\n\nprint(twice(21))\n"

const pureCallsReadGoWithContract = "import go \"example.com/app/password\"\n\nfn twice(n Int) Int\n  requires n > -1000000 && n < 1000000\n  ensures result == n * 2\n{\n  password.double(n)\n}\n"

// unchanged says nothing under dir was written, added or removed.
func unchanged(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	after := snapshot(t, dir)
	if len(after) != len(before) {
		t.Errorf("files changed:\nbefore %v\nafter  %v", before, after)
	}
	for name, text := range before {
		if after[name] != text {
			t.Errorf("%s changed", name)
		}
	}
}

// A pure fn that calls a Go function that is read completely passes check, and
// nothing in the user's module is written.
func TestCheckPassesAPureFnCallingAReadGoFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, pureCallsReadGo)
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	unchanged(t, filepath.Dir(path), before)
}

// A pipe into the Go function is the same call, and passes check too.
func TestCheckPassesAPureFnPipingIntoAReadGoFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"example.com/app/password\"\n\nfn twice(n Int) Int {\n  n |> password.double\n}\n\nprint(twice(21))\n")
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// With a theorem about it, verify expands the Go function into what it does,
// proves the theorem, and says which Go functions the proof read. Nothing in
// the module is written.
func TestVerifyProvesATheoremAboutAReadGoFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, pureCallsReadGoWithContract)
	before := snapshot(t, filepath.Dir(path))
	var out, errs strings.Builder
	if code := runVerify(envOf(t), []string{path}, &out, &errs); code != 0 {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
	}
	if want := "proved: twice\n  reads Go: password.Double (password/password.go:3)\n"; out.String() != want {
		t.Errorf("stdout:\n%s\nwant:\n%s", out.String(), want)
	}
	unchanged(t, filepath.Dir(path), before)
}

// A Go type written as a call is a conversion, not a Go function that was read:
// verify still skips it, with the reason it always gave.
func TestVerifySkipsAGoConversionWithoutCallingItRead(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"time\"\n\nfn nanos(n Int) Int\n  requires n >= -1000 && n <= 1000\n  ensures result == n * 2\n{\n  time.Duration(n) * 2\n}\n")
	var out, errs strings.Builder
	if code := runVerify(envOf(t), []string{path}, &out, &errs); code != 0 {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
	}
	if strings.Contains(out.String(), "read as pure") || !strings.Contains(out.String(), "skipped: nanos (a call of time.Duration is not supported)") {
		t.Errorf("stdout:\n%s", out.String())
	}
}

// A pure fn that calls a Go function with a loop the reader does not read is
// tried: check passes, and says it is not proved, with the Go file, the line
// and the reason.
func TestCheckTriesAPureFnCallingAGoFunctionWithALoop(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"example.com/app/loop\"\n\nfn total(n Int) Int\n  requires n <= 1000\n  ensures result >= 0\n{\n  loop.sum(n)\n}\n")
	out, errs, code := checkIn(t, path)
	for _, want := range []string{
		"not proved: total (it calls loop.sum, Go that is not read: loop/loop.go:5: a label on anything but a loop or a switch is not read",
		"\n  tried: ",
		"\nAll checks passed, but 1 contract is not proved: it was only tried on generated inputs (named above)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 0 || strings.Contains(out, "\nproved: ") || strings.HasPrefix(out, "proved: ") || t.Failed() {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// An effect fn may call either.
func TestCheckPassesAnEffectFnCallingAnyGoFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"example.com/app/password\"\nimport go \"example.com/app/loop\"\n\neffect fn a(n Int) Int { password.double(n) }\neffect fn b(n Int) Int { loop.sum(n) }\n")
	out, errs, code := checkIn(t, path)
	if code != 0 {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// The standard library is not read.
func TestCheckRefusesAPureFnCallingTheStandardLibrary(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"strconv\"\n\nfn up(n Int) String\n  ensures len(result) >= 0\n{\n  strconv.itoa(n)\n}\n")
	out, errs, code := checkIn(t, path)
	if code != 1 || strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	if !strings.Contains(errs, "function up is pure, so it cannot call strconv.itoa, which has side effects; declare it as effect fn") {
		t.Errorf("stderr:\n%s", errs)
	}
}

// A pipe into a Go function that takes two arguments is the call with one,
// and check refuses it as it refuses that call: the build would otherwise
// call the function with one argument when the program runs.
func TestCheckRefusesAPipeIntoAGoFunctionThatTakesTwo(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"example.com/app/pair\"\n\nfn f(n Int) Int {\n  n |> pair.add\n}\n\nprint(f(21))\n")
	writeGuardFile(t, filepath.Dir(path), "pair/pair.go", "package pair\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n")
	out, errs, code := checkIn(t, path)
	if code == 0 || !strings.Contains(errs, "pair.add expects 2 arguments but got 1") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

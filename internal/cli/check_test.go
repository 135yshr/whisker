package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// checkIn runs check on args with the dialect set, answering the output and the
// exit status.
func checkIn(t *testing.T, args ...string) (out, errs string, code int) {
	t.Helper()
	var o, e bytes.Buffer
	code = runCheck(envOf(t), args, &o, &e)
	return o.String(), e.String(), code
}

// A pure function that calls a value of no known type: refused under -strict.
const checkUnknownWhisker = "fn f(g Dynamic, x Int) Int\n  ensures result >= 0\n{\n  _ := g(x)\n  if x < 0 { 0 } else { x }\n}\n"

// A builtin that calls the function it is given passes it values, and a
// function with effects among them does not fit a pure parameter (#266).
func TestCheckRefusesAnEffectPassedByACallbackBuiltin(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "f.wsk")
	src := "effect fn loud(n Int) Int {\n  print(\"side effect\")\n  n\n}\n\nfn take(g fn(Int) Int) Int { g(7) }\n\nfn viaUser() List[Int] { map([loud], take) }\n\nprint(viaUser())\n"
	writeGuardFile(t, filepath.Dir(path), "f.wsk", src)
	out, errs, code := checkIn(t, path)
	if code != 1 || !strings.Contains(errs, "Argument 1 of take, which map calls: expected fn(Int) Int but got effect fn(Int) Int") || !strings.Contains(errs, "check refused") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckPassesAProvableContract(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "f.wsk")
	writeGuardFile(t, filepath.Dir(path), "f.wsk", absWhisker)
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "proved: abs") || !strings.Contains(out, "All checks passed") || errs != "" {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckRefusesAStrictFailure(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "f.wsk")
	writeGuardFile(t, filepath.Dir(path), "f.wsk", checkUnknownWhisker)
	out, errs, code := checkIn(t, path)
	if code != 1 || !strings.Contains(errs, "cannot call g, whose type is not known") || !strings.Contains(errs, "check refused") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckRefusesASkippedFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "f.wsk")
	writeGuardFile(t, filepath.Dir(path), "f.wsk", skipWhisker)
	out, errs, code := checkIn(t, path)
	if code != 1 || !strings.Contains(out, "skipped: f (") || !strings.Contains(errs, "check refused") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// Without -since, guard does not run: the clause removed here is not seen.
func TestCheckWithoutSinceDoesNotGuard(t *testing.T) {
	t.Parallel()
	needZ3(t)
	old := "fn abs(x Int) Int\n  requires x > 0 - 9223372036854775807\n  requires x < 100\n  ensures result >= 0\n{\n  if x < 0 { 0 - x } else { x }\n}\n"
	dir := guardRepo(t, map[string]string{"a.wsk": old})
	writeGuardFile(t, dir, "a.wsk", absWhisker)
	out, errs, code := checkIn(t, filepath.Join(dir, "a.wsk"))
	if code != 0 || strings.Contains(out, "removed or changed") || errs != "" {
		t.Errorf("without -since the change is only verified; code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckSinceRefusesADeletedClause(t *testing.T) {
	t.Parallel()
	needZ3(t)
	// The old version has a second, redundant requires; the new one drops it and
	// still verifies, so only guard can refuse it.
	old := "fn abs(x Int) Int\n  requires x > 0 - 9223372036854775807\n  requires x < 100\n  ensures result >= 0\n{\n  if x < 0 { 0 - x } else { x }\n}\n"
	dir := guardRepo(t, map[string]string{"a.wsk": old})
	writeGuardFile(t, dir, "a.wsk", absWhisker)
	out, errs, code := checkIn(t, "-since", "HEAD", filepath.Join(dir, "a.wsk"))
	if code != 1 || !strings.Contains(out, "proved: abs") || !strings.Contains(out, "requires removed or changed: x < 100") || !strings.Contains(errs, "check refused") {
		t.Errorf("verify passes and guard refuses; code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckSinceAcceptsTheEqualsForm(t *testing.T) {
	t.Parallel()
	needZ3(t)
	dir := guardRepo(t, map[string]string{"a.wsk": absWhisker})
	out, errs, code := checkIn(t, "-since=HEAD", filepath.Join(dir, "a.wsk"))
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD") || !strings.Contains(out, "All checks passed") || errs != "" {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckUnknownFlagIsAnError(t *testing.T) {
	t.Parallel()
	out, errs, code := checkIn(t, "-bogus")
	if code != 1 || !strings.Contains(errs, "error:") || !strings.Contains(errs, "-bogus") || out != "" {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckBadTimeoutRunsNothing(t *testing.T) {
	t.Parallel()
	_, errs, code := checkIn(t, "-timeout", "soon")
	if code != 1 || !strings.Contains(errs, "-timeout") {
		t.Errorf("code %d\nstderr:\n%s", code, errs)
	}
}

func TestCheckHelpIsWhiskersOwn(t *testing.T) {
	t.Parallel()
	got := helpText(t, "check")
	for _, word := range []string{"beg", "vow", "pounce", "meow", "Meow", "nab"} {
		if strings.Contains(got, word) {
			t.Errorf("whisker help check mentions %q:\n%s", word, got)
		}
	}
	if !strings.Contains(got, "whisker check -since") || !strings.Contains(got, "z3") {
		t.Errorf("whisker help check:\n%s", got)
	}
}

// With no files, check reads ./... too, so the subdirectory's contract is refused.
func TestCheckWithoutArgumentsReadsSubdirectories(t *testing.T) {
	// Not parallel: runs in dir as the working directory, which is the whole process's.
	needZ3(t)
	dir := defaultScopeTree(t)
	inWorkingDir(t, dir, func() {
		var out, errs bytes.Buffer
		code := runCheck(envOf(t), nil, &out, &errs)
		if code != 1 || !strings.Contains(out.String(), "counterexample: broken") || !strings.Contains(errs.String(), "check refused") {
			t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
		}
	})
}

// With no files and .wsk files only in a subdirectory, check reads them: an
// empty current directory is not "no files".
func TestCheckWithoutArgumentsFindsFilesOnlyInASubdirectory(t *testing.T) {
	// Not parallel: runs in dir as the working directory, which is the whole process's.
	needZ3(t)
	dir := t.TempDir()
	writeGuardFile(t, dir, "sub/b.wsk", "fn broken(x Int) Int\n  ensures result >= 0\n{\n  if x < 0 { 0 - x } else { x }\n}\n")
	inWorkingDir(t, dir, func() {
		var out, errs bytes.Buffer
		code := runCheck(envOf(t), nil, &out, &errs)
		if code != 1 || !strings.Contains(out.String(), "counterexample: broken") || strings.Contains(errs.String(), "No .wsk files found") {
			t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
		}
	})
}

// With no .wsk file under the directory, check refuses, and says so once, even
// with -since, which runs guard as well.
func TestCheckWithNoFilesRefusesOnce(t *testing.T) {
	t.Parallel()
	dir := guardRepo(t, map[string]string{"README.md": "no whisker here\n"})
	out, errs, code := checkIn(t, "-since", "HEAD", dir+"/...")
	if code != 1 || out != "" || strings.Count(errs, "No .wsk files found") != 1 || !strings.Contains(errs, "check refused") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// With -allow-empty, no files is a pass with a note on stdout.
func TestCheckAllowEmptyPassesWithNoFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	out, errs, code := checkIn(t, "-allow-empty", dir+"/...")
	if code != 0 || !strings.Contains(out, "No .wsk files found; nothing to check") || errs != "" {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// -allow-empty changes nothing when there are files: the checks run as before.
func TestCheckAllowEmptyWithFilesRunsTheChecks(t *testing.T) {
	t.Parallel()
	needZ3(t)
	path := filepath.Join(t.TempDir(), "f.wsk")
	writeGuardFile(t, filepath.Dir(path), "f.wsk", absWhisker)
	out, errs, code := checkIn(t, "-allow-empty", path)
	if code != 0 || !strings.Contains(out, "proved: abs") || !strings.Contains(out, "All checks passed") || strings.Contains(out, "nothing to check") || errs != "" {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

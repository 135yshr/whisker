package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The tests run this package's binary as whisker too: FAKE says what the fake
// whisker does, so that no shell script is needed.
func TestMain(m *testing.M) {
	mode := os.Getenv("FAKE")
	if mode == "" {
		if len(os.Args) == 2 && os.Args[1] == "burn" {
			return
		}
		os.Exit(m.Run())
	}
	os.Exit(fakeWhisker(mode))
}

func fakeWhisker(mode string) int {
	verdict := "proved: f"
	status := 0
	switch mode {
	case "broken":
		verdict, status = "counterexample: f (x = 5)\n  breaks: ensures result > 0", 1
	case "flaky":
		// Every other run answers unknown.
		mark := os.Getenv("FAKE_MARK")
		if _, err := os.Stat(mark); err == nil {
			_ = os.Remove(mark)
			verdict, status = "unknown: f (the solver did not answer)", 1
		} else {
			_ = os.WriteFile(mark, nil, 0o600)
		}
	}
	fmt.Println(verdict)
	return status
}

// repo makes a folder that looks like the root of the repository and goes
// there, and answers this binary, to be run as whisker.
func repo(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "examples", "a.wsk"), "")
	write(t, filepath.Join(dir, "testdata", "verifywatch", "b.wsk"), "")
	write(t, filepath.Join(dir, "testdata", "verifywatch", "b.lean"), "")
	t.Chdir(dir)
	return self
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVerdicts(t *testing.T) {
	self := repo(t)
	ask := func(mode string, more ...string) (string, error) {
		t.Setenv("FAKE", mode)
		var out strings.Builder
		err := run(append([]string{"verdicts", "-whisker", self, "-load", "1"}, more...), &out)
		return out.String(), err
	}

	if out, err := ask("good", "-update"); err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if out, err := ask("good"); err != nil || !strings.Contains(out, "0 changed, 0 unsteady, 0 new") {
		t.Fatalf("the same answers: %v\n%s", err, out)
	}
	out, err := ask("broken")
	if !errors.Is(err, errChanged) || !strings.Contains(out, "CHANGED verify examples/a.wsk\n  - exit 0\n  - proved: f\n  + exit 1\n  + counterexample: f\n") {
		t.Fatalf("a changed verdict: %v\n%s", err, out)
	}
	if !strings.Contains(out, "CHANGED prove testdata/verifywatch/b.wsk") {
		t.Fatalf("prove is not asked:\n%s", out)
	}

	t.Setenv("FAKE_MARK", filepath.Join(t.TempDir(), "mark"))
	out, err = ask("flaky")
	if !errors.Is(err, errChanged) || !strings.Contains(out, "UNSTEADY") {
		t.Fatalf("an unsteady verdict: %v\n%s", err, out)
	}

	write(t, "examples/new.wsk", "")
	if out, err = ask("good"); !errors.Is(err, errChanged) || !strings.Contains(out, "NEW verify examples/new.wsk") {
		t.Fatalf("a new case with a verdict: %v\n%s", err, out)
	}
	if err = os.Remove("examples/new.wsk"); err != nil {
		t.Fatal(err)
	}

	if err = os.Remove("examples/a.wsk"); err != nil {
		t.Fatal(err)
	}
	out, err = ask("good")
	if !errors.Is(err, errChanged) || !strings.Contains(out, "GONE verify examples/a.wsk") {
		t.Fatalf("a case that is gone: %v\n%s", err, out)
	}
}

func TestTiming(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	self := repo(t)
	t.Setenv("FAKE", "good")
	slow := filepath.Join(t.TempDir(), "slow")
	write(t, slow, "#!/bin/sh\nsleep 1\necho 'proved: f'\n")
	if err := os.Chmod(slow, 0o755); err != nil {
		t.Fatal(err)
	}
	ask := func(whisker string) (string, error) {
		var out strings.Builder
		err := run([]string{"time", "-whisker", whisker, "-ref", self, "-reps", "2"}, &out)
		return out.String(), err
	}
	if out, err := ask(self); err != nil {
		t.Fatalf("the same speed: %v\n%s", err, out)
	}
	out, err := ask(slow)
	if !errors.Is(err, errChanged) || !strings.Contains(out, "SLOWER verify examples/a.wsk") || !strings.Contains(out, "SLOWER in total") {
		t.Fatalf("a slower whisker: %v\n%s", err, out)
	}
}

func TestTestTimes(t *testing.T) {
	dir := t.TempDir()
	report, baseline := filepath.Join(dir, "report.json"), filepath.Join(dir, "tests.txt")
	event := func(name, seconds string) string {
		return `{"Action":"pass","Package":"p","Test":"` + name + `","Elapsed":` + seconds + "}\n"
	}
	// ask times the tests, each taking what alone says.
	ask := func(alone map[string]string, c testTimes) (string, error) {
		var out strings.Builder
		c.out, c.baseline = &out, baseline
		c.measure = func(name string) ([]byte, error) {
			seconds, ok := alone[name]
			if !ok {
				return nil, nil
			}
			test := strings.TrimPrefix(name, "p.")
			// The test's own time leaves its parallel subtests out, so the
			// package's is the one that counts.
			whole := `{"Action":"pass","Package":"p","Elapsed":` + seconds + "}\n"
			return []byte("not an event\n" + event(test+"/part", "900") + event(test, "0") + whole), nil
		}
		err := c.run()
		return out.String(), err
	}
	write(t, report, event("TestSlow", "0")+event("TestSlow/a", "15")+event("TestSlow/b", "0")+event("TestSlow/b/c", "15")+event("TestQuick", "1"))
	if out, err := ask(map[string]string{"p.TestSlow": "60"}, testTimes{report: report, update: true}); err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if out, err := ask(map[string]string{"p.TestSlow": "110"}, testTimes{}); err != nil {
		t.Fatalf("within the noise: %v\n%s", err, out)
	}
	out, err := ask(map[string]string{"p.TestSlow": "130"}, testTimes{})
	if !errors.Is(err, errChanged) || !strings.Contains(out, "SLOWER p.TestSlow: 130s, was 60s") {
		t.Fatalf("a slower test: %v\n%s", err, out)
	}
	// An update keeps a test the report does not have, and writes nothing when
	// one does not run: a line is taken out by hand.
	write(t, report, event("TestOther", "30"))
	both := map[string]string{"p.TestSlow": "61", "p.TestOther": "30"}
	if out, err = ask(both, testTimes{report: report, update: true}); err != nil || !strings.Contains(out, "took p.TestSlow 61") {
		t.Fatalf("update from a report without it: %v\n%s", err, out)
	}
	if out, err = ask(map[string]string{"p.TestOther": "30"}, testTimes{report: report, update: true}); !errors.Is(err, errChanged) {
		t.Fatalf("update with a test that did not run: %v\n%s", err, out)
	}
	out, err = ask(nil, testTimes{})
	if !errors.Is(err, errChanged) || !strings.Contains(out, "GONE p.TestSlow") {
		t.Fatalf("a test that did not run: %v\n%s", err, out)
	}
}

// An answer that was cut off is not written to the baseline.
func TestCutOff(t *testing.T) {
	interrupted := []string{"exit 1", "proved: f", "error: whether an input reaches each branch of f is not known: z3 was ended, so nothing was decided"}
	if !cutOff(interrupted) {
		t.Errorf("cutOff(%q) = false", interrupted)
	}
	for want, verdict := range map[bool][]string{
		true:  {"exit 1", "undecided: f (z3 was ended before it had answered)"},
		false: {"exit 1", "unknown: g (it relies on the contract of f, which is undecided)"},
	} {
		if got := cutOff(verdict); got != want {
			t.Errorf("cutOff(%q) = %v", verdict, got)
		}
	}
}

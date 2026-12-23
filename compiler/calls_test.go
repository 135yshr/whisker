package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// The program of BuildCalls is built once and calls the functions asked for
// on the inputs it is given, as many times as asked: what each returned, an
// input its own requires refuses, a defect, and, past a call that ends the
// program for want of stack or does not end in time, the calls after it, made
// by the program started again. Its top level does not run.
func TestBuildCallsCallsEachFunctionOnTheInputsGiven(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := "fn half(x Int, y Int) Int\n  requires x >= 0\n{\n  x / y\n}\n\n" +
		"fn deep(n Int) Int {\n  if n <= 0 { 0 } else { 1 + deep(n - 1) }\n}\n\n" +
		"fn loop(n Int) Int {\n  if n <= 0 { 0 } else { loop(n - 1) }\n}\n\n" +
		"fn shout(s String, n List[(Int, Bool)]) (String, Int) {\n  (s + \"!\", len(n))\n}\n\n" +
		"fn moved(d Dict[Int]) Dict[Int] {\n  put(remove(d, \"a\"), \"b\", d[\"a\"])\n}\n\n" +
		"fn code(c Rune) Int {\n  0\n}\n\n" +
		"print(\"the top level ran\")\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "a.wsk")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	calls, err := whiskerCompiler().BuildCalls(path, []byte(src), []string{"half", "deep", "loop", "shout", "moved", "code"})
	if err != nil {
		t.Fatal(err)
	}
	defer calls.Close()
	// Long enough for the stack of deep to run out first on a machine the
	// tests running in parallel keep busy, and for loop not to end in.
	calls.Timeout = 5 * time.Second
	if !strings.Contains(calls.NotServed["code"], "rune") || calls.NotServed["half"] != "" || calls.NotServed["moved"] != "" {
		t.Errorf("not served: %v", calls.NotServed)
	}

	got, err := calls.Run("half", [][]string{{"7", "2"}, {"-1", "2"}, {"1", "0"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []compiler.CallOutcome{
		{Status: rttesting.CallOK, Value: "3"},
		{Status: rttesting.CallRefused},
		{Status: rttesting.CallDefect, Kind: "divByZero", Message: "error: Division by zero"},
	}
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Errorf("half call %d: %+v, want %+v", i+1, got, w)
		}
	}

	got, err = calls.Run("deep", [][]string{{"3"}, {"9223372036854775807"}, {"5"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Value != "3" || got[1].Status != compiler.CallStopped || !strings.Contains(got[1].Message, "stack") || got[2].Value != "5" {
		t.Errorf("deep: %+v", got)
	}
	// A call of itself last is a loop in Go, which on the largest Int does
	// not end in time.
	got, err = calls.Run("loop", [][]string{{"9223372036854775807"}, {"2"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Status != compiler.CallTimedOut || got[1].Value != "0" {
		t.Errorf("loop: %+v", got)
	}

	got, err = calls.Run("shout", [][]string{{`"a\xff"`, "[(1,true),(2,false)]"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Value != `("a\xff!",2)` {
		t.Errorf("shout: %+v", got)
	}
	got, err = calls.Run("moved", [][]string{{`%{"a":1,"c":3}`}, {`%{}`}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Value != `%{"b":1,"c":3}` || got[1].Status != rttesting.CallDefect || got[1].Kind != "index" {
		t.Errorf("moved: %+v", got)
	}
	if _, err := calls.Run("code", [][]string{{"97"}}); err == nil {
		t.Error("code was called")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the program left files beside the source: %v", entries)
	}
}

// An answer longer than a line is read to is no outcome of the call, but a
// program that answered what cannot be read: an error, never a call that
// stopped.
func TestBuildCallsTurnsAnAnswerTooLongToReadIntoAnError(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	src := "fn grow(s String, n Int) String {\n  if n <= 0 { s } else { grow(s + s, n - 1) }\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	calls, err := whiskerCompiler().BuildCalls(path, []byte(src), []string{"grow"})
	if err != nil {
		t.Fatal(err)
	}
	defer calls.Close()
	// 2 to the 25th bytes is past the 16 MiB a line is read to.
	got, err := calls.Run("grow", [][]string{{`"x"`, "3"}, {`"x"`, "25"}})
	if err == nil || !strings.Contains(err.Error(), "the program that calls grow answered what cannot be read") {
		t.Errorf("err %v, outcomes %+v", err, got)
	}
}

// The program is built from the bytes it is given, the ones the model was
// written from, not from the file as it is by then.
func TestBuildCallsBuildsTheBytesGiven(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte("fn one() Int {\n  1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls, err := whiskerCompiler().BuildCalls(path, []byte("fn one() Int {\n  2\n}\n"), []string{"one"})
	if err != nil {
		t.Fatal(err)
	}
	defer calls.Close()
	got, err := calls.Run("one", [][]string{{}})
	if err != nil || len(got) != 1 || got[0].Value != "2" {
		t.Errorf("err %v, outcomes %+v", err, got)
	}
}

// An answer too long to read is reported as soon as it is read, though a
// call after it does not end: not as a call that did not end in time.
func TestBuildCallsReportsAnAnswerTooLongBeforeACallThatHangs(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	src := "fn grow(s String, n Int) String {\n  if n <= 0 { s } else { grow(s + s, n - 1) }\n}\n\n" +
		"fn spin(n Int) String {\n  if n <= 0 { \"\" } else { spin(n - 1) }\n}\n\n" +
		"fn answer(n Int) String {\n  if n > 100 { spin(n) } else { grow(\"x\", n) }\n}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	calls, err := whiskerCompiler().BuildCalls(path, []byte(src), []string{"answer"})
	if err != nil {
		t.Fatal(err)
	}
	defer calls.Close()
	// Far longer than the first call takes, even on a machine the tests
	// running in parallel keep busy, so that an error that waited for the
	// second call is told from one that did not.
	calls.Timeout = 20 * time.Second
	// The first call answers 2 to the 25th bytes; the second, on the largest
	// Int, does not end.
	start := time.Now()
	got, err := calls.Run("answer", [][]string{{"25"}, {"9223372036854775807"}})
	if err == nil || !strings.Contains(err.Error(), "the program that calls answer answered what cannot be read") {
		t.Errorf("err %v, outcomes %+v", err, got)
	}
	if took := time.Since(start); took >= calls.Timeout {
		t.Errorf("the error waited for the call after it: %s", took)
	}
}

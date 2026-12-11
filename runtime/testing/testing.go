package rttesting

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
)

// assertionFailure ends the test (or the program) with the failure of an
// assertion: it panics, and Run, Example and the property runner are where it
// is met.
func assertionFailure(msg string) rt.Value {
	return rt.AssertionFailed(msg)
}

// panicSaid is a panic that ended a test, in the program's voice. A broken
// contract is a defect and fails the test as one — with its report, whose values
// sit on lines of their own under the test's — and the run goes on to the next
// test, as it does for any other failure.
func panicSaid(r any) string {
	if v, ok := rt.AsViolation(r); ok {
		return strings.ReplaceAll(v.Report(), "\n", "\n    ")
	}
	return rt.SayPanic(r)
}

type testResult struct {
	name    string
	passed  bool
	skipped bool // could not be run: neither passed nor failed
	msg     string
}

var (
	output  io.Writer = os.Stdout
	results []testResult
	exitFn  = func(code int) { os.Exit(code) }
)

// Reset clears accumulated test results and reconfigures output/exit.
func Reset(w io.Writer, exit func(int)) {
	results = nil
	if w != nil {
		output = w
	} else {
		output = os.Stdout
	}
	if exit != nil {
		exitFn = exit
	} else {
		exitFn = func(code int) { os.Exit(code) }
	}
}

// Assert asserts that a condition is truthy. On failure it panics with an
// AssertionFailure, which Run/Example meet. Returns NewUnit on success.
func Assert(args ...rt.Value) rt.Value {
	if len(args) < 1 {
		return rt.Defect("%s", "Hiss! assert expects at least 1 argument, nya~")
	}
	if !rt.Cond(args[0]) {
		msg := "assertion failed: expected true"
		if len(args) >= 2 {
			msg = args[1].String()
		}
		return assertionFailure(msg)
	}
	return rt.NewUnit()
}

// AssertEq asserts that two values are equal (by String representation).
func AssertEq(args ...rt.Value) rt.Value {
	if len(args) < 2 {
		return rt.Defect("%s", "Hiss! assertEq expects at least 2 arguments, nya~")
	}
	actual := args[0]
	expected := args[1]
	if actual.String() != expected.String() {
		msg := fmt.Sprintf("expected %s, got %s", expected.String(), actual.String())
		if len(args) >= 3 {
			msg = fmt.Sprintf("%s: expected %s, got %s", args[2].String(), expected.String(), actual.String())
		}
		return assertionFailure(msg)
	}
	return rt.NewUnit()
}

// AssertViolates asserts that calling fn breaks a contract, and answers with the report
// of the break: a value whose kind, function, clause, values and position can be
// read. Whisker spells it assert_violates.
//
// It is the one place a defect is looked at rather than ended on. A contract
// violation is not an error, so nothing in a program can catch one, and a test
// of a contract needs to see it happen; this sees it, once, and hands it back.
//
// Like the other assertions it fails with an AssertionFailure, which ends the test
// that called it: when fn returns, so the contract held; and when fn fails with
// an error, since an error is not what was being asked for.
func AssertViolates(fn rt.Value) (result rt.Value) {
	name := "assertViolates"
	f, ok := fn.(*rt.Func)
	if !ok {
		return assertionFailure(fmt.Sprintf("Hiss! %s expects a function, got %s, nya~", name, fn.Type()))
	}
	// A violation is raised from inside the function that broke its contract,
	// which leaves the program pointing there. Taken here, it goes back to
	// where assertViolates was called, so what fails next is reported where it happens.
	here := rt.Where()
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		// A defect is not a broken contract: it ends the program as it would
		// anywhere else.
		if v, ok := rt.AsViolation(r); ok && v.Kind != rt.KindDefect {
			rt.Here(here)
			result = v.Value()
			return
		}
		panic(r)
	}()
	ret := f.Call()
	if fb, ok := rt.AsFailure(ret); ok {
		rt.Here(here)
		return notAViolation(name, fb.Msg())
	}
	return assertionFailure(fmt.Sprintf("Hiss! %s expected the function to break a contract, but it ran to the end, nya~", name))
}

// notAViolation is AssertViolates's failure for a function that failed with an error,
// which is a different thing from breaking a contract and is said to be.
func notAViolation(name, msg string) rt.Value {
	return assertionFailure(fmt.Sprintf("Hiss! %s expected the function to break a contract, but it failed with an error: %s, nya~", name, bare(msg)))
}

// bare is an error's message without the opener and the closer it was said
// with, so that it can sit inside a message that has its own: the framing is
// said once, in the program's voice, and what the error reported is left to
// read as the sentence's own end. What the error says is kept as it is.
func bare(msg string) string {
	msg = strings.TrimPrefix(msg, "Hiss! ")
	for _, closer := range []string{", nya~", " nya~"} {
		if trimmed, ok := strings.CutSuffix(msg, closer); ok {
			return trimmed
		}
	}
	return msg
}

// AssertNot asserts that a condition is falsy.
func AssertNot(args ...rt.Value) rt.Value {
	if len(args) < 1 {
		return rt.Defect("%s", "Hiss! assertNot expects at least 1 argument, nya~")
	}
	if rt.Cond(args[0]) {
		msg := "assertion failed: expected false"
		if len(args) >= 2 {
			msg = args[1].String()
		}
		return assertionFailure(msg)
	}
	return rt.NewUnit()
}

// Run executes a named test function, recording the result.
// A failed assertion (an AssertionFailure panic) or any other panic is treated
// as a failure.
func Run(args ...rt.Value) rt.Value {
	if len(args) < 2 {
		return rt.Defect("%s", "Hiss! run expects 2 arguments (name, fn), nya~")
	}
	name, ok := args[0].(*rt.String)
	if !ok {
		return rt.Defect("%s", fmt.Sprintf("Hiss! run expects a String name, got %s, nya~", args[0].Type()))
	}
	fn, ok := args[1].(*rt.Func)
	if !ok {
		return rt.Defect("%s", fmt.Sprintf("Hiss! run expects a Func, got %s, nya~", args[1].Type()))
	}

	passed, msg := runBody(fn)
	record(name.Val, passed, msg)
	return rt.NewBool(passed)
}

// runBody runs the body of a test. A failed assertion (an AssertionFailure
// panic), any other panic and an error it gives back are each a failure, and
// msg says what it was.
func runBody(fn *rt.Func) (passed bool, msg string) {
	passed = true
	func() {
		defer func() {
			if r := recover(); r != nil {
				passed = false
				if af, ok := r.(rt.AssertionFailure); ok {
					msg = (&rt.Failure{Message: af.Message}).String()
				} else {
					msg = panicSaid(r)
				}
			}
		}()
		ret := fn.Call()
		if f, ok := ret.(*rt.Failure); ok {
			passed = false
			msg = f.String()
			return
		}
		// A body made as a lambda has somewhere to return to, so a `?` in it
		// gives back the Err (or the None) rather than ending the test. It
		// ends it here, with the same report.
		if failedTry(ret) {
			rt.TryEnd(rt.TryError(ret))
		}
	}()
	return passed, msg
}

// failedTry reports whether a test's body gave back an Err or a None.
func failedTry(v rt.Value) bool {
	k, ok := v.(*rt.Struct)
	return ok && (k.Sum == rt.SumResult && k.TypeName == rt.VariantErr ||
		k.Sum == rt.SumOption && k.TypeName == rt.VariantNone)
}

// record prints a test's line and keeps its result for Report.
func record(name string, passed bool, msg string) {
	fmt.Fprintf(output, "  %s: %s", statusLabel(passed), name)
	if msg != "" {
		fmt.Fprintf(output, " - %s", msg)
	}
	fmt.Fprintln(output)
	results = append(results, testResult{name: name, passed: passed, msg: msg})
}

// Example executes a named function, captures stdout, and compares it with
// the expected output. A failed assertion or a panic inside the function counts
// as a failure.
func Example(args ...rt.Value) rt.Value {
	if len(args) < 3 {
		return rt.Defect("%s", "Hiss! catwalk expects 3 arguments (name, fn, expected), nya~")
	}
	name, ok := args[0].(*rt.String)
	if !ok {
		return rt.Defect("%s", fmt.Sprintf("Hiss! catwalk expects a String name, got %s, nya~", args[0].Type()))
	}
	fn, ok := args[1].(*rt.Func)
	if !ok {
		return rt.Defect("%s", fmt.Sprintf("Hiss! catwalk expects a Func, got %s, nya~", args[1].Type()))
	}
	expected, ok := args[2].(*rt.String)
	if !ok {
		return rt.Defect("%s", fmt.Sprintf("Hiss! catwalk expects a String expected, got %s, nya~", args[2].Type()))
	}

	// Capture stdout using os.Pipe.
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		return &rt.Failure{Message: fmt.Sprintf("Hiss! cannot create pipe, nya~: %v", err)}
	}
	os.Stdout = w

	// Read pipe output in a goroutine to prevent deadlock.
	captured := make(chan string)
	go func() {
		var buf bytes.Buffer
		buf.ReadFrom(r)
		captured <- buf.String()
	}()

	passed := true
	var msg string
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				passed = false
				if af, ok := rec.(rt.AssertionFailure); ok {
					msg = (&rt.Failure{Message: af.Message}).String()
				} else if _, ok := rt.AsViolation(rec); ok {
					msg = panicSaid(rec)
				} else {
					msg = "panic: " + rt.SayPanic(rec)
				}
			}
		}()
		ret := fn.Call()
		if f, ok := ret.(*rt.Failure); ok {
			passed = false
			msg = f.String()
		}
	}()

	// Close writer and restore stdout.
	w.Close()
	os.Stdout = oldStdout
	got := <-captured
	r.Close()

	// Compare output if function didn't panic.
	if passed && got != expected.Val {
		passed = false
		msg = fmt.Sprintf("output mismatch:\ngot:\n%swant:\n%s", got, expected.Val)
	}

	fmt.Fprintf(output, "  %s: %s", statusLabel(passed), name.Val)
	if msg != "" {
		fmt.Fprintf(output, " - %s", msg)
	}
	fmt.Fprintln(output)

	results = append(results, testResult{name: name.Val, passed: passed, msg: msg})
	return rt.NewBool(passed)
}

// Report outputs the test summary. Calls os.Exit(1) if any test failed.
func Report(args ...rt.Value) rt.Value {
	passed := 0
	failed := 0
	skipped := 0
	for _, r := range results {
		switch {
		case r.skipped:
			skipped++
		case r.passed:
			passed++
		default:
			failed++
		}
	}

	fmt.Fprintln(output)
	skips := ""
	if skipped > 0 {
		skips = fmt.Sprintf(" (%d skipped)", skipped)
	}
	if failed == 0 {
		fmt.Fprintln(output, paint(ansiGreen, rt.Say(fmt.Sprintf("All %d tests passed%s, nya~!", passed, skips))))
	} else {
		fmt.Fprintln(output, paint(ansiRed, rt.Say(fmt.Sprintf("%d passed, %d failed%s, nya~", passed, failed, skips))))
	}

	if failed > 0 {
		exitFn(1)
	}
	return rt.NewUnit()
}

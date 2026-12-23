package rttesting_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

func setup(t *testing.T) (out *bytes.Buffer, code *int) {
	t.Helper()
	var buf bytes.Buffer
	var exitCode int
	rttesting.Reset(&buf, func(code int) { exitCode = code })
	return &buf, &exitCode
}

func TestAssertPass(t *testing.T) {
	t.Parallel()
	result := rttesting.Assert(rt.NewBool(true))
	if _, ok := result.(*rt.UnitValue); !ok {
		t.Errorf("expected UnitValue, got %T", result)
	}
}

func TestAssertTrue(t *testing.T) {
	t.Parallel()
	result := rttesting.Assert(rt.NewBool(true))
	if _, ok := result.(*rt.UnitValue); !ok {
		t.Errorf("expected UnitValue, got %T", result)
	}
}

// There is no truthiness: a condition that is not a bool is a defect.
func TestAssertAndAssertNotWantABool(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]func(...rt.Value) rt.Value{"assert": rttesting.Assert, "assertNot": rttesting.AssertNot} {
		func() {
			defer func() {
				r := recover()
				if r == nil || !strings.Contains(fmt.Sprint(r), "condition must be bool, got Int") {
					t.Errorf("%s(42): recovered %v", name, r)
				}
			}()
			f(rt.NewInt(42))
		}()
	}
}

func TestAssertFail(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value { return rttesting.Assert(rt.NewBool(false)) })
	if _, ok := v.(*rt.Failure); !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
}

func TestAssertFailWithMessage(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value { return rttesting.Assert(rt.NewBool(false), rt.NewString("custom message")) })
	f, ok := v.(*rt.Failure)
	if !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "custom message") {
		t.Errorf("expected custom message in Failure, got %q", f.Message)
	}
}

func TestAssertNoArgs(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value { return rttesting.Assert() })
	f, ok := v.(*rt.Failure)
	if !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "error:") {
		t.Errorf("expected error: in Failure, got: %s", f.Message)
	}
}

func TestAssertEqPass(t *testing.T) {
	t.Parallel()
	result := rttesting.AssertEq(rt.NewInt(42), rt.NewInt(42))
	if _, ok := result.(*rt.UnitValue); !ok {
		t.Errorf("expected UnitValue, got %T", result)
	}
}

func TestAssertEqPassString(t *testing.T) {
	t.Parallel()
	result := rttesting.AssertEq(rt.NewString("hello"), rt.NewString("hello"))
	if _, ok := result.(*rt.UnitValue); !ok {
		t.Errorf("expected UnitValue, got %T", result)
	}
}

func TestAssertEqFail(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value { return rttesting.AssertEq(rt.NewInt(1), rt.NewInt(2)) })
	if _, ok := v.(*rt.Failure); !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
}

func TestAssertEqFailWithMessage(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value {
		return rttesting.AssertEq(rt.NewInt(1), rt.NewInt(2), rt.NewString("values differ"))
	})
	f, ok := v.(*rt.Failure)
	if !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "values differ") {
		t.Errorf("expected custom message, got %q", f.Message)
	}
}

func TestAssertEqNoArgs(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value { return rttesting.AssertEq(rt.NewInt(1)) })
	f, ok := v.(*rt.Failure)
	if !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "error:") {
		t.Errorf("expected error: in Failure, got: %s", f.Message)
	}
}

func TestAssertNotPass(t *testing.T) {
	t.Parallel()
	result := rttesting.AssertNot(rt.NewBool(false))
	if _, ok := result.(*rt.UnitValue); !ok {
		t.Errorf("expected UnitValue, got %T", result)
	}
}

func TestAssertNotFail(t *testing.T) {
	t.Parallel()
	v := failing(func() rt.Value { return rttesting.AssertNot(rt.NewBool(true)) })
	if _, ok := v.(*rt.Failure); !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunPass(t *testing.T) {
	buf, _ := setup(t)
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		return rt.NewUnit()
	})
	result := rttesting.Run(rt.NewString("test_example"), fn)
	b, ok := result.(*rt.Bool)
	if !ok || !b.Val {
		t.Errorf("expected true, got %v", result)
	}
	if !strings.Contains(buf.String(), "PASS: test_example") {
		t.Errorf("expected PASS output, got: %s", buf.String())
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunFailAssertion(t *testing.T) {
	buf, _ := setup(t)
	// In the new model, an assertion returns a Failure that the surrounding
	// (generated) function would short-circuit-return. The hand-written test
	// fn mirrors that by returning the assertion's Failure directly.
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		if f, ok := rttesting.Assert(rt.NewBool(false)).(*rt.Failure); ok {
			return f
		}
		return rt.NewUnit()
	})
	result := rttesting.Run(rt.NewString("test_fail"), fn)
	b, ok := result.(*rt.Bool)
	if !ok || b.Val {
		t.Errorf("expected false, got %v", result)
	}
	if !strings.Contains(buf.String(), "FAIL: test_fail") {
		t.Errorf("expected FAIL output, got: %s", buf.String())
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunCatchesAPanic(t *testing.T) {
	buf, _ := setup(t)
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		panic("error: something broke")
	})
	result := rttesting.Run(rt.NewString("test_failing"), fn)
	b, ok := result.(*rt.Bool)
	if !ok || b.Val {
		t.Errorf("expected false, got %v", result)
	}
	out := buf.String()
	if !strings.Contains(out, "FAIL: test_failing") {
		t.Errorf("expected FAIL output, got: %s", out)
	}
	if !strings.Contains(out, "error:") {
		t.Errorf("expected error: in failure message, got: %s", out)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunMultipleAccumulates(t *testing.T) {
	buf, _ := setup(t)
	for i := range 3 {
		fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
			return rt.NewUnit()
		})
		rttesting.Run(rt.NewString(fmt.Sprintf("test_%d", i)), fn)
	}
	out := buf.String()
	if strings.Count(out, "PASS") != 3 {
		t.Errorf("expected 3 PASS lines, got: %s", out)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestReportAllPass(t *testing.T) {
	buf, exitCode := setup(t)
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		return rt.NewUnit()
	})
	rttesting.Run(rt.NewString("test_a"), fn)
	rttesting.Run(rt.NewString("test_b"), fn)
	rttesting.Report()
	if *exitCode != 0 {
		t.Errorf("expected exit code 0, got %d", *exitCode)
	}
	out := buf.String()
	if !strings.Contains(out, "All 2 tests passed!") {
		t.Errorf("expected all-pass message, got: %s", out)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestReportWithFailures(t *testing.T) {
	buf, exitCode := setup(t)
	passFn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		return rt.NewUnit()
	})
	failFn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		if f, ok := rttesting.Assert(rt.NewBool(false)).(*rt.Failure); ok {
			return f
		}
		return rt.NewUnit()
	})
	rttesting.Run(rt.NewString("test_pass"), passFn)
	rttesting.Run(rt.NewString("test_fail"), failFn)
	rttesting.Report()
	if *exitCode != 1 {
		t.Errorf("expected exit code 1, got %d", *exitCode)
	}
	out := buf.String()
	if !strings.Contains(out, "1 passed, 1 failed") {
		t.Errorf("expected failure summary, got: %s", out)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestRunBadArgs(t *testing.T) {
	setup(t)
	v := failing(func() rt.Value { return rttesting.Run(rt.NewInt(1), rt.NewInt(2)) })
	f, ok := v.(*rt.Failure)
	if !ok {
		t.Fatalf("expected Failure, got %T", v)
	}
	if !strings.Contains(f.Message, "error:") {
		t.Errorf("expected error: in Failure, got: %s", f.Message)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestExamplePass(t *testing.T) {
	buf, _ := setup(t)
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		fmt.Print("Hello, Tama!\n")
		return rt.NewUnit()
	})
	result := rttesting.Example(
		rt.NewString("exampleHello"),
		fn,
		rt.NewString("Hello, Tama!\n"),
	)
	b, ok := result.(*rt.Bool)
	if !ok || !b.Val {
		t.Errorf("expected true, got %v", result)
	}
	if !strings.Contains(buf.String(), "PASS: exampleHello") {
		t.Errorf("expected PASS output, got: %s", buf.String())
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestExampleFail(t *testing.T) {
	buf, _ := setup(t)
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		fmt.Print("wrong output\n")
		return rt.NewUnit()
	})
	result := rttesting.Example(
		rt.NewString("exampleMismatch"),
		fn,
		rt.NewString("expected output\n"),
	)
	b, ok := result.(*rt.Bool)
	if !ok || b.Val {
		t.Errorf("expected false, got %v", result)
	}
	out := buf.String()
	if !strings.Contains(out, "FAIL: exampleMismatch") {
		t.Errorf("expected FAIL output, got: %s", out)
	}
	if !strings.Contains(out, "output mismatch") {
		t.Errorf("expected output mismatch message, got: %s", out)
	}
}

// Not parallel: writes the package's output and results, which Reset and the runners share across the process.
func TestExamplePanic(t *testing.T) {
	buf, _ := setup(t)
	fn := rt.NewFunc("test", func(args ...rt.Value) rt.Value {
		panic("error: something broke")
	})
	result := rttesting.Example(
		rt.NewString("examplePanic"),
		fn,
		rt.NewString("anything\n"),
	)
	b, ok := result.(*rt.Bool)
	if !ok || b.Val {
		t.Errorf("expected false, got %v", result)
	}
	out := buf.String()
	if !strings.Contains(out, "FAIL: examplePanic") {
		t.Errorf("expected FAIL output, got: %s", out)
	}
}

// TestAssertionsNameThemselves: an assertion called wrongly names itself as a
// program writes it.
func TestAssertionsNameThemselves(t *testing.T) {
	t.Parallel()
	for name, got := range map[string]rt.Value{
		"assert":    failing(func() rt.Value { return rttesting.Assert() }),
		"assertEq":  failing(func() rt.Value { return rttesting.AssertEq() }),
		"assertNot": failing(func() rt.Value { return rttesting.AssertNot() }),
	} {
		if !strings.Contains(got.String(), "error: "+name+" expects") {
			t.Errorf("%s with no arguments: %q, want it to name %s", name, got, name)
		}
	}
}

// failing runs an assertion and turns the failure it panics with into a
// Failure, so a test can look at the message.
func failing(fn func() rt.Value) (result rt.Value) {
	defer func() {
		if r := recover(); r != nil {
			if a, ok := r.(rt.AssertionFailure); ok {
				result = &rt.Failure{Message: a.Message}
				return
			}
			if v, ok := rt.AsViolation(r); ok && v.Kind == rt.KindDefect {
				result = &rt.Failure{Message: v.Message}
				return
			}
			panic(r)
		}
	}()
	return fn()
}

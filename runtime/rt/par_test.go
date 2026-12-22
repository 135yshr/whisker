package rt

import (
	"runtime"
	"sync/atomic"
	"testing"
)

// constant is a function of no arguments that answers v.
func constant(v Value) Value {
	return NewFuncWithArity("constant", 0, func(args ...Value) Value { return v })
}

func tupleInts(t *testing.T, v Value) []int64 {
	t.Helper()
	tu, ok := v.(*Tuple)
	if !ok {
		t.Fatalf("got %T, want a tuple", v)
	}
	out := make([]int64, len(tu.Elems))
	for i, e := range tu.Elems {
		out[i] = e.(*Int).Val
	}
	return out
}

func TestParAnswersTheResultsInArgumentOrder(t *testing.T) {
	t.Parallel()
	fs := make([]Value, 8)
	for i := range fs {
		fs[i] = constant(NewInt(int64(i * 10)))
	}
	calls := map[int]func(fs []Value) Value{
		2: func(f []Value) Value { return Par2(f[0], f[1]) },
		3: func(f []Value) Value { return Par3(f[0], f[1], f[2]) },
		4: func(f []Value) Value { return Par4(f[0], f[1], f[2], f[3]) },
		5: func(f []Value) Value { return Par5(f[0], f[1], f[2], f[3], f[4]) },
		6: func(f []Value) Value { return Par6(f[0], f[1], f[2], f[3], f[4], f[5]) },
		7: func(f []Value) Value { return Par7(f[0], f[1], f[2], f[3], f[4], f[5], f[6]) },
		8: func(f []Value) Value { return Par8(f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]) },
	}
	for n := 2; n <= 8; n++ {
		got := tupleInts(t, calls[n](fs[:n]))
		if len(got) != n {
			t.Fatalf("par%d answered %d elements", n, len(got))
		}
		for i, g := range got {
			if g != int64(i*10) {
				t.Errorf("par%d element %d = %d, want %d", n, i, g, i*10)
			}
		}
		// The interpreter's order is the same answer.
		in := tupleInts(t, ParInOrder("par"+string(rune('0'+n)), fs[:n]...))
		for i := range in {
			if in[i] != got[i] {
				t.Errorf("par%d in order, element %d = %d, want %d", n, i, in[i], got[i])
			}
		}
	}
}

// Each element keeps its own type, and a Result is an element like any other.
func TestParElementsKeepTheirOwnTypes(t *testing.T) {
	t.Parallel()
	got := Par3(constant(NewString("tama")), constant(NewInt(3)), constant(Ok(NewInt(1)))).(*Tuple)
	if s, ok := got.Elems[0].(*String); !ok || s.Val != "tama" {
		t.Errorf("element 0 = %v, want tama", got.Elems[0])
	}
	if n, ok := got.Elems[1].(*Int); !ok || n.Val != 3 {
		t.Errorf("element 1 = %v, want 3", got.Elems[1])
	}
	if v, ok := got.Elems[2].(*Struct); !ok || v.Sum != SumResult || v.TypeName != VariantOk {
		t.Errorf("element 2 = %v, want Ok(1)", got.Elems[2])
	}
}

// The functions really do run on more than one goroutine: each waits for the
// other to start, which cannot happen if they are called one after another.
// Not parallel: needs two goroutines at once; another test's defect replay (or GOMAXPROCS(1)) would run par in order and this would spin forever.
func TestParRunsTheFunctionsAtTheSameTime(t *testing.T) {
	if runtime.GOMAXPROCS(0) < 2 {
		t.Skip("needs two processors")
	}
	var started atomic.Int32
	wait := NewFuncWithArity("wait", 0, func(args ...Value) Value {
		started.Add(1)
		for started.Load() < 2 {
			runtime.Gosched()
		}
		return NewInt(1)
	})
	got := tupleInts(t, Par2(wait, wait))
	if got[0] != 1 || got[1] != 1 {
		t.Errorf("got %v, want [1 1]", got)
	}
}

// A function that is not a function is refused before any of them runs.
func TestParChecksEveryArgumentBeforeRunningAny(t *testing.T) {
	t.Parallel()
	var ran atomic.Bool
	first := NewFuncWithArity("first", 0, func(args ...Value) Value {
		ran.Store(true)
		return NewInt(1)
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("par2 of a function and an Int did not fail")
			}
		}()
		Par2(first, NewInt(2))
	}()
	if ran.Load() {
		t.Error("the first function ran although the second argument is not a function")
	}
}

// A defect of the leftmost function that fails is the one that is raised,
// whichever finishes first.
func TestParRaisesTheDefectOfTheLeftmostFunctionThatFails(t *testing.T) {
	t.Parallel()
	bad := func(msg string) Value {
		return NewFuncWithArity("bad", 0, func(args ...Value) Value { panic(msg) })
	}
	for range 50 {
		func() {
			defer func() {
				if r := recover(); r != "second" {
					t.Errorf("recovered %v, want the second function's defect", r)
				}
			}()
			Par3(constant(NewInt(1)), bad("second"), bad("third"))
		}()
	}
}

// A pure function that calls par at every level of a recursion reaches the
// failing path once per level, not twice per level: the replay of a defect runs
// the par calls inside it in order.
func TestParDoesNotReplayANestedDefectOncePerPath(t *testing.T) {
	t.Parallel()
	const depth = 12
	var base atomic.Int64
	var nest func(d int) Value
	nest = func(d int) Value {
		if d == 0 {
			base.Add(1)
			panic("base")
		}
		return Par2(
			NewFuncWithArity("down", 0, func(args ...Value) Value { return nest(d - 1) }),
			constant(NewInt(0)))
	}
	func() {
		defer func() {
			if r := recover(); r != "base" {
				t.Errorf("recovered %v, want the base defect", r)
			}
		}()
		nest(depth)
	}()
	if got := base.Load(); got > 2*depth {
		t.Errorf("the base defect ran %d times at depth %d, want about one per level (%d without the fix)", got, depth, 1<<depth)
	}
}

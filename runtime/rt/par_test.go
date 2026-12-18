package rt

import (
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// constant is a function of no arguments that answers v.
func constant(v Value) Value {
	return NewFuncWithArity("constant", 0, func(...Value) Value { return v })
}

func TestParNAnswersATupleInArgumentOrder(t *testing.T) {
	for n := 2; n <= 8; n++ {
		fs := make([]Value, n)
		for i := range fs {
			fs[i] = constant(NewInt(int64(i * 10)))
		}
		for _, got := range []Value{ParN(fs...), ParNInOrder(fs...)} {
			tup, ok := got.(*Tuple)
			if !ok || len(tup.Elems) != n {
				t.Fatalf("par%d: got %v, want a tuple of %d", n, got, n)
			}
			for i, e := range tup.Elems {
				if e.(*Int).Val != int64(i*10) {
					t.Errorf("par%d: element %d is %s, want %d", n, i, e, i*10)
				}
			}
		}
	}
}

func TestPar2To8CallParN(t *testing.T) {
	c := func(i int64) Value { return constant(NewInt(i)) }
	got := []Value{
		Par2(c(1), c(2)),
		Par3(c(1), c(2), c(3)),
		Par4(c(1), c(2), c(3), c(4)),
		Par5(c(1), c(2), c(3), c(4), c(5)),
		Par6(c(1), c(2), c(3), c(4), c(5), c(6)),
		Par7(c(1), c(2), c(3), c(4), c(5), c(6), c(7)),
		Par8(c(1), c(2), c(3), c(4), c(5), c(6), c(7), c(8)),
	}
	for k, v := range got {
		if n := len(v.(*Tuple).Elems); n != k+2 {
			t.Errorf("Par%d answers %d elements", k+2, n)
		}
	}
}

// Every function is called once, on goroutines of their own when there are
// processors for them: run with -race.
func TestParNCallsEachFunctionOnce(t *testing.T) {
	var calls [8]atomic.Int64
	fs := make([]Value, 8)
	for i := range fs {
		fs[i] = NewFuncWithArity("count", 0, func(...Value) Value {
			calls[i].Add(1)
			return NewInt(int64(i))
		})
	}
	for range 100 {
		ParN(fs...)
	}
	for i := range calls {
		if c := calls[i].Load(); c != 100 {
			t.Errorf("function %d was called %d times, want 100", i, c)
		}
	}
}

// A failure a function answers with is an element of the tuple.
func TestParNKeepsAFailureAsAnElement(t *testing.T) {
	fail := NewFuncWithArity("fail", 0, func(...Value) Value { return Err(NewString("no")) })
	got := ParN(fail, constant(NewInt(1))).(*Tuple)
	if !strings.Contains(got.Elems[0].String(), "no") {
		t.Errorf("element 0 is %s, want the Err", got.Elems[0])
	}
}

// Where the second and third functions both raise a defect, the second's is
// raised, with one processor or many.
func TestParNRaisesTheLeftmostDefect(t *testing.T) {
	for _, procs := range []int{1, runtime.NumCPU()} {
		func() {
			defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(procs))
			for range 20 {
				got := func() (r any) {
					defer func() { r = recover() }()
					ParN(constant(NewInt(1)),
						NewFuncWithArity("second", 0, func(...Value) Value { panic("second") }),
						NewFuncWithArity("third", 0, func(...Value) Value { panic("third") }))
					return nil
				}()
				if got != "second" {
					t.Fatalf("GOMAXPROCS %d: raised %v, want the second's", procs, got)
				}
			}
		}()
	}
}

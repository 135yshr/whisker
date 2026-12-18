package rt

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

// parallel answers call(0) .. call(n-1), worked out on up to GOMAXPROCS
// goroutines, each written to its own index: what calling them one after
// another, in order, answers. call must be pure.
//
// A defect in a worker does not end the program from that goroutine. The
// worker recovers it and records the index, and when every worker is done
// call is made again here, on the calling goroutine, for the lowest index
// that failed. call is pure, so that raises the same defect — the one calling
// them in order would have raised first — with its position and the usual
// exit. An index after one that has failed is not started: its answer would
// never be seen.
func parallel(n int, call func(i int) Value) []Value {
	result := make([]Value, n)
	if n == 0 {
		return result
	}
	from := Where()

	var (
		next    atomic.Int64 // the next index to hand out
		mu      sync.Mutex
		failed  = n // the lowest index that failed; n while none has
		problem any // what that index's panic carried
		wg      sync.WaitGroup
	)
	run := func(i int) {
		defer func() {
			if r := recover(); r != nil {
				mu.Lock()
				if i < failed {
					failed, problem = i, r
				}
				mu.Unlock()
			}
		}()
		result[i] = call(i)
	}
	for range min(runtime.GOMAXPROCS(0), n) {
		wg.Go(func() {
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				mu.Lock()
				// Indices are handed out in order, so once one has failed
				// every index after it is past the defect that will be raised.
				skip := i > failed
				mu.Unlock()
				if skip {
					return
				}
				run(i)
			}
		})
	}
	wg.Wait()

	Here(from)
	if failed < n {
		call(failed)
		// call is pure, so the call above panics as the worker's did.
		// Should it not, the worker's own panic is still the answer.
		panic(problem)
	}
	return result
}

// parWord is the name a parN's messages give: par2 .. par8.
func parWord(n int) string { return fmt.Sprintf("par%d", n) }

// parFuncs checks that each of fs is a function, left to right.
func parFuncs(word string, fs []Value) []*Func {
	out := make([]*Func, len(fs))
	for i, v := range fs {
		out[i] = requireFunc(word, v)
	}
	return out
}

// ParN calls each of fs, functions of no arguments, on up to GOMAXPROCS
// goroutines (see parallel), and answers their results as a tuple, in the
// order of fs. A failure a function answers with is an element like any
// other; a defect is the one of the leftmost function that raises one.
func ParN(fs ...Value) Value {
	word := parWord(len(fs))
	f := parFuncs(word, fs)
	return NewTuple(parallel(len(f), func(i int) Value {
		return callWithArity(word, f[i])
	})...)
}

// ParNInOrder is ParN one function after another, on the calling goroutine:
// the same answer, the same defect at the same position. The interpreter
// runs par2 .. par8 with it, since what it walks is not shared between
// goroutines.
func ParNInOrder(fs ...Value) Value {
	word := parWord(len(fs))
	f := parFuncs(word, fs)
	out := make([]Value, len(f))
	for i := range f {
		out[i] = callWithArity(word, f[i])
	}
	return NewTuple(out...)
}

// Par2 .. Par8 are ParN of two to eight functions, as compiled code calls
// them.
func Par2(a, b Value) Value                { return ParN(a, b) }
func Par3(a, b, c Value) Value             { return ParN(a, b, c) }
func Par4(a, b, c, d Value) Value          { return ParN(a, b, c, d) }
func Par5(a, b, c, d, e Value) Value       { return ParN(a, b, c, d, e) }
func Par6(a, b, c, d, e, f Value) Value    { return ParN(a, b, c, d, e, f) }
func Par7(a, b, c, d, e, f, g Value) Value { return ParN(a, b, c, d, e, f, g) }
func Par8(a, b, c, d, e, f, g, h Value) Value {
	return ParN(a, b, c, d, e, f, g, h)
}

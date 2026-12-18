package rt

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// parRun is what parMap and par2 to par8 share: it answers call(0) to
// call(n-1), in that order, worked out by up to GOMAXPROCS goroutines, each
// result written to its own index. The calls are pure.
//
// A defect in a worker does not end the program from that goroutine. The
// worker recovers it and records the index, and when every worker is done the
// call is made again here, on the calling goroutine, for the lowest index that
// failed: the one a run in order would have raised first, with its position
// and the usual exit.
func parRun(n int, call func(i int) Value) []Value {
	from := Where()
	result := make([]Value, n)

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
		// The function is pure, so the call above panics as the worker's did.
		// Should it not, the worker's own panic is still the answer.
		panic(problem)
	}
	return result
}

// Par2 to Par8 (par2 .. par8) run up to eight functions of no arguments at
// once, each on a goroutine of its own, at most GOMAXPROCS at a time, and
// answer their results as a tuple, in the order the functions are given. Each
// result keeps its own type; a Result a function answers is an element of the
// tuple like any other. A defect in one is the leftmost one's, at its own
// position, on every run (see parRun). The functions are pure: the checker
// accepts nothing else.
func Par2(a, b Value) Value { return par("par2", a, b) }

func Par3(a, b, c Value) Value { return par("par3", a, b, c) }

func Par4(a, b, c, d Value) Value { return par("par4", a, b, c, d) }

func Par5(a, b, c, d, e Value) Value { return par("par5", a, b, c, d, e) }

func Par6(a, b, c, d, e, f Value) Value { return par("par6", a, b, c, d, e, f) }

func Par7(a, b, c, d, e, f, g Value) Value { return par("par7", a, b, c, d, e, f, g) }

func Par8(a, b, c, d, e, f, g, h Value) Value { return par("par8", a, b, c, d, e, f, g, h) }

func par(word string, fs ...Value) Value {
	fns := requireFuncs(word, fs)
	return NewTuple(parRun(len(fns), func(i int) Value { return callWithArity(word, fns[i]) })...)
}

// ParInOrder is par2 to par8 one function after another, on the calling
// goroutine, left to right: the same answer, and the same defect at the same
// position. The interpreter runs the par builtins with it; word names the
// builtin in a message.
func ParInOrder(word string, fs ...Value) Value {
	fns := requireFuncs(word, fs)
	result := make([]Value, len(fns))
	for i, f := range fns {
		result[i] = callWithArity(word, f)
	}
	return NewTuple(result...)
}

// requireFuncs checks every argument before any function runs, so that a call
// that is wrong at its last argument does not run the first.
func requireFuncs(word string, fs []Value) []*Func {
	fns := make([]*Func, len(fs))
	for i, v := range fs {
		fns[i] = requireFunc(word, v)
	}
	return fns
}

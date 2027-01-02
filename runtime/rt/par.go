package rt

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/135yshr/whisker/runtime/steps"
)

// replaying counts the replays in progress (see parRun). While one is, a
// parallel call anywhere runs its functions in order on its own goroutine: the
// same answer and the same defect, only not at the same time. Without it, a
// pure function that calls par at every level of a recursion would run the
// failing path twice at each level, once in a worker and once in the replay,
// and so 2^depth times in all.
var replaying atomic.Int32

// working counts the goroutines parRun has started and that have not ended, in
// all its calls together. It holds them to GOMAXPROCS. A parallel call that
// finds fewer than two of those free runs on its own goroutine, so that a
// recursion through parMap adds to one stack, and is stopped when it fills it
// (see Deeper), where a goroutine for every level would run the machine out of
// memory first.
var working atomic.Int32

// takeWorkers reserves up to n goroutines of those free, and answers how many
// and whether no other call had any. Fewer than two are not worth starting, and
// none are reserved.
func takeWorkers(n int) (got int, outermost bool) {
	for {
		busy := working.Load()
		got = min(n, runtime.GOMAXPROCS(0)-int(busy))
		if got < 2 {
			return 0, busy == 0
		}
		if working.CompareAndSwap(busy, busy+int32(got)) {
			return got, busy == 0
		}
	}
}

// parRun is what parMap and parallel share: it answers call(0) to
// call(n-1), in that order, worked out by up to GOMAXPROCS goroutines, each
// result written to its own index. The calls are pure.
//
// A defect in a worker does not end the program from that goroutine. The
// worker recovers it and records the index, and when every worker is done the
// call is made again here, on the calling goroutine, for the lowest index that
// failed: the one a run in order would have raised first, with its position
// and the usual exit. Only the outermost parallel call does so, once every
// goroutine of the program's parallel calls has ended: one inside it hands the
// defect on as it is.
func parRun(n int, call func(i int) Value) []Value {
	from := Where()
	result := make([]Value, n)
	workers, outermost := 0, false
	if replaying.Load() == 0 && !steps.Counting() {
		workers, outermost = takeWorkers(n)
	}
	if workers == 0 {
		// There are not two goroutines to be had; or the steps of the run are
		// counted, and are the same each time only in order; or a defect is
		// being replayed (below), and a replay runs in order: the
		// first call that fails is the leftmost, so nothing needs sorting out
		// afterwards, and a nested par does not replay itself again.
		for i := range result {
			result[i] = call(i)
		}
		Here(from)
		return result
	}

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
	for range workers {
		wg.Go(func() {
			defer working.Add(-1)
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
		if !outermost {
			panic(problem)
		}
		replaying.Add(1)
		defer replaying.Add(-1)
		call(failed)
		// The function is pure, so the call above panics as the worker's did.
		// Should it not, the worker's own panic is still the answer.
		panic(problem)
	}
	return result
}

// Parallel (parallel) runs the functions of no arguments it is given at once
// where there are goroutines free for them (see working), and answers their
// results as a tuple, in the order the functions are given. Each result keeps
// its own type; a Result a function answers is an element of the tuple like any
// other. A defect in one is the leftmost one's, at its own position, on every
// run (see parRun). The functions are pure: the checker accepts nothing else.
func Parallel(fs ...Value) Value {
	fns := requireParallel(fs)
	return NewTuple(parRun(len(fns), func(i int) Value { return callWithArity("parallel", fns[i]) })...)
}

// ParallelInOrder is parallel one function after another, on the calling
// goroutine, left to right: the same answer, and the same defect at the same
// position. The interpreter runs parallel with it.
func ParallelInOrder(fs ...Value) Value {
	fns := requireParallel(fs)
	result := make([]Value, len(fns))
	for i, f := range fns {
		result[i] = callWithArity("parallel", f)
	}
	return NewTuple(result...)
}

// requireParallel checks the count and every argument before any function runs,
// so that a call that is wrong at its last argument does not run the first.
func requireParallel(fs []Value) []*Func {
	if len(fs) < 2 {
		Defectf("error: parallel requires at least 2 argument(s), got %d", len(fs))
	}
	return requireFuncs("parallel", fs)
}

// requireFuncs is every argument as a function.
func requireFuncs(word string, fs []Value) []*Func {
	fns := make([]*Func, len(fs))
	for i, v := range fs {
		fns[i] = requireFunc(word, v)
	}
	return fns
}

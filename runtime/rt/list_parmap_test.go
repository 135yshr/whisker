package rt

import (
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// parMapInts lists the Ints from 0 up to, but not including, n.
func parMapInts(n int) *List {
	items := make([]Value, n)
	for i := range items {
		items[i] = NewInt(int64(i))
	}
	return NewList(items...)
}

// squarePlusOne is a pure function of one Int, built in Go.
var squarePlusOne = NewFuncWithArity("squarePlusOne", 1, func(args ...Value) Value {
	v := args[0].(*Int).Val
	return NewInt(v*v + 1)
})

// sameInts fails the test unless got and want are lists of the same Ints, in
// the same order.
func sameInts(t *testing.T, got, want Value) {
	t.Helper()
	g, w := got.(*List), want.(*List)
	if g.Len() != w.Len() {
		t.Fatalf("got %d elements, want %d", g.Len(), w.Len())
	}
	for i := range w.Items {
		if g.Items[i].(*Int).Val != w.Items[i].(*Int).Val {
			t.Fatalf("element %d: got %s, want %s", i, g.Items[i], w.Items[i])
		}
	}
}

func TestParMapAnswersWhatMapListAnswers(t *testing.T) {
	t.Parallel()
	lst := parMapInts(10_000)
	sameInts(t, ParMap(lst, squarePlusOne), MapList(lst, squarePlusOne))
}

// Not parallel: counts the goroutines of the whole process, which other tests start.
func TestParMapOfAnEmptyListStartsNoGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	got := ParMap(NewList(), squarePlusOne)
	// A goroutine of an earlier test may still be exiting, so only a rise
	// would be one started here.
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("goroutines: %d before, %d after", before, after)
	}
	if l, ok := got.(*List); !ok || l.Len() != 0 {
		t.Errorf("got %v, want an empty list", got)
	}
}

// Not parallel: sets GOMAXPROCS, which is process-wide.
func TestParMapWithOneProcessorAnswersTheSame(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	lst := parMapInts(10_000)
	sameInts(t, ParMap(lst, squarePlusOne), MapList(lst, squarePlusOne))
}

// Over [1, 0, 2, 0] dividing by the element fails at indices 1 and 3; the
// defect raised is always index 1's, as MapList's would be, and it is raised on the
// calling goroutine with the caller's position.
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestParMapRaisesTheLowestIndexDefect(t *testing.T) {
	defer Here(Where())
	lst := NewList(NewInt(1), NewInt(0), NewInt(2), NewInt(0))
	var last atomic.Pointer[Int] // the last element a division by zero was tried on
	tenOver := NewFuncWithArity("tenOver", 1, func(args ...Value) Value {
		x := args[0].(*Int)
		if x.Val == 0 {
			last.Store(x)
		}
		return Div(NewInt(10), x)
	})
	for run := range 100 {
		Here("caller.wsk:3:5")
		var v *Violation
		func() {
			defer func() {
				r := recover()
				var ok bool
				if v, ok = AsViolation(r); !ok {
					t.Fatalf("run %d: recovered %v, want a defect", run, r)
				}
			}()
			ParMap(lst, tenOver)
		}()
		if v.Kind != KindDefect || !strings.Contains(v.Message, "Division by zero") {
			t.Fatalf("run %d: got %v %q, want a division-by-zero defect", run, v.Kind, v.Message)
		}
		if v.Position != "caller.wsk:3:5" {
			t.Fatalf("run %d: position %q, want the caller's", run, v.Position)
		}
		if last.Load() != lst.Items[1] {
			t.Fatalf("run %d: the defect raised was not index 1's", run)
		}
	}
}

func TestParMapKeepsAFailureAsAnElement(t *testing.T) {
	t.Parallel()
	lst := parMapInts(100)
	failAtSeven := NewFuncWithArity("failAtSeven", 1, func(args ...Value) Value {
		if args[0].(*Int).Val == 7 {
			return &Failure{Message: "error: seven"}
		}
		return args[0]
	})
	got := ParMap(lst, failAtSeven).(*List)
	for i, v := range got.Items {
		if f, failed := AsFailure(v); i == 7 {
			if !failed || f.Message != "error: seven" {
				t.Errorf("element 7: got %v, want the failure", v)
			}
		} else if failed || v != lst.Items[i] {
			t.Errorf("element %d: got %v, want %v", i, v, lst.Items[i])
		}
	}
}

// After ParMap the program is where it is after MapList: at the call, with the
// functions it ran having returned through Returning as generated code does.
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestParMapLeavesThePositionAsMapListDoes(t *testing.T) {
	defer Here(Where())
	inner := NewFuncWithArity("inner", 1, func(args ...Value) Value {
		caller := Where()
		Here("inner.wsk:9:2")
		return Returning(caller, args[0])
	})
	lst := parMapInts(1_000)

	Here("caller.wsk:4:7")
	MapList(lst, inner)
	afterMapList := Where()

	Here("caller.wsk:4:7")
	ParMap(lst, inner)
	if got := Where(); got != afterMapList {
		t.Errorf("after ParMap the position is %q, after MapList %q", got, afterMapList)
	}
}

func TestParMapRefusesWhatIsNotAListOrAFunc(t *testing.T) {
	t.Parallel()
	if _, ok := defectAsFailure(func() Value { return ParMap(NewInt(1), squarePlusOne) }).(*Failure); !ok {
		t.Error("ParMap over an Int should be a defect")
	}
	if _, ok := defectAsFailure(func() Value { return ParMap(parMapInts(3), NewInt(1)) }).(*Failure); !ok {
		t.Error("ParMap of an Int should be a defect")
	}
}

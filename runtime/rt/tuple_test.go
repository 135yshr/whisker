package rt_test

import (
	"testing"

	rt "github.com/135yshr/whisker/runtime/rt"
)

func TestTuplePrintsLikeAList(t *testing.T) {
	t.Parallel()
	tup := rt.NewTuple(rt.NewInt(1), rt.NewString("a"), rt.NewTuple(rt.NewBool(true), rt.NewUnit()))
	if got, want := tup.String(), "(1, a, (true, ()))"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := rt.NewList(rt.NewInt(1), rt.NewString("a")).String(), "[1, a]"; got != want {
		t.Errorf("a list prints %q, want %q: a tuple prints its strings the same way", got, want)
	}
}

func TestTuplesCompareByValue(t *testing.T) {
	t.Parallel()
	mk := func(a int64, s string) rt.Value { return rt.NewTuple(rt.NewInt(a), rt.NewString(s)) }
	for _, tc := range []struct {
		a, b rt.Value
		want bool
	}{
		{mk(1, "a"), mk(1, "a"), true},
		{mk(1, "a"), mk(2, "a"), false},
		{mk(1, "a"), mk(1, "b"), false},
		{rt.NewTuple(rt.NewInt(1), rt.NewInt(2)), rt.NewTuple(rt.NewInt(1), rt.NewInt(2), rt.NewInt(3)), false},
	} {
		got := rt.Equal(tc.a, tc.b).(*rt.Bool).Val
		if got != tc.want {
			t.Errorf("%s == %s is %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	if rt.NotEqual(mk(1, "a"), mk(1, "a")).(*rt.Bool).Val {
		t.Error("equal tuples are not unequal")
	}
}

func TestMatchTupleAndElements(t *testing.T) {
	t.Parallel()
	tup := rt.NewTuple(rt.NewInt(1), rt.NewInt(2))
	if !rt.MatchTuple(tup, 2) || rt.MatchTuple(tup, 3) || rt.MatchTuple(rt.NewList(rt.NewInt(1), rt.NewInt(2)), 2) {
		t.Error("a tuple matches only a tuple of its own size")
	}
	if got := rt.TupleElem(tup, 1).(*rt.Int).Val; got != 2 {
		t.Errorf("element 1 is %d", got)
	}
	if rt.TupleOf(tup, 2) != rt.Value(tup) {
		t.Error("TupleOf answers the tuple itself")
	}
	for name, f := range map[string]func(){
		"wrong size":      func() { rt.TupleOf(tup, 3) },
		"not a tuple":     func() { rt.TupleOf(rt.NewInt(1), 2) },
		"element missing": func() { rt.TupleElem(tup, 5) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: want a defect", name)
				}
			}()
			f()
		}()
	}
}

func tupleOk(n int64) rt.Value   { return rt.Ok(rt.NewInt(n)) }
func tupleErr(s string) rt.Value { return rt.Err(rt.NewString(s)) }

func TestPartitionSplitsAndKeepsOrder(t *testing.T) {
	t.Parallel()
	got := rt.Partition(rt.NewList(tupleOk(1), tupleErr("a"), tupleOk(2), tupleErr("b"), tupleOk(3)))
	if want := "([1, 2, 3], [a, b])"; got.String() != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := rt.Partition(rt.NewList()); got.String() != "([], [])" {
		t.Errorf("partition of nothing is %s", got)
	}
}

func TestPartitionOfAnythingButResultsIsADefect(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]rt.Value{
		"a list of ints": rt.NewList(rt.NewInt(1)),
		"not a list":     rt.NewInt(1),
		"an option":      rt.Some(rt.NewInt(1)),
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: want a defect", name)
				}
			}()
			if f, ok := rt.Partition(v).(*rt.Failure); ok {
				panic(f.Msg())
			}
		}()
	}
}

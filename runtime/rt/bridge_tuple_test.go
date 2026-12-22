package rt_test

import (
	"net"
	"strings"
	"testing"

	rt "github.com/135yshr/whisker/runtime/rt"
)

// Several results of a Go function, with no out-parameter, come back as a
// tuple: the same shape the out-parameters give, and the one the checker types.
func TestSeveralGoResultsAreATuple(t *testing.T) {
	t.Parallel()
	got := rt.CallGo("strings.Cut", strings.Cut, rt.NewString("a=b"), rt.NewString("="))
	tup, ok := got.(*rt.Tuple)
	if !ok {
		t.Fatalf("got a %s, want a Tuple", got.Type())
	}
	if len(tup.Elems) != 3 || tup.Elems[0].String() != "a" || tup.Elems[1].String() != "b" || tup.Elems[2].String() != "true" {
		t.Errorf("got %s", tup)
	}
}

func TestSeveralGoResultsAndAnErrorAreAnOkOfATuple(t *testing.T) {
	t.Parallel()
	got := rt.CallGo("net.SplitHostPort", net.SplitHostPort, rt.NewString("example.com:80"))
	inner := rt.UnwrapOr(got, rt.NewUnit())
	tup, ok := inner.(*rt.Tuple)
	if !ok {
		t.Fatalf("got a %s inside the Ok, want a Tuple", inner.Type())
	}
	if len(tup.Elems) != 2 || tup.Elems[0].String() != "example.com" || tup.Elems[1].String() != "80" {
		t.Errorf("got %s", tup)
	}
}

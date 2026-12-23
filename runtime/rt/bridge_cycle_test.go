package rt_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
)

// A map or slice that holds itself is met again through its interface and must
// be held, not read to the depth limit down every branch.
func TestAContainerThatHoldsItselfIsRead(t *testing.T) {
	t.Parallel()
	m := map[string]any{}
	m["a"], m["b"] = m, m
	s := make([]any, 2)
	s[0], s[1] = s, s

	done := make(chan struct{})
	go func() {
		defer close(done)
		got := rt.CallGo("map", func() map[string]any { return m })
		_ = got.String()
		got = rt.CallGo("slice", func() []any { return s })
		_ = got.String()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("reading a self-referencing container did not end")
	}

	// A small container with nothing cyclic reads as before, shared parts included.
	shared := []any{1}
	got := rt.CallGo("acyclic", func() []any { return []any{shared, shared} })
	if got.String() != "[[1], [1]]" {
		t.Errorf("got %q", got.String())
	}
}

// Parts shared without any cycle still fan out to every path through them. Past
// a budget, what is left is held rather than read two to the thirtieth times.
// Not parallel: asserts that reading takes under 2s, which other tests' load would break.
func TestSharedPartsAreNotReadOnceForEveryPath(t *testing.T) {
	var v any = []any{1}
	for range 30 {
		v = []any{v, v}
	}
	start := time.Now()
	got := rt.CallGo("shared", func() any { return v })
	if got.Type() != "List" {
		t.Fatalf("got %s", got.Type())
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %s", d)
	}
}

// A method that needs an address, called on a value held whole, runs on a copy;
// the answer is that copy read afresh, not the handle that never changed.
func TestACopiedReceiverIsReadAfreshAfterAMethodChangedIt(t *testing.T) {
	t.Parallel()
	made := rt.CallGo("parse", func() netip.Addr { return netip.MustParseAddr("127.0.0.1") })
	got := rt.CallMember(made, "unmarshal_text", rt.NewList(
		rt.NewInt(49), rt.NewInt(48), rt.NewInt(46), rt.NewInt(48),
		rt.NewInt(46), rt.NewInt(48), rt.NewInt(46), rt.NewInt(49)))
	if got.Type() == "Failure" {
		t.Fatalf("failed: %s", got)
	}
	if got.String() == made.String() {
		t.Errorf("still says %q, want the updated address", got.String())
	}
}

package rt_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestAPointerToAUIntIsReadAndKeptAndReadAgain(t *testing.T) {
	t.Parallel()
	n := uint64(5)
	made := rt.CallGo("count", func() *uint64 { return &n })
	if !strings.HasPrefix(made.String(), "<*uint64 #") {
		t.Fatalf("got %s %q", made.Type(), made.String())
	}
	n = 9
	got := rt.CallGo("read", func(p *uint64) uint64 { return *p }, made)
	if got.String() != "9" {
		t.Errorf("handed on: got %q", got.String())
	}
	if deref := rt.CallMember(made, "deref"); deref.String() != "9" {
		t.Errorf("deref: got %q", deref.String())
	}
}

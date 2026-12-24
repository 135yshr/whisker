package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestGuardReportsAModelAddedRemovedOrChanged(t *testing.T) {
	t.Parallel()
	const head = "import go \"example.com/m/db\"\n\ntype S struct { n Int }\n\n"
	const model = "model db.Store for S\n  get = dbGet\n  put = dbPut\n\n"
	const funcs = "limit := 3\n\nfn dbGet(s S) (S, Int) { (s, found(s)) }\n\n" +
		"fn found(s S) Int { if s.n < limit { s.n } else { limit } }\n\n" +
		"fn dbPut(s S, n Int) (S, Unit) { ({s | n: n}, ()) }\n"
	base := head + model + funcs
	change := func(old, new string) string { return strings.Replace(base, old, new, 1) }
	for _, c := range []struct {
		name, old, new string
		want           []string
	}{
		{"unchanged", base, base, nil},
		{"laid out otherwise", base, change("fn found(s S) Int {", "// The count.\nfn found(s S) Int {\n"), nil},
		{"lines in another order", base, change("  get = dbGet\n  put = dbPut\n", "  put = dbPut\n  get = dbGet\n"), nil},
		{"added", head + funcs, base, []string{"f.wsk: model db.Store added, which proofs may rest on"}},
		{"removed", base, head + funcs, []string{"f.wsk: model db.Store removed"}},
		{"a method dropped", base, change("  put = dbPut\n", ""), []string{"f.wsk: model db.Store: bound otherwise: get = dbGet, put = dbPut, now get = dbGet"}},
		{"another state", base, change("for S\n", "for T\n"), []string{"f.wsk: model db.Store: the type of its state changed"}},
		{"a body changed", base, change("(s, found(s))", "(s, 0)"), []string{"f.wsk: model db.Store: dbGet changed, which proofs rest on"}},
		{"a function it calls changed", base, change("{ limit } }", "{ 0 } }"), []string{"f.wsk: model db.Store: found changed, which proofs rest on"}},
		{"a binding it reads changed", base, change("limit := 3", "limit := 0"), []string{"f.wsk: model db.Store: limit changed, which proofs rest on"}},
	} {
		got := guardCompare("f.wsk", parseGuard(t, c.old), parseGuard(t, c.new))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A model in a test file may call a function of the source file, which is
// then what proofs rest on, though the test file did not change.
func TestGuardReportsAChangeToWhatATestFilesModelCalls(t *testing.T) {
	t.Parallel()
	before := "fn found(n Int) Int { n }\n"
	after := "fn found(n Int) Int { 0 }\n"
	tests := "import go \"example.com/m/db\"\n\nmodel db.Store for Int\n  get = dbGet\n\nfn dbGet(s Int) (Int, Int) { (s, found(s)) }\n"
	got := guardModelsOfTests("f.wsk", parseGuard(t, tests), parseGuard(t, before), parseGuard(t, after))
	want := []string{"f.wsk: model db.Store: found changed, which proofs rest on"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

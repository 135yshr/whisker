package cli

import (
	"path/filepath"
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
	const imp = "import go \"example.com/m/db\"\n\nmodel db.Store for "
	contract := imp + "Int\n  get = dbGet\n\nfn dbGet(s Int) (Int, Int)\n  requires allowed(s)\n{ (s, s) }\n\n" +
		"fn allowed(n Int) Bool { n >= 0 }\n"
	fields := imp + "S\n  put = dbPut\n\ntype S struct { a Int, b Int }\n\nfn dbPut(s S, n Int) (S, Unit) { (S(n, 0), ()) }\n"
	sum := imp + "Int\n  get = dbGet\n\ntype Mode struct { On, Off }\n\n" +
		"fn dbGet(s Int) (Int, Int) { (s, pick(On)) }\n\nfn pick(m Mode) Int { 1 }\n"
	pair := imp + "Int\n  get = dbGet\n\n(limit, _) := (3, 0)\n\nfn dbGet(s Int) (Int, Int) { (s, limit) }\n"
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
		{"a contract's function changed", contract, strings.Replace(contract, "n >= 0", "n >= 1", 1), []string{"f.wsk: allowed changed, which is used by the contract of dbGet", "f.wsk: model db.Store: allowed changed, which proofs rest on"}},
		{"the state's fields reordered", fields, strings.Replace(fields, "a Int, b Int", "b Int, a Int", 1), []string{"f.wsk: model db.Store: S changed, which proofs rest on"}},
		{"a sum type's variants reordered", sum, strings.Replace(sum, "On, Off", "Off, On", 1), []string{"f.wsk: model db.Store: Mode changed, which proofs rest on"}},
		{"a destructured binding changed", pair, strings.Replace(pair, "(3, 0)", "(0, 0)", 1), []string{"f.wsk: model db.Store: limit changed, which proofs rest on"}},
	} {
		got := guardCompare("f.wsk", parseGuard(t, c.old), parseGuard(t, c.new))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The source file and its test file are one program: a model of either rests
// on the definitions of both, as they were at each revision, whichever of the
// two files guard is given.
func TestGuardComparesAFileWithItsTestFileAtEachRevision(t *testing.T) {
	t.Parallel()
	const source = "fn found(n Int) Int { n }\n"
	const tests = "import go \"example.com/m/db\"\n\nmodel db.Store for Int\n  get = dbGet\n\n" +
		"fn dbGet(s Int) (Int, Int) { (s, found(s)) }\n"
	changedSource := strings.Replace(source, "{ n }", "{ 0 }", 1)
	changedTests := strings.Replace(tests, "(s, found(s))", "(s, 0)", 1)
	for _, c := range []struct {
		name, source, tests string
		args                []string
		want                string
	}{
		{"the source changed, the source given", changedSource, tests, []string{"f.wsk"}, "f.wsk: model db.Store: found changed"},
		{"the source changed, the test file given", changedSource, tests, []string{"f_test.wsk"}, "f_test.wsk: model db.Store: found changed"},
		{"the test file changed, the source given", source, changedTests, []string{"f.wsk"}, "f.wsk: model db.Store: dbGet changed"},
		{"the test file changed, both given", source, changedTests, []string{"f.wsk", "f_test.wsk"}, "f.wsk: model db.Store: dbGet changed"},
		{"the source changed, both given", changedSource, tests, []string{"f.wsk", "f_test.wsk"}, "f.wsk: model db.Store: found changed"},
		{"the source changed, no file given", changedSource, tests, nil, "f.wsk: model db.Store: found changed"},
		{"the test file emptied", source, "", []string{"f.wsk"}, "f.wsk: model db.Store removed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := guardRepo(t, map[string]string{"f.wsk": source, "f_test.wsk": tests})
			writeGuardFile(t, dir, "f.wsk", c.source)
			writeGuardFile(t, dir, "f_test.wsk", c.tests)
			args := []string{"-since", "HEAD"}
			for _, name := range c.args {
				args = append(args, filepath.Join(dir, name))
			}
			out, errs, code := guardIn(t, dir, args...)
			// A file given by its path is shown by it.
			if code != 1 || strings.Count(out, "model db.Store") != 1 || !strings.Contains(out, c.want) {
				t.Errorf("code %d, got %q, want one line on the model with %q\n%s", code, out, c.want, errs)
			}
		})
	}
}

// A test file that does not parse hides its models, so guard fails.
func TestGuardFailsWhenTheTestFileDoesNotParse(t *testing.T) {
	t.Parallel()
	dir := guardRepo(t, map[string]string{"f.wsk": "fn found(n Int) Int { n }\n"})
	writeGuardFile(t, dir, "f_test.wsk", "fn (\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD", filepath.Join(dir, "f.wsk"))
	if code != 1 || !strings.Contains(errs, "f_test.wsk") {
		t.Errorf("code %d, want a failure that names f_test.wsk:\n%s%s", code, out, errs)
	}
}

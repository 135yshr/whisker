package cli

import (
	"strings"
	"testing"
)

// A contract that reads the same is about other values once a Go type it names
// is another, and is reported (#354). A type that holds the values it held is
// not.
func TestGuardComparesTheGoTypesAContractIsAbout(t *testing.T) {
	t.Parallel()
	const head = "import go \"example.com/app/calc\"\n\n"
	const result = "fn f(n Int) calc.Size\n  ensures result != 0\n{ 1 }\n"
	const field = "fn f(p calc.P) Int\n  ensures result == p.N\n{ p.N }\n"
	for _, c := range []struct {
		name, was, now, wsk string
		// want is what is reported, "" when nothing is.
		want string
	}{
		{"an alias", "type Size = uint", "type Size = int", result,
			"main.wsk: Go type calc.Size changed since HEAD (uint is now int), which is used by the contract of f"},
		{"a defined type", "type Size uint", "type Size int", result,
			"(example.com/app/calc.Size: uint is now int)"},
		{"a field's type", "type P struct{ N int; M uint }", "type P struct{ N int; M int }", field,
			"field M: uint is now int"},
		{"a field removed", "type P struct{ N, M int }", "type P struct{ N int }", field,
			"field M is removed"},
		{"a pointer", "type P struct{ N int }\ntype Q = P", "type P struct{ N int }\ntype Q = *P",
			"fn f(p calc.Q) Int\n  ensures result == 0\n{ 0 }\n", "is now *example.com/app/calc.P"},
		{"inside Whisker's types", "type Size = uint", "type Size = int",
			"type S = calc.Size\ntype T struct { s List[S] }\n\nfn f(t T) Int\n  ensures result == 0\n{ 0 }\n",
			"Go type calc.Size changed since HEAD (uint is now int), which is used by the contract of f"},
		{"a type's clauses", "type Size = uint", "type Size = int",
			"type T struct { s calc.Size }\n  requires s != 0\n", "which is used by the clauses of T"},
		{"a property's inputs", "type Size = int", "type Size = uint",
			"fn propF(n calc.Size) {\n  assertEq(n, n)\n}\n", "which is used by the property propF"},
		{"a conversion in a clause", "type Size = uint", "type Size = int",
			"fn f(n Int) Bool\n  ensures result == (calc.Size(1).string() == \"1\")\n{ true }\n",
			"Go type calc.Size changed since HEAD (uint is now int), which is used by the contract of f"},
		{"a method added to an interface taken", "type I interface{ A() int }",
			"type I interface{ A() int; B() int }",
			"fn f(r calc.I) Int\n  ensures result == 0\n{ 0 }\n", "method B is added"},
		{"an unexported field renamed", "type P struct{ N int; a int }", "type P struct{ N int; b int }", field, ""},
		{"blank fields", "type P struct{ _ int; N int; _ int }", "type P struct{ _ int; N int; _ int }\n\nfunc Z() {}", field, ""},
		{"int made int64", "type Size = int", "type Size = int64", result, ""},
		{"an alias of an alias", "type Size = uint", "type base = uint\ntype Size = base", result, ""},
		{"byte made uint8", "type Size = byte", "type Size = uint8", result, ""},
		{"a field and a method added", "type P struct{ N int }",
			"type P struct{ N, M int }\nfunc (P) X() int { return 0 }", field, ""},
		{"a type that holds itself", "type P struct{ Next *P; N int }",
			"type P struct{ Next *P; N int }\n\nfunc Z() {}", field, ""},
		{"a type no contract names", "type Size = uint\ntype O = int", "type Size = uint\ntype O = string", result, ""},
		{"a function with no contract", "type Size = uint", "type Size = int", "fn f(n Int) calc.Size { 1 }\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			offlineGo(t)
			dir := guardRepo(t, map[string]string{
				"go.mod":       "module example.com/app\n\ngo 1.27\n",
				"calc/calc.go": "package calc\n\n" + c.was + "\n",
				"main.wsk":     head + c.wsk,
			})
			writeGuardFile(t, dir, "calc/calc.go", "package calc\n\n"+c.now+"\n")
			out, errs, code := guardIn(t, dir, "-since", "HEAD")
			if c.want == "" {
				if code != 0 || strings.Contains(out, "Go type") {
					t.Errorf("reported a change of no value; code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
				}
				return
			}
			if code != 1 || !strings.Contains(out, c.want) {
				t.Errorf("missing %q; code %d\nstdout:\n%s\nstderr:\n%s", c.want, code, out, errs)
			}
		})
	}
}

package whisker

import "testing"

// Whatever the source, the parser answers: a program, or errors of which no
// more than a parse gives are kept.
func FuzzParse(f *testing.F) {
	for _, src := range []string{
		"fn f(x Int) Int { x }\n", "type A {\n  x Int\n}\n", "fn f( {\n", "match x { case 1 => 2 }",
		"print(\"abc)\n", "/* abc", "x := (\n}\n]\n=> x += 1\n", "if a or b {\n} elif c {",
	} {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		prog, errs := Parse(src, "a.wsk")
		if (prog == nil) != (len(errs) > 0) {
			t.Errorf("%q: program %v with %d errors", src, prog != nil, len(errs))
		}
	})
}

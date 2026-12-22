package linter

import "testing"

// The shadowing rule looks for a name taken from a builtin wherever an
// expression can hold a lambda. Each case hides one parameter called len in a
// different shape of expression and expects it to be found exactly once.
func TestAShadowingNameIsFoundInEveryShapeOfExpression(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"a list":       "a := [fn(len) { len }]\nprint(a)",
		"a tuple":      "a := (fn(len) { len }, 1)\nprint(a)",
		"an index":     "a := [fn(len) { len }][0]\nprint(a)",
		"a pipe":       "a := 1 |> fn(len) { len }\nprint(a)",
		"a unary":      "a := -(fn(len) { len })(1)\nprint(a)",
		"a binary":     "a := (fn(len) { len })(1) + 1\nprint(a)",
		"a call":       "a := print(fn(len) { len })\nprint(a)",
		"a try":        "a := (fn(len) { len })(1)?\nprint(a)",
		"a match arm":  "a := match 1 {\n  n => (fn(len) { len })(n),\n}\nprint(a)",
		"a match test": "a := match (fn(len) { len })(1) {\n  n => n,\n}\nprint(a)",
		"a guard":      "a := match 1 {\n  n if (fn(len) { len })(n) == 1 => n,\n  _ => 0,\n}\nprint(a)",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			diags := only(lint(t, src), "shadows-builtin")
			if len(diags) != 1 {
				t.Fatalf("expected one shadows-builtin diagnostic, got %d: %v", len(diags), diags)
			}
		})
	}
}

func TestLintingNothingReportsNothing(t *testing.T) {
	t.Parallel()
	var none *Linter
	if got := none.Lint(parse(t, "print(1)")); got != nil {
		t.Errorf("a nil linter reported %v", got)
	}
	if got := New().Lint(nil); got != nil {
		t.Errorf("a nil program reported %v", got)
	}
}

// Diagnostics come back in the order a reader walks the file: by line, then
// column, then rule name.
func TestDiagnosticsAreOrderedByLineColumnAndRule(t *testing.T) {
	t.Parallel()
	diags := lint(t, "len := 1\nmap := 2\nx := fn() {}\nprint(len, map)")
	for i := 1; i < len(diags); i++ {
		a, b := diags[i-1], diags[i]
		switch {
		case a.Pos.Line != b.Pos.Line:
			if a.Pos.Line > b.Pos.Line {
				t.Errorf("line %d comes before line %d", a.Pos.Line, b.Pos.Line)
			}
		case a.Pos.Column != b.Pos.Column:
			if a.Pos.Column > b.Pos.Column {
				t.Errorf("column %d comes before column %d on line %d", a.Pos.Column, b.Pos.Column, a.Pos.Line)
			}
		case a.Rule > b.Rule:
			t.Errorf("rule %s comes before %s at one position", a.Rule, b.Rule)
		}
	}
	if len(diags) < 2 {
		t.Fatalf("expected at least two diagnostics to order, got %v", diags)
	}
}

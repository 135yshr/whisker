package compiler

import (
	"strings"
	"testing"
)

// What `go build` says of a program's mistake with a Go package is about a file
// nobody wrote. It is said at the place the program wrote it instead.
func TestBuildErrorsAboutGoPackagesAreSaidInTheProgramsTerms(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, source, goLine, goMsg, want string
	}{
		{
			"a type used as a value",
			"import go u \"net/url\"\nprint(u.values({}).encode())\n",
			`rt.CallGo("u.values", go_u.Values)`,
			"go_u.Values (type) is not an expression",
			"p.wsk:2:7: error: u.values is a Go type, not a value",
		},
		{
			"a constant too big",
			"import go \"math\"\nprint(math.MaxUint64)\n",
			`rt.FromGo(go_math.MaxUint64)`,
			"cannot use go_math.MaxUint64 (untyped int constant 18446744073709551615) as int value in argument to rt.FromGo (overflows)",
			"p.wsk:2:7: error: math.MaxUint64 is 18446744073709551615, which does not fit in an Int",
		},
		{
			"a generic function",
			"import go \"slices\"\nprint(slices.contains([1], 1))\n",
			`rt.CallGo("slices.contains", go_slices.Contains)`,
			"in call to rt.CallGo, cannot infer S (declared at $GOROOT/src/slices/slices.go:117:15)",
			"p.wsk:2:7: error: slices.contains is a generic function",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			goCode := "package main\n" + tt.goLine + "\n"
			out := "# whisker_build\n./main.go:2:3: " + tt.goMsg + "\n"
			got := explainBuildErrors(out, goCode, map[string]string{"p.wsk": tt.source}, nil, "p.wsk")
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want it to contain %q", got, tt.want)
			}
			if strings.Contains(got, "main.go") {
				t.Errorf("still names the generated file: %q", got)
			}
		})
	}

	// In a program of several files the package can have another name than the
	// one its file writes, and the name another file gives something else.
	got := explainBuildErrors("./main.go:2:3: go_u2.Values (type) is not an expression\n", "package main\nx\n",
		map[string]string{"a.wsk": "u.values\n", "b.wsk": "\nu.values\n"},
		map[string]map[string]string{"b.wsk": {"u2.": "u."}}, "a.wsk")
	if want := "b.wsk:2:1: error: u.values is a Go type"; !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	// Anything else is left as Go said it.
	other := "./main.go:2:3: undefined: nope\n"
	if got := explainBuildErrors(other, "package main\nx\n", nil, nil, "p.wsk"); got != other {
		t.Errorf("rewrote %q as %q", other, got)
	}
}

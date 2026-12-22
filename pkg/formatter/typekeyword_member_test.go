package formatter

import "testing"

func TestFormatMinusAfterOrdinaryMemberIsUnchanged(t *testing.T) {
	t.Parallel()
	const src = "r := 3\nprint(r.size - 1)\n"
	if got := format(t, src); got != src {
		t.Errorf("got:\n%s\nwant:\n%s", got, src)
	}
}

// The types Whisker names are PascalCase: a `-` after one in a type position
// is unary.
func TestFormatWhiskerMinusAfterATypeIsUnary(t *testing.T) {
	t.Parallel()
	const src = "x Int := -1\nfn f(a Int) Int {\n  -1\n}\n"
	if got := format(t, src); got != src {
		t.Errorf("got:\n%s\nwant:\n%s", got, src)
	}
}

// In Whisker `int` is no keyword (the type is `Int`), so `r.int - 1` is a
// binary minus, as any member's is.
func TestFormatWhiskerMinusAfterIntMember(t *testing.T) {
	t.Parallel()
	const src = "r := 3\nprintln(r.int - 1)\nprintln(r.uint - 1)\n"
	if got := FormatSource(src, "t.wsk"); got != src {
		t.Errorf("got:\n%s\nwant:\n%s", got, src)
	}
}

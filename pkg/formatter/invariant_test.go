package formatter

import "testing"

func TestFormatInvariant(t *testing.T) {
	t.Parallel()
	want := "import go \"example.com/m/lib\"\n\ninvariant lib.sum at \"lib/lib.go:12\"\n  s >= 0 && i <= len(xs)\n\nfn f() Int { 1 }\n"
	for _, input := range []string{
		want,
		"import go \"example.com/m/lib\"\n\ninvariant lib.sum at \"lib/lib.go:12\"\ns >= 0 && i <= len(xs)\n\nfn f() Int { 1 }\n",
		"import go \"example.com/m/lib\"\n\ninvariant lib.sum at \"lib/lib.go:12\" s >= 0 && i <= len(xs)\n\nfn f() Int { 1 }\n",
	} {
		if got := format(t, input); got != want {
			t.Errorf("%q:\ngot:\n%s\nwant:\n%s", input, got, want)
		}
	}
}

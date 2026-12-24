package formatter

import "testing"

// A model is laid out with its lines one step in, and what it writes is left
// as it is: its = binds nothing, its interface keeps its capital, and error is
// the type of a Go error.
func TestFormatModel(t *testing.T) {
	t.Parallel()
	want := "model bank.Counter for Dict[Int]\n  get = tallyGet\n  // why\n  add = tallyAdd\n\nfn f(e error) Int { 1 }\n"
	for _, input := range []string{
		want,
		"model   bank.Counter for Dict[Int]\nget=tallyGet\n      // why\n      add  =  tallyAdd\n\nfn f(e error) Int { 1 }\n",
	} {
		if got := format(t, input); got != want {
			t.Errorf("%q:\ngot:\n%s\nwant:\n%s", input, got, want)
		}
		if got := FormatSource(input, "main.wsk"); got != want {
			t.Errorf("FormatSource %q:\ngot:\n%s\nwant:\n%s", input, got, want)
		}
	}
}

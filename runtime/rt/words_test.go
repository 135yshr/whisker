package rt

import "testing"

// Values print in Whisker's words: a function as fn, an error value as its
// message, the unit value as (). A Failure's type is called Failure.
func TestValuesPrintInWhiskersWords(t *testing.T) {
	t.Parallel()
	if got := NewFunc("f", func(...Value) Value { return nil }).String(); got != "<fn f>" {
		t.Errorf("a Func prints %q, want %q", got, "<fn f>")
	}
	f := &Failure{Message: "error: Division by zero"}
	if got := f.Type(); got != "Failure" {
		t.Errorf("a Failure's type is %q, want %q", got, "Failure")
	}
	if got := f.String(); got != "error: Division by zero" {
		t.Errorf("an error prints %q", got)
	}
	if got := NewUnit().String(); got != "()" {
		t.Errorf("unit prints %q", got)
	}
}

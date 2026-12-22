package interpreter

import "testing"

// `_` runs its value and binds nothing: it may be written again in one scope,
// at the top level and in a function, and nothing is left behind to read.
func TestDiscardRunsItsValueAndBindsNothing(t *testing.T) {
	t.Parallel()
	const src = `effect fn note(n Int) Int {
  print("noted", n)
  n
}

effect fn f() {
  _ := note(1)
  _ := note(2)
}

_ := note(3)
_ := note(4)
f()
`
	got, err := runErr(t, src)
	if err != nil {
		t.Fatal(err)
	}
	if want := "noted 3\nnoted 4\nnoted 1\nnoted 2\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}

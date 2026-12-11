package meowrt

import "testing"

// TestWordsNameTheProgramsDialect: with a dialect's words in use, runtime
// messages say its words for types; without them, meow's.
func TestWordsNameTheProgramsDialect(t *testing.T) {
	t.Cleanup(func() { UseWords(nil) })
	check := func(want map[string]string) {
		t.Helper()
		if got := NewFunc("f", func(...Value) Value { return nil }).String(); got != "<"+want["meow"]+" f>" {
			t.Errorf("a Func prints %q, want %q", got, "<"+want["meow"]+" f>")
		}
		if got := (&Furball{Message: "x"}).Type(); got != want["Furball"] {
			t.Errorf("a Furball's type is %q, want %q", got, want["Furball"])
		}
	}
	check(map[string]string{"meow": "meow", "Furball": "Furball"})
	UseWords(map[string]string{"meow": "fn", "Furball": "Error"})
	check(map[string]string{"meow": "fn", "Furball": "Error"})
	UseWords(nil)
	check(map[string]string{"meow": "meow", "Furball": "Furball"})
}

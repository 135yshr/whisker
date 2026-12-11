package builtins_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/builtins"
)

func TestKnownAnswersForABuiltinAndNothingElse(t *testing.T) {
	for _, name := range []string{"print", "len", "replace", "seed"} {
		if !builtins.Known(name) {
			t.Errorf("%s is a builtin, want Known to say so", name)
		}
	}
	for _, name := range []string{"", "values", "Len", "file.snoop"} {
		if builtins.Known(name) {
			t.Errorf("%s is not a builtin, want Known to say so", name)
		}
	}
}

func TestArityAnswersTheCountAndWhetherThereIsOne(t *testing.T) {
	for name, want := range map[string]int{
		"len":     1,
		"pad":     2,
		"replace": 3,
		"print":   builtins.Variadic,
	} {
		got, ok := builtins.Arity(name)
		if !ok {
			t.Errorf("%s is a builtin, want an arity for it", name)
			continue
		}
		if got != want {
			t.Errorf("%s takes %d, want %d", name, got, want)
		}
	}
	if _, ok := builtins.Arity("values"); ok {
		t.Error("values is not a builtin, want no arity for it")
	}
}

func TestWrongRefusesOnlyACountItCanJudge(t *testing.T) {
	cases := []struct {
		name  string
		got   int
		want  int
		wrong bool
	}{
		{"len", 1, 1, false},
		{"len", 0, 1, true},
		{"len", 2, 1, true},
		{"replace", 3, 3, false},
		// A builtin that takes what it is given has no count to be wrong about.
		{"print", 0, builtins.Variadic, false},
		{"print", 7, builtins.Variadic, false},
		// Neither has a name that is no builtin: refusing it is not this
		// table's to do, and something else has already said it is undefined.
		{"values", 2, 0, false},
	}
	for _, c := range cases {
		want, wrong := builtins.Wrong(c.name, c.got)
		if wrong != c.wrong {
			t.Errorf("Wrong(%q, %d) says wrong=%v, want %v", c.name, c.got, wrong, c.wrong)
		}
		if wrong && want != c.want {
			t.Errorf("Wrong(%q, %d) wants %d, want %d", c.name, c.got, want, c.want)
		}
	}
}

// Every builtin takes a number of arguments that a program could actually
// write. A negative count other than Variadic would have genBuiltinValue
// building a Go call with a negative number of arguments.
func TestEveryArityIsAWritableCount(t *testing.T) {
	for _, name := range builtins.Names() {
		n, _ := builtins.Arity(name)
		if n < 0 && n != builtins.Variadic {
			t.Errorf("%s takes %d arguments, which is no count at all", name, n)
		}
	}
}

// The decoders: four constants, which are values and not called, and the
// functions that build, combine and apply them.
var decoderBuiltins = map[string]int{
	"asInt": 0, "asFloat": 0, "asString": 0, "asBool": 0,
	"asList": 1, "asDict": 1, "field": 2, "optionalField": 2,
	"decode": 2, "decodeMap": 2, "decodeAndThen": 2, "decodeSucceed": 1, "decodeFail": 1, "decodeOneOf": 1,
	"decodeMap2": 3, "decodeMap3": 4, "decodeMap4": 5, "decodeMap5": 6,
	"decodeMap6": 7, "decodeMap7": 8, "decodeMap8": 9,
}

func TestTheDecoderBuiltinsAreInTheTableWithTheirArities(t *testing.T) {
	if len(decoderBuiltins) != 21 {
		t.Fatalf("the list holds %d decoder builtins, want 21", len(decoderBuiltins))
	}
	for name, arity := range decoderBuiltins {
		b, ok := builtins.Lookup(name)
		if !ok {
			t.Errorf("%s is not a builtin", name)
			continue
		}
		if b.Arity != arity {
			t.Errorf("%s takes %d, want %d", name, b.Arity, arity)
		}
		if b.Purity != builtins.Pure {
			t.Errorf("%s is not pure", name)
		}
		if b.Go == "" || (b.Run == nil && !b.Const) {
			t.Errorf("%s has no Go name (%q) or nothing to run", name, b.Go)
		}
	}
}

func TestOnlyTheFourScalarDecodersAreConstants(t *testing.T) {
	want := map[string]bool{"asInt": true, "asFloat": true, "asString": true, "asBool": true}
	for _, name := range builtins.Names() {
		b, _ := builtins.Lookup(name)
		if b.Const != want[name] {
			t.Errorf("%s: Const = %v, want %v", name, b.Const, want[name])
		}
		if b.Const && (b.Value == nil || b.Arity != 0) {
			t.Errorf("%s is a constant with value %v and arity %d", name, b.Value, b.Arity)
		}
	}
}

func TestNamesListsEveryBuiltinInOrder(t *testing.T) {
	names := builtins.Names()
	if len(names) == 0 {
		t.Fatal("no builtins at all")
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Fatalf("names are not in order: %q before %q", names[i-1], names[i])
		}
	}
	for _, name := range names {
		if !builtins.Known(name) {
			t.Errorf("Names lists %q but Known does not answer for it", name)
		}
	}
}

func TestEveryBuiltinNamesTheFunctionBothBackendsCall(t *testing.T) {
	for _, name := range builtins.Names() {
		b, ok := builtins.Lookup(name)
		if !ok || b.Name != name {
			t.Fatalf("Lookup(%q) = %+v, %v", name, b, ok)
		}
		if b.Go == "" || (b.Run == nil && !b.Const) {
			t.Errorf("%s has no Go function (%q) or no Run", name, b.Go)
		}
	}
	if b, _ := builtins.Lookup("print"); b.Go != "meow.Nya" {
		t.Errorf("print calls %q, want meow.Nya", b.Go)
	}
}

func TestPurityIsReadOffTheTable(t *testing.T) {
	for name, want := range map[string]builtins.Purity{
		"print":  builtins.Impure,
		"len":    builtins.Pure,
		"map":    builtins.Pure,
		"assert": builtins.Impure,
	} {
		if b, _ := builtins.Lookup(name); b.Purity != want {
			t.Errorf("%s purity = %v, want %v", name, b.Purity, want)
		}
	}
}

// A builtin held as a value has a name to be shown by, and a name nothing
// lists is shown as it is.
func TestShownAnswersTheNameAValueIsShownBy(t *testing.T) {
	for _, name := range builtins.Names() {
		if builtins.Shown(name) == "" {
			t.Errorf("%s is shown as nothing", name)
		}
	}
	if got := builtins.Shown("noSuchBuiltin"); got != "noSuchBuiltin" {
		t.Errorf("an unlisted name is shown as %q, want it as it is", got)
	}
}

// The name a value is shown by leads back to the builtin.
func TestWrittenLeadsBackFromTheShownName(t *testing.T) {
	for _, name := range builtins.Names() {
		shown := builtins.Shown(name)
		if shown == name {
			continue
		}
		if got, ok := builtins.Written(shown); !ok || got != name {
			t.Errorf("Written(%q) = %q, %v; want %q", shown, got, ok, name)
		}
	}
	if got, ok := builtins.Written("noSuchBuiltin"); ok {
		t.Errorf("Written(noSuchBuiltin) = %q, want no builtin", got)
	}
}

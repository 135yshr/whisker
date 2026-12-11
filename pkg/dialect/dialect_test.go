package dialect_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

func TestSpellingAnswersTheWordForAToken(t *testing.T) {
	if got, ok := dialect.Whisker.Spelling(token.LET); !ok || got != "let" {
		t.Errorf("Spelling(LET) = %q, %v; want let", got, ok)
	}
	if _, ok := dialect.Whisker.Spelling(token.TYPE_INT); ok {
		t.Error("Whisker spells TYPE_INT, want no spelling")
	}
}

func TestWhiskerReservesElevenWords(t *testing.T) {
	want := []string{"break", "continue", "else", "fn", "for", "if", "import", "let", "match", "return", "type"}
	got := dialect.Whisker.Keywords()
	if len(got) != len(want) {
		t.Fatalf("Whisker reserves %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Whisker reserves %v, want %v", got, want)
		}
	}
	for _, word := range []string{"nyan", "true", "print", "struct", "in", "pure", "int"} {
		if dialect.Whisker.Lookup(word) != token.IDENT {
			t.Errorf("Whisker reserves %q, want it left a name", word)
		}
	}
}

func TestWhiskerWritesCatNamedBuiltinsInPlainWords(t *testing.T) {
	for name, canonical := range map[string]string{
		"print": "nya", "map": "lick", "filter": "picky",
		"fold": "curl", "len": "len", "assertEq": "expect", "unwrapOr": "settle",
		"flatMap": "knead", "indexOf": "track", "parseInt": "chew_int", "parseFloat": "chew_float",
		"toString": "voice", "toFloat": "fluff", "truncate": "clip",
		"range": "pace", "each": "prowl", "keys": "scent", "get": "snag", "find": "stalk",
	} {
		got, ok := dialect.Whisker.Builtin(name)
		if !ok || got != canonical {
			t.Errorf("Builtin(%q) = %q, %v; want %q", name, got, ok, canonical)
		}
	}
	for _, name := range []string{"nya", "lick", "hiss", "judge", "fail", "try", "is_error", "gag", "is_furball",
		// snake_case is not how Whisker spells a builtin, and a conversion that
		// is not one of the five is not there at all.
		"assert_eq", "unwrap_or", "flat_map", "index_of", "to_string", "to_int", "to_float", "to_bytes", "to_runes", "int", "float", "string"} {
		if _, ok := dialect.Whisker.Builtin(name); ok {
			t.Errorf("%s reaches a builtin in Whisker, want it left to the program", name)
		}
	}
	// Every builtin is named.
	for _, canonical := range builtins.Names() {
		if _, ok := dialect.Whisker.BuiltinName(canonical); !ok {
			t.Errorf("Whisker does not name %s", canonical)
		}
	}
}

// The decoders have a Whisker spelling for every canonical name, and Whisker
// does not reach the canonical one.
func TestWhiskerSpellsTheDecoderBuiltins(t *testing.T) {
	spelled := map[string]string{
		"asInt": "taste_int", "asFloat": "taste_float", "asString": "taste_string", "asBool": "taste_bool",
		"asList": "taste_litter", "asDict": "taste_basket", "field": "sniff_out", "optionalField": "sniff_maybe",
		"decode": "taste", "decodeMap": "taste_map", "decodeAndThen": "taste_then",
		"decodeSucceed": "taste_serve", "decodeFail": "taste_spit", "decodeOneOf": "taste_any",
		"decodeMap2": "taste_map2", "decodeMap3": "taste_map3", "decodeMap4": "taste_map4",
		"decodeMap5": "taste_map5", "decodeMap6": "taste_map6", "decodeMap7": "taste_map7",
		"decodeMap8": "taste_map8",
	}
	if len(spelled) != 21 {
		t.Fatalf("%d spellings, want 21", len(spelled))
	}
	for name, canonical := range spelled {
		got, ok := dialect.Whisker.Builtin(name)
		if !ok || got != canonical {
			t.Errorf("Whisker: Builtin(%q) = %q, %v; want %q", name, got, ok, canonical)
		}
		if _, ok := dialect.Whisker.Builtin(canonical); ok {
			t.Errorf("Whisker reaches %s by its meow name", canonical)
		}
	}
}

// The prefixes that mark a test function are part of the dialect's table.
func TestTestFunctionPrefixes(t *testing.T) {
	want := dialect.Prefixes{Test: "test", Prop: "prop", Fuzz: "fuzz", Output: "example"}
	if got := dialect.Whisker.Prefixes; got != want {
		t.Errorf("Prefixes = %+v, want %+v", got, want)
	}
}

// Whisker has no migration period: the prefixes it dropped are named so that a
// function still written with one can be refused with a rename, in camelCase.
func TestRetiredPrefixes(t *testing.T) {
	for old, want := range map[string]string{
		"catwalk_greeting":  "exampleGreeting",
		"example_greeting":  "exampleGreeting",
		"test_add_numbers":  "testAddNumbers",
		"prop_is_symmetric": "propIsSymmetric",
		"fuzz_parse":        "fuzzParse",
	} {
		if got, ok := dialect.Whisker.RenamedPrefix(old); !ok || got != want {
			t.Errorf("Whisker.RenamedPrefix(%s) = %q, %v; want %s, true", old, got, ok, want)
		}
	}
	for _, name := range []string{"exampleGreeting", "testAdd", "testimony"} {
		if got, ok := dialect.Whisker.RenamedPrefix(name); ok {
			t.Errorf("Whisker.RenamedPrefix(%s) = %q, true; want false", name, got)
		}
	}
}

// A Whisker test is testXxx: the prefix is followed by a capital or a digit, so
// that testimony is no test.
func TestHasPrefix(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		want         bool
	}{
		{"testAdd", "test", true},
		{"test1", "test", true},
		{"test", "test", false},
		{"testimony", "test", false},
		{"attest", "test", false},
	} {
		if got := dialect.HasPrefix(tc.name, tc.prefix); got != tc.want {
			t.Errorf("HasPrefix(%q, %q) = %v, want %v", tc.name, tc.prefix, got, tc.want)
		}
	}
}

func TestCamelAndPascal(t *testing.T) {
	for in, want := range map[string]string{"read_file": "readFile", "a": "a", "x_1": "x1", "alreadyCamel": "alreadyCamel", "_hidden": "hidden"} {
		if got := dialect.Camel(in); got != want {
			t.Errorf("Camel(%q) = %q, want %q", in, got, want)
		}
	}
	if got := dialect.Pascal("add_numbers"); got != "AddNumbers" {
		t.Errorf("Pascal(add_numbers) = %q", got)
	}
}

// [決定] return was removed: the word stays reserved, as the loop
// words do, and only a copy of the dialect for the formatter still reads it as
// the return statement.
func TestTheReturnWordIsRetiredAndOnlyWithReturnReadsIt(t *testing.T) {
	for _, d := range []*dialect.Dialect{dialect.Whisker} {
		if got := d.Lookup(d.ReturnWord); got != token.RETIRED {
			t.Errorf("%s: Lookup(%q) = %v, want RETIRED", d.Name, d.ReturnWord, got)
		}
		old := d.WithReturn()
		if got := old.Lookup(d.ReturnWord); got != token.RETURN {
			t.Errorf("%s: WithReturn().Lookup(%q) = %v, want RETURN", d.Name, d.ReturnWord, got)
		}
		// The copy leaves the dialect itself alone.
		if got := d.Lookup(d.ReturnWord); got != token.RETIRED {
			t.Errorf("%s: WithReturn changed the dialect: Lookup(%q) = %v", d.Name, d.ReturnWord, got)
		}
		if len(old.Keywords()) != len(d.Keywords()) {
			t.Errorf("%s: WithReturn changed the number of reserved words", d.Name)
		}
	}
}

package dialect_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

func TestTermGivesWhiskersWordForWhatTheRuntimeCallsIt(t *testing.T) {
	cases := map[string]string{
		"prey":    "result",
		"beg":     "requires",
		"vow":     "ensures",
		"nobody":  "nobody", // a word with no entry is returned as it is
		"Option":  "Option",
		"__Some":  "__Some",
		"unknown": "unknown",
	}
	for word, want := range cases {
		if got := dialect.Whisker.Term(word); got != want {
			t.Errorf("Term(%q) = %q, want %q", word, got, want)
		}
	}
}

func TestSharedWordStripsTheInternalPrefixOfBuiltInSums(t *testing.T) {
	cases := map[string]string{
		"__Some":   "Some",
		"__None":   "None",
		"__Ok":     "Ok",
		"__Err":    "Err",
		"__Option": "Option",
		"__Result": "Result",
		"__Point":  "__Point", // a prefix on a user name is left alone
		"Some":     "Some",
		"point":    "point",
	}
	for name, want := range cases {
		if got := dialect.SharedWord(name); got != want {
			t.Errorf("SharedWord(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSpellSumWritesABuiltInSumInWhiskersWord(t *testing.T) {
	if got := dialect.Whisker.SpellSum("__Some"); got != "Some" {
		t.Errorf("SpellSum(__Some) = %q, want Some", got)
	}
	if got := dialect.Whisker.SpellSum("point"); got != "point" {
		t.Errorf("SpellSum(point) = %q, want point", got)
	}
	var none *dialect.Dialect
	if got := none.SpellSum("__Err"); got != "Err" {
		t.Errorf("a nil dialect: SpellSum(__Err) = %q, want Err", got)
	}
}

func TestTokenNameIsWhiskersWordOrTheTokensOwnName(t *testing.T) {
	if got := dialect.Whisker.TokenName(token.FUNC); got != "fn" {
		t.Errorf("TokenName(FUNC) = %q, want fn", got)
	}
	if got, want := dialect.Whisker.TokenName(token.PLUS), token.PLUS.String(); got != want {
		t.Errorf("TokenName(PLUS) = %q, want %q", got, want)
	}
}

func TestCamelAndPascalSpellASnakeName(t *testing.T) {
	camel := map[string]string{
		"first_even": "firstEven",
		"firstEven":  "firstEven",
		"_private":   "private",
		"trailing_":  "trailing",
		"_":          "_", // nothing left to spell: returned as it is
		"x":          "x",
	}
	for name, want := range camel {
		if got := dialect.Camel(name); got != want {
			t.Errorf("Camel(%q) = %q, want %q", name, got, want)
		}
	}
	if got := dialect.Pascal("first_even"); got != "FirstEven" {
		t.Errorf("Pascal(first_even) = %q, want FirstEven", got)
	}
}

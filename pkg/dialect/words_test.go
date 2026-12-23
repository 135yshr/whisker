package dialect_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
)

func TestSharedWordStripsTheInternalPrefixOfBuiltInSums(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	if got := dialect.Whisker.TokenName(token.FUNC); got != "fn" {
		t.Errorf("TokenName(FUNC) = %q, want fn", got)
	}
	if got, want := dialect.Whisker.TokenName(token.PLUS), token.PLUS.String(); got != want {
		t.Errorf("TokenName(PLUS) = %q, want %q", got, want)
	}
}

func TestCamelAndPascalSpellASnakeName(t *testing.T) {
	t.Parallel()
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

// Each comparison and each operator of arithmetic has its words, and each
// operator's words take its two operands (#210).
func TestEveryOperatorHasItsEnglish(t *testing.T) {
	t.Parallel()
	w := dialect.Whisker.Reading
	for _, op := range []token.TokenType{token.EQ, token.NEQ, token.LT, token.LTE, token.GT, token.GTE} {
		if w.Compare[op] == "" {
			t.Errorf("no words for %s", op)
		}
	}
	for _, op := range []token.TokenType{token.PLUS, token.MINUS, token.STAR, token.SLASH, token.PERCENT} {
		if strings.Count(w.Arith[op], "%s") != 2 {
			t.Errorf("the words for %s take no two operands: %q", op, w.Arith[op])
		}
	}
	for name, word := range map[string]string{
		"ForEvery": w.ForEvery, "SuchThat": w.SuchThat, "When": w.When, "Returns": w.Returns, "Result": w.Result,
		"Is": w.Is, "True": w.True, "False": w.False, "And": w.And, "Or": w.Or, "Not": w.Not, "Minus": w.Minus,
		"Case": w.Case, "Otherwise": w.Otherwise,
	} {
		if word == "" {
			t.Errorf("no word for %s", name)
		}
	}
}

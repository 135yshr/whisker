package lexer_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/token"
)

// A hexadecimal literal is kept as written, 0x or 0X and digits in either case,
// and a u at its end makes it a UInt even though f is a digit before it.
func TestHexLiteral(t *testing.T) {
	t.Parallel()
	tokens := collect(lexer.New("0x7e 0X7E 0xAbC 0xffu 0XFFFFFFFFFFFFFFFFu 0x0 0755 0", "test.wsk"))
	want := []struct {
		typ token.TokenType
		lit string
	}{
		{token.INT, "0x7e"}, {token.INT, "0X7E"}, {token.INT, "0xAbC"},
		{token.UINT, "0xffu"}, {token.UINT, "0XFFFFFFFFFFFFFFFFu"}, {token.INT, "0x0"},
		{token.INT, "0755"}, {token.INT, "0"}, {token.EOF, ""},
	}
	if len(tokens) != len(want) {
		t.Fatalf("got %d tokens, want %d: %v", len(tokens), len(want), tokens)
	}
	for i, w := range want {
		if tokens[i].Type != w.typ || tokens[i].Literal != w.lit {
			t.Errorf("token[%d] = %v %q, want %v %q", i, tokens[i].Type, tokens[i].Literal, w.typ, w.lit)
		}
	}
}

// A hexadecimal literal runs to the end of the word, so a malformed one is one
// token for the parser to refuse, not a number followed by a name; what ends a
// word ends it, as after any number.
func TestHexLiteralTakesTheWholeWord(t *testing.T) {
	t.Parallel()
	tokens := collect(lexer.New("0x 0xg 0x1g 0xff_ff 0xu 0x7e+1 0x7e.x", "test.wsk"))
	want := []struct {
		typ token.TokenType
		lit string
	}{
		{token.INT, "0x"}, {token.INT, "0xg"}, {token.INT, "0x1g"}, {token.INT, "0xff_ff"},
		{token.UINT, "0xu"},
		{token.INT, "0x7e"}, {token.PLUS, "+"}, {token.INT, "1"},
		{token.INT, "0x7e"}, {token.DOT, "."}, {token.IDENT, "x"},
		{token.EOF, ""},
	}
	if len(tokens) != len(want) {
		t.Fatalf("got %d tokens, want %d: %v", len(tokens), len(want), tokens)
	}
	for i, w := range want {
		if tokens[i].Type != w.typ || tokens[i].Literal != w.lit {
			t.Errorf("token[%d] = %v %q, want %v %q", i, tokens[i].Type, tokens[i].Literal, w.typ, w.lit)
		}
	}
}

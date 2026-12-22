package lexer_test

import (
	"slices"
	"testing"

	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/token"
)

// := is one token, and the colon of a dict literal or a type is still its own.
func TestColonEqualsIsOneToken(t *testing.T) {
	t.Parallel()
	for src, want := range map[string][]token.TokenType{
		"x := 1":        {token.IDENT, token.DEFINE, token.INT, token.EOF},
		"x:=1":          {token.IDENT, token.DEFINE, token.INT, token.EOF},
		"x = 1":         {token.IDENT, token.ASSIGN, token.INT, token.EOF},
		`{"a": 1}`:      {token.LBRACE, token.STRING, token.COLON, token.INT, token.RBRACE, token.EOF},
		"x uint8 := 25": {token.IDENT, token.IDENT, token.DEFINE, token.INT, token.EOF},
	} {
		var got []token.TokenType
		for _, tok := range collect(lexer.New(src, "t.wsk")) {
			got = append(got, tok.Type)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q lexes to %v, want %v", src, got, want)
		}
	}
	if tok := collect(lexer.New("x := 1", "t.wsk"))[1]; tok.Literal != ":=" {
		t.Errorf("literal is %q, want :=", tok.Literal)
	}
}

// A lone | is the bar of `int | error`; || and the pipes keep their own tokens.
func TestLoneBarIsOneToken(t *testing.T) {
	t.Parallel()
	type tc struct {
		src  string
		want []token.TokenType
	}
	for _, c := range []tc{
		{"int | error", []token.TokenType{token.IDENT, token.BAR, token.IDENT, token.EOF}},
		{"int|error", []token.TokenType{token.IDENT, token.BAR, token.IDENT, token.EOF}},
		{"a || b", []token.TokenType{token.IDENT, token.OR, token.IDENT, token.EOF}},
		{"a |> f", []token.TokenType{token.IDENT, token.PIPE, token.IDENT, token.EOF}},
	} {
		var got []token.TokenType
		for _, tok := range collect(lexer.New(c.src, "t")) {
			got = append(got, tok.Type)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q lexes to %v, want %v", c.src, got, c.want)
		}
	}
}

// ? is one token (#254).
func TestQuestionMarkIsOneToken(t *testing.T) {
	t.Parallel()
	var got []token.TokenType
	for _, tok := range collect(lexer.New("f()?", "t")) {
		got = append(got, tok.Type)
	}
	want := []token.TokenType{token.IDENT, token.LPAREN, token.RPAREN, token.QUESTION, token.EOF}
	if !slices.Equal(got, want) {
		t.Errorf("f()? lexes to %v, want %v", got, want)
	}
}

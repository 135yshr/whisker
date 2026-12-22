package lexer_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/token"
)

func TestComposeOperatorsAreOneTokenEach(t *testing.T) {
	t.Parallel()
	var got []token.TokenType
	for _, tok := range collect(lexer.New("a >> b << c > d >= e < f <= g", "t")) {
		if tok.Type != token.IDENT && tok.Type != token.EOF {
			got = append(got, tok.Type)
		}
	}
	want := []token.TokenType{token.COMPOSE_R, token.COMPOSE_L, token.GT, token.GTE, token.LT, token.LTE}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d is %v, want %v", i, got[i], want[i])
		}
	}
}

// The bar of an update is a token of its own beside the pipe's.
func TestTheBarOfAnUpdateIsNotThePipe(t *testing.T) {
	t.Parallel()
	var got []token.TokenType
	for _, tok := range collect(lexer.New("{ u | a: 1 } |> f", "t")) {
		if tok.Type == token.BAR || tok.Type == token.PIPE {
			got = append(got, tok.Type)
		}
	}
	if len(got) != 2 || got[0] != token.BAR || got[1] != token.PIPE {
		t.Errorf("got %v, want a bar then the pipe", got)
	}
}

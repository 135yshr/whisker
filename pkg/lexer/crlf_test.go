package lexer_test

import (
	"reflect"
	"testing"

	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/token"
)

// A file checked out with CRLF, as Git does on Windows, reads as the same
// program: a string over two lines holds no CR.
func TestCRLFReadsAsLF(t *testing.T) {
	t.Parallel()
	read := func(src string) []token.Token {
		var out []token.Token
		for tok := range lexer.New(src, "f.wsk").Tokens() {
			out = append(out, tok)
		}
		return out
	}
	const lf = "# a comment\nfn f() String {\n  \"a\nb\"\n}\n"
	const crlf = "# a comment\r\nfn f() String {\r\n  \"a\r\nb\"\r\n}\r\n"
	if got, want := read(crlf), read(lf); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

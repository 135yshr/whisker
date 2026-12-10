// Package lexer implements the lexical scanner for the Whisker language.
// It converts source text into a stream of tokens using [iter.Seq].
//
// # Usage
//
//	l := lexer.New(source, "hello.wsk")
//	for tok := range l.Tokens() {
//	    fmt.Println(tok.Type, tok.Literal)
//	}
//
// The lexer handles all Whisker token types including keywords, operators
// (such as the |> pipe), string/number literals, line comments (//) and block
// comments (/* ... */).
package lexer

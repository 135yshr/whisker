// Package token defines the lexical token types, keywords, and source positions
// used throughout the Whisker language compiler.
//
// # Keywords
//
// The keyword token types have neutral names (LET, FUNC, RETURN, ...). The
// words that spell them live in pkg/dialect: Whisker writes LET as `let`,
// which it only refuses; a binding is `:=`.
//
// # Operators
//
//   - -   *   /   %          arithmetic
//     ==  !=                     equality
//     <   >   <=  >=             comparison
//     &&  ||  !                  logical
//     |>                         pipe
//     ..                         range (used in match arms)
//     =>                         match arm separator
//     =                          assignment
//
// # Delimiters
//
//	( )    parentheses   — function calls, grouping
//	{ }    braces        — blocks
//	[ ]    brackets      — list literals, index access
//	,      comma         — separator
//
// # Comments
//
// Comment syntax is the dialect's too: Whisker uses // and /* ... */.
//
// # Literals
//
//	42           integer
//	3.14         float
//	"hello"      string
package token

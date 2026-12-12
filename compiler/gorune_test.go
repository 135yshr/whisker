package compiler_test

import (
	"strings"
	"testing"
)

// Go's rune is a Rune. An Int where Go wants a rune, and a rune used where Go
// wants an Int, are refused before anything is built, with how to rewrite
// them. This goes through the real loader.
func TestGoRuneAndIntDoNotMeetAndTheErrorSaysHowToRewrite(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{
			"an Int for a rune",
			"import go \"unicode\"\nprint(unicode.isUpper(65))\n",
			"Argument 1: expected Rune but got Int; Go's rune is a Rune here: write 'A', or intToRune(n) and match the Option",
		},
		{
			"a rune result used as an Int",
			"import go \"unicode\"\nprint(unicode.toUpper('a') + 1)\n",
			"runeToInt",
		},
		{
			"a rune for a byte",
			"import go \"strconv\"\nprint(strconv.unquoteChar(\"x\", 'a'))\n",
			"Argument 2: expected Int but got Rune; runeToInt(c) gives the Int",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := whiskerCompiler().CompileToGo(tt.src, "p.wsk")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}

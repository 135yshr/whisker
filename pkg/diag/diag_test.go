package diag

import (
	"errors"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/token"
)

func TestLines(t *testing.T) {
	t.Parallel()
	at := func(column int) func(error) token.Position {
		return func(error) token.Position { return token.Position{File: "a.wsk", Line: 1, Column: column} }
	}
	long := strings.Repeat("a", 500) + "!" + strings.Repeat("b", 500)
	tests := map[string]struct {
		src    string
		column int
		want   string
	}{
		"a caret under the column": {"x := nul\n", 6, "e\n    1 | x := nul\n      |      ^"},
		"a tab stays a tab":        {"\tx\n", 2, "e\n    1 | \tx\n      | \t^"},
		"a wide character":         {"\"日本\" 1\n", 6, "e\n    1 | \"日本\" 1\n      |        ^"},
		"a long vowel mark":        {"\"コー\" 1\n", 6, "e\n    1 | \"コー\" 1\n      |        ^"},
		"a combining mark":         {"\"e\u0301\" 1\n", 6, "e\n    1 | \"e\u0301\" 1\n      |     ^"},
		"a character not shown":    {"\"a\u200bb\" 1\n", 7, "e\n    1 | \"a?b\" 1\n      |       ^"},
		"an emoji":                 {"\"\U0001F600\" 1\n", 5, "e\n    1 | \"\U0001F600\" 1\n      |      ^"},
		"a long line is cut":       {long, 501, "e\n    1 | ..." + long[450:550] + "...\n      |    " + strings.Repeat(" ", 50) + "^"},
		"an empty line":            {"\n", 1, "e"},
		"a control character":      {"a\x1b[2J\n", 2, "e\n    1 | a?[2J\n      |  ^"},
	}
	for name, tt := range tests {
		got := Lines([]error{errors.New("e")}, at(tt.column), File("a.wsk", tt.src))
		if got != tt.want {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, tt.want)
		}
	}
}

func TestLinesCountsWhatItDoesNotShow(t *testing.T) {
	t.Parallel()
	errs := make([]error, Max+3)
	for i := range errs {
		errs[i] = errors.New("e")
	}
	at := func(error) token.Position { return token.Position{} }
	got := Lines(errs, at, File("", ""))
	if strings.Count(got, "e\n") != Max || !strings.HasSuffix(got, "(3 more errors are not shown)") {
		t.Errorf("got:\n%s", got)
	}
}

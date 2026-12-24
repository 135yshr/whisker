package checker_test

import (
	"strings"
	"testing"
)

func TestDictLiteralThatWritesAKeyTwiceIsRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, want string }{
		"same spelling":   {"d := {\"a\": 1, \"a\": 2}\n", `t.wsk:1:15: error: key "a" is written twice`},
		"on a later line": {"d := {\n  \"a\": 1,\n  \"b\": 2,\n  \"a\": 3,\n}\n", `t.wsk:4:3: error: key "a" is written twice`},
		// A tab written as itself and written \t are one key.
		"a key like an internal name": {"d := {\"__Some\": 1, \"__Some\": 2}\n", `key "__Some" is written twice`},
		"two spellings":               {"d := {\"a\\tb\": 1, \"a\tb\": 2}\n", `key "a\tb" is written twice`},
		"nested":                      {"d := {\"x\": {\"a\": 1, \"a\": 2}}\n", `key "a" is written twice`},
		"argument":                    {"print({\"a\": 1, \"a\": 2})\n", `key "a" is written twice`},
	} {
		t.Run(name, func(t *testing.T) {
			got := wskErrs(t, tc.src)
			if !strings.Contains(got, tc.want) || strings.Count(got, "\n") != 1 {
				t.Errorf("errors %q, want only %q", got, tc.want)
			}
		})
	}
}

func TestDictLiteralWithDifferentKeysIsAccepted(t *testing.T) {
	t.Parallel()
	// The same key in two dicts, and keys that only look alike.
	src := "d := {\"a\": {\"a\": 1}, \"A\": 2, \"a \": 3, \"a\\\\t\": 4, \"a\\t\": 5}\ne := {\"a\": 1}\nprint(d)\nprint(e)\n"
	if got := wskErrs(t, src); got != "" {
		t.Errorf("errors %q, want none", got)
	}
}

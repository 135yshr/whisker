package checker_test

import (
	"strings"
	"testing"
)

// Starts Green: the spellings the checker suggests are accepted.
func TestGoMemberSpellingsTheCheckerAccepts(t *testing.T) {
	t.Parallel()
	spellings := []string{
		"import go \"time\"\n\nx := time.rfc3339\n",
		"import go \"encoding/json\"\n\nx := json.htmlEscape\n",
		"import go \"time\"\n\nx := time.rFC3339\n",
	}
	for _, src := range spellings {
		if got := effectErrs(t, src); got != "" {
			t.Errorf("%q: unexpected errors %q", src, got)
		}
	}
}

// Whisker keeps refusing a member written with a capital, and the spelling it
// suggests is the one that builds: an acronym is lowercased with the rest of
// its run (codegen then matches it to the Go name).
func TestWhiskerRefusesACapitalisedGoMemberAndSuggestsTheLowercaseSpelling(t *testing.T) {
	t.Parallel()
	tests := []struct {
		pkg, member, want string
	}{
		{"time", "RFC3339", "so write rfc3339"},
		{"encoding/json", "HTMLEscape", "so write htmlEscape"},
		{"net/http", "URLFor", "so write urlFor"},
		{"strings", "ToUpper", "so write toUpper"},
	}
	for _, tt := range tests {
		t.Run(tt.member, func(t *testing.T) {
			t.Parallel()
			name := tt.pkg[strings.LastIndex(tt.pkg, "/")+1:]
			src := "import go \"" + tt.pkg + "\"\n\nx := " + name + "." + tt.member + "\n"
			got := effectErrs(t, src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("errors %q, want %q", got, tt.want)
			}
		})
	}
}

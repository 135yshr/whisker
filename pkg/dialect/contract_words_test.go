package dialect_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A contract is named in a message in the program's own words (#240).
func TestContractWords(t *testing.T) {
	for word, want := range map[string]string{
		"beg":  "requires",
		"vow":  "ensures",
		"prey": "result",
	} {
		if got := dialect.Whisker.Term(word); got != want {
			t.Errorf("whisker word for %q = %q, want %q", word, got, want)
		}
	}
}

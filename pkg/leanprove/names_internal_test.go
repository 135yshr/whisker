package leanprove

import (
	"slices"
	"testing"
)

// A name can hold the mark that Lean puts around it.
func TestTheAxiomsOfANameWithAMark(t *testing.T) {
	no := dependsNo.FindStringSubmatch("'Whisker.money'addTax' does not depend on any axioms")
	if len(no) == 0 || !slices.Equal(no[1:], []string{"Whisker.money'addTax"}) {
		t.Errorf("got %q", no)
	}
	on := dependsOn.FindStringSubmatch("'Whisker.«税'of»' depends on axioms: [propext, x']")
	if len(on) == 0 || !slices.Equal(on[1:], []string{"Whisker.«税'of»", "propext, x'"}) {
		t.Errorf("got %q", on)
	}
}

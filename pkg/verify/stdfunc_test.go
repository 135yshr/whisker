package verify_test

import (
	"strings"
	"testing"
)

// A function given to strings.ContainsFunc that branches defines its
// condition on the way: the script is still one z3 reads, and the proof holds.
func TestABranchingFunctionGivenToStringsIsProved(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"lib/lib.go":       "package lib\n\nimport (\n\t\"strings\"\n\n\t\"" + goModule + "/filter\"\n)\n\nfunc HasX(s string) bool { return strings.ContainsFunc(s, filter.Keep) }\n",
		"filter/filter.go": "package filter\n\nfunc Keep(r rune) bool {\n\tif r == 'x' {\n\t\treturn true\n\t}\n\treturn false\n}\n",
	}
	wantProved(t, goRunFiles(t, files, "amd64", "fn hasX(s String) Bool\n  requires s == \"axb\"\n  ensures result\n{\n  lib.hasX(s)\n}\n", "hasX"))
}

// Two packages of the same name, each with a Keep: each call is of its own.
func TestFunctionsOfTwoPackagesOfOneNameAreTwo(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"lib/lib.go":         "package lib\n\nimport (\n\t\"strings\"\n\n\tyes \"" + goModule + "/a/filter\"\n\tno \"" + goModule + "/b/filter\"\n)\n\nfunc Both(s string) bool { return strings.ContainsFunc(s, yes.Keep) && !strings.ContainsFunc(s, no.Keep) }\n",
		"a/filter/filter.go": "package filter\n\nfunc Keep(r rune) bool { return r == 'x' }\n",
		"b/filter/filter.go": "package filter\n\nfunc Keep(r rune) bool { return r != 'x' }\n",
	}
	wantProved(t, goRunFiles(t, files, "amd64", "fn both(s String) Bool\n  requires s == \"xx\"\n  ensures result\n{\n  lib.both(s)\n}\n", "both"))
}

// A function given to strings that may panic is refused, also where it is
// first met in a callee's contract.
func TestAFunctionThatMayPanicIsRefusedFromAContractToo(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"lib/lib.go": "package lib\n\nimport \"strings\"\n\nfunc Bad(r rune) bool { return 1/int(r-'x') > 0 }\n\nfunc HasBad(s string) bool { return strings.ContainsFunc(s, Bad) }\n",
	}
	src := "fn ok(s String) Bool\n  ensures result == lib.hasBad(s)\n{\n  lib.hasBad(s)\n}\n\nfn f(s String) Bool\n  requires ok(s) || !ok(s)\n  ensures true\n{\n  lib.hasBad(s)\n}\n"
	_, err := goTranslate(t, files, "amd64", src, "f")
	if err == nil || !strings.Contains(err.Error(), "may panic") {
		t.Fatalf("got %v", err)
	}
}

// unicode.In with no tables is a call of one argument, read: it is false.
func TestUnicodeInOfNoTablesIsFalse(t *testing.T) {
	t.Parallel()
	files := map[string]string{"lib/lib.go": "package lib\n\nimport \"unicode\"\n\nfunc None(n int) bool { return unicode.In(rune(n)) }\n"}
	wantProved(t, goRunFiles(t, files, "amd64", "fn none(n Int) Bool\n  ensures !result\n{\n  lib.none(n)\n}\n", "none"))
}

package suggest

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// Every helper a written claim may bring is one verify looks through: a claim
// that calls one it cannot is refused by check however true it is.
func TestVerifyLooksThroughEveryHelper(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	// The calls of Go are taken out: verify models those, and what is asked
	// here is what the helpers do around them.
	stub := strings.NewReplacer("unicode.isLetter(c)", "c > 'a'", "unicode.isMark(c)", "c > 'b'", "unicode.isUpper(c)", "c > 'c'")
	for _, name := range slices.Sorted(maps.Keys(helpers)) {
		src.WriteString("\n" + stub.Replace(helpers[name]))
	}
	prog, errs := whisker.Parse(src.String(), "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		f, ok := s.(*ast.FuncStmt)
		if !ok {
			continue
		}
		if _, err := verify.Translate(prog, info, f); err != nil {
			t.Errorf("%s: %v", f.Name, err)
		}
	}
}

// A package called by a name a written claim uses for something else is
// imported under another: a value made of it is v, and a helper calls the
// unicode of the standard library.
func TestAPackageNamedAsSomethingAClaimBindsIsAliased(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"v", "v2", "s", "c", "a", "line", "result", "unicode", "split"} {
		if got, line := qualifierOf("example.com/m/"+name, name); got != name+"Package" {
			t.Errorf("qualifierOf(%s) = %s, %s", name, got, line)
		}
	}
	for path, name := range map[string]string{"unicode": "unicode", "example.com/m/money": "money", "strings": "strings"} {
		if got, _ := qualifierOf(path, name); got != name {
			t.Errorf("qualifierOf(%s) = %s, want %s", path, got, name)
		}
	}
}

// A comparison gives a number below 0 by its nature, so none is claimed of it.
func TestNoComparisonIsClaimedNotNegative(t *testing.T) {
	t.Parallel()
	number := Type{Kind: Int}
	pkg := Package{Path: "example.com/m/n", Name: "n"}
	for _, name := range []string{"Compare", "CompareText", "Cmp"} {
		for _, c := range Candidates(pkg, Func{Name: name, Params: []Type{number, number}, Result: &number}) {
			if strings.HasSuffix(c.Name, "IsNotNegative") {
				t.Errorf("%s: %s", name, c.Source)
			}
		}
	}
}

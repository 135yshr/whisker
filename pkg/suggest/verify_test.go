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

// Every helper a written claim may carry is one verify looks through: a claim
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

// "Does not stop" goes unsaid only where another claim says it: one tried on
// every input the call was, each of which ended.
func TestDoesNotStopIsSaidUnlessAnotherClaimSaysIt(t *testing.T) {
	t.Parallel()
	stops := Candidate{Name: "fDoesNotStop", Says: "never stops with an error", Stops: true}
	whole := Candidate{Name: "fAgrees", Says: "agrees", Whole: true}
	for _, c := range []struct {
		name        string
		stops, part Trial
		said        bool
	}{
		{"all ran", Trial{Cases: 200}, Trial{Cases: 200}, false},
		{"some of its inputs did not end", Trial{Cases: 200, Slow: 2}, Trial{Cases: 200}, true},
		{"some of the other's did not end", Trial{Cases: 200}, Trial{Cases: 198, Slow: 2}, true},
		{"the other ran fewer", Trial{Cases: 200}, Trial{Cases: 150}, true},
	} {
		var out strings.Builder
		Result{Count: 200, Tried: []Tried{{Func: Func{Name: "F"}, Candidates: []Candidate{stops, whole}, Trials: []Trial{c.stops, c.part}}}}.Write(&out)
		if said := strings.Contains(out.String(), "fDoesNotStop: "); said != c.said {
			t.Errorf("%s: said %v:\n%s", c.name, said, out.String())
		}
	}
	// A claim that requires more of its inputs than the call takes says
	// nothing of the others.
	number := Type{Kind: Int}
	text := Type{Kind: String}
	pkg := Package{Path: "example.com/m/n", Name: "n"}
	pad := Func{Name: "Pad", Params: []Type{text, number}, Result: &text}
	pkg.Funcs = []Func{pad}
	for _, c := range Candidates(pkg, pad) {
		if c.Whole {
			t.Errorf("%s takes no negative width, and says it of the whole:\n%s", c.Name, c.Source)
		}
	}
}

// A run the clock ended is said to be: what it comes to is the machine's
// doing.
func TestARunTheClockEndedIsSaidToBe(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	Result{Count: 200, Tried: []Tried{{Func: Func{Name: "F"}, Candidates: []Candidate{{Name: "fDoesNotStop", Stops: true}},
		Trials: []Trial{{Undecided: "the run was still running after 5m0s"}}}}}.Write(&out)
	if want := "is undecided by the time limit (the run was still running after 5m0s)"; !strings.Contains(out.String(), want) {
		t.Errorf("no %q in:\n%s", want, out.String())
	}
}

// Inputs that did not end are not said to have failed the requires.
func TestInputsThatDidNotEndAreSaidNotToHaveEnded(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	Result{Count: 200, Tried: []Tried{{Func: Func{Name: "F"}, Candidates: []Candidate{{Name: "fKeeps"}},
		Trials: []Trial{{Cases: 40, Slow: 20}}}}}.Write(&out)
	if got := out.String(); !strings.Contains(got, "ran to an end on fewer than 100 inputs") || strings.Contains(got, "meet the requires") {
		t.Errorf("got:\n%s", got)
	}
}

// A comparison gives -1, 0 or 1: twice the length of a text says nothing of it.
func TestNoComparisonIsHeldToTheLength(t *testing.T) {
	t.Parallel()
	text, number := Type{Kind: String}, Type{Kind: Int}
	pkg := Package{Path: "example.com/m/n", Name: "n"}
	for _, c := range Candidates(pkg, Func{Name: "Compare", Params: []Type{text, text}, Result: &number}) {
		if strings.Contains(c.Name, "TwiceTheLength") {
			t.Errorf("%s", c.Source)
		}
	}
}

// "Does not stop" is not what is claimed: a call that never ends breaks
// nothing.
func TestTheClaimOfNoStopSaysStopWithAnError(t *testing.T) {
	t.Parallel()
	text := Type{Kind: String}
	c := Candidates(Package{Path: "example.com/m/n", Name: "n"}, Func{Name: "F", Params: []Type{text}, Result: &text})[0]
	if c.Says != "never stops with an error" {
		t.Errorf("says %q", c.Says)
	}
}

// Checking a claim can take a minute, so the file says to keep a few.
func TestAWrittenFileSaysToCheckAFewClaimsAtATime(t *testing.T) {
	t.Parallel()
	got := Result{Tried: []Tried{{Func: Func{Name: "F"}, Candidates: []Candidate{{Name: "fKeeps", Source: "fn fKeeps() Bool\n  ensures result\n{\n  true\n}\n"}},
		Trials: []Trial{{Cases: 200}}}}}.File(func(string) bool { return true })
	if !strings.Contains(got, "check a few claims at a time") {
		t.Errorf("got:\n%s", got)
	}
}

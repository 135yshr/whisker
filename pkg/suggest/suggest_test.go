package suggest_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/formatter"
	"github.com/135yshr/whisker/pkg/suggest"
)

var (
	module = suggest.Package{Path: "example.com/m", Name: "m"}
	text   = suggest.Type{Kind: suggest.String}
	number = suggest.Type{Kind: suggest.Int}
)

func names(cs []suggest.Candidate) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func source(t *testing.T, cs []suggest.Candidate, name string) string {
	t.Helper()
	for _, c := range cs {
		if c.Name == name {
			return c.Source
		}
	}
	t.Fatalf("no candidate %s in %v", name, names(cs))
	return ""
}

// The claims written for a function follow from its types alone.
func TestCandidatesFollowTheTypes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		f    suggest.Func
		want []string
		not  []string
	}{
		{"text to text", suggest.Func{Name: "Clean", Params: []suggest.Type{text}, Result: &text},
			[]string{"cleanDoesNotStop", "cleanKeepsLowercase", "cleanKeepsLowercaseWithMarks", "cleanKeepsInk", "cleanLeavesNoHyphen"},
			[]string{"cleanFitsTheLimit", "cleanIsNotNegative"}},
		{"text and a width", suggest.Func{Name: "Wrap", Params: []suggest.Type{text, number}, Result: &text},
			[]string{"wrapFitsTheLimit", "wrapLinesFitTheLimit", "wrapKeepsDigits"}, nil},
		{"a number alone is not a limit", suggest.Func{Name: "Show", Params: []suggest.Type{number}, Result: &text},
			[]string{"showDoesNotStop"}, []string{"showFitsTheLimit", "showKeepsDigits"}},
		{"text to a number", suggest.Func{Name: "Width", Params: []suggest.Type{text}, Result: &number},
			[]string{"widthIsNotNegative", "widthIsAtMostTwiceTheLength"}, []string{"widthKeepsInk"}},
		{"a result no claim is written of", suggest.Func{Name: "Parse", Params: []suggest.Type{text}},
			[]string{"parseDoesNotStop"}, []string{"parseKeepsInk"}},
	}
	for _, c := range cases {
		got := names(suggest.Candidates(module, c.f))
		for _, w := range c.want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: no %s in %v", c.name, w, got)
			}
		}
		for _, w := range c.not {
			if slices.Contains(got, w) {
				t.Errorf("%s: %s is in %v", c.name, w, got)
			}
		}
	}
}

func TestAFunctionLeftOutHasNoCandidate(t *testing.T) {
	t.Parallel()
	f := suggest.Func{Name: "Save", Params: []suggest.Type{text}, LeftOut: suggest.MayHaveEffects}
	if got := suggest.Candidates(module, f); len(got) != 0 {
		t.Errorf("got %v", names(got))
	}
}

func TestNumbersAreKeptInRange(t *testing.T) {
	t.Parallel()
	small := suggest.Type{Kind: suggest.Int, Bits: 8, Unsigned: true}
	cs := suggest.Candidates(module, suggest.Func{Name: "Pad", Params: []suggest.Type{text, number}, Result: &text})
	if got := source(t, cs, "padDoesNotStop"); !strings.Contains(got, "requires n >= -64\n  requires n <= 64\n") {
		t.Errorf("the claim that it does not stop takes negative numbers:\n%s", got)
	}
	if got := source(t, cs, "padKeepsDigits"); !strings.Contains(got, "requires n >= 0\n  requires n <= 64\n  requires len(toRunes(s)) <= n\n") {
		t.Errorf("only what fits comes back:\n%s", got)
	}
	cs = suggest.Candidates(module, suggest.Func{Name: "Level", Params: []suggest.Type{small}, Result: &text})
	if got := source(t, cs, "levelDoesNotStop"); !strings.Contains(got, "requires n >= 0\n  requires n <= 255\n") {
		t.Errorf("a narrow Go integer:\n%s", got)
	}
}

// A keyword, or a path that does not end in the package's name, is imported
// under a name a program can write.
func TestThePackageIsNamedAsAProgramCanWriteIt(t *testing.T) {
	t.Parallel()
	f := suggest.Func{Name: "Run", Params: []suggest.Type{text}}
	for _, c := range []struct{ path, pkg, line, call string }{
		{"example.com/go-things", "things", `import go things "example.com/go-things"`, "things.run(s)"},
		{"example.com/match", "match", `import go matchPackage "example.com/match"`, "matchPackage.run(s)"},
		{"example.com/plain", "plain", `import go "example.com/plain"`, "plain.run(s)"},
	} {
		got := suggest.Candidates(suggest.Package{Path: c.path, Name: c.pkg}, f)[0]
		if !slices.Contains(got.Imports, c.line) || !strings.Contains(got.Source, c.call) {
			t.Errorf("%s: %v\n%s", c.path, got.Imports, got.Source)
		}
	}
}

// What is printed and written is what `whisker fmt` gives.
func TestTheProgramIsFormatted(t *testing.T) {
	t.Parallel()
	var all []suggest.Candidate
	for _, f := range []suggest.Func{
		{Name: "Wrap", Params: []suggest.Type{text, number}, Result: &text},
		{Name: "Decode", Params: []suggest.Type{text}, Result: &text, Fails: true},
		{Name: "Width", Params: []suggest.Type{{Kind: suggest.Rune}}, Result: &number},
	} {
		all = append(all, suggest.Candidates(module, f)...)
	}
	got := suggest.Program(all)
	if again := formatter.FormatSource(got, "x.wsk"); again != got {
		t.Errorf("formatting it again changes it:\n%s", again)
	}
}

func TestUniqueRenamesWhatIsTaken(t *testing.T) {
	t.Parallel()
	all := [][]suggest.Candidate{
		{{Name: "aKeepsInk", Source: "fn aKeepsInk() Bool {}\n"}},
		{{Name: "aKeepsInk", Source: "fn aKeepsInk() Bool {}\n"}},
	}
	suggest.Unique(all)
	if all[1][0].Name != "aKeepsInk2" || !strings.HasPrefix(all[1][0].Source, "fn aKeepsInk2(") {
		t.Errorf("got %+v", all[1][0])
	}
}

func TestClassify(t *testing.T) {
	t.Parallel()
	claim := suggest.Candidate{Name: "c"}
	stops := suggest.Candidate{Name: "c", Stops: true}
	cases := []struct {
		name string
		c    suggest.Candidate
		t    suggest.Trial
		want suggest.Class
	}{
		{"no input broke it", claim, suggest.Trial{Cases: 100}, suggest.Held},
		{"one did", claim, suggest.Trial{Cases: 10000, Broken: 1}, suggest.Look},
		{"five in a hundred", claim, suggest.Trial{Cases: 1000, Broken: 50}, suggest.Look},
		{"more than that", claim, suggest.Trial{Cases: 1000, Broken: 51}, suggest.Often},
		{"too few", claim, suggest.Trial{Cases: 99}, suggest.Few},
		{"too few, though one broke it", claim, suggest.Trial{Cases: 99, Broken: 1}, suggest.Few},
		{"a stop is not a break of the claim", claim, suggest.Trial{Cases: 1000, Stops: 10}, suggest.Stopping},
		{"nor one of those tried", claim, suggest.Trial{Cases: 150, Stops: 100}, suggest.Few},
		{"a stop breaks the claim that it does not stop", stops, suggest.Trial{Cases: 1000, Stops: 10}, suggest.Look},
		{"and is shown however often", stops, suggest.Trial{Cases: 1000, Stops: 900}, suggest.Look},
		{"a wider claim held", claim, suggest.Trial{Skipped: true}, suggest.Implied},
		{"not tried", claim, suggest.Trial{Not: "why"}, suggest.Untried},
		{"stopped by the time limit", claim, suggest.Trial{Undecided: "why"}, suggest.Undecided},
	}
	for _, c := range cases {
		if got := suggest.Classify(c.c, c.t); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// Nothing is said to be proved, and a claim a few inputs broke is in the file
// as a comment, so that `whisker check` passes on the file as it is.
func TestTheReportAndTheFile(t *testing.T) {
	t.Parallel()
	f := suggest.Func{Name: "Clean", Params: []suggest.Type{text}, Result: &text}
	cs := suggest.Candidates(module, f)
	trials := make([]suggest.Trial, len(cs))
	for i := range trials {
		trials[i] = suggest.Trial{Cases: 1000, Broken: 900}
	}
	trials[0] = suggest.Trial{Cases: 1000}
	trials[1] = suggest.Trial{Cases: 1000, Broken: 2, Grouped: 2, Shapes: 2, Examples: []suggest.Example{
		{Args: "s = \"e\u0301\"", Gives: "\"e\"", Of: 1},
		{Args: "s = \"A\"", Gives: "\"\"", Of: 1},
	}}
	r := suggest.Result{Path: "example.com/m", Seed: 1, Count: 1000, Tried: []suggest.Tried{{Func: f, Candidates: cs, Trials: trials}}}
	var out bytes.Buffer
	r.Write(&out)
	for _, want := range []string{"broke on 2 of 1000 inputs (0.20%)", "(50% of them)", `input: s = "A"`, `input: s = "e\u{301}"`, `gives: "e"`, "on 1000 inputs", "which is not a proof", "claims broke on more than 5% of inputs.", "cleanDoesNotStop: never stops with an error, on 1000 inputs"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
	file := r.File(func(string) bool { return true })
	if !strings.Contains(file, "\nfn cleanDoesNotStop(") || !strings.Contains(file, "\n// fn cleanKeepsDigits(") || strings.Contains(file, "cleanKeepsInk") {
		t.Errorf("file:\n%s", file)
	}
	if formatter.FormatSource(file, "x.wsk") != file {
		t.Errorf("the file is not formatted:\n%s", file)
	}
}

// A change that breaks a few inputs of all text is shown once, not again for
// each part of the text it was also tried on.
func TestAPartOfADomainIsNotShownAgain(t *testing.T) {
	t.Parallel()
	f := suggest.Func{Name: "Clean", Params: []suggest.Type{text}, Result: &text}
	cs := suggest.Candidates(module, f)
	trials := make([]suggest.Trial, len(cs))
	for i, c := range cs {
		trials[i] = suggest.Trial{Cases: 1000, Broken: 900}
		if strings.HasPrefix(c.Name, "cleanIgnoresCase") {
			trials[i] = suggest.Trial{Cases: 1000, Broken: 1}
		}
	}
	var out bytes.Buffer
	suggest.Result{Path: module.Path, Tried: []suggest.Tried{{Func: f, Candidates: cs, Trials: trials}}}.Write(&out)
	if got := out.String(); !strings.Contains(got, "fn cleanIgnoresCase(") || strings.Contains(got, "fn cleanIgnoresCaseOf") {
		t.Errorf("output:\n%s", got)
	}
}

// What left too few inputs is said as it was: a call that stopped is not an
// input that does not meet the requires.
func TestReportSaysWhatLeftTooFewInputs(t *testing.T) {
	t.Parallel()
	claim := func(name string) suggest.Candidate {
		return suggest.Candidate{Name: name, Source: "fn " + name + "(s String) String\n  ensures true\n{\n  s\n}\n"}
	}
	var b strings.Builder
	suggest.Result{Path: "p", Count: 100, Tried: []suggest.Tried{{
		Func:       suggest.Func{Name: "F"},
		Candidates: []suggest.Candidate{claim("a"), claim("b"), claim("c")},
		Trials:     []suggest.Trial{{Cases: 100, Stops: 100}, {Cases: 40, Slow: 60}, {Cases: 40, Stops: 40}},
	}}}.Write(&b)
	for _, want := range []string{
		"Not shown: 1 claim gave a result on fewer than 100 inputs: the call stopped on others",
		"Not shown: 1 claim ran to an end on fewer than 100 inputs: others did not end",
		"Not shown: 1 claim had fewer than 100 inputs that meet the requires.",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in\n%s", want, b.String())
		}
	}
}

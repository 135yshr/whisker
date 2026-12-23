package verify

import (
	"fmt"
	"math/rand/v2"
	"os/exec"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
)

// regexpPatterns are the patterns whose models are compared with Go: those of
// the acceptance tests of issue #120, and one of each thing a pattern can do,
// in each of the three ways a match is translated (see regexp.go).
var regexpPatterns = []string{
	// The subjects.
	`^[A-Z]{3}-[0-9]{4}$`, `^\pL+$`,
	// Over bytes: ASCII, anchored or not at either end.
	`abc`, `a|b$`, `^a*$`, `^$`, `x*`, `\d+`, `^\w+@\w+\.\w+$`, `a{2,3}$`, `^(ab|cd)+$`, `\A\z`,
	`(?U)a+`, `^[a-c]?z{0,2}$`, `^(?:a|bc|)$`, `[[:alpha:]][[:digit:]]`, `(?i)ab`,
	// ^C+$ and ^C*$ over runes.
	`^[^a]+$`, `^.*$`, `^\p{Greek}*$`, `^(?i)k+$`, `^é+$`, `^[\x{80}-\x{10FFFF}]+$`, `^\PL+$`,
	// Programs.
	`(?i)k`, `(?i)straße`, `^.$`, `(?s)^.$`, `\bfoo\b`, `\Bo`, `(?m)^b$`, `(?m)a$`, `[^a]`, `é+`,
	`[α-ω]`, `^\x{FFFD}$`, `^.{2}$`, `^\pL\d$`, `x\b`, `\b`, `(?m)^$`, `^(?i)σ$`, `a.c`, `(?s)a.c`,
}

// regexpInputs are the strings every pattern is matched with: those the
// models of strings are compared on, then ones made from the pattern, the
// same broken a little, and random ones.
func regexpInputs(pattern string, rng *rand.Rand) []string {
	in := slices.Clone(stdInputs)
	in = append(in, "ABC-1234", "abc-1234", "AB-1234", "ABCD-1234", "ABC-12345", "ABC_1234", "ABC-123\xff", "ÀBC-1234",
		"foo", "a foo b", "foobar", "b\nb", "a\nb\n", "\n", "a\n", "straße", "STRASSE", "σ", "Σ", "ς", "k", "K", "\u212a",
		"abc", "xabcx", "ab", "cd", "abcd", "abab", "a@b.c", "αβγ", "ωmega", "\x00", "a\x00c", "a\nc", "aac", "aaa", "a1", "é1")
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		panic(err)
	}
	for range 30 {
		s, ok := regexpSample(re, rng)
		if !ok {
			continue
		}
		in = append(in, s, regexpBreak(s, rng))
	}
	for range 10 {
		b := make([]byte, rng.IntN(6))
		for i := range b {
			b[i] = byte(rng.IntN(256))
		}
		in = append(in, string(b))
	}
	return in
}

// regexpBreak is s a little broken: a byte changed, put in or taken out.
func regexpBreak(s string, rng *rand.Rand) string {
	b := []byte(s)
	switch k := rng.IntN(4); {
	case k == 0 && len(b) > 0:
		b[rng.IntN(len(b))] ^= byte(1 << rng.IntN(8))
	case k == 1:
		i := rng.IntN(len(b) + 1)
		b = slices.Insert(b, i, []byte{0xff, 'a', 0x80, '\n'}[rng.IntN(4)])
	case k == 2 && len(b) > 0:
		i := rng.IntN(len(b))
		b = slices.Delete(b, i, i+1)
	default:
		b = append(b, "\xc3"...)
	}
	return string(b)
}

func newTestTranslator() *translator {
	return &translator{
		bodies: map[string]int{}, measure: -1, goMeasure: -1,
		prog: map[string]*ast.FuncStmt{}, pc: "true", assume: -1,
		names: map[string]int{}, applied: map[string]string{},
		used: map[string]bool{"result": true}, active: map[string]bool{},
		declared: map[string]bool{}, constVals: map[string]*val{},
		reading: map[string]bool{},
	}
}

// Each pattern's model matches what regexp matches, on every input; and what
// is said besides of a string matched (regexpFacts) holds of it, or the
// script would have no model.
func TestTheRegexpModelsAreGos(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, pattern := range regexpPatterns {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			rng := rand.New(rand.NewPCG(uint64(i), 120))
			compareRegexp(t, z3, pattern, regexpInputs(pattern, rng))
		})
	}
	wg.Wait()
}

func compareRegexp(t *testing.T, z3, pattern string, inputs []string) {
	tr := newTestTranslator()
	tr.usesStrings = true
	want := regexp.MustCompile(pattern)
	var terms []string
	for _, s := range inputs {
		e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: pattern}
		got, err := tr.stdRegexp(e, []val{{term: stringLit(s), sort: stringSort}}, []sort{boolSort})
		if err != nil {
			t.Errorf("%s: %v", pattern, err)
			return
		}
		terms = append(terms, got[0])
	}
	// The bytes of the last input, matched with Match.
	byteList := sort{elem: &sort{bits: 8}}
	tr.need(byteList)
	last := inputs[len(inputs)-1]
	l := nilOf(byteList)
	for i := len(last) - 1; i >= 0; i-- {
		l = fmt.Sprintf("(cons_%s %s %s)", byteList.smt(), bvLit(int64(last[i]), sort{bits: 8}), l)
	}
	e := &goreader.Std{Pkg: "regexp", Name: "Match", Pattern: pattern}
	got, err := tr.stdRegexp(e, []val{{term: l, sort: byteList}}, []sort{boolSort, errorSort})
	if err != nil {
		t.Errorf("%s: %v", pattern, err)
		return
	}
	terms = append(terms, got[0], got[1])
	head := stripMarked(tr.head(pattern, "compared with Go", nil, nil), lemmaMark, boundMark, instanceMark, opaqueMark)
	head = strings.Replace(head, byteAtDecl, byteAtDef, 1)
	script := head + "(check-sat)\n(get-value (" + strings.Join(terms, " ") + "))\n"
	cmd := exec.Command(z3, "-in", "-T:120")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	answers := readSexps(string(out))
	if err != nil || len(answers) != 2 || answers[0].atom != "sat" || len(answers[1].list) != len(terms) {
		t.Errorf("%s: z3 answered %v:\n%s", pattern, err, firstLines(string(out), 5))
		return
	}
	for i, s := range append(inputs, last) {
		v := answers[1].list[i].list[1]
		if !v.isAtom() || v.atom != "true" && v.atom != "false" {
			t.Errorf("%s on %q: the model is %v", pattern, s, v)
			continue
		}
		if g, w := v.atom == "true", want.MatchString(s); g != w {
			t.Errorf("%s on %q: Go matches %v, the model %v", pattern, s, w, g)
		}
	}
	// Match of a pattern that compiles gives a nil error, as Go's does.
	if _, goErr := regexp.Match(pattern, []byte(last)); goErr != nil {
		t.Errorf("%s: Go's Match fails: %v", pattern, goErr)
	}
	if v := answers[1].list[len(terms)-1].list[1]; modelToken(v, goreader.Type{Kind: goreader.Error}, errorSort, nil) != "nil" {
		t.Errorf("%s: the error of Match is %v, not nil", pattern, v)
	}
}

// A pattern is matched over bytes, over the runes with a quantifier, or as a
// program, as the top of regexp.go says.
func TestARegexpIsTranslatedTheWayItsPatternAllows(t *testing.T) {
	t.Parallel()
	for pattern, want := range map[string]string{
		`^[A-Z]{3}-[0-9]{4}$`: "str.in_re", `abc`: "str.in_re", `a|b$`: "str.in_re", `(?i)ab`: "str.in_re",
		`^\pL+$`: "rx_all_", `^[^a]*$`: "rx_all_", `^.*$`: "rx_all_",
		`(?i)k`: "(rx_", `é+`: "(rx_", `\bfoo\b`: "(rx_", `(?m)^b$`: "(rx_", `.`: "(rx_",
	} {
		tr := newTestTranslator()
		e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: pattern}
		got, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort})
		if err != nil {
			t.Errorf("%s: %v", pattern, err)
			continue
		}
		if !strings.Contains(got[0], want) || want == "(rx_" && strings.Contains(got[0], "rx_all_") {
			t.Errorf("%s is translated as %.80s, not with %s", pattern, got[0], want)
		}
	}
}

// \pL is unicode.IsLetter's own function, so a proof compares the two
// directly; and a class that rests on the tables marks the proof so.
func TestALetterClassIsTheModelOfIsLetter(t *testing.T) {
	t.Parallel()
	tr := newTestTranslator()
	e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: `^\pL+$`}
	if _, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort}); err != nil {
		t.Fatal(err)
	}
	if !tr.declared["u_IsLetter"] || !tr.unicode {
		t.Errorf("\\pL is not u_IsLetter, or the proof does not rest on the tables: %v", tr.funs)
	}
	tr = newTestTranslator()
	e = &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: `^[A-Z]+$`}
	if _, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort}); err != nil {
		t.Fatal(err)
	}
	if tr.unicode {
		t.Errorf("an ASCII class rests on the Unicode tables")
	}
}

// A string a pattern anchored at both ends matches, whose classes are left as
// they are by a case mapping, is left as it is by the mapping of strings, as
// regexpMapInstances says; and the patterns whose classes are not, or that
// are not anchored, have no such instance.
func TestAStringMatchedIsItsOwnCaseMappingWhereTheClassesAre(t *testing.T) {
	t.Parallel()
	maps := map[string]func(string) string{"u_ToUpper": strings.ToUpper, "u_ToLower": strings.ToLower, "u_ToTitle": strings.ToTitle}
	rng := rand.New(rand.NewPCG(1, 120))
	seen := 0
	for _, pattern := range regexpPatterns {
		tr := newTestTranslator()
		e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: pattern}
		if _, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort}); err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile(pattern)
		for _, r := range tr.regexpMatched {
			for _, g := range r.fixed {
				seen++
				for _, s := range regexpInputs(pattern, rng) {
					if re.MatchString(s) && maps[g](s) != s {
						t.Errorf("%s matches %q, which %s changes", pattern, s, g)
					}
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no pattern has an instance")
	}
	for pattern, g := range map[string]string{`^[A-Z]{3}-[0-9]{4}$`: "u_ToUpper", `^[a-z]+$`: "u_ToLower"} {
		tr := newTestTranslator()
		e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: pattern}
		if _, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort}); err != nil {
			t.Fatal(err)
		}
		if len(tr.regexpMatched) != 1 || !slices.Contains(tr.regexpMatched[0].fixed, g) {
			t.Errorf("%s: %v has no instance of %s", pattern, tr.regexpMatched, g)
		}
	}
	for _, pattern := range []string{`[A-Z]+`, `^[A-Za-z]+$`, `^.+$`, `(?m)^[A-Z]$`, `^\x{FFFD}$`} {
		tr := newTestTranslator()
		e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: pattern}
		if _, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort}); err != nil {
			t.Fatal(err)
		}
		for _, r := range tr.regexpMatched {
			if slices.Contains(r.fixed, "u_ToUpper") {
				t.Errorf("%s has an instance of u_ToUpper", pattern)
			}
		}
	}
}

// The tables regexp/syntax builds its classes from are the models', so that
// a class that is a classification of the unicode package is its model.
func TestTheRegexpTablesAreTheModels(t *testing.T) {
	t.Parallel()
	if unicode.Version != unicodeVersion {
		t.Skipf("this toolchain's Unicode is %s, the models' %s", unicode.Version, unicodeVersion)
	}
	re, err := syntax.Parse(`\pL`, syntax.Perl)
	if err != nil {
		t.Fatal(err)
	}
	if name, ok := unicodeClassOf(normalize(re.Rune)); !ok || name != "IsLetter" {
		t.Errorf("\\pL is %q (%v), not IsLetter", name, ok)
	}
	if !utf8.ValidRune(unicode.MaxRune) {
		t.Fatal("unicode.MaxRune is no rune")
	}
}

// A repetition nested in repetitions would make a sample of gigabytes: it is
// dropped, and the match is translated all the same.
func TestASampleOfNestedRepetitionsIsDropped(t *testing.T) {
	t.Parallel()
	pattern := "^" + strings.Repeat("(?:a", 18) + strings.Repeat(")*", 18) + "$"
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	if s, ok := regexpSampleOf(re, rng, 1); ok || s != "" {
		t.Errorf("a sample of %d bytes was made", len(s))
	}
	if s, ok := regexpSampleOf(re, rng, 0); !ok || s != "" {
		t.Errorf("the shortest sample is %q, %v", s, ok)
	}
	tr := newTestTranslator()
	e := &goreader.Std{Pkg: "regexp", Name: "MatchString", Pattern: pattern}
	if _, err := tr.stdRegexp(e, []val{{term: "s", sort: stringSort}}, []sort{boolSort}); err != nil {
		t.Fatal(err)
	}
	for _, s := range tr.regexpSamples {
		if len(s) > regexpSampleBudget {
			t.Errorf("a sample of %d bytes is tried", len(s))
		}
	}
}

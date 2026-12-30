package leanexport

import (
	goast "go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A ' in a name starts no character literal.
func TestATermWithAMarkInAName(t *testing.T) {
	for term, want := range map[string]string{
		"money'addTax 1":       "(money'addTax 1)",
		"money'zero":           "money'zero",
		"(money'addTax 'a' 1)": "(money'addTax 'a' 1)",
		"' '":                  "' '",
		"f ' '":                "(f ' ')",
	} {
		if got := atom(term); got != want {
			t.Errorf("atom(%s) is %s, want %s", term, got, want)
		}
	}
	if got, want := outsideBrackets("money'a'b (';' ;) ';';x"), "money'a'b   ; x"; got != want {
		t.Errorf("outsideBrackets is %q, want %q", got, want)
	}
}

func TestNamesInLean(t *testing.T) {
	for n, want := range map[string]string{
		"addTax": "addTax", "end": "«end»", "money·addTax": "money'addTax", "money·end": "money'end",
		"税": "«税»", "税·of": "«税'of»", "σ": "σ", "café": "café", "ł": "ł", "λx": "«λx»", "«c#2»": "«c#2»",
	} {
		if got := name(n); got != want {
			t.Errorf("name(%s) is %s, want %s", n, got, want)
		}
	}
}

// Every word the export writes on its own is sorted: a variable of the name is
// written otherwise (coreNames, leanRenamed), it is a keyword (leanReserved), or a
// variable of the name takes nothing from it, for the reason given here. A
// word is read off what the export writes of the programs of this repository,
// less their own words, and off the pieces of Lean in the export's own code.
func TestEveryWordWrittenIsSorted(t *testing.T) {
	sorted := map[string]bool{}
	for w := range strings.FieldsSeq(harmlessWords) {
		sorted[w] = true
	}
	found := map[string]string{}
	word := regexp.MustCompile(`(?:^|[^\p{L}\p{N}_'.%«\\])([\p{L}_][\p{L}\p{N}_']*)`)
	add := func(text, from string) {
		for _, m := range word.FindAllStringSubmatch(text, -1) {
			if w := m[1]; !sorted[w] && !leanRenamed[w] && coreNames[w] == "" && !leanReserved[w] && !generated.MatchString(w) {
				found[w] = from
			}
		}
	}
	// The pieces of Lean the export is written with: its string literals, but
	// for those that say why something is left out, which read as English.
	english := regexp.MustCompile(`\b(the|is|are|it|its|not|which|that|of an?)\b`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		goast.Inspect(tree, func(n goast.Node) bool {
			switch n := n.(type) {
			case *goast.ImportSpec, *goast.Field:
				return false
			case *goast.BasicLit:
				s, err := strconv.Unquote(n.Value)
				// What holds no space, mark or dot is a name the code looks
				// for, not a piece of Lean.
				if n.Kind == token.STRING && err == nil && !strings.HasPrefix(s, "--") &&
					!english.MatchString(s) && strings.ContainsAny(s, " .(:") {
					add(leanComment.ReplaceAllString(s, ""), f)
				}
			}
			return true
		})
	}
	for _, w := range slices.Sorted(maps.Keys(found)) {
		t.Errorf("%s (%s) is written and not sorted: a variable of the name may be read for it", w, found[w])
	}
}

var (
	leanComment = regexp.MustCompile(`(?m)--.*$|"(?:\\.|[^"\\])*"`)
	// generated are the names the export makes for itself, each made anew
	// where a variable has it.
	generated = regexp.MustCompile(`^__`)
)

// harmlessWords are written, and no variable takes anything from them, line by
// line: what starts with _ is the export's own; a namespace of the models is
// named from Whisker's where a variable has its name (see qualified), and what
// binds Run or a name of a model it calls is left out; deriving
// takes classes, which no variable is read for; what follows is read only
// after a dot; and the rest are words of messages, and names the export makes
// anew where a variable has them.
const harmlessWords = `
	_ _' _root_
	rt strings strconv unicode utf8 Run
	DecidableEq Inhabited Repr
	casesOn ctorIdx mk noConfusion noConfusionType recOn
	a an and arm as b back bare branch cannot comes compares contract count dict e effect effects errors export
	fmt fn function functions github has holds indexing itself l later lean lit m map model models negative nil no
	of on out p parameter q reads requirement runtime say shift side slicing tuple type values version whisker whose
	written B Go ID L Lean N Struct
`

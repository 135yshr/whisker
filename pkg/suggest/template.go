package suggest

import "fmt"

// Candidate is one claim about a Go function, written as a Whisker function
// with a contract.
type Candidate struct {
	// Name is the Whisker function's.
	Name string
	// Source is its declaration.
	Source string
	// Type is which of the design's sorts of claim it is (see the types
	// below).
	Type int
	// Stops says the claim is that the call does not stop, so that an input
	// that stops it breaks it.
	Stops bool
	// Whole says the claim is of every input, none cut down or refused, so
	// that holding it says the call does not stop.
	Whole bool
	// Wider are the names of claims of the same function that say what this
	// one does of more: when one holds, this one is not tried.
	Wider []string
	// Helpers are the names of what Source uses, and Imports the lines that
	// import what it calls.
	Helpers []string
	Imports []string
}

// The sorts of claim, numbered as they were designed.
const (
	Unchanged  = 1
	Invariant  = 2
	Characters = 3
	Limits     = 4
	RoundTrip  = 5
	Agreement  = 6
	Order      = 7
	NoStop     = 8
)

// helpers are the functions candidates use, by name: what an input is cut
// down to, and what is compared.
var helpers = map[string]string{
	"lowercaseOf": keeping("lowercaseOf", "c >= 'a' && c <= 'z'"),
	"digitsOf":    keeping("digitsOf", "c >= '0' && c <= '9'"),
	"lettersOf":   keeping("lettersOf", "unicode.isLetter(c)"),
	// What is added to the lowercase letters is the one thing that differs
	// from lowercaseOf, so that a function that changes the case of a letter
	// does not hide what it does to the rest.
	"lowercaseAndMarksOf": keeping("lowercaseAndMarksOf",
		"c >= 'a' && c <= 'z' || unicode.isMark(c)"),
	"lowercaseAndZeroWidthOf": keeping("lowercaseAndZeroWidthOf",
		`c >= 'a' && c <= 'z' || c == '\u{200B}' || c == '\u{200C}' || c == '\u{200D}' || c == '\u{2060}' || c == '\u{FEFF}'`),
	"lettersAndMarksOf": keeping("lettersAndMarksOf", "unicode.isLetter(c) || unicode.isMark(c)"),
	"asciiOf":           keeping("asciiOf", "c < '\\u{80}'"),
	"swappedOf": `fn swappedOf(s String) String {
  runesToString(map(toRunes(s), fn(c Rune) { if c == '-' { '_' } else if c == '_' { '-' } else { c } }))
}
`,
	"inkOf": `fn inkOf(s String) List[Rune] {
  filter(toRunes(s), fn(c Rune) { c != ' ' && (c < '\t' || c > '\r') })
}
`,
}

// helperImports are the Go packages a helper calls.
var helperImports = map[string]string{
	"lettersOf": "unicode", "lowercaseAndMarksOf": "unicode", "lettersAndMarksOf": "unicode",
}

func keeping(name, cond string) string {
	return fmt.Sprintf(`fn %s(s String) String {
  runesToString(filter(toRunes(s), fn(c Rune) { %s }))
}
`, name, cond)
}

// classes are the sorts of text a function with nothing to do on them might
// be expected to give back as they are, the wider of two first: a claim of one
// that holds says what the narrower would, which is then not tried.
var classes = []struct {
	suffix, helper string
	wider          []string
}{
	{"KeepsDigits", "digitsOf", nil},
	{"KeepsLetters", "lettersOf", nil},
	{"KeepsLowercaseWithMarks", "lowercaseAndMarksOf", nil},
	{"KeepsLowercaseWithZeroWidth", "lowercaseAndZeroWidthOf", nil},
	{"KeepsLowercase", "lowercaseOf", []string{"KeepsLetters", "KeepsLowercaseWithMarks", "KeepsLowercaseWithZeroWidth"}},
}

// domains are what a claim that a change of the input changes nothing is tried
// on: all text, and, where that does not hold, parts of it.
var domains = []struct{ suffix, helper string }{
	{"", ""},
	{"OfASCII", "asciiOf"},
	{"OfLettersWithMarks", "lettersAndMarksOf"},
	{"OfLetters", "lettersOf"},
}

// changes are the changes of a text that might change nothing: each writes the
// text given and the one it is compared with.
var changes = []struct {
	suffix, helper string
	given, against func(s string) string
}{
	{"IgnoresZeroWidthBefore", "", func(s string) string { return zeroWidth + " + " + s }, asIs},
	{"IgnoresZeroWidthAfter", "", func(s string) string { return s + " + " + zeroWidth }, asIs},
	{"IgnoresHyphenOrUnderscore", "swappedOf", func(s string) string { return "swappedOf(" + s + ")" }, asIs},
	{"IgnoresCase", "", func(s string) string { return "upper(" + s + ")" }, func(s string) string { return "lower(" + s + ")" }},
}

func asIs(s string) string { return s }

// zeroWidth is a text of one character of no width, U+200B.
const zeroWidth = `runesToString(['\u{200B}'])`

// symbols are the characters a conversion may be expected to leave none of.
var symbols = []struct{ suffix, text string }{
	{"LeavesNoHyphen", "-"},
	{"LeavesNoUnderscore", "_"},
	{"LeavesNoSpace", " "},
	{"LeavesNoDot", "."},
}

// maxSize is the largest number a candidate gives a function that also takes
// text or a list, where a number is likely a length, a width or a count, and
// one as large as an Int would have the function make that much.
const maxSize = 64

package suggest

import "fmt"

// Candidate is one claim about a Go function, written as a Whisker function
// with a contract.
type Candidate struct {
	// Name is the Whisker function's.
	Name string
	// Source is its declaration.
	Source string
	// Says is what the claim says, in a line.
	Says string
	// Partner is the Key of the other function a claim of two is about, and
	// "" for a claim of one.
	Partner string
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
		`c >= 'a' && c <= 'z' || c == '\u{200B}' || c == '\u{200C}' || c == '\u{200D}' || c == '\u{2060}' || c == '\u{FEFF}' || c >= '\u{FE00}' && c <= '\u{FE0F}'`),
	"lettersAndMarksOf": keeping("lettersAndMarksOf", "unicode.isLetter(c) || unicode.isMark(c)"),
	"isNoWidth": `fn isNoWidth(c Rune) Bool {
  c >= '\u{200B}' && c <= '\u{200D}' || c == '\u{2060}' || c == '\u{FEFF}' || c >= '\u{FE00}' && c <= '\u{FE0F}' || c >= '\u{300}' && c <= '\u{36F}' || c >= '\u{20D0}' && c <= '\u{20F0}'
}
`,
	"startsUpper":     ending("startsUpper", "toRunes(s)", "unicode.isUpper(c)"),
	"startsSeparator": ending("startsSeparator", "toRunes(s)", "c == '-' || c == '_' || c == '.'"),
	"startsSpace":     ending("startsSpace", "toRunes(s)", "c == ' ' || c >= '\\t' && c <= '\\r'"),
	"endsSeparator":   ending("endsSeparator", "reverse(toRunes(s))", "c == '-' || c == '_' || c == '.'"),
	"endsSpace":       ending("endsSpace", "reverse(toRunes(s))", "c == ' ' || c >= '\\t' && c <= '\\r'"),
	"upTo": `fn upTo(s String, sep String) String {
  match reverse(split(s, sep)) {
    [last, ..before] => if len(before) == 0 { s } else { join(reverse(before), sep) }
    [] => s
  }
}
`,
	// changed adds, drops or replaces one part of s, parts being set apart
	// by dots and hyphens.
	"changed": `fn changed(s String, how Int, part String) String {
  if how == 0 { s + "." + part } else if how == 1 { s + "-" + part } else if how == 2 { s + part } else if how == 3 { upTo(s, ".") } else if how == 4 { upTo(s, "-") } else if how == 5 { upTo(s, ".") + "." + part } else if how == 6 { upTo(s, "-") + "-" + part } else { part }
}
`,
	"asciiOf": keeping("asciiOf", "c < '\\u{80}'"),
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
	"lettersOf": "unicode", "lowercaseAndMarksOf": "unicode", "lettersAndMarksOf": "unicode", "startsUpper": "unicode",
}

// ending is a helper that says whether the first of chars, the characters of
// a text from one of its ends, is one cond holds of. It takes the list apart
// with match, which verify can look through, as head it cannot.
func ending(name, chars, cond string) string {
	return fmt.Sprintf(`fn %s(s String) Bool {
  match %s {
    [c, ..rest] => %s
    [] => false
  }
}
`, name, chars, cond)
}

// helperNeeds are the helpers a helper calls.
var helperNeeds = map[string][]string{"changed": {"upTo"}}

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
	suffix, helper, what string
	wider                []string
}{
	{"KeepsDigits", "digitsOf", "ASCII digits", nil},
	{"KeepsLetters", "lettersOf", "letters", nil},
	{"KeepsLowercaseWithMarks", "lowercaseAndMarksOf", "lowercase letters with combining marks", nil},
	{"KeepsLowercaseWithZeroWidth", "lowercaseAndZeroWidthOf", "lowercase letters with characters of no width", nil},
	{"KeepsLowercase", "lowercaseOf", "ASCII lowercase letters", []string{"KeepsLetters", "KeepsLowercaseWithMarks", "KeepsLowercaseWithZeroWidth"}},
}

// domains are what a claim that a change of the input changes nothing is tried
// on: all text, and, where that does not hold, parts of it.
var domains = []struct{ suffix, helper, what string }{
	{"", "", ""},
	{"OfASCII", "asciiOf", " (of ASCII text)"},
	{"OfLettersWithMarks", "lettersAndMarksOf", " (of letters and combining marks)"},
	{"OfLetters", "lettersOf", " (of letters)"},
}

// changes are the changes of a text that might change nothing: each writes the
// text given and the one it is compared with. Those that are width are only
// of what measures a width.
var changes = []struct {
	suffix, helper, what string
	width                bool
	given, against       func(s string) string
}{
	{"IgnoresZeroWidthBefore", "", "with a character of no width before the text", false, adding(zeroWidth, true), asIs},
	{"IgnoresZeroWidthAfter", "", "with a character of no width after the text", false, adding(zeroWidth, false), asIs},
	{"IgnoresHyphenOrUnderscore", "swappedOf", "with - and _ changed for one another", false,
		func(s string) string { return "swappedOf(" + s + ")" }, asIs},
	{"IgnoresCase", "", "in upper or lower case", false,
		func(s string) string { return "upper(" + s + ")" }, func(s string) string { return "lower(" + s + ")" }},
	{"IgnoresCombiningMark", "", "with a combining mark after the text", true, adding(`runesToString(['\u{301}'])`, false), asIs},
	{"IgnoresVariationSelector", "", "with a variation selector after the text", true, adding(`runesToString(['\u{FE0F}'])`, false), asIs},
	{"IgnoresJoiner", "", "with a joiner after the text", true, adding(`runesToString(['\u{200D}'])`, false), asIs},
}

// adding puts what before the text, or after it.
func adding(what string, before bool) func(string) string {
	return func(s string) string {
		if before {
			return what + " + " + s
		}
		return s + " + " + what
	}
}

func asIs(s string) string { return s }

// zeroWidth is a text of one character of no width, U+200B.
const zeroWidth = `runesToString(['\u{200B}'])`

// symbols are the characters a conversion may be expected to leave none of.
var symbols = []struct{ suffix, text, what string }{
	{"LeavesNoHyphen", "-", "hyphen"},
	{"LeavesNoUnderscore", "_", "underscore"},
	{"LeavesNoSpace", " ", "space"},
	{"LeavesNoDot", ".", "dot"},
}

// maxSize is the largest number a candidate gives a function that also takes
// text or a list, where a number is likely a length, a width or a count, and
// one as large as an Int would have the function make that much.
const maxSize = 64

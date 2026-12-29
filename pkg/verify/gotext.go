package verify

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The functions of errors, fmt and strconv that goreader reads (see
// goreader/text.go) are translated here.

// madeError is the term of an error a modeled function makes, with the message
// msg: a number no sentinel error has, so it is equal to none and is not nil.
func (t *translator) madeError(msg string) string {
	t.usesStrings = true
	t.need(errorSort)
	return fmt.Sprintf("(goerr %s %s)", bvLit(errorMade, sort{bits: 32}), msg)
}

// stdErrors translates a function of errors.
func (t *translator) stdErrors(e *goreader.Std, args []val) ([]string, error) {
	t.converts = true
	if e.Name != "New" {
		return nil, unsup("%s: errors.%s is not modeled", e.At, e.Name)
	}
	if err := stdArgs(e, args, stringSort); err != nil {
		return nil, err
	}
	return []string{t.madeError(args[0].term)}, nil
}

// stdFmt translates fmt.Sprintf of a format in its parts: what is written of
// each part, one after another. A string is written as it is (with %q, as
// strconv.Quote gives it), an integer in decimal, a bool as true or false, and
// an error as its message, nil as fmt writes a nil interface.
func (t *translator) stdFmt(e *goreader.Std, args []val) ([]string, error) {
	if e.Name != "Sprintf" {
		return nil, unsup("%s: fmt.%s is not modeled", e.At, e.Name)
	}
	t.usesStrings, t.converts = true, true
	var out []string
	for _, p := range e.Format {
		if p.Verb == 0 {
			out = append(out, stringLit(p.Text))
			continue
		}
		if len(args) == 0 {
			return nil, unsup("%s: fmt.Sprintf is given too few operands", e.At)
		}
		a := args[0]
		args = args[1:]
		switch {
		case a.sort.equal(errorSort):
			out = append(out, t.errorText(a.term, p.Verb))
		case a.sort.isStr && p.Verb == 'q':
			out = append(out, t.quoted(a.term))
		case a.sort.isStr && (p.Verb == 's' || p.Verb == 'v'):
			out = append(out, a.term)
		case a.sort.isInt() && (p.Verb == 'd' || p.Verb == 'v'):
			out = append(out, intText(a.term, a.sort))
		case a.sort.isBool && p.Verb == 'v':
			out = append(out, boolAsText(a.term))
		default:
			return nil, unsup("%s: fmt.Sprintf is given an operand that is not modeled with %%%c", e.At, p.Verb)
		}
	}
	switch len(out) {
	case 0:
		return []string{stringLit("")}, nil
	case 1:
		return out, nil
	}
	return []string{"(str.++ " + strings.Join(out, " ") + ")"}, nil
}

// errorText is what fmt writes of the error err with %s or %v: its message,
// and of nil what fmt writes of a nil interface. Every error that is read is
// nil, a sentinel error or one a modeled function made (a parameter or a field
// of type error is not read), none of which has a Format method.
func (t *translator) errorText(err string, verb byte) string {
	null := "<nil>"
	if verb == 's' {
		null = "%!s(<nil>)"
	}
	t.need(errorSort)
	return fmt.Sprintf("(ite %s %s %s)", isNilError(err), stringLit(null), errorMessage(err))
}

// stdStrconv translates a function of strconv, each result exactly what Go's
// gives, on failure too: a parse out of range gives the nearest limit, one of
// what is not a number 0, and an error with strconv's text.
func (t *translator) stdStrconv(e *goreader.Std, args []val) ([]string, error) {
	if len(args) != 1 {
		return nil, unsup("%s: strconv.%s is not modeled so", e.At, e.Name)
	}
	v := args[0]
	t.usesStrings, t.converts = true, true
	switch e.Name {
	case "Itoa", "FormatInt", "FormatUint":
		if !v.sort.isInt() || v.sort.isRune {
			return nil, unsup("%s: strconv.%s is given what is not an integer", e.At, e.Name)
		}
		return []string{intText(v.term, v.sort)}, nil
	case "FormatBool":
		if !v.sort.isBool {
			return nil, unsup("%s: strconv.%s is given what is not a bool", e.At, e.Name)
		}
		return []string{boolAsText(v.term)}, nil
	}
	if err := stdArgs(e, args, stringSort); err != nil {
		return nil, err
	}
	s := v.term
	failed := func(reason string) string {
		return t.madeError(fmt.Sprintf("(str.++ %s %s %s %s)", stringLit("strconv."+e.Name+": parsing "), t.quoted(s), stringLit(": "), reason))
	}
	switch e.Name {
	case "ParseBool":
		one := func(texts ...string) string {
			var out []string
			for _, x := range texts {
				out = append(out, fmt.Sprintf("(= %s %s)", s, stringLit(x)))
			}
			return "(or " + strings.Join(out, " ") + ")"
		}
		yes := one("1", "t", "T", "TRUE", "true", "True")
		known := or(yes, one("0", "f", "F", "FALSE", "false", "False"))
		return []string{yes, fmt.Sprintf("(ite %s %s %s)", known, nilError, failed(stringLit("invalid syntax")))}, nil
	case "Atoi", "ParseInt", "ParseUint":
		p := parseNumber(s, e.Bits, e.Name != "ParseUint")
		t.need(errorSort)
		reason := fmt.Sprintf("(ite %s %s %s)", p.outOfRange, stringLit("value out of range"), stringLit("invalid syntax"))
		return []string{p.value, fmt.Sprintf("(ite (or %s %s) %s %s)", p.syntax, p.outOfRange, failed(reason), nilError)}, nil
	}
	return nil, unsup("%s: strconv.%s is not modeled", e.At, e.Name)
}

// boolAsText is the text of the Bool b.
func boolAsText(b string) string {
	return fmt.Sprintf("(ite %s %s %s)", b, stringLit("true"), stringLit("false"))
}

// intText is the decimal text of the integer x of the sort s.
func intText(x string, s sort) string {
	digits := func(x string) string { return fmt.Sprintf("(str.from_int (bv2nat %s))", x) }
	if !s.signed {
		return digits(x)
	}
	// The negation of the least integer is itself, whose unsigned value is
	// what it is less than zero.
	return fmt.Sprintf("(ite (bvslt %s %s) (str.++ %s %s) %s)", x, bvLit(0, s), stringLit("-"), digits("(bvneg "+x+")"), digits(x))
}

// numberRead is what a parse of an integer comes to: the value, and whether the
// text is not a number or is one out of range.
type numberRead struct{ value, syntax, outOfRange string }

// parseNumber is strconv's parse of the string s in base 10 into an integer of
// bits bits, signed or not. A signed one may begin with + or -, an unsigned one
// may not. Go reads the digits left to right and stops at the first that goes
// past the unsigned bits, before it looks at what follows, so digits that do
// are out of range whatever comes after them.
func parseNumber(s string, bits int, signed bool) numberRead {
	rest, neg := s, "false"
	if signed {
		sign := fmt.Sprintf("(or (str.prefixof %s %s) (str.prefixof %s %s))", stringLit("+"), s, stringLit("-"), s)
		rest = fmt.Sprintf("(ite %s (str.substr %s 1 (- (str.len %s) 1)) %s)", sign, s, s, s)
		neg = fmt.Sprintf("(str.prefixof %s %s)", stringLit("-"), s)
	}
	most := uint64(1)<<(bits-1)<<1 - 1 // all ones, of bits bits, 64 too
	digits := fmt.Sprintf(`(str.in_re %s (re.+ (re.range "0" "9")))`, rest)
	over := fmt.Sprintf("(str.in_re %s %s)", rest, pastRE(most))
	n := fmt.Sprintf("(str.to_int %s)", rest)
	p := numberRead{syntax: fmt.Sprintf("(and (not %s) (not %s))", over, digits)}
	value := func(v string) string { return fmt.Sprintf("((_ int2bv 64) %s)", v) }
	limit := func(v uint64) string { return fmt.Sprintf("(_ bv%d 64)", v) }
	if !signed {
		p.outOfRange = over
		p.value = fmt.Sprintf("(ite %s %s (ite %s %s %s))", p.syntax, limit(0), over, limit(most), value(n))
		return p
	}
	half := uint64(1) << (bits - 1)
	cut := strconv.FormatUint(half, 10)
	p.outOfRange = fmt.Sprintf("(or %s (and %s (ite %s (> %s %s) (>= %s %s))))", over, digits, neg, n, cut, n, cut)
	// -half is half itself in 64 bits, negated.
	least := "(bvneg " + limit(half) + ")"
	p.value = fmt.Sprintf("(ite %s %s (ite %s (ite %s %s %s) %s))", p.syntax, limit(0), p.outOfRange, neg, least, limit(half-1),
		value(fmt.Sprintf("(ite %s (- %s) %s)", neg, n, n)))
	return p
}

// pastRE are the strings that begin with digits of a number greater than most:
// any zeros, then either more digits than most has, the first not zero, or as
// many that are greater, and then anything.
func pastRE(most uint64) string {
	m := strconv.FormatUint(most, 10)
	digit := `(re.range "0" "9")`
	times := func(n int) string { return fmt.Sprintf("((_ re.loop %d %d) %s)", n, n, digit) }
	alts := []string{fmt.Sprintf(`(re.++ (re.range "1" "9") %s)`, times(len(m)))}
	for i := range len(m) {
		if m[i] == '9' {
			continue
		}
		parts := []string{}
		if i > 0 {
			parts = append(parts, fmt.Sprintf("(str.to_re %s)", stringLit(m[:i])))
		}
		parts = append(parts, fmt.Sprintf(`(re.range "%c" "9")`, m[i]+1))
		if left := len(m) - i - 1; left > 0 {
			parts = append(parts, times(left))
		}
		if len(parts) == 1 {
			alts = append(alts, parts[0])
			continue
		}
		alts = append(alts, "(re.++ "+strings.Join(parts, " ")+")")
	}
	return `(re.++ (re.* (str.to_re "0")) (re.union ` + strings.Join(alts, " ") + `) re.all)`
}

// plainRE are the characters strconv.Quote writes as they are: the printable
// ones of ASCII but the quote and the backslash.
const plainRE = `(re.* (re.union (re.range " " "!") (re.range "#" "[") (re.range "]" "~")))`

// quoteDecl declares what strconv.Quote gives of a string that is not all
// plain, of which nothing is said: a proof then holds whatever it gives, and a
// counterexample that rests on it is one only if a run breaks too. Where a
// model is evaluated on an input, it is defined (see quoteDef).
const quoteDecl = "(declare-fun go_quote (String) String)"

// quoted is strconv.Quote of the string s: exact where s is plain.
func (t *translator) quoted(s string) string {
	t.unsaid = true
	if !t.declared["go_quote"] {
		t.declared["go_quote"] = true
		t.funs = append(t.funs, quoteDecl, fmt.Sprintf("(define-fun go_quoted ((s String)) String (ite (str.in_re s %s) (str.++ %s s %s) (go_quote s)))", plainRE, stringLit(`"`), stringLit(`"`)))
	}
	return "(go_quoted " + s + ")"
}

// nativeOfStrings are the functions of strings said with what the solver's
// strings have. The others are functions that recurse over a text, which the
// solver does not end on in a time its steps bound where the text has a quoted
// part of which nothing is said (see restsOnQuote).
var nativeOfStrings = map[string]bool{
	"Contains": true, "HasPrefix": true, "HasSuffix": true, "Index": true,
	"Cut": true, "CutPrefix": true, "CutSuffix": true, "TrimPrefix": true, "TrimSuffix": true, "Clone": true,
}

// restsOnQuote says whether term is made of a text strconv.Quote gives, itself
// or through the symbols it names.
func (t *translator) restsOnQuote(term string) bool {
	if !t.declared["go_quote"] {
		return false
	}
	defs := make(map[string]string, len(t.defRecs))
	for _, d := range t.defRecs {
		defs[d.name] = d.term
	}
	seen := map[string]bool{}
	for todo := []string{term}; len(todo) > 0; {
		next := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, s := range smtSymbol.FindAllString(next, -1) {
			if s == "go_quoted" {
				return true
			}
			if d, ok := defs[s]; ok && !seen[s] {
				seen[s] = true
				todo = append(todo, d)
			}
		}
	}
	return false
}

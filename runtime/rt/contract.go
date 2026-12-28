package rt

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// A broken contract is a defect, not an error.
//
// An error is what the world outside the program does to it, and a correct
// program meets errors: a missing file, text that is not a number. A contract
// is the program's own promise about itself, so a clause that does not hold
// means a function was called wrongly (requires) or answered wrongly (ensures), and
// there is no correct program in which that happens. Handling it would turn a
// bug into a default value, so nothing in the language handles it: it is not a
// Failure, nothing that handles a failure (`?`, a match on a Result) lets it
// past, and the run ends with the report and exit status 3.
//
// It travels as a panic carrying a *Violation, in boxed and typed code alike,
// because a panic is the one way out that no Failure-shaped check stops. The
// place that recovers a panic — the reflection bridge — passes it on, and
// RunMain, the test runner and the playground are the places that end at it.

// Violation kinds: a requires clause is a precondition and an ensures clause a
// postcondition. A kind is the word a program writes it with.
const (
	KindRequires = "requires"
	KindEnsures  = "ensures"
	// KindDefect is a defect that is not a contract: an operation that cannot
	// be done (a division by zero, an index out of range) or a builtin that was
	// misused. It is reported and ends the program the way a broken contract
	// does, with status 3, and nothing catches it.
	KindDefect = "defect"
)

// ExitContract is the status a program that broke a contract ends with. 1 is an
// error nothing handled, and 2 is left alone because Go's own runtime ends a
// program with it for a panic that is nobody's report.
const ExitContract = 3

// valueWidth is how many characters of one value a report shows.
const valueWidth = 80

// Violation is a broken contract clause: the report of a defect.
type Violation struct {
	// Kind is KindRequires or KindEnsures.
	Kind string
	// Function is the function whose contract it is.
	Function string
	// Clause is the clause as the program wrote it, with `result` for the
	// returned value.
	Clause string
	// Names and Values are the names the clause mentions that have a value to
	// show — the function's parameters, and the returned value for an ensures
	// clause — in the order the clause meets them, and what each held.
	Names  []string
	Values []Value
	// Position is who is answerable: where the function was called from for a
	// requires clause, where the function is for an ensures clause.
	Position string
	// Message is the whole message of a KindDefect, which has no clause.
	Message string
	// Panicked says, of a KindDefect, that a Go function called panic with
	// a value that is not a run-time error of Go: the defect is a panic,
	// whatever Message says.
	Panicked bool
}

func (v *Violation) Error() string { return v.Report() }

// Defect is the value a defect panics with, under the name a Go caller of a
// package written by `whisker export go` recovers it by: a broken contract, an
// overflow or a division by zero alike. It is a Violation, so Error is what
// the program would print, and Msg the message without the position.
type Defect = Violation

// Violated panics with the Violation of a clause that did not hold. kv are the
// names and values to report, alternating: "lo", lo, "hi", hi. For a requires clause the
// position is the call site the callee was handed (see Site), or the statement
// that was running when none was.
func Violated(kind, fn, clause, pos string, kv ...any) {
	v := &Violation{Kind: kind, Function: fn, Clause: clause, Position: pos}
	for i := 0; i+1 < len(kv); i += 2 {
		name, _ := kv[i].(string)
		val, _ := kv[i+1].(Value)
		if val == nil {
			val = NewUnit()
		}
		if strings.Contains(name, labelSep) {
			name = displayName(name) // of a file that is imported
		}
		v.Names = append(v.Names, name)
		v.Values = append(v.Values, val)
	}
	if v.Position == "" {
		v.Position = Where()
	}
	panic(v)
}

// site is the position of the call about to enter a function that has a
// contract. See Site. Like here it is atomic, so that parMap's goroutines can
// note and take it at once; nil means nothing is noted.
var site atomic.Pointer[string]

// clearSite forgets the noted site. Here calls it before every statement, and
// nearly always there is nothing to forget, so it only loads unless there is.
func clearSite() {
	if site.Load() != nil {
		site.Store(nil)
	}
}

// Site notes where a call is made from and hands back v untouched. Generated
// code wraps the last argument of a call to a function with a contract in it,
// so that it runs after every argument has been worked out and just before the
// function is entered, and the function's checks read it with TakeSite.
//
// Without it a requires clause could only report the statement the call is in, which is the
// right line and the wrong column for `print(clamp(1, 5, 2))`.
func Site[T any](pos string, v T) T {
	NoteSite(pos)
	return v
}

// CallAt is Site for a call with no argument to wrap: it notes where the call
// is made from, then makes it.
func CallAt[T any](pos string, f func() T) T {
	NoteSite(pos)
	return f()
}

// NoteSite is Site for a caller that has no argument to wrap, the interpreter.
func NoteSite(pos string) { site.Store(pinned(pos)) }

// EnterFromGo is Here for a function of a package written by `whisker export
// go`: the function a Go program called calls it first, so that until the
// Whisker function runs the program is at the line of Go that made the call,
// file:line. A defect raised converting what Go handed in names that line,
// and so does a broken requires, as a program's report names the call that
// broke it, rather than wherever the program last was.
func EnterFromGo() {
	// 0 is EnterFromGo, 1 the exported function, 2 the Go code that called it.
	if _, file, line, ok := runtime.Caller(2); ok {
		Here(file + ":" + strconv.Itoa(line))
	}
}

// TakeSite is the position the call entering the function was made from: the
// one Site noted, once, or where the program was when nothing was noted, as a
// call by value or through a pipe is.
func TakeSite() string {
	if s := site.Swap(nil); s != nil && *s != "" {
		return *s
	}
	return Where()
}

// KindWord is the word a program writes the kind with: requires or ensures,
// and defect for a defect.
func (v *Violation) KindWord() string {
	return v.Kind
}

// Msg is what was broken, without the position: a defect's own message, or
// for a broken contract the clause, named with the function and its kind.
//
// A function of an imported file is called as that file writes it, or, where
// EnvLabels is set, by the name it has in the whole program.
func (v *Violation) Msg() string {
	if v.Kind == KindDefect {
		return v.Message
	}
	fn := v.Function
	if os.Getenv(EnvLabels) == "" {
		fn = displayName(fn)
	}
	return fmt.Sprintf("contract violated: %s %s %s", fn, v.KindWord(), v.Clause)
}

// Report is the whole report as it is printed: the position and the message,
// then each value on a line of its own, cut to a width a terminal can read.
func (v *Violation) Report() string {
	var b strings.Builder
	if v.Position != "" {
		b.WriteString(v.Position)
		b.WriteString(": ")
	}
	b.WriteString(v.Msg())
	for i, name := range v.Names {
		b.WriteString("\n  ")
		b.WriteString(name)
		b.WriteString(" = ")
		b.WriteString(Shorten(v.Values[i]))
	}
	return b.String()
}

// Shorten is a value as a report shows it: on one line, with a string quoted
// and every control character written out, cut at 80 characters and ended with
// …. A string that was cut is closed first, so what is shown is well formed. The
// value itself, in the report's values field, is never cut.
//
// The value is written only as far as the line needs: the rest of a huge list
// or string is never turned into text.
func Shorten(val Value) string {
	c := &clipper{max: valueWidth}
	c.value(val)
	if c.cut {
		c.b.WriteString("…")
	}
	return c.b.String()
}

// clipper writes a value as a report shows it, up to a number of characters.
type clipper struct {
	b   strings.Builder
	n   int // characters written
	max int
	cut bool // the value did not fit, and writing has stopped
}

// plain writes text, one character at a time, until the line is full. A
// character that is not printable is written out as an escape.
func (c *clipper) plain(s string) {
	for _, r := range s {
		if c.cut {
			return
		}
		c.text(escapeRune(r, false))
	}
}

// text writes one character, whole or not at all.
func (c *clipper) text(s string) {
	w := utf8.RuneCountInString(s)
	if c.n+w > c.max {
		c.cut = true
		return
	}
	c.b.WriteString(s)
	c.n += w
}

// quoted writes a string in quotes, closing the quote when the string is cut.
func (c *clipper) quoted(s string) {
	if c.cut {
		return
	}
	if c.n+2 > c.max {
		c.cut = true
		return
	}
	c.b.WriteByte('"')
	c.n++
	// One character is kept back for the closing quote.
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		text := escapeRune(r, true)
		if r == utf8.RuneError && size == 1 {
			text = fmt.Sprintf(`\x%02x`, s[i])
		}
		w := utf8.RuneCountInString(text)
		if c.n+w+1 > c.max {
			c.cut = true
			break
		}
		c.b.WriteString(text)
		c.n += w
		i += size
	}
	c.b.WriteByte('"')
	c.n++
}

// value writes v the way a program writes it: strings in quotes, a list, a
// dict, a struct and a variant with their parts written the same way.
func (c *clipper) value(v Value) {
	if c.cut {
		return
	}
	switch v := v.(type) {
	case *String:
		c.quoted(v.Val)
	case *List:
		c.plain("[")
		for i, item := range v.Items {
			if c.cut {
				return
			}
			if i > 0 {
				c.plain(", ")
			}
			c.value(item)
		}
		c.plain("]")
	case *Tuple:
		c.plain("(")
		for i, item := range v.Elems {
			if c.cut {
				return
			}
			if i > 0 {
				c.plain(", ")
			}
			c.value(item)
		}
		c.plain(")")
	case *Map:
		c.plain("{")
		first := true
		for k, item := range v.All() {
			if c.cut {
				return
			}
			if !first {
				c.plain(", ")
			}
			first = false
			c.plain(k)
			c.plain(": ")
			c.value(item)
		}
		c.plain("}")
	case *Struct:
		c.structValue(v)
	default:
		c.plain(v.String())
	}
}

func (c *clipper) structValue(k *Struct) {
	switch {
	case k.isWrapper():
		c.plain(displayName(k.TypeName) + "(")
		c.value(k.Fields["value"])
		c.plain(")")
	case k.Sum != "":
		c.plain(displayName(k.TypeName))
		if len(k.FieldNames) == 0 {
			return
		}
		c.plain("(")
		for i, name := range k.FieldNames {
			if c.cut {
				return
			}
			if i > 0 {
				c.plain(", ")
			}
			c.value(k.Fields[name])
		}
		c.plain(")")
	default:
		c.plain(displayName(k.TypeName) + "{")
		for i, name := range k.FieldNames {
			if c.cut {
				return
			}
			if i > 0 {
				c.plain(", ")
			}
			c.plain(name + ": ")
			c.value(k.Fields[name])
		}
		c.plain("}")
	}
}

// escapeRune is how a character is written on a line of a report: as it is when
// it can be seen, and as an escape when it cannot, so that nothing a value holds
// ends the line or moves the cursor. In a quoted string a quote and a backslash
// are escaped too.
func escapeRune(r rune, inString bool) string {
	if unicode.IsPrint(r) && (!inString || (r != '"' && r != '\\')) {
		return string(r)
	}
	q := strconv.Quote(string(r))
	return q[1 : len(q)-1]
}

// Value is the report as a value a program can read, which `assertViolates` and
// `assert_violates` hand back: a struct of the five fields, kind, function,
// clause, position as strings and values as a dict from each name to what it
// held, whole.
func (v *Violation) Value() Value {
	items := make(map[string]Value, len(v.Names))
	for i, name := range v.Names {
		items[name] = v.Values[i]
	}
	return NewStruct("ContractViolation",
		[]string{"kind", "function", "clause", "values", "position"},
		NewString(v.KindWord()), NewString(displayName(v.Function)), NewString(v.Clause),
		NewMap(items), NewString(v.Position))
}

// AsViolation reports whether a recovered panic is a broken contract.
func AsViolation(r any) (*Violation, bool) {
	v, ok := r.(*Violation)
	return v, ok
}

// reportAndExit ends the program with a report: through the same hook Exit
// uses, so that a test can stand in for the process.
func reportAndExit(v *Violation) {
	fmt.Fprintln(os.Stderr, v.Report())
	exit(ExitContract)
}

// Defectf ends the program with a report: an operation that cannot be done, or a
// builtin used wrongly, is a defect in the program, not an error it can
// handle. It panics with a *Violation of kind KindDefect, so everything that
// lets a broken contract through lets this through, and RunMain, the test
// runner and the playground end at it with status 3. It has a Value result so
// that a helper can write `return Defectf(...)` where it used to return a
// Failure.
func Defectf(format string, args ...any) Value {
	panic(&Violation{Kind: KindDefect, Message: fmt.Sprintf(format, args...), Position: Where()})
}

// Holds reads a contract clause that is not a plain Go bool as true or false;
// like any condition it must be a bool.
// A clause that is a failure cannot be read as either, which is a defect.
func Holds(v Value) bool {
	if f, ok := v.(*Failure); ok {
		Defectf("error: a contract clause could not be worked out: %s", f.Msg())
	}
	return Cond(v)
}

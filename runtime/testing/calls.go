package rttesting

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
)

// A program `prove` builds runs pure functions of a program on inputs it is
// given, and writes what each did, so that the Lean model of each can be held
// to the program: ServeCalls reads a call a line and answers it a line.
//
// A value is written as a token: an int or a uint in decimal, a bool as true or
// false, a float as ~ and the bits of its IEEE 754 binary64 in decimal, a
// string quoted as Go quotes it, a list as [its elements, by commas], a
// tuple as (its elements, by commas), a struct or a new type as {its fields,
// in order, by commas} and a variant as @, its name as a program writes it,
// and {its fields}, and a Dict as %{its entries, by commas, in the order of
// their keys, each the key quoted, a : and the value}. A call is the function's
// name and its arguments, each after a tab; a token holds no tab, as a quoted string writes
// it \t.

// CallMark starts each line ServeCalls writes, so that nothing else the
// program writes is taken for an answer.
const CallMark = "whisker-call:"

// The answers ServeCalls writes after CallMark, a tab after each part.
const (
	// CallOK is a call that returned: the value follows.
	CallOK = "ok"
	// CallRefused is an input the function's own requires refused: it is not
	// one the function is given.
	CallRefused = "refused"
	// CallDefect is a call that stopped on a defect or a Go panic: the kind
	// follows, as a Lean model names it (DefectKind), "" when it is none of
	// those, then the message, quoted.
	CallDefect = "defect"
	// CallContract is a call that stopped where a model of the function has
	// nothing to say: on an ensures, or in the clauses of one, or in the
	// function's own requires as they are worked out on the way in. The report
	// follows, quoted. A requires that does not hold where a function is
	// called is a CallDefect of the kind DefectContract.
	CallContract = "contract"
	// CallError is a call that could not be made: why follows, quoted.
	CallError = "error"
	// CallSlow is a call that made CallSteps steps and was stopped.
	CallSlow = "slow"
)

// DefectContract is the kind of a CallDefect that stopped on the requires of a
// function called, as a Lean model names it. The requires of the function the
// call is of, broken by a call it makes on itself, is one too.
const DefectContract = "contract"

// Where the call being answered is: whether the requires of the function
// called were passed on the way in, and how many ensures are being checked. A
// check that stops leaves its count, so it is not zero after a call that
// stopped in one.
var (
	entry    atomic.Pointer[string]
	entered  atomic.Bool
	checking atomic.Int64
)

// Entered says that the requires of fn have held. The program ServeCalls is
// called by marks each function so.
func Entered(fn string) {
	if at := entry.Load(); at != nil && *at == fn {
		entered.Store(true)
	}
}

// EnsuresBegin says that the ensures of a function are being checked, and
// EnsuresEnd that they held.
func EnsuresBegin() { checking.Add(1) }

// EnsuresEnd ends what EnsuresBegin began.
func EnsuresEnd() { checking.Add(-1) }

// CallStack is the most stack a call may use, 64 MB. A function that calls
// itself on an input far deeper than any test would run out of Go's own
// limit, a gigabyte, only after seconds: the program stops sooner, and the
// input is one Go does not answer.
const CallStack = 64 << 20

// CallTarget is a function ServeCalls can call: its name, the names of its
// parameters and the type names of their values (as GenFor reads them), and
// the function, taking them boxed.
type CallTarget struct {
	Name      string
	Params    []string
	TypeNames []string
	// Guarded says that the function has requires, which it marks as passed
	// (see Entered).
	Guarded bool
	Fn      func(args ...rt.Value) rt.Value
}

// ServeCalls answers the calls of standard input, each on a line, until it
// ends: the line of each answer is written once the call is done, so that a
// call that stops the program, as a stack that overflows does, is the one
// after the last answer.
func ServeCalls(targets ...CallTarget) rt.Value {
	debug.SetMaxStack(CallStack)
	serveCalls(os.Stdin, os.Stdout, targets)
	return rt.NewUnit()
}

func serveCalls(in io.Reader, out io.Writer, targets []CallTarget) {
	byName := map[string]CallTarget{}
	for _, t := range targets {
		byName[t.Name] = t
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<24)
	for sc.Scan() {
		fmt.Fprintln(out, CallMark+"\t"+answer(byName, sc.Text()))
	}
}

// answer makes the call of one line and says what it did.
func answer(byName map[string]CallTarget, line string) string {
	parts := strings.Split(line, "\t")
	t, ok := byName[parts[0]]
	if !ok {
		return CallError + "\t" + strconv.Quote("no function "+parts[0])
	}
	if len(parts)-1 != len(t.TypeNames) {
		return CallError + "\t" + strconv.Quote(fmt.Sprintf("%s takes %d arguments, got %d", t.Name, len(t.TypeNames), len(parts)-1))
	}
	args := make([]rt.Value, len(t.TypeNames))
	for i, tn := range t.TypeNames {
		v, err := DecodeValue(tn, parts[i+1])
		if err != nil {
			return CallError + "\t" + strconv.Quote(fmt.Sprintf("argument %d of %s: %v", i+1, t.Name, err))
		}
		args[i] = v
	}
	// An argument that no program could make, a record breaking the clauses of
	// its type, is refused as one the function's own requires refuses is.
	steps.Give(CallSteps)
	_, unmet, broken := drawInput(func() []rt.Value {
		for i, v := range args {
			checkDecoded(t.TypeNames[i], v)
		}
		return args
	})
	if steps.Spent() {
		return CallSlow
	}
	if unmet != "" {
		return CallRefused
	}
	if broken != nil {
		return answerFailure(broken)
	}
	var result rt.Value
	entry.Store(&t.Name)
	entered.Store(false)
	checking.Store(0)
	steps.Give(CallSteps)
	f := callProp(func(a ...rt.Value) rt.Value {
		result = t.Fn(a...)
		return result
	}, args)
	switch {
	case steps.Spent():
		return CallSlow
	case f == nil:
		return CallOK + "\t" + EncodeValue(result)
	case isRefusal(t.Name, t.Params, args, f):
		return CallRefused
	case checking.Load() != 0 || t.Guarded && !entered.Load():
		return CallContract + "\t" + strconv.Quote(f.Msg)
	case f.Violation != nil && f.Violation.Kind == rt.KindRequires:
		return CallDefect + "\t" + DefectContract + "\t" + strconv.Quote(f.Msg)
	}
	return answerFailure(f)
}

// answerFailure says what a call that did not return stopped on.
func answerFailure(f *Failure) string {
	switch {
	case f.Violation != nil && f.Violation.Kind != rt.KindDefect:
		return CallContract + "\t" + strconv.Quote(f.Msg)
	case f.Violation != nil && f.Violation.Panicked:
		// A Go function the bridge called called panic: a panic, as the
		// Lean model writes one, whatever its value says.
		return CallDefect + "\tpanic\t" + strconv.Quote(f.Violation.Message)
	case f.Violation != nil:
		return CallDefect + "\t" + DefectKind(f.Violation.Message, false) + "\t" + strconv.Quote(f.Violation.Message)
	case f.Kind == FailPanic:
		msg := strings.TrimPrefix(f.Msg, "panic: ")
		kind := "panic"
		if f.Runtime {
			kind = DefectKind(msg, true)
		}
		return CallDefect + "\t" + kind + "\t" + strconv.Quote(msg)
	}
	return CallError + "\t" + strconv.Quote(f.Msg)
}

// defectWords are what a message says of each kind of defect, as a Lean model
// names the kind: Whisker's own defects, and the run-time errors of Go.
var defectWords = []struct{ kind, word string }{
	{"divByZero", "division by zero"},
	{"divByZero", "integer divide by zero"},
	{"overflow", "integer overflow"},
	{"overflow", "does not fit in"},
	{"shift", "negative shift amount"},
	{"nil", "nil pointer"},
	{"nil", "cannot deref nothing"},
	{"index", "index out of range"},
	{"index", "slice bounds out of range"},
	// What the runtime stops a string builtin on, which its model gives as
	// a panic (see leanexport's strbuiltin.go).
	{"panic", "replace needs something to search for"},
	{"panic", "pad expects a width of at most"},
	// Go's words for what a Lean model stops a map's write and a make of a
	// slice with.
	{"nil", "assignment to entry in nil map"},
	{"index", "makeslice: len out of range"},
}

// DefectKind names the kind of defect a message reports as a Lean model
// names it: divByZero, overflow, shift, nil or index, or panic for what the
// runtime stops replace and pad on. A Go panic (goPanic)
// that is none of those is a panic; another defect is "". The message is
// Whisker's own, or a run-time error of Go: a Go function that calls panic
// is a panic whatever it says, which its caller tells from the value it
// panicked with before it asks.
func DefectKind(msg string, goPanic bool) string {
	// A Dict read at a key it does not hold says which key, which may be any
	// words, those of another defect among them: it is asked first.
	if strings.HasPrefix(msg, `error: key "`) && strings.HasSuffix(msg, `" not found`) {
		return "index"
	}
	lower := strings.ToLower(msg)
	for _, w := range defectWords {
		if strings.Contains(lower, w.word) {
			return w.kind
		}
	}
	// Whisker's own index of a list says which index: "Index 3 out of range".
	if strings.HasPrefix(lower, "error: index ") && strings.HasSuffix(lower, " out of range") {
		return "index"
	}
	// A Go function the bridge called that panicked came apart.
	if goPanic || strings.Contains(lower, "came apart") {
		return "panic"
	}
	return ""
}

// EncodeValue writes a value as a token (see ServeCalls). A value of a kind a
// token has no form for is written ? and how it prints, quoted.
func EncodeValue(v rt.Value) string {
	switch v := v.(type) {
	case *rt.Int:
		return strconv.FormatInt(v.Val, 10)
	case *rt.UInt:
		return strconv.FormatUint(v.Val, 10)
	case *rt.Rune:
		// The int32 it is, which need not be a code point.
		return strconv.FormatInt(int64(v.Val), 10)
	case *rt.Bool:
		return strconv.FormatBool(v.Val)
	case *rt.Float:
		return "~" + strconv.FormatUint(math.Float64bits(v.Val), 10)
	case *rt.String:
		return strconv.Quote(v.Val)
	case *rt.List:
		return "[" + encodeAll(v.Items) + "]"
	case *rt.Tuple:
		return "(" + encodeAll(v.Elems) + ")"
	case *rt.Map:
		parts := make([]string, 0, v.Len())
		for k, item := range v.All() {
			parts = append(parts, strconv.Quote(k)+":"+EncodeValue(item))
		}
		return "%{" + strings.Join(parts, ",") + "}"
	case *rt.Struct:
		fields := make([]rt.Value, len(v.FieldNames))
		for i, name := range v.FieldNames {
			fields[i] = v.Fields[name]
		}
		out := "{" + encodeAll(fields) + "}"
		if v.Sum != "" {
			out = "@" + strings.TrimPrefix(v.TypeName, "__") + out
		}
		return out
	case nil:
		return "?" + strconv.Quote("nothing")
	}
	return "?" + strconv.Quote(v.String())
}

func encodeAll(vs []rt.Value) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = EncodeValue(v)
	}
	return strings.Join(parts, ",")
}

// DecodeValue reads a token as a value of the type named (as GenFor reads the
// name): an int, a uint, a bool, a float, a string, a list or a tuple of
// those, or a type given to Declare made of them.
func DecodeValue(typeName, text string) (rt.Value, error) {
	n, ok := parseType(typeName)
	if !ok {
		return nil, fmt.Errorf("the type %s is not one a value can be read of", typeName)
	}
	v, rest, err := decode(n, text)
	if err != nil {
		return nil, err
	}
	if rest != "" {
		return nil, fmt.Errorf("%q is left after a %s", rest, typeName)
	}
	return v, nil
}

// Decodable reports whether DecodeValue reads values of the type named. A
// declared type's name is taken to be one it reads: whether it does is known
// to the program that declares it.
func Decodable(typeName string) bool {
	n, ok := parseType(typeName)
	return ok && decodable(n)
}

func decodable(n *typeNode) bool {
	switch n.kind {
	case "int", "uint", "rune", "anyrune", "float", "bool", "string", "named":
		return true
	case "list", "tuple", "dict":
		for _, e := range n.elems {
			if !decodable(e) {
				return false
			}
		}
		return true
	}
	return false
}

// decode reads a value of n at the start of s, and answers what is left.
func decode(n *typeNode, s string) (rt.Value, string, error) {
	switch n.kind {
	case "int":
		tok, rest := number(s)
		v, err := strconv.ParseInt(tok, 10, 64)
		return rt.NewInt(v), rest, err
	case "rune", "anyrune":
		tok, rest := number(s)
		v, err := strconv.ParseInt(tok, 10, 32)
		return rt.NewRune(rune(v)), rest, err
	case "uint":
		tok, rest := number(s)
		v, err := strconv.ParseUint(tok, 10, 64)
		return rt.NewUInt(v), rest, err
	case "float":
		tok, rest := number(strings.TrimPrefix(s, "~"))
		bits, err := strconv.ParseUint(tok, 10, 64)
		if !strings.HasPrefix(s, "~") && err == nil {
			err = fmt.Errorf("a float is ~ and its bits, not %q", s)
		}
		return rt.NewFloat(math.Float64frombits(bits)), rest, err
	case "bool":
		for _, b := range []bool{true, false} {
			if rest, ok := strings.CutPrefix(s, strconv.FormatBool(b)); ok {
				return rt.NewBool(b), rest, nil
			}
		}
		return nil, s, fmt.Errorf("%q is not a bool", s)
	case "string":
		q, err := strconv.QuotedPrefix(s)
		if err != nil {
			return nil, s, fmt.Errorf("%q is not a quoted string", s)
		}
		str, err := strconv.Unquote(q)
		return rt.NewString(str), s[len(q):], err
	case "list", "tuple":
		open, closing := "[", "]"
		if n.kind == "tuple" {
			open, closing = "(", ")"
		}
		rest, ok := strings.CutPrefix(s, open)
		if !ok {
			return nil, s, fmt.Errorf("%q does not start with %s", s, open)
		}
		var items []rt.Value
		for i := 0; ; i++ {
			if after, ok := strings.CutPrefix(rest, closing); ok && (n.kind == "list" || i == len(n.elems)) {
				if n.kind == "tuple" {
					return rt.NewTuple(items...), after, nil
				}
				return rt.NewList(items...), after, nil
			}
			if i > 0 {
				after, ok := strings.CutPrefix(rest, ",")
				if !ok {
					return nil, rest, fmt.Errorf("%q does not go on with , or %s", rest, closing)
				}
				rest = after
			}
			el := n.elems[0]
			if n.kind == "tuple" {
				if i >= len(n.elems) {
					return nil, rest, fmt.Errorf("a tuple of %d elements has more", len(n.elems))
				}
				el = n.elems[i]
			}
			v, after, err := decode(el, rest)
			if err != nil {
				return nil, rest, err
			}
			items = append(items, v)
			rest = after
		}
	case "dict":
		rest, ok := strings.CutPrefix(s, "%{")
		if !ok {
			return nil, s, fmt.Errorf("%q does not start with %%{", s)
		}
		items := map[string]rt.Value{}
		for i := 0; ; i++ {
			if after, done := strings.CutPrefix(rest, "}"); done {
				return rt.NewMap(items), after, nil
			}
			if i > 0 {
				if rest, ok = strings.CutPrefix(rest, ","); !ok {
					return nil, s, fmt.Errorf("%q has no comma after an entry", s)
				}
			}
			q, err := strconv.QuotedPrefix(rest)
			if err != nil {
				return nil, s, fmt.Errorf("%q is not a quoted key", rest)
			}
			key, err := strconv.Unquote(q)
			if err != nil {
				return nil, s, err
			}
			if rest, ok = strings.CutPrefix(rest[len(q):], ":"); !ok {
				return nil, s, fmt.Errorf("%q has no : after a key", s)
			}
			if items[key], rest, err = decode(n.elems[0], rest); err != nil {
				return nil, s, err
			}
		}
	case "named":
		return decodeDeclared(n.name, s)
	}
	return nil, s, fmt.Errorf("a value of a type of kind %s cannot be read", n.kind)
}

// decodeDeclared reads a value of the declared type name at the start of s.
func decodeDeclared(name, s string) (rt.Value, string, error) {
	declMu.Lock()
	decl, ok := declared[name]
	declMu.Unlock()
	if !ok {
		return nil, s, fmt.Errorf("the type %s is not declared", name)
	}
	fields, variant, rest := decl.Fields, "", s
	if decl.isSum() {
		after, marked := strings.CutPrefix(s, "@")
		shown, body, found := strings.Cut(after, "{")
		if !marked || !found {
			return nil, s, fmt.Errorf("%q is not a variant of %s", s, name)
		}
		i := slices.IndexFunc(decl.Variants, func(v Variant) bool { return strings.TrimPrefix(v.Name, "__") == shown })
		if i < 0 {
			return nil, s, fmt.Errorf("%s has no variant %s", name, shown)
		}
		variant, fields, rest = decl.Variants[i].Name, decl.Variants[i].Fields, "{"+body
	}
	rest, ok = strings.CutPrefix(rest, "{")
	if !ok {
		return nil, s, fmt.Errorf("%q does not start with {", s)
	}
	values := make([]rt.Value, len(fields))
	for i, f := range fields {
		if i > 0 {
			if rest, ok = strings.CutPrefix(rest, ","); !ok {
				return nil, s, fmt.Errorf("%q has no comma after a field", s)
			}
		}
		n, parsed := parseType(f.Type)
		if !parsed {
			return nil, s, fmt.Errorf("the type %s is not one a value can be read of", f.Type)
		}
		var err error
		if values[i], rest, err = decode(n, rest); err != nil {
			return nil, s, err
		}
	}
	if rest, ok = strings.CutPrefix(rest, "}"); !ok {
		return nil, s, fmt.Errorf("%q does not end with }", s)
	}
	if decl.isSum() {
		return rt.NewVariant(decl.Type, variant, fieldNames(fields), values...), rest, nil
	}
	return rt.NewStruct(decl.Type, fieldNames(fields), values...), rest, nil
}

// number cuts the decimal number at the start of s, a - included.
func number(s string) (tok, rest string) {
	i := 0
	if strings.HasPrefix(s, "-") {
		i = 1
	}
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i], s[i:]
}

package observe

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// Target is a Go function that may be called.
type Target struct {
	// Fn is the function, or for a method the method expression, whose first
	// parameter is what it is called on.
	Fn any
	// Operands says what each of Fn's parameters is made from, a
	// context.Context and the one that repeats of a variadic function apart.
	Operands []Operand
	// Makers are the functions a recipe names, by the names it gives them.
	Makers map[string]any
	// Reads are methods of what a method with no result is called on, which
	// take nothing and give what is there to see afterwards.
	Reads []Read
}

// Read is one of them, and its name.
type Read struct {
	Name string
	Fn   any
}

// Operand is what one parameter is given.
type Operand struct {
	// Maker is the function that makes the value, and nil for a value written
	// in the call.
	Maker any
	// N is how many values Maker is given.
	N int
	// Recipe says that the value is written as a recipe, which may name a
	// function of the Target's Makers.
	Recipe bool
	// History says that the value is a recipe of calls that are made on the
	// receiver before the call, each naming a function of the Target's Makers.
	History bool
}

// values is how many values a call of t is written with.
func (t Target) values() int {
	n := 0
	for _, o := range t.Operands {
		if o.Maker == nil {
			n++
		} else {
			n += o.N
		}
	}
	return n
}

// Own says which values are of the module compared, and what may be asked of
// them.
type Own struct {
	// Module is the path of the module.
	Module string
	// Looks are, by a type's import path, a dot and its name, the methods that
	// may be called to see what a value of it holds: they give something, and
	// stay in the memory of the program.
	Looks map[string][]string
	// Errors are what is asked of the error a call gives.
	Errors Errors
}

// Serve answers the calls of standard input, a line each, until it ends, on
// standard output, between what the calls write there (see Written). The first
// line is the mark its own lines start with. A call is the name of a target and its values, each after a tab, a value written as
// rttesting.ServeCalls reads one. said are the types, by their import path, a
// dot and their name, whose String has no side effect.
func Serve(said []string, own Own, targets map[string]Target) {
	debug.SetMaxStack(rttesting.CallStack)
	rt.LeaveStackToGo()
	// A time in the zone of the machine would differ from one to another.
	time.Local = time.UTC
	// The time zones are looked for where ZONEINFO says when one is first asked
	// for: asking now has nothing a call sets there matter.
	_, _ = time.LoadLocation("no/such/zone")
	if !serve(os.Stdin, os.Stdout, os.Stderr, said, own, targets) {
		os.Exit(1)
	}
}

// serve reports whether every answer could be written.
func serve(in io.Reader, out, errs io.Writer, said []string, own Own, targets map[string]Target) bool {
	shown := map[string]bool{}
	for _, name := range said {
		shown[name] = true
	}
	asked := &asking{bad: map[string]bool{}, meter: newMeter()}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<24)
	if !sc.Scan() {
		return true
	}
	mark := sc.Text()
	// What was written so far is not of a call.
	if !ownLine(out, mark, nil) || !ownLine(errs, mark, nil) {
		return false
	}
	for sc.Scan() {
		text, err := json.Marshal(answer(sc.Text(), shown, own, targets, asked))
		if err != nil {
			text, _ = json.Marshal(Obs{Kind: Broken, Text: err.Error()})
		}
		if !ownLine(errs, mark, nil) || !ownLine(out, mark, text) {
			return false
		}
	}
	return true
}

// ownLine writes a line of Serve's own, and reports whether it could.
func ownLine(w io.Writer, mark string, text []byte) bool {
	_, err := fmt.Fprintf(w, "\n%s%s\n", mark, text)
	return err == nil
}

// answer makes the call of one line.
func answer(line string, said map[string]bool, own Own, targets map[string]Target, a *asking) Obs {
	parts := strings.Split(line, "\t")
	given, asked, bare, direct := int64(rttesting.TrialInputSteps), false, false, false
	stack := rttesting.CallStack
	for {
		if name, long := strings.CutPrefix(parts[0], Long); long {
			parts[0], given, stack = name, given*LongTimes, LongStack
		} else if name, say := strings.CutPrefix(parts[0], Say); say {
			parts[0], asked = name, true
		} else if name, un := strings.CutPrefix(parts[0], Unplaced); un {
			parts[0], bare = name, true
		} else if rest, drop := strings.CutPrefix(parts[0], Drop); drop {
			key, name, _ := strings.Cut(rest, Drop)
			parts[0], a.bad[key] = name, true
		} else if name, only := strings.CutPrefix(parts[0], Direct); only {
			parts[0], direct = name, true
		} else {
			break
		}
	}
	t, ok := targets[parts[0]]
	if !ok {
		return Obs{Kind: Broken, Text: "no function " + parts[0]}
	}
	if len(parts)-1 != t.values() {
		return Obs{Kind: Broken, Text: fmt.Sprintf("%s takes %d values, got %d", parts[0], t.values(), len(parts)-1)}
	}
	debug.SetMaxStack(stack)
	steps.Give(given)
	before := runtime.NumGoroutine()
	e := &encoder{said: said, say: asked, unplaced: bare, path: map[uintptr]bool{}, own: own.Module, looks: own.Looks, errs: own}
	a.meter.start()
	o, recv := call(t, parts[1:], e)
	spent := a.meter.end()
	o.Running = !settled(before)
	if steps.Spent() {
		o = Obs{Kind: Slow, Running: o.Running}
	}
	o.Steps = given - steps.Left()
	steps.Give(math.MaxInt64 / 2)
	// What is asked next is no part of the call, and decides nothing of how it
	// ended.
	if !direct && spent <= lookMemory && !o.Running && (o.Kind == OK || o.Kind == Failed) {
		var reads []Read
		if recv.IsValid() {
			reads = t.Reads
		}
		a.spoiled = nil
		e.see(&o, a, reads, recv)
		o.Spoiled = a.spoiled
	}
	o.Text = e.text(o.Text)
	o.Placed = e.placed
	return bounded(o)
}

// settling is how long the goroutines a call started have to end after it.
// A call that leaves one running ends the comparison of its function, so this is
// waited in full but once for it, and long enough for a busy machine.
const settling = time.Second

// settled waits for them, and reports whether no more run than before.
func settled(before int) bool {
	for i, end := 0, time.Now().Add(settling); runtime.NumGoroutine() > before; i++ {
		if i < 100 {
			runtime.Gosched()
			continue
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(time.Millisecond / 10)
	}
	return true
}

// call makes the call of t, and gives what the Reads of t are to be read of,
// which is valid where the function gives nothing.
func call(t Target, tokens []string, e *encoder) (o Obs, recv reflect.Value) {
	fn := reflect.ValueOf(t.Fn)
	ft := fn.Type()
	var in []reflect.Value
	var operands []reflect.Value // those of the call, a context apart
	rest := t.Operands
	for i := range ft.NumIn() {
		pt := ft.In(i)
		if pt == contextType {
			in = append(in, reflect.ValueOf(context.Background()))
			continue
		}
		if len(rest) == 0 {
			break // the one that repeats
		}
		operand := rest[0]
		rest = rest[1:]
		var v reflect.Value
		switch {
		case operand.Recipe:
			made, why := build(tokens[0], pt, t.Makers)
			if why != nil {
				return *why, recv
			}
			v = made
			tokens = tokens[1:]
		case operand.Maker == nil:
			var err error
			if v, err = value(tokens[0], pt); err != nil {
				return Obs{Kind: Broken, Text: err.Error()}, recv
			}
			tokens = tokens[1:]
		default:
			made, why := makeOperand(operand.Maker, tokens[:operand.N], pt)
			if why != nil {
				return *why, recv
			}
			v = made
			tokens = tokens[operand.N:]
		}
		in = append(in, v)
		operands = append(operands, v)
		if len(rest) > 0 && rest[0].History {
			if why := history(tokens[0], v, t.Makers); why != nil {
				return *why, recv
			}
			rest, tokens = rest[1:], tokens[1:]
		}
	}
	defer func() {
		if r := recover(); r != nil {
			o = Obs{Kind: Panicked, Text: panicText(r)}
		}
	}()
	var results []reflect.Value
	if ft.IsVariadic() && len(in) == ft.NumIn() {
		results = fn.CallSlice(in)
	} else {
		results = fn.Call(in)
	}
	o = Obs{Kind: OK}
	e.args = operands
	// Only error itself is the error of a call: a value of a type that has the
	// method is a result like any other.
	if n := len(results); n > 0 && ft.Out(n-1) == errorType {
		if last := results[n-1]; !isNil(last) {
			// What is given beside it is compared too.
			err := last.Interface().(error)
			o = Obs{Kind: Failed, Text: errorText(err), Is: which(err, e.errs)}
		}
		results = results[:n-1]
	}
	// A function with nothing to give is called for what it does to what it is
	// given: that is its result.
	if len(results) == 0 && o.Kind == OK {
		results, o.Nothing = operands, true
		if len(t.Reads) > 0 {
			recv = operands[0]
		}
	} else {
		for _, v := range operands {
			if mayChange(v) {
				o.After = append(o.After, e.encode(v))
			}
		}
	}
	for _, r := range results {
		o.Values = append(o.Values, e.encode(r))
	}
	return o, recv
}

// mayChange reports whether a call may change what v leads to, where that can be
// read: what a struct keeps to itself is not.
func mayChange(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		return !v.IsNil()
	case reflect.Interface:
		return !v.IsNil() && mayChange(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && mayChange(v.Field(i)) {
				return true
			}
		}
	case reflect.Array:
		switch v.Type().Elem().Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Struct, reflect.Array:
			for i := range v.Len() {
				if mayChange(v.Index(i)) {
					return true
				}
			}
		}
	}
	return false
}

var contextType = reflect.TypeFor[context.Context]()

// makeOperand makes the value of type want that maker makes of tokens, or says
// how that failed.
func makeOperand(maker any, tokens []string, want reflect.Type) (v reflect.Value, why *Obs) {
	fn := reflect.ValueOf(maker)
	ft := fn.Type()
	var in []reflect.Value
	for i := range ft.NumIn() {
		pt := ft.In(i)
		if pt == contextType && i == 0 {
			in = append(in, reflect.ValueOf(context.Background()))
			continue
		}
		if len(tokens) == 0 {
			break
		}
		arg, err := value(tokens[0], pt)
		if err != nil {
			return v, &Obs{Kind: Broken, Text: err.Error()}
		}
		in = append(in, arg)
		tokens = tokens[1:]
	}
	defer func() {
		if r := recover(); r != nil {
			why = &Obs{Kind: Unmade, Text: "panic"}
		}
	}()
	out := fn.Call(in)
	if len(out) == 2 && !isNil(out[1]) {
		return v, &Obs{Kind: Unmade, Text: "error"}
	}
	v = out[0]
	switch {
	case v.Type().AssignableTo(want):
	case v.Kind() == reflect.Pointer && v.Type().Elem().AssignableTo(want):
		if v.IsNil() {
			return v, &Obs{Kind: Unmade, Text: "nil"}
		}
		v = v.Elem()
	case want.Kind() == reflect.Pointer && v.Type().AssignableTo(want.Elem()):
		p := reflect.New(want.Elem())
		p.Elem().Set(v)
		v = p
	default:
		return v, &Obs{Kind: Broken, Text: fmt.Sprintf("a %s is not a %s", v.Type(), want)}
	}
	return v, nil
}

// value reads token as a value of type t.
func value(token string, t reflect.Type) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	var name string
	switch t.Kind() {
	case reflect.String:
		name = "string"
	case reflect.Bool:
		name = "bool"
	case reflect.Float32, reflect.Float64:
		name = "float"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		name = "int"
	case reflect.Uint, reflect.Uint64:
		name = "uint"
	case reflect.Uint8, reflect.Uint16, reflect.Uint32:
		name = "int"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			name = "string"
			break
		}
		name = "list[int]"
		switch t.Elem().Kind() {
		case reflect.String:
			name = "list[string]"
		case reflect.Int32:
			name = "list[rune]"
		}
	default:
		return out, fmt.Errorf("no value of type %s is written", t)
	}
	v, err := rttesting.DecodeValue(name, token)
	if err != nil {
		return out, err
	}
	return out, set(out, v)
}

func set(out reflect.Value, v rt.Value) error {
	switch v := v.(type) {
	case *rt.String:
		if out.Kind() == reflect.Slice {
			out.Set(reflect.ValueOf([]byte(v.Val)).Convert(out.Type()))
		} else {
			out.SetString(v.Val)
		}
	case *rt.Bool:
		out.SetBool(v.Val)
	case *rt.Float:
		out.SetFloat(v.Val)
	case *rt.Int:
		if out.CanUint() {
			out.SetUint(uint64(v.Val))
		} else {
			out.SetInt(v.Val)
		}
	case *rt.Rune:
		out.SetInt(int64(v.Val))
	case *rt.UInt:
		out.SetUint(v.Val)
	case *rt.List:
		items := reflect.MakeSlice(out.Type(), len(v.Items), len(v.Items))
		for i, item := range v.Items {
			if err := set(items.Index(i), item); err != nil {
				return err
			}
		}
		out.Set(items)
	default:
		return fmt.Errorf("no %s is read of a %s", out.Type(), v.Type())
	}
	return nil
}

func isNil(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

// errorText is what err says, "" where asking it panics.
func errorText(err error) (text string) {
	defer func() {
		if recover() != nil {
			text = ""
		}
	}()
	return err.Error()
}

// panicText is what a panic was given, as fmt writes it.
func panicText(r any) (text string) {
	defer func() {
		if recover() != nil {
			text = ""
		}
	}()
	return fmt.Sprint(r)
}

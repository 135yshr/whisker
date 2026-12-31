// Package compare tells where two builds of a Go function give different
// results for the same inputs. It knows nothing of where the two come from: a
// Side is given a call and says what it did.
package compare

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/observe"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// Side is one of the two builds.
type Side interface {
	// Call makes the call of the function key with the values written in
	// tokens (see observe.Serve), how being observe.Long, observe.Say, both or
	// neither.
	Call(how, key string, tokens []string) observe.Obs
}

// Operand is what one parameter of a function is given: a value written in the
// call, or one the function Maker makes of N of them.
type Operand struct {
	Maker string
	N     int
}

// Func is a function both sides have, as it is called.
type Func struct {
	// Key is its name, and T.M for a method.
	Key string
	// Method says that the first operand is what it is called on.
	Method   bool
	Operands []Operand
	// Params are the types of the values of a call, in order.
	Params []suggest.Type
	// Shapes, where it is not nil, is as long as Params, and says for each of
	// them that is not nil that the value is a recipe of it.
	Shapes []*Shape
	// Values are what inputs are built on.
	Values rttesting.TrialValues
}

// Options are what a comparison is made with.
type Options struct {
	Seed uint64
	// Count is how many inputs a function is run on.
	Count int
	// Show is how many inputs are shown for each way of differing, 1 where it
	// is 0.
	Show int
}

// Status is what a comparison of one function came to.
type Status int

// The statuses.
const (
	Differs Status = iota + 1
	Same
	// SameCode is a function whose code is the same on both sides, which is not
	// run.
	SameCode
	NotCompared
)

// Result is what a comparison of one function came to.
type Result struct {
	Key    string
	Status Status
	// Why says why it was not compared.
	Why string
	// Compared is how many inputs gave a result on both sides to compare,
	// Differing how many of them differ, and TextOnly how many differ in
	// nothing but what an error says.
	Compared, Differing, TextOnly int
	// Undecided is how many inputs ran into a limit, so that nothing is said of
	// them.
	Undecided int
	// Kinds are the ways the two differ, a few, the first being the one most
	// looked for.
	Kinds []Kind
	// MoreKinds is how many ways there are besides.
	MoreKinds int
	// Notes are what else is to be said of the function.
	Notes []string
}

// Kind is one way the two sides differ, with the smallest input found that
// shows it.
type Kind struct {
	// Old and New are how the call ends on each side (see observe.OK).
	Old, New string
	Count    int
	// Call is the call, as it is written, and OldGave and NewGave what each
	// side did.
	Call             string
	OldGave, NewGave string
	// More are further inputs that differ this way.
	More []Example
}

// Example is a call and what each side did with it.
type Example struct {
	Call             string
	OldGave, NewGave string
}

const (
	// maxKinds is how many ways of differing are shown.
	maxKinds = 3
	// maxEnded is how many inputs may end a program, or run into a limit that
	// ends it, before the function is run no more, and maxStopped how many may
	// be stopped by the clock, each of which takes seconds.
	maxEnded, maxStopped = 20, 3
	// rerun is how many inputs are run again, to see that each side gives the
	// same each time, and confirm how many times a differing input is.
	rerun, confirm = 100, 3
	// attempts is how many inputs are made at most for each one that is run.
	attempts = 10
)

type kindKey struct{ older, newer string }

type found struct {
	count int
	args  []rt.Value
	size  int
	// more are other inputs of the kind, the first found.
	more [][]rt.Value
}

type past struct {
	args             []rt.Value
	tokens           []string
	oldSaid, newSaid string
}

// comparison is the running of one function.
type comparison struct {
	f            Func
	older, newer Side
}

// Run compares the two sides of f.
func Run(f Func, older, newer Side, opt Options) Result {
	out := Result{Key: f.Key}
	in, err := rttesting.NewInputsOf(f.gens, f.Values, opt.Seed)
	if err != nil {
		out.Status, out.Why = NotCompared, strings.TrimPrefix(err.Error(), "error: ")
		return out
	}
	count := max(opt.Count, 1)
	if len(f.Params) == 0 {
		count = 1 // there is one input
	}
	c := comparison{f, older, newer}
	kinds := map[kindKey]*found{}
	var kept []past
	var oldSteps, newSteps int64
	notes := map[string]bool{}
	ended, stopped, broken := 0, 0, ""
	// An input no value could be made of on either side is not one of those
	// asked for.
	for run, made := 0, 0; run < count && made < count*attempts && ended < maxEnded && stopped < maxStopped; made++ {
		args := in.Next()
		if !f.fits(args) {
			continue
		}
		run++
		tokens := encode(args)
		a, b, steps := c.both(tokens)
		oldSteps, newSteps = oldSteps+steps[0], newSteps+steps[1]
		if ends(a.Kind) || ends(b.Kind) {
			ended++
		}
		if a.Kind == observe.Stopped || b.Kind == observe.Stopped {
			stopped++
		}
		if a.Kind == observe.Broken || b.Kind == observe.Broken {
			broken = a.Text + b.Text
		}
		verdict, said := judge(a, b)
		for _, n := range said {
			notes[n] = true
		}
		switch verdict {
		case undecided:
			out.Undecided++
		case dropped:
			run--
		case same:
			out.Compared++
		case textOnly:
			out.Compared++
			out.TextOnly++
		case differs:
			out.Compared++
			out.Differing++
			key := kindKey{a.Kind, b.Kind}
			size := len(f.written(args))
			if at := kinds[key]; at == nil {
				kinds[key] = &found{count: 1, args: args, size: size}
			} else {
				at.count++
				if len(at.more) < opt.Show-1 {
					at.more = append(at.more, args)
				}
				if size < at.size {
					at.args, at.size = args, size
				}
			}
		}
		if len(kept) < rerun && !ends(a.Kind) && !ends(b.Kind) {
			kept = append(kept, past{args, tokens, outcome(a), outcome(b)})
		}
		// Each side has the steps a trial has.
		if oldSteps >= rttesting.TrialSteps || newSteps >= rttesting.TrialSteps {
			break
		}
	}
	if stopped >= maxStopped {
		out.Notes = append(out.Notes, fmt.Sprintf("it is run no more once %d calls were stopped, having not ended within the time a call has", maxStopped))
	} else if ended >= maxEnded {
		out.Notes = append(out.Notes, fmt.Sprintf("it is run no more once %d inputs ended the program or ran into a limit", maxEnded))
	}
	if why := c.unsteady(kept); why != "" {
		return Result{Key: f.Key, Status: NotCompared, Why: why}
	}
	out.Kinds, out.MoreKinds = c.show(kinds, in.Gens())
	if out.Differing > 0 && len(out.Kinds) == 0 {
		return Result{Key: f.Key, Status: NotCompared, Why: "it does not give the same each time: no difference showed again"}
	}
	for n := range notes {
		out.Notes = append(out.Notes, n)
	}
	slices.Sort(out.Notes)
	switch {
	case out.Differing > 0:
		out.Status = Differs
	case out.Compared > 0:
		out.Status = Same
	default:
		out.Status, out.Why = NotCompared, "no input gave a result on both sides to compare"
		if broken != "" {
			out.Why = "it could not be called: " + broken
		}
	}
	return out
}

// ends reports whether a call that ends this way ends the program too.
func ends(kind string) bool {
	return kind == observe.Crashed || kind == observe.TooMuch || kind == observe.Stopped
}

// both makes one call on each side, and answers what each did and the steps
// each made at first. Where one side alone runs out of steps or of stack, it is
// called again with more: only a call that still does not end differs from one
// that does. Where values that keep their state to themselves differ, both are
// called again to ask what they say.
func (c comparison) both(tokens []string) (a, b observe.Obs, steps [2]int64) {
	a, b = c.older.Call("", c.f.Key, tokens), c.newer.Call("", c.f.Key, tokens)
	steps = [2]int64{a.Steps, b.Steps}
	more := ""
	out := func(o observe.Obs) bool { return o.Kind == observe.Slow || o.Kind == observe.Crashed }
	switch {
	case out(a) && !out(b):
		a, more = c.older.Call(observe.Long, c.f.Key, tokens), observe.Long
	case out(b) && !out(a):
		b, more = c.newer.Call(observe.Long, c.f.Key, tokens), observe.Long
	}
	if sayWanted(a, b) {
		a, b = c.older.Call(more+observe.Say, c.f.Key, tokens), c.newer.Call(more+observe.Say, c.f.Key, tokens)
	}
	return a, b, steps
}

// outcome is what a call did, to tell whether it does it again: what an error or
// a panic says is left out, which may name an address.
func outcome(o observe.Obs) string {
	o.Steps, o.Text = 0, ""
	o.Values, o.After = unhidden(o.Values), unhidden(o.After)
	text, _ := json.Marshal(o)
	return string(text)
}

// unhidden is nodes without the digests of what they keep to themselves, which
// is not compared.
func unhidden(nodes []observe.Node) []observe.Node {
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Hidden, out[i].Parts = "", unhidden(out[i].Parts)
	}
	return out
}

// unsteady makes the calls kept again, and says how one side came to something
// else, or "".
func (c comparison) unsteady(kept []past) string {
	for _, p := range kept {
		a, b, _ := c.both(p.tokens)
		for _, again := range []struct {
			o    observe.Obs
			said string
		}{{a, p.oldSaid}, {b, p.newSaid}} {
			// A limit on the memory of the program or on its time may end
			// any call: that tells nothing of what the function gives.
			if outcome(again.o) != again.said && !ends(again.o.Kind) {
				return "it does not give the same each time, on " + c.f.written(p.args)
			}
		}
	}
	return ""
}

// show makes the input of each of a few kinds small, and sees that the two
// sides differ on it each time it is run.
func (c comparison) show(kinds map[kindKey]*found, gens []rttesting.Gen) (out []Kind, more int) {
	keys := make([]kindKey, 0, len(kinds))
	for k := range kinds {
		keys = append(keys, k)
	}
	// Results that differ come first, then the commonest ways.
	slices.SortFunc(keys, func(x, y kindKey) int {
		values := func(k kindKey) int {
			if k.older == observe.OK && k.newer == observe.OK {
				return 0
			}
			return 1
		}
		if d := values(x) - values(y); d != 0 {
			return d
		}
		if d := kinds[y].count - kinds[x].count; d != 0 {
			return d
		}
		return strings.Compare(x.older+" "+x.newer, y.older+" "+y.newer)
	})
	for _, key := range keys {
		if len(out) == maxKinds {
			return out, len(keys) - maxKinds
		}
		still := func(args []rt.Value) (observe.Obs, observe.Obs, bool) {
			a, b, _ := c.both(encode(args))
			verdict, _ := judge(a, b)
			return a, b, verdict == differs && a.Kind == key.older && b.Kind == key.newer
		}
		at := kinds[key]
		small := at.args
		// One that ends the program is not made small: each step would start
		// the program again.
		if !ends(key.older) && !ends(key.newer) && key.older != observe.Slow && key.newer != observe.Slow {
			failure := &rttesting.Failure{Kind: rttesting.FailAssert}
			small, _, _ = rttesting.Shrink(func(args []rt.Value) *rttesting.Failure {
				if !c.f.fits(args) {
					return nil
				}
				if _, _, ok := still(args); ok {
					return failure
				}
				return nil
			}, gens, at.args, failure)
		}
		steady := func(args []rt.Value) (a, b observe.Obs, ok bool) {
			var first string
			for i := range confirm {
				a, b, ok = still(args)
				if !ok || i > 0 && outcome(a)+outcome(b) != first {
					return a, b, false
				}
				first = outcome(a) + outcome(b)
			}
			return a, b, true
		}
		a, b, ok := steady(small)
		if !ok {
			small = at.args
			if a, b, ok = steady(small); !ok {
				continue
			}
		}
		oldGave, newGave := given(a, b)
		k := Kind{Old: key.older, New: key.newer, Count: at.count, Call: c.f.written(small), OldGave: oldGave, NewGave: newGave}
		for _, args := range at.more {
			a, b, ok := steady(args)
			if call := c.f.written(args); ok && call != k.Call {
				oldGave, newGave := given(a, b)
				k.More = append(k.More, Example{call, oldGave, newGave})
			}
		}
		out = append(out, k)
	}
	return out, 0
}

// fits reports whether each value of args is one the Go parameter it is for
// can hold.
func (f Func) fits(args []rt.Value) bool {
	for i, p := range f.Params {
		n, ok := args[i].(*rt.Int)
		if !ok || p.Bits == 0 || f.shape(i) != nil {
			continue
		}
		low, high := int64(-1)<<(p.Bits-1), int64(1)<<(p.Bits-1)-1
		if p.Unsigned {
			low, high = 0, int64(1)<<p.Bits-1
		}
		if n.Val < low || n.Val > high {
			return false
		}
	}
	return true
}

// shape is the shape of the i-th value of a call, or nil.
func (f Func) shape(i int) *Shape {
	if i < len(f.Shapes) {
		return f.Shapes[i]
	}
	return nil
}

// gens are the generators of the values of a call.
func (f Func) gens() ([]rttesting.Gen, error) {
	out := make([]rttesting.Gen, len(f.Params))
	for i, p := range f.Params {
		if s := f.shape(i); s != nil {
			out[i] = s.gen()
			continue
		}
		g, ok := rttesting.GenFor(typeName(p))
		if !ok {
			return nil, fmt.Errorf("error: cannot generate a value of type %s", typeName(p))
		}
		out[i] = g
	}
	return out, nil
}

// typeName is the name of the generator of a value of type t.
func typeName(t suggest.Type) string {
	names := map[suggest.Kind]string{suggest.String: "string", suggest.Int: "int", suggest.UInt: "uint",
		suggest.Float: "float", suggest.Bool: "bool", suggest.Rune: "rune"}
	if t.Kind == suggest.List {
		return "list[" + names[t.Elem] + "]"
	}
	return names[t.Kind]
}

func encode(args []rt.Value) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = rttesting.EncodeValue(a)
	}
	return out
}

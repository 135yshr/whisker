// Package compare tells where two builds of a Go function give different
// results for the same inputs. It knows nothing of where the two come from: a
// Side is given a call and says what it did.
package compare

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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
	// History says that the value is calls made on the receiver first.
	History bool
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
	// Seeds are what the module calls it with, Flags, where it is not nil, the
	// constants each number parameter may be, and Alphabet the characters the
	// code compares with.
	Seeds    []Seed
	Flags    [][]int64
	Alphabet []string
	// Variadic says that the last operand is the one that repeats.
	Variadic bool
	// Keeps is what it may leave in the memory of the program for a later call,
	// and where, and "" where it is known to leave nothing.
	Keeps string
	// Unsafe is where it uses package unsafe, and how, and "" where neither side
	// does.
	Unsafe string
	// Varies is where it may read the clock or a random number, and Seeded where
	// the program does as it starts, and "" where they do not.
	Varies, Seeded string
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
	// AfterOthers is a function that differs only on calls made after others.
	AfterOthers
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
	// Carried is how some calls differ that do not alone, or nil. They are not
	// counted in Differing.
	Carried *Carried
	// Keeps is Func.Keeps.
	Keeps string
	// Clocked says that the clock ended some calls, so that how many inputs were
	// run, and all the counts, are other ones on a slower machine.
	Clocked bool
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
	// Halts are how one side alone did not finish calls that the other did,
	// of which nothing is compared.
	Halts []Halt
}

// Halt is one way a side alone did not finish calls.
type Halt struct {
	// Newer says which side, and Kind how (observe.Stopped or observe.TooMuch).
	Newer bool
	Kind  string
	Count int
	// Call is the first of them.
	Call string
	// After says that it did not only after the calls made before it, and Once
	// that it did when it was called again.
	After, Once bool
	args        []rt.Value
	before      [][]string
}

// halted adds the input args to Halts, where one side of it alone was ended for
// its time or its memory.
func (r *Result) halted(f Func, a, b observe.Obs, args []rt.Value, before [][]string) {
	halts := func(kind string) bool { return kind == observe.Stopped || kind == observe.TooMuch }
	if halts(a.Kind) == halts(b.Kind) {
		return
	}
	kind, newer := a.Kind, halts(b.Kind)
	if newer {
		kind = b.Kind
	}
	for i := range r.Halts {
		if h := &r.Halts[i]; h.Newer == newer && h.Kind == kind {
			h.Count++
			return
		}
	}
	r.Halts = append(r.Halts, Halt{Newer: newer, Kind: kind, Count: 1, Call: f.written(args), args: args, before: before})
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
	// From is where the input comes from, and "" for a generated one.
	From string
	// More are further inputs that differ this way.
	More []Example
}

// Example is a call and what each side did with it.
type Example struct {
	Call             string
	OldGave, NewGave string
	From             string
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
	rerun, confirm, confirmLong = 100, 5, 3
	// attempts is how many inputs are made at most for each one that is run.
	attempts = 10
	// steady is confirm of a function that may read the clock or a random number,
	// which may differ by chance: of one that gives a value by the toss of a
	// coin, the two sides differ the same way so many times once in 4^20.
	steady = 20
)

// timeStep is waited before such a function is run again: a time is most often
// told in seconds, and gives itself away by the next.
var timeStep = 1100 * time.Millisecond

// kindKey tells the ways of differing apart: how each side ends, and what
// sort of thing it gives where they differ.
type kindKey struct{ older, newer, shape string }

// leaves starts the shape of a difference in what a call leaves of what it was
// given alone.
const leaves = "left "

// shapeOf is the sort of the difference between a and b.
func shapeOf(a, b observe.Obs) string {
	if a.Kind != b.Kind || a.Kind != observe.OK && a.Kind != observe.Failed {
		return ""
	}
	sort := func(n observe.Node) string {
		switch {
		case n.Kind == observe.Nil:
			return "nil"
		case n.Kind == observe.List || n.Kind == observe.Map:
			return n.Kind + strconv.Itoa(min(len(n.Parts), 2))
		case n.Kind != observe.Scalar:
			return n.Kind
		case n.Value == "true" || n.Value == "false" || n.Value == "0" || n.Value == `""`:
			return n.Value
		case strings.HasPrefix(n.Value, `"`):
			return "text"
		case strings.HasPrefix(n.Value, "-"):
			return "negative"
		}
		return "number"
	}
	for n, both := range [][2][]observe.Node{{a.Values, b.Values}, {a.After, b.After}} {
		for i := range min(len(both[0]), len(both[1])) {
			at := &nodes{}
			at.compare(both[0][i], both[1][i])
			if at.differ {
				return []string{"", leaves}[n] + strconv.Itoa(i) + " " + sort(both[0][i]) + " " + sort(both[1][i])
			}
		}
	}
	switch {
	case a.Out != b.Out:
		return "standard output"
	case a.Err != b.Err:
		return "standard error"
	}
	return ""
}

type found struct {
	count int
	args  []rt.Value
	size  int
	// older and newer are what the two sides did with args, and before the
	// calls the same programs had made.
	older, newer observe.Obs
	before       [][]string
	// first are the inputs found first.
	first [][]rt.Value
	// more are other inputs of the kind, the first found.
	more [][]rt.Value
	// from is where args come from, and firstFrom and moreFrom where those of
	// first and more do.
	from                string
	firstFrom, moreFrom []string
}

type past struct {
	// restart says that the program of each side was started for the call.
	restart    bool
	args       []rt.Value
	tokens     []string
	gave, then observe.Obs
}

// comparison is the running of one function.
type comparison struct {
	f            Func
	older, newer Side
	// dropped are the methods that are asked no more.
	dropped *notAsked
	// patience is what was found of the inputs that no side is done with.
	patience *patience
	// gone says that a call that is told as one that ran out of steps ended its
	// program, which starts anew.
	gone *bool
	// kept is what the last call of both did with what the function keeps.
	kept *leftover
	// past are the calls both programs made since they were started, kept of a
	// function that keeps something for later ones.
	past *history
}

// leftover is what the last call of both left of the calls before it, for a
// function that keeps something for later ones, on which the two sides are to
// have made the same calls.
type leftover struct {
	// stale says that both programs are to be started again before the next call:
	// one of them was ended in the middle of a call, at a place that tells
	// nothing.
	stale bool
}

// Run compares the two sides of f.
func Run(f Func, older, newer Side, opt Options) Result {
	out := Result{Key: f.Key, Keeps: f.Keeps}
	in, err := rttesting.NewInputsOf(f.gens, f.Values, opt.Seed)
	if err != nil {
		out.Status, out.Why = NotCompared, strings.TrimPrefix(err.Error(), "error: ")
		return out
	}
	count := max(opt.Count, 1)
	if len(f.Params) == 0 {
		count = 1 // there is one input
	}
	c := comparison{f, older, newer, &notAsked{}, &patience{ended: map[string]bool{}}, new(bool), &leftover{}, &history{}}
	restarted := true
	c.restart()
	kinds := map[kindKey]*found{}
	var kept []past
	var oldSteps, newSteps int64
	notes := map[string]bool{}
	ended, stopped, broken, vetted := 0, 0, "", 0
	// calls are those made since both sides were last started.
	var calls [][]string
	// An input no value could be made of on either side is not one of those
	// asked for.
	mix := &mixer{f: f, in: in, r: rttesting.NewRand(opt.Seed + 1)}
	for run, made := 0, 0; run < count && made < count*attempts && ended < maxEnded && stopped < maxStopped; made++ {
		args, from := mix.input()
		if !f.fits(args) {
			continue
		}
		run++
		tokens := encode(args)
		before := calls
		calls = append(calls, tokens)
		gone := len(c.dropped.methods)
		a, b, steps := c.both(tokens)
		if len(c.dropped.methods) != gone {
			// Both programs were started again for the call.
			restarted, before, calls = true, nil, [][]string{tokens}
		}
		oldSteps, newSteps = oldSteps+steps[0], newSteps+steps[1]
		if why := running(a, b); why != "" {
			c.restart()
			return Result{Key: f.Key, Status: NotCompared, Why: why}
		}
		if a.Kind == observe.Stopped || b.Kind == observe.Stopped {
			stopped++
		}
		if a.Kind == observe.Broken || b.Kind == observe.Broken {
			broken = a.Text + b.Text
		}
		if !c.chancy() {
			out.halted(f, a, b, args, before)
		}
		verdict, said := c.judge(a, b)
		anew := false // whether the next call is the first of a program
		if verdict == differs && vetted < maxVetted && asked(a, b) {
			vetted++
			if calls = nil; !c.vet(tokens) {
				anew = true
			} else {
				restarted, before, calls = true, nil, [][]string{tokens}
				a, b, _ = c.both(tokens)
				verdict, said = c.judge(a, b)
			}
		}
		for _, n := range said {
			notes[n] = true
		}
		switch verdict {
		case undecided:
			out.Undecided++
			if f.Keeps != "" && a.Kind == observe.Slow && b.Kind == observe.Slow {
				notes[neitherEnds] = true
			}
		case dropped:
			run--
		case same:
			out.Compared++
		case textOnly:
			out.Compared++
			out.TextOnly++
		case differs:
			out.Compared++
			if stopped > 0 && len(kinds) > 0 {
				break // which there are after that is for the clock to say
			}
			out.Differing++
			key := kindKey{a.Kind, b.Kind, shapeOf(a, b)}
			size := len(f.written(args))
			if at := kinds[key]; at == nil {
				kinds[key] = &found{count: 1, args: args, size: size, older: a, newer: b, before: before, from: from, first: [][]rt.Value{args}, firstFrom: []string{from}}
			} else {
				at.count++
				if len(at.first) < maxAlone {
					at.first, at.firstFrom = append(at.first, args), append(at.firstFrom, from)
				}
				if len(at.more) < opt.Show-1 {
					at.more, at.moreFrom = append(at.more, args), append(at.moreFrom, from)
				}
				if size < at.size {
					at.args, at.size, at.older, at.newer, at.from, at.before = args, size, a, b, from, before
				}
			}
		}
		if ends(a.Kind) || ends(b.Kind) || *c.gone {
			*c.gone = false
			ended++
			restarted, calls = true, nil
			c.restart() // both forget the calls before
		} else {
			if len(kept) < rerun {
				kept = append(kept, past{restarted, args, tokens, a, b})
			}
			if c.kept.stale {
				c.restart()
				calls, anew = nil, true
			}
			restarted = anew
		}
		// Each side has the steps a trial has.
		if oldSteps >= rttesting.TrialSteps || newSteps >= rttesting.TrialSteps {
			break
		}
	}
	out.Clocked = stopped > 0
	c.settleHalts(&out)
	if stopped >= maxStopped {
		out.Notes = append(out.Notes, fmt.Sprintf("it is run no more once %d calls were stopped, having not ended within the time a call has", maxStopped))
	} else if ended >= maxEnded {
		out.Notes = append(out.Notes, fmt.Sprintf("it is run no more once %d inputs ended the program or ran into a limit", maxEnded))
	}
	if why := c.unsteady(kept); why != "" {
		return Result{Key: f.Key, Status: NotCompared, Why: c.notSteady(why), Halts: out.Halts}
	}
	var unsure, lost int
	out.Kinds, out.MoreKinds, out.Carried, unsure, lost = c.show(kinds, in.Gens())
	if out.Carried != nil {
		out.Differing -= out.Carried.Count
	}
	if unsure > 0 {
		out.Differing -= unsure
		out.Compared -= unsure
		out.Undecided += unsure
		notes["some inputs differ after the calls before them, and not when those calls are made again, so nothing is said of them"] = true
		if out.Differing == 0 && out.Carried == nil {
			return Result{Key: f.Key, Status: NotCompared, Why: c.notSteady("it does not give the same each time: made again after the same calls, an input that differed gives something else"), Halts: out.Halts}
		}
	}
	if lost > 0 && len(out.Kinds) > 0 {
		out.Differing -= lost
		out.Compared -= lost
		out.Undecided += lost
		notes["some inputs differ once, and not each time they are asked again, so nothing is said of them"] = true
	}
	if out.Differing > 0 && len(out.Kinds) == 0 {
		return Result{Key: f.Key, Status: NotCompared, Why: c.notSteady("it does not give the same each time: no difference showed again"), Halts: out.Halts}
	}
	if f.Varies != "" && (out.Differing > 0 || out.Carried != nil) {
		notes["it may read the clock or a random number, so a difference is shown only where each version gave the same "+strconv.Itoa(steady)+" times over: "+f.Varies] = true
	}
	for n := range notes {
		out.Notes = append(out.Notes, n)
	}
	slices.Sort(out.Notes)
	switch {
	case out.Differing > 0:
		out.Status = Differs
	case out.Carried != nil:
		out.Status = AfterOthers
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

// both makes one call on each side (see ask), and notes what is left of the calls
// before it.
func (c comparison) both(tokens []string) (a, b observe.Obs, steps [2]int64) {
	*c.kept = leftover{}
	a, b, steps = c.ask(tokens)
	if c.f.Keeps != "" && (a.Kind == observe.Slow || b.Kind == observe.Slow) {
		c.kept.stale = true
	}
	return a, b, steps
}

// ask makes one call on each side, and answers what each did and the steps
// each made at first. Where one side alone runs out of steps or of stack, it is
// called again with more: only a call that still does not end differs from one
// that does. Where both run out of steps, both are called again with more, and what
// they did stands only where neither runs out again: how near the longer limit each
// comes tells nothing of what it does. Where values that keep their state to themselves differ, both are
// called again to ask what they say. Of a function that keeps something for a later
// call, a call made again is made in new programs, after the same calls as at
// first, on both sides: what a side does only after earlier calls is not lost,
// and a call that one side alone made, or made in part, is no part of it.
func (c comparison) ask(tokens []string) (a, b observe.Obs, steps [2]int64) {
	before := len(c.past.calls)
	a, b = c.each("", tokens)
	steps = [2]int64{a.Steps, b.Steps}
	more := ""
	out := func(o observe.Obs) bool { return o.Kind == observe.Slow || o.Kind == observe.Crashed }
	var earlier []called
	if c.f.Keeps != "" {
		earlier = slices.Clone(c.past.calls[:before])
	}
	long := func() (x, y observe.Obs) {
		if c.f.Keeps == "" {
			return c.each(observe.Long, tokens)
		}
		return c.after(earlier, observe.Long, tokens)
	}
	switch {
	case a.Kind == observe.Slow && b.Kind == observe.Slow:
		if input := strings.Join(tokens, "\t"); c.patience.with(input) {
			x, y := long()
			a.Running, b.Running = a.Running || x.Running, b.Running || y.Running
			switch slow := x.Kind == observe.Slow || y.Kind == observe.Slow; {
			case !slow:
				c.patience.ended[input] = true
				a, b, more = x, y, observe.Long
			case ends(x.Kind) || ends(y.Kind):
				// The program of one side is gone, and nothing is told.
				a, b = observe.Obs{Kind: observe.TooMuch}, observe.Obs{Kind: observe.TooMuch}
				c.patience.lost++
			default:
				c.patience.lost++
			}
		}
	case out(a) != out(b) && c.f.Keeps != "":
		x, y := long()
		if out(a) {
			a, b = c.unlessTooMuch(x, a, b), y
		} else {
			a, b = x, c.unlessTooMuch(y, b, a)
		}
		more = observe.Long
	case out(a) && !out(b):
		a, more = c.longer(c.older, a, b, tokens), observe.Long
	case out(b) && !out(a):
		b, more = c.longer(c.newer, b, a, tokens), observe.Long
	}
	if sayWanted(a, b, c.chancy()) {
		// What the calls gave stands where asking fails.
		said := func(call func(string, []string) (observe.Obs, observe.Obs)) (x, y observe.Obs, ok bool) {
			x, y = call(more+observe.Say, tokens)
			*c.gone = *c.gone || ends(x.Kind) || ends(y.Kind)
			// What a call leaves running is told though its answer is not taken.
			a.Running, b.Running = a.Running || x.Running, b.Running || y.Running
			return x, y, x.Kind == a.Kind && y.Kind == b.Kind && !x.Running && !y.Running
		}
		x, y, ok := said(c.each)
		if ok && c.f.Keeps != "" && (!again(a, x) || !again(b, y)) {
			// The call gives something else the second time. Where that is not
			// what differs, what the value says is asked of the first call,
			// made again after the same calls.
			if verdict, _ := c.judge(a, b); verdict == differs {
				ok = false
			} else {
				x, y, ok = said(func(how string, tokens []string) (observe.Obs, observe.Obs) {
					return c.after(earlier, how, tokens)
				})
				if ok = ok && again(a, x) && again(b, y); !ok {
					c.kept.stale = true
				}
			}
		}
		if ok {
			a, b = x, y
		}
	}
	if len(a.Spoiled) > 0 || len(b.Spoiled) > 0 {
		// Asking a method did not end, or left something running: it is not
		// asked again, in programs where none did.
		c.restart()
		both := slices.Concat(a.Spoiled, b.Spoiled)
		slices.Sort(both)
		c.dropped.add(slices.Compact(both))
		return c.ask(tokens)
	}
	a, b = matched(a, b)
	if c.f.Keeps != "" {
		a.Text, b.Text = unaddressed(a.Text), unaddressed(b.Text)
	}
	for _, wrote := range []*string{&a.Out, &a.Err, &b.Out, &b.Err} {
		*wrote = unaddressed(*wrote)
		if c.f.Varies != "" {
			*wrote = untimed(*wrote)
		}
	}
	return a, b, steps
}

// longer calls side again with more, where it ran out of steps or of stack, as o
// tells, and the other did not. One that asks for more memory than such a call may
// before it runs out again does not end either, where the other did.
func (c comparison) longer(side Side, o, other observe.Obs, tokens []string) observe.Obs {
	return c.unlessTooMuch(side.Call(observe.Long+c.how(), c.f.Key, tokens), o, other)
}

func (c comparison) unlessTooMuch(again, o, other observe.Obs) observe.Obs {
	if again.Kind != observe.TooMuch || ends(other.Kind) {
		return again
	}
	*c.gone = true
	return o
}

// maxPatience is how many inputs both sides may fail to end on with the steps of a
// Long call before none is given them any more.
const maxPatience = 3

// patience is which inputs both sides ended on with the steps of a Long call, and
// how many they did not. An input they ended on is given those steps each time it
// is asked again.
type patience struct {
	ended map[string]bool
	lost  int
}

func (p *patience) with(input string) bool { return p.ended[input] || p.lost < maxPatience }

// chancy reports whether what the function gives may differ by chance.
func (c comparison) chancy() bool { return c.f.Varies != "" || c.f.Seeded != "" }

// notSteady is why, which says that the function does not give the same each time.
// Which input shows it is itself by chance where the clock or a random number may
// be read, and so is left out.
func (c comparison) notSteady(why string) string {
	if at := cmp.Or(c.f.Varies, c.f.Seeded); at != "" {
		return "it does not give the same each time, and may depend on the clock or on a random number: " + at
	}
	return why
}

// outcome is what a call did, to tell whether it does it again: what an error or
// a panic says is left out, which may name an address.
func outcome(o observe.Obs) string {
	o.Steps, o.Text = 0, ""
	o.Values, o.After = unhidden(o.Values), unhidden(o.After)
	text, _ := json.Marshal(o)
	return string(text)
}

// unhidden is nodes without the digests of what those of the module keep to
// themselves, which is not compared: when it was made, or a seed.
func unhidden(nodes []observe.Node) []observe.Node {
	out := slices.Clone(nodes)
	for i := range out {
		if out[i].Kind == observe.Held && out[i].Own {
			out[i].Value = ""
		}
		out[i].Hidden, out[i].Parts, out[i].Seen = "", unhidden(out[i].Parts), unhidden(out[i].Seen)
	}
	return out
}

// unsteady makes the calls kept again, in the same order from a program that
// made none, and says how one side came to something else, or "".
func (c comparison) unsteady(kept []past) string {
	if c.f.Varies != "" {
		time.Sleep(timeStep)
	}
	for _, p := range kept {
		if p.restart {
			c.restart()
		}
		a, b, _ := c.both(p.tokens)
		for _, once := range [][2]observe.Obs{{a, p.gave}, {b, p.then}} {
			// A limit on the memory of the program or on its time may end
			// any call: that tells nothing of what the function gives.
			// What is read afterwards is left out: a method that reads may
			// change what the next one reads, and which of them are still
			// asked depends on the calls a program made before.
			x, y := once[1], once[0]
			x.After, y.After = unread(x.After), unread(y.After)
			if !again(x, y) && !ends(once[0].Kind) {
				// Which input gave something else is a matter of chance, so
				// none is named: the report is the same for the same seed.
				return "it does not give the same each time: asked again of another program, an input gave something else"
			}
		}
	}
	return ""
}

// show makes the input of each of a few kinds small, and sees that the two
// sides differ on it each time it is the only call of a program. carried are
// those that do not differ so on any input tried, unsure counts those of which
// that is not seen again either, and lost those that differed alone, and not
// each time.
func (c comparison) show(kinds map[kindKey]*found, gens []rttesting.Gen) (out []Kind, more int, carried *Carried, unsure, lost int) {
	keys := make([]kindKey, 0, len(kinds))
	for k := range kinds {
		keys = append(keys, k)
	}
	// Results that differ come first, then the commonest ways, and last what
	// differs only in what it was given, which one change may do to every call.
	slices.SortFunc(keys, func(x, y kindKey) int {
		values := func(k kindKey) int {
			switch {
			case strings.HasPrefix(k.shape, leaves):
				return 2
			case k.older == observe.OK && k.newer == observe.OK:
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
		return strings.Compare(x.older+" "+x.newer+" "+x.shape, y.older+" "+y.newer+" "+y.shape)
	})
	// One of each way of ending comes before a second of one.
	seen := map[[2]string]bool{}
	var firsts, rest []kindKey
	for _, k := range keys {
		if ways := [2]string{k.older, k.newer}; seen[ways] {
			rest = append(rest, k)
		} else {
			seen[ways] = true
			firsts = append(firsts, k)
		}
	}
	keys = slices.Concat(firsts, rest)
	for n, key := range keys {
		if len(out) == maxKinds {
			return out, len(keys) - n, carried, unsure, lost
		}
		still := func(args []rt.Value) bool {
			a, b, _ := c.both(encode(args))
			verdict, _ := c.judge(a, b)
			return verdict == differs && a.Kind == key.older && b.Kind == key.newer && shapeOf(a, b) == key.shape
		}
		at := kinds[key]
		start, from := at.args, at.from
		_, _, ok := c.alone(key, start, 1)
		for i := 0; !ok && i < len(at.first); i++ {
			start, from = at.first[i], at.firstFrom[i]
			_, _, ok = c.alone(key, start, 1)
		}
		if !ok {
			if !c.replays(at) {
				unsure += at.count
				continue
			}
			if carried == nil {
				oldGave, newGave := given(at.older, at.newer)
				carried = &Carried{Example: Kind{Old: key.older, New: key.newer, Call: c.f.written(at.args), OldGave: oldGave, NewGave: newGave, From: at.from}}
			}
			carried.Count += at.count
			continue
		}
		small := start
		times := confirm
		if c.chancy() {
			times = steady
		}
		// One that does not end, or ends the program, is not made small, and is
		// run fewer times: each takes long.
		if ends(key.older) || ends(key.newer) || key.older == observe.Slow || key.newer == observe.Slow || c.patience.ended[strings.Join(encode(start), "\t")] {
			if !c.chancy() {
				times = confirmLong
			}
		} else {
			failure := &rttesting.Failure{Kind: rttesting.FailAssert}
			small, _, _ = rttesting.Shrink(func(args []rt.Value) *rttesting.Failure {
				if !c.f.fits(args) {
					return nil
				}
				if still(args) {
					return failure
				}
				return nil
			}, gens, start, failure)
		}
		a, b, ok := c.alone(key, small, times)
		if !ok {
			small = start
			if a, b, ok = c.alone(key, small, times); !ok {
				lost += at.count
				continue
			}
		}
		oldGave, newGave := given(a, b)
		k := Kind{Old: key.older, New: key.newer, Count: at.count, Call: c.f.written(small), OldGave: oldGave, NewGave: newGave, From: from}
		if from != "" && c.f.written(start) != k.Call {
			k.From = "made smaller, " + from
		}
		for i, args := range at.more {
			a, b, ok := c.alone(key, args, times)
			if call := c.f.written(args); ok && call != k.Call {
				oldGave, newGave := given(a, b)
				k.More = append(k.More, Example{call, oldGave, newGave, at.moreFrom[i]})
			}
		}
		out = append(out, k)
	}
	return out, 0, carried, unsure, lost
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

// notAsked are the methods of one function's comparison that are asked no more.
type notAsked struct {
	methods []string
	// all says that nothing is asked any more, there having been too many.
	all bool
}

// maxDropped is how many methods are dropped one by one, each of which costs a
// new program and the time until it was found out.
const maxDropped = 8

func (d *notAsked) add(methods []string) {
	for _, m := range methods {
		if slices.Contains(d.methods, m) {
			d.all = true // it was asked though dropped: nothing more is
		} else {
			d.methods = append(d.methods, m)
		}
	}
	d.all = d.all || len(d.methods) > maxDropped
}

// how is how a call is told what is not to be asked.
func (d *notAsked) how() (how string) {
	if d.all {
		return observe.Direct
	}
	for _, m := range d.methods {
		how += observe.Drop + m + observe.Drop
	}
	return how
}

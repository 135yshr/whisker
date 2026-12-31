package rttesting

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
)

// repeater calls a function again on inputs it was called on before, once the
// others have been run: a function that gives another result then keeps
// something between calls, and having run it says nothing of the next call.
type repeater struct {
	fn    func(args ...rt.Value) rt.Value
	last  rt.Value
	calls []pastCall
}

type pastCall struct {
	args []rt.Value
	gave string
	// held is told of the Go values held in what it gave (see heldIn).
	held string
}

// heldIn tells apart the Go values held whole in v by all of their fields, which
// their text may leave out: a String of theirs is not asked. It is text and not
// the values, which may change after the call.
func heldIn(v rt.Value) string {
	var b strings.Builder
	var look func(v rt.Value)
	look = func(v rt.Value) {
		switch x := v.(type) {
		case *rt.Opaque:
			b.WriteString(rt.HeldDigest(x) + "\n")
		case *rt.List:
			for _, item := range x.Items {
				look(item)
			}
		case *rt.Tuple:
			for _, item := range x.Elems {
				look(item)
			}
		case *rt.Struct:
			for _, name := range x.FieldNames {
				look(x.Fields[name])
			}
		case *rt.Map:
			for _, item := range x.All() {
				look(item)
			}
		}
	}
	look(v)
	return b.String()
}

const (
	// repeatInputs is how many inputs are run again at most, and repeatCalls
	// how many calls that is at least.
	repeatInputs = 100
	repeatCalls  = 100
)

// call is fn, noting what it gave.
func (p *repeater) call(args ...rt.Value) rt.Value {
	p.last = nil
	p.last = p.fn(args...)
	return p.last
}

// keep notes the last call, which was on args and kept the contract, to be made
// again.
func (p *repeater) keep(args []rt.Value) {
	if p.last != nil && len(p.calls) < repeatInputs {
		p.calls = append(p.calls, pastCall{args, formatValue(p.last), heldIn(p.last)})
	}
}

// differs makes the calls again, and says how one of them came to something
// else, or "". They have steps of their own when counted, as many as a trial
// has: the calls fitted in those once, so that each is made again at least once
// unless they now make more.
func (p *repeater) differs(names []string, counted bool) string {
	var b *budget
	if counted {
		b = &budget{left: TrialSteps}
	}
	for made := 0; len(p.calls) > 0 && made < max(repeatCalls, len(p.calls)); {
		for _, c := range p.calls {
			if made >= len(p.calls) && b.spent() {
				return ""
			}
			made++
			f, slow := b.call(p.call, c.args)
			now, held := "what breaks its contract", c.held
			switch {
			case slow && made > len(p.calls) && b.spent():
				return "" // cut short by the end of the steps, not of its own
			case slow:
				now = "no end within the steps a run has"
			case f == nil && p.last != nil:
				now, held = formatValue(p.last), heldIn(p.last)
			}
			if now == c.gave && held == c.held {
				continue
			}
			if now == c.gave {
				now = "one that differs in what it keeps to itself"
			}
			on := ""
			if len(c.args) > 0 {
				on = " on " + formatArgs(names, c.args)
			}
			return fmt.Sprintf("it does not give the same each time: %s, and then %s%s, so a run does not tell what the next one does", c.gave, now, on)
		}
	}
	return ""
}

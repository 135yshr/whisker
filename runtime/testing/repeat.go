package rttesting

import (
	"fmt"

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
		p.calls = append(p.calls, pastCall{args, formatValue(p.last)})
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
			now := "what breaks its contract"
			switch {
			case slow && made > len(p.calls) && b.spent():
				return "" // cut short by the end of the steps, not of its own
			case slow:
				now = "no end within the steps a run has"
			case f == nil && p.last != nil:
				now = formatValue(p.last)
			}
			if now == c.gave {
				continue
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

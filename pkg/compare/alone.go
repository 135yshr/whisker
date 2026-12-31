package compare

import (
	"github.com/135yshr/whisker/runtime/observe"
	"github.com/135yshr/whisker/runtime/rt"
)

// A function may keep something from one call to the next, in a variable of its
// package or behind a lock, and then a call may differ for what was called before
// it and not for what it was given. So each function starts in programs that
// have called nothing, and what differs is called again as the only call of a
// program on each side.

// Restarter is a Side whose next call can be made by a program that made none
// before.
type Restarter interface{ Restart() }

func (c comparison) restart() {
	for _, s := range []Side{c.older, c.newer} {
		if r, ok := s.(Restarter); ok {
			r.Restart()
		}
	}
}

// each makes one call on both sides at once.
func (c comparison) each(how string, tokens []string) (a, b observe.Obs) {
	how += c.how()
	done := make(chan observe.Obs, 1)
	go func() { done <- c.older.Call(how, c.f.Key, tokens) }()
	b = c.newer.Call(how, c.f.Key, tokens)
	return <-done, b
}

// how is how every call is made. Only a function that uses what lasts in the
// memory of the program can say where it is: of any other, a text that looks as
// an address does is one it worked out.
func (c comparison) how() string {
	how := ""
	if c.f.Keeps != "" {
		how = observe.Unplaced
	}
	return how + c.dropped.how()
}

// maxAlone is how many of the inputs that differ in one way are called alone,
// to find one that differs so too.
const maxAlone = 20

// alone makes the call of args times over, in programs of their own, and
// reports whether the two sides differ each time as key says, and give the same
// as the first time.
func (c comparison) alone(key kindKey, args []rt.Value, times int) (a, b observe.Obs, ok bool) {
	tokens := encode(args)
	var older, newer observe.Obs
	for i := range times {
		c.restart()
		a, b, _ = c.both(tokens)
		if verdict, _ := c.judge(a, b); verdict != differs || a.Kind != key.older || b.Kind != key.newer {
			return a, b, false
		}
		if i == 0 {
			older, newer = a, b
		} else if !c.steady(older, a) || !c.steady(newer, b) {
			return a, b, false
		}
	}
	return a, b, true
}

// replays reports whether the input of at, made again after the same calls in
// programs of their own, twice or more, gives on each side what it gave: what differs
// for the calls before it does, and what differs by chance seldom.
func (c comparison) replays(at *found) bool {
	times := 2
	if c.chancy() {
		times = steady
	}
	for range times {
		c.restart()
		for _, tokens := range at.before {
			c.both(tokens)
		}
		a, b, _ := c.both(encode(at.args))
		if verdict, _ := c.judge(a, b); verdict != differs || !c.steady(at.older, a) || !c.steady(at.newer, b) {
			return false
		}
	}
	return true
}

// Carried is a way the two sides differ that no input shows alone, only after
// the calls made before it.
type Carried struct {
	Count int
	// Example is the shortest call that differed so.
	Example Kind
}

// running says which side of a call left a goroutine running, or "".
func running(a, b observe.Obs) string {
	switch {
	case a.Running && b.Running:
		return "a call leaves a goroutine running, which may change what the next gives"
	case a.Running:
		return "a call leaves a goroutine running in the older version, which may change what the next gives"
	case b.Running:
		return "a call leaves a goroutine running in the newer version, which may change what the next gives"
	}
	return ""
}

// settleHalts makes the first call of each of the Halts of the clock again, alone
// and then after the calls that were made before it, and tells how it did not end.
// One that ends both times is kept, since nothing is known of it.
func (c comparison) settleHalts(r *Result) {
	for i := range r.Halts {
		h := &r.Halts[i]
		if h.Kind != observe.Stopped {
			continue // what a call asks for does not depend on the machine
		}
		halts := func(before [][]string) bool {
			c.restart()
			for _, tokens := range before {
				c.both(tokens)
			}
			a, b, _ := c.both(encode(h.args))
			if h.Newer {
				a, b = b, a
			}
			return a.Kind == observe.Stopped && !ends(b.Kind)
		}
		if halts(nil) {
			continue
		}
		h.After = len(h.before) > 0 && halts(h.before)
		h.Once = !h.After
	}
	c.restart()
	*c.gone = false
}

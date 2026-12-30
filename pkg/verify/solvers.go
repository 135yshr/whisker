package verify

import (
	"context"
	"sync"
)

// The z3 that run at once are bounded by the memory of the machine. Each is
// given memoryMB, and as many are asked at once as a question has ways to be
// asked, so that without a bound they can take more than there is, and the
// system ends one, or z3 is refused memory: the answer would then depend on the
// machine. A z3 over the bound waits, which changes only how long verify takes.
//
// The bound is for one process: another whisker, or anything else, takes memory
// too. A z3 the system ends all the same is run again with no other beside it
// (see runBounded).

// solvers is the gate every question's z3 goes through.
var solvers = newGate(solversAtOnce(totalMemory()))

// solversAtOnce is how many z3 may run at once on a machine with total bytes of
// memory: as many as memoryMB each leaves a quarter of it to everything else,
// and one at least. 0, for memory that cannot be told, is no bound.
func solversAtOnce(total uint64) int {
	if total == 0 {
		return 0
	}
	return int(max(total/4*3/(memoryMB<<20), 1))
}

// gate lets at most cap solvers run at once, or one with no other.
type gate struct {
	mu sync.Mutex
	// cap is how many may run at once, any number when 0.
	cap, running int
	// alone is set while one runs that no other may run beside, and waiting
	// counts those that wait to: none starts while one does.
	alone   bool
	waiting int
	// started counts the solvers let in.
	started uint64
	// changed is closed, and made anew, when one ends or stops waiting.
	changed chan struct{}
}

func newGate(most int) *gate { return &gate{cap: most, changed: make(chan struct{})} }

// enter waits until a solver may run, alone or not, or ctx is done. The solver
// calls leave when it ends, which says whether another ran while it did.
func (g *gate) enter(ctx context.Context, alone bool) (leave func() (beside bool), err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if alone {
		g.waiting++
		defer func() {
			g.waiting--
			g.wake()
		}()
	}
	for {
		var free bool
		if alone {
			free = g.running == 0
		} else {
			free = !g.alone && g.waiting == 0 && (g.cap == 0 || g.running < g.cap)
		}
		if free {
			break
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-changed:
			g.mu.Lock()
		case <-ctx.Done():
			g.mu.Lock()
			return nil, ctx.Err()
		}
	}
	g.running++
	g.alone = alone
	others := g.running > 1
	g.started++
	at := g.started
	return func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.running--
		g.alone = false
		g.wake()
		// Another ran beside it if one did as it started, or started since.
		return others || g.started > at
	}, nil
}

// wake lets those that wait look again. g.mu is held.
func (g *gate) wake() {
	close(g.changed)
	g.changed = make(chan struct{})
}

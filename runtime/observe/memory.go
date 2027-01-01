package observe

import (
	"math"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"sync/atomic"
	"time"

	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// meter ends the program once a call asked for more memory than one may. What a
// call asks for in all is counted, whether it let go of it or not: that is the same
// each time the call is made, where how much is held at a time depends on when
// garbage is collected, and what is seen of it on how busy the machine is.
type meter struct {
	// most is how many bytes a call may ask for.
	most uint64
	// from is what the program had asked for as the call that is being made began.
	from uint64
	// until is what the program may have asked for since it started once the
	// call that is being made has.
	until atomic.Uint64
}

const (
	// beside is how much a program may hold more than a call may ask for, which
	// what is asked after a call and what is kept from call to call count for.
	beside = 1 << 30
	// littering is how much a program may hold as a call starts before what is
	// garbage of it is collected.
	littering = 256 << 20
)

// newMeter is the meter of a program that rttesting.EnvTrialMemory limits, and
// one that lets everything pass where that is not set.
func newMeter() *meter {
	m := &meter{}
	m.until.Store(math.MaxUint64)
	mib, err := strconv.ParseUint(os.Getenv(rttesting.EnvTrialMemory), 10, 32)
	if err != nil || mib == 0 {
		return m
	}
	m.most = mib << 20
	go func() {
		// Seen while the call runs, since what it holds then is what the
		// machine has to have.
		for range time.Tick(5 * time.Millisecond) {
			if m.passed(inUse()) {
				os.Exit(rttesting.MemoryStatus)
			}
		}
	}()
	return m
}

// usage is what the program asked for since it started, or a little less, what it
// holds, and what it was given by the system and holds nothing in.
type usage struct{ asked, held, spare uint64 }

func inUse() usage {
	s := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}, {Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/released:bytes"}, {Name: "/memory/classes/heap/free:bytes"}}
	metrics.Read(s)
	return usage{s[0].Value.Uint64(), s[1].Value.Uint64(), s[2].Value.Uint64() + s[3].Value.Uint64()}
}

// passed reports whether the program is to end. One block of a size that no
// machine has is counted as asked for only once it is made, which takes longer
// than a call may where the system gives the room for it, as macOS does, and is
// refused at once where it does not: what the heap has room for tells it before.
func (m *meter) passed(u usage) bool {
	return u.asked > m.until.Load() || u.held > m.most+beside ||
		u.spare > 4*(m.most+beside) // more than is left of all it may have held
}

// start has the count start for a call.
func (m *meter) start() {
	if inUse().held > littering {
		runtime.GC()
	}
	m.from = asked()
	if m.most > 0 {
		m.until.Store(m.from + m.most)
	}
}

// end is what the call that was made asked for. It ends the program where that was
// too much and the call was done before that was seen. What follows is not counted.
func (m *meter) end() uint64 {
	now := asked()
	if now > m.until.Load() {
		os.Exit(rttesting.MemoryStatus)
	}
	m.until.Store(math.MaxUint64)
	return now - m.from
}

// asked is what the program asked for since it started.
func asked() uint64 {
	var all runtime.MemStats
	runtime.ReadMemStats(&all)
	return all.TotalAlloc
}

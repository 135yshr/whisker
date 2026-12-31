package rttesting

import (
	"fmt"
	"os"
	"runtime/metrics"
	"strconv"
	"time"
)

// EnvTrialMemory is the variable that, when it holds a number of MiB, has a
// trial end the run once more than that is held: a function given a large
// number can ask for gigabytes, which no count of steps sees. `whisker suggest`
// sets it.
const EnvTrialMemory = "WHISKER_TRIAL_MEMORY"

// MemoryStatus is what a run that held too much ends with.
const MemoryStatus = 3

// WatchMemory ends the run, saying so, once it holds more than EnvTrialMemory
// says. What is asked for at once is counted at once, touched or not, so that
// it is seen while the function still holds it. A trial does this, and so does
// another program that calls a function on inputs.
func WatchMemory() {
	most, err := strconv.ParseUint(os.Getenv(EnvTrialMemory), 10, 32)
	if err != nil || most == 0 {
		return
	}
	go func() {
		held := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for range time.Tick(5 * time.Millisecond) {
			metrics.Read(held)
			if held[0].Value.Uint64() > most<<20 {
				fmt.Fprintf(os.Stderr, "it held more than %d MiB of memory, which a run of suggest may not\n", most)
				os.Exit(MemoryStatus)
			}
		}
	}()
}

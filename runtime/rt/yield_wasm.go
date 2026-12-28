package rt

import "runtime"

// yieldEvery is how many calls of Yield are made between two that empty the
// host's stack.
const yieldEvery = 1024

var yields uint

// Yield is called on the way into each level of a recursion, and every so often
// empties the host's stack. A WebAssembly function calls another on the stack of
// the JavaScript engine, which holds a few thousand calls and ends the program
// with a RangeError past them. Go keeps its own stack in memory, and leaves the
// engine's by returning from every function when a goroutine is switched away
// from. It counts its calls and not the depth: however they nest, that many
// calls make the engine's stack at most that many levels deeper.
func Yield() {
	yields++
	if yields%yieldEvery == 0 {
		runtime.Gosched()
	}
}

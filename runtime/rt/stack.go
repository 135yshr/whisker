package rt

// maxStack is the most of a goroutine's stack that calls of Whisker functions
// may fill. A stack is grown by doubling and may not pass a gigabyte, so 512 MiB
// is the last size one has, and filling it ends the process with a dump that
// nothing can catch. A call is refused a little before that, with room left for
// what runs inside it.
const maxStack uintptr = 500 << 20

// stackLimit is what Deeper refuses past: maxStack, unless LeaveStackToGo has
// lifted it.
var stackLimit = maxStack

// LeaveStackToGo has a recursion that goes too deep end the program as Go ends
// it, and not as a defect. A trial of a contract asks for it: it takes a run
// that fills the stack to say nothing of the contract, and a defect, which the
// trial would recover, would be read as breaking it. It is called before the
// program starts another goroutine.
func LeaveStackToGo() { stackLimit = ^uintptr(0) }

// Deeper stops the program, as a defect at the line the call is made from, when
// the calls running have filled the stack. Generated code calls it on the way
// into each function that can call another, so that a recursion that goes too
// deep is an error of the program and not a crash of the Go runtime.
//
// It reads how much stack is in use, not how many calls are running: a call of
// a large function takes more than one of a small function.
func Deeper() {
	if stackUsed() > stackLimit {
		tooDeep()
	}
}

//go:noinline
func tooDeep() {
	Defectf("error: recursion too deep: the calls have filled the stack")
}

// Package observe is what the programs `whisker compare` builds run: they are
// given a call of a Go function on a line, make it, and write down what it did,
// so that the same call of two versions of the function can be compared.
package observe

// The ways a call ends.
const (
	// OK is a call that returned: Obs.Values are its results.
	OK = "ok"
	// Failed is a call that returned an error: Obs.Text is what it says.
	Failed = "error"
	// Panicked is a call that panicked.
	Panicked = "panic"
	// Slow is a call that made all the steps an input has (see
	// rttesting.TrialInputSteps).
	Slow = "slow"
	// Unmade is an input no value the call takes could be made of: the
	// function that makes it returned an error or panicked.
	Unmade = "unmade"
	// Crashed is a call that ended the program, as a stack that overflows
	// does. The one who runs the program says so, as it says the next two.
	Crashed = "crash"
	// TooMuch is a call that asked for more memory than a run may.
	TooMuch = "memory"
	// Stopped is a call that did not end within the time a run has.
	Stopped = "clock"
	// Broken is a call that could not be made: Text says why.
	Broken = "broken"
)

// How a call is to be made: each of these is written before the name of the
// function in the line of a call.
const (
	// Long gives the call LongTimes the steps and the stack, to tell a call
	// that does not end from one that is slower.
	Long = "+"
	// Say has the String of a value that keeps its state to itself asked,
	// where it is known to have no side effect. It may cost much more than
	// the call, so it is asked only where the digests of two differ.
	Say = "?"
	// Unplaced leaves the addresses of variables and functions, and the places of
	// the code, out of the texts the call gives, for a function that may name one: a program built from
	// another version has others.
	Unplaced = "@"
	// Direct asks nothing after the call but what it gave.
	Direct = "-"
	// Drop, before and after the name of a method, has it asked no more.
	Drop = "!"
)

// LongTimes is how many times the steps of an input a Long call has, and
// LongStack the most stack it may use. LongMemory is how many times the memory of
// another it may ask for.
const (
	LongTimes  = 20
	LongStack  = 512 << 20
	LongMemory = 4
)

// Obs is what one call did.
type Obs struct {
	Kind   string `json:"k"`
	Values []Node `json:"v,omitempty"`
	// After are what the call was given that it may change, its receiver
	// among them, as they are once it has returned.
	After []Node `json:"w,omitempty"`
	Text  string `json:"t,omitempty"`
	// Is names the sentinels and the types of Own.Errors that the error of a
	// call that Failed is.
	Is []string `json:"e,omitempty"`
	// Nothing says that the function gives nothing: Values are what it was
	// given, as they are once it has returned.
	Nothing bool `json:"g,omitempty"`
	// Steps is how many steps the call made.
	Steps int64 `json:"s,omitempty"`
	// Running says that a goroutine the call started was still running after
	// it, so that what later calls give may depend on it.
	Running bool `json:"r,omitempty"`
	// Placed says that an address was left out (see Unplaced).
	Placed bool `json:"p,omitempty"`
	// Out and Err are what the call wrote to standard output and to standard
	// error. The one who runs the program says so (see Written).
	Out string `json:"o,omitempty"`
	Err string `json:"u,omitempty"`
	// Spoiled are the methods asked after the call that did not end or left a
	// goroutine running: the program is not to be called again, and they are
	// not to be asked again (see Drop).
	Spoiled []string `json:"x,omitempty"`
}

// The sorts of Node.
const (
	// Scalar is a number, a Bool or a text: Node.Value is it, written as Go
	// writes it.
	Scalar = ""
	Nil    = "nil"
	List   = "list"
	// Map has a Node of two for each entry, the key and the value, in the
	// order of the keys.
	Map = "map"
	// Struct has the exported fields of a struct: Names names them.
	Struct = "struct"
	// Error is an error held inside a result, of which only that it is one is
	// told: none of its methods is run.
	Error = "error"
	// Held is a value that keeps its state to itself: Value is a digest of it,
	// Layout tells apart the ways its type is laid out, and Said is what its
	// String says, where that is known to have no side effect.
	Held = "held"
	// Opaque is a value nothing is told of but its type, as a function or a
	// channel.
	Opaque = "opaque"
	// Big is a result too large to write out: Value is a digest of it.
	Big = "big"
)

// Node is a part of a result.
type Node struct {
	Kind  string `json:"k,omitempty"`
	Type  string `json:"y,omitempty"`
	Value string `json:"v,omitempty"`
	// Names are the names of the fields of a Struct, one for each of Parts.
	Names  []string `json:"n,omitempty"`
	Parts  []Node   `json:"c,omitempty"`
	Layout string   `json:"l,omitempty"`
	Said   *string  `json:"s,omitempty"`
	// Sayable says that a Say call would ask the value's String.
	Sayable bool `json:"a,omitempty"`
	// Hidden is a digest of a Struct that has fields it keeps to itself.
	Hidden string `json:"h,omitempty"`
	// Empty says that a slice or a map with nothing in it is nil, and Negative
	// that a zero is -0: neither is counted as a difference.
	Empty    bool `json:"e,omitempty"`
	Negative bool `json:"m,omitempty"`
	// Of names the method that was called afterwards and gave this, and More
	// says that the same method gave it as the one before.
	Of   string `json:"o,omitempty"`
	More bool   `json:"r,omitempty"`
	// Own says that a Held value is of a type of the module compared: what it
	// keeps to itself is not compared, only what its methods show of it.
	Own bool `json:"x,omitempty"`
	// Seen are, in the answer to a Say call, what the methods of an Own value
	// give, one Node for each, Of naming it.
	Seen []Node `json:"z,omitempty"`
	// Asked is, of a Held value that was asked and of what a read gave, the type it
	// was asked of, as Drop names it before a dot and the method.
	Asked string `json:"q,omitempty"`
	// look is one more than the place of a Held value among those still to be
	// asked about.
	look int
}

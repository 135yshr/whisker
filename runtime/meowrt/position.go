package meowrt

import (
	"sync/atomic"
	"unsafe"
)

// here is where the program is: the source position of the last statement to
// start running.
//
// A failure knows what went wrong and not where. Everything a program reads
// from outside itself arrives as text, so "Cannot read "3 " as an Int" is a
// message a real program produces — and without a position, finding which of
// two hundred lines asked for that number is the reader's problem.
//
// It is a single variable rather than something carried on each Furball because
// a Furball is built in a hundred places, and because the answer wanted is the
// same either way: a failure ends the work that raised it, so the last
// statement to start is the innermost one that was running.
//
// It is atomic because parMap runs function bodies on several goroutines, and
// each records where it is. While they run, the position read may be any one
// of theirs; parMap runs a failing element again on the calling goroutine to
// report the exact one.
var here atomic.Pointer[string]

// Here records where the program is. Generated code calls it before each
// statement, and the interpreter calls it as it walks them, so both report the
// same position for the same program.
func Here(pos string) {
	if p := here.Load(); p == nil || !same(*p, pos) {
		here.Store(pinned(pos))
	}
	clearSite()
}

// recent holds pointers to positions already recorded, so that recording one
// again stores the same pointer rather than allocating a new one. Generated
// code records string literals, whose bytes never move, so a program soon finds
// every position it records here and Here allocates nothing.
//
// A slot is chosen by where the string's bytes are, and a string is only taken
// to be the slot's when its bytes are the very same ones, which the slot's
// pointer keeps alive; two goroutines filling a slot at once only cost a miss.
var recent [512]atomic.Pointer[string]

// pinned is a pointer to a string equal to pos, one already made when it can be.
func pinned(pos string) *string {
	data := uint64(uintptr(unsafe.Pointer(unsafe.StringData(pos))))
	slot := &recent[(data*0x9E3779B97F4A7C15)>>(64-9)]
	if p := slot.Load(); p != nil && same(*p, pos) {
		return p
	}
	p := new(string)
	*p = pos
	slot.Store(p)
	return p
}

// same reports whether a and b are the very same bytes, not merely equal ones.
func same(a, b string) bool {
	return len(a) == len(b) && unsafe.StringData(a) == unsafe.StringData(b)
}

// Where reports the position last recorded by Here, or "" before any statement
// has run.
func Where() string {
	if p := here.Load(); p != nil {
		return *p
	}
	return ""
}

// Located prefixes a message with where the program was, in the form the
// compiler's own errors use — file:line:column. A failure with nowhere to point
// at is left alone rather than given an empty prefix.
func Located(message string) string {
	where := Where()
	if where == "" {
		return message
	}
	return where + ": " + message
}

// Returning restores the position a call was made from and hands back v.
//
// Generated code returns through it so that a call which succeeds does not
// leave the program pointing inside the function it just came back from: a
// failure later in the same statement would be blamed on the callee's last
// line, which is code that worked.
//
// It restores only on the way back from a call that succeeded, the rule Call
// keeps too. A typed body that fails panics and never reaches it, but a boxed
// body hands its failure back as a value — an unhandled Furball — and that
// comes through here like any result. Restoring then blamed a failure inside a
// lambda, or inside any function whose result is boxed, on the line that
// called it (#163), so the innermost position — where the failure actually
// happened — is left to survive.
func Returning[T any](pos string, v T) T {
	if value, ok := any(v).(Value); ok {
		if _, failed := AsFurball(value); failed {
			return v
		}
	}
	Here(pos)
	return v
}

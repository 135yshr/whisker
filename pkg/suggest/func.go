// Package suggest writes candidate contracts for the functions of a Go
// package, from their types alone, and reads what trying them came to. It
// runs nothing: `whisker suggest` does.
package suggest

// Kind is the sort of Whisker value a Go value is made from.
type Kind int

// The sorts of value an input can be made of.
const (
	None Kind = iota
	String
	Int
	UInt
	Float
	Bool
	Rune
	List
)

// Type is a Go type as a candidate reaches it.
type Type struct {
	Kind Kind
	// Elem is the sort of a List's elements.
	Elem Kind
	// Bits is how wide an Int is where Go's is narrower than Whisker's, and 0
	// where it is not. Unsigned says Go's holds no negative number.
	Bits     int
	Unsigned bool
	// Named says Go's type is a named one of a plain one, as time.Duration is.
	// A value of the plain one is passed where it is taken, but what it gives
	// is a value of Go's type, which no claim is written of.
	Named bool
}

// Func is an exported function of a Go package.
type Func struct {
	Name   string
	Params []Type
	// Result is the one value the function gives, its error apart, and nil
	// when it gives none, several, or one no claim is written of.
	Result *Type
	// Fails says the last result is an error, which makes a call a Result.
	Fails bool
	// LeftOut says why no candidate is written for the function, and is ""
	// for one that has some.
	LeftOut Reason
}

// Reason is why a function is left out.
type Reason string

// The reasons a function is left out, as they are shown.
const (
	Generic        Reason = "it has type parameters"
	CannotMake     Reason = "it takes a value that cannot be made here"
	TakesNothing   Reason = "it takes nothing to generate"
	MayHaveEffects Reason = "it may have side effects, so it is never run"
	NotChecked     Reason = "a claim about it does not pass the type checker"
)

// reasons is the order the reasons are shown in.
var reasons = []Reason{MayHaveEffects, CannotMake, Generic, TakesNothing, NotChecked}

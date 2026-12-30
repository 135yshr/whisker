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
	// Object is a value of a type of the package, which one of its functions
	// makes.
	Object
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
	// Object is the name of the package's type, for an Object.
	Object string
}

// Func is an exported function of a Go package, or method of one of its types.
type Func struct {
	Name string
	// Recv is the name of the type a method is of, and "" for a function.
	Recv   string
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

// Key is the name f is asked for by: a function's own, and a method's after
// its type's, as `Version.LessThan`.
func (f Func) Key() string {
	if f.Recv != "" {
		return f.Recv + "." + f.Name
	}
	return f.Name
}

// Package is a Go package as suggest reads it.
type Package struct {
	Path, Name string
	// Funcs are the exported functions, and the exported methods of the
	// exported types, in the order of their keys.
	Funcs []Func
	// Makers are, by the name of a type of the package, the function a value
	// of it is made by.
	Makers map[string]Func
	// Literals are the short texts the package's source names, in order.
	Literals []string
}

// Reason is why a function is left out.
type Reason string

// The reasons a function is left out, as they are shown.
const (
	Generic        Reason = "it has type parameters"
	CannotMake     Reason = "it takes a value that cannot be made here"
	TakesNothing   Reason = "it takes nothing to generate"
	MayHaveEffects Reason = "it may have side effects, so it is never run"
	NoMaker        Reason = "no exported function makes the value it takes from ones that can be made"
	Unwritable     Reason = "its Go name has an underscore, which Whisker cannot write"
	NotChecked     Reason = "a claim about it does not pass the type checker"
)

// reasons is the order the reasons are shown in.
var reasons = []Reason{MayHaveEffects, NoMaker, CannotMake, Generic, TakesNothing, Unwritable, NotChecked}

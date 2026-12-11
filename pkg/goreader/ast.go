package goreader

import (
	"fmt"
	"math/big"
	"strings"
)

// Pos is where something is in the user's module: a Go file, named by its path
// from the module's root with slashes, and a line.
type Pos struct {
	File string
	Line int
}

func (p Pos) String() string {
	if p.File == "" {
		return ""
	}
	if p.Line == 0 {
		return p.File
	}
	return fmt.Sprintf("%s:%d", p.File, p.Line)
}

// Kind is what a Go type is made of, for what is read.
type Kind int

// The kinds of value that are read.
const (
	// Int is int, int8 ... int64 and uint8 ... uint32: Whisker's Int. It is
	// uint too where uint is narrower than 64 bits: on a 32-bit target, uint
	// is Kind Int, Bits 32, Signed false.
	Int Kind = iota + 1
	// UInt is uint64, and uint on a 64-bit target: Whisker's UInt.
	UInt
	// Bool is bool.
	Bool
)

// Type is a type that is read. Named types are what they are made of: the
// width and signedness are those of the underlying type.
type Type struct {
	Kind Kind
	// Bits is the width. For int and uint it is the target's, 32 or 64 (as
	// GOARCH says). It is 0 for Bool.
	Bits int
	// Signed is true for the signed integer types.
	Signed bool
	// Go is how Go spells the type, for messages.
	Go string
}

func (t Type) String() string { return t.Go }

// Param is a parameter or a result. Name is "_" for a parameter that has none,
// and "" for a result that is not named.
type Param struct {
	Name string
	Type Type
}

// Func is a Go function that was read completely.
type Func struct {
	// Pkg is the import path of its package, and Name its name.
	Pkg, Name string
	// Qualified is how a message names it: the package's name, a dot, the name.
	Qualified string
	At        Pos
	Params    []Param
	Results   []Param
	// Body is what the function does. It ends in a Return or a Panic on
	// every path, as Go requires.
	Body []Stmt
	// Calls are the functions this one calls directly, once each, in the order
	// they are first called.
	Calls []*Func
}

// Reached lists the functions f calls, directly or not, each once, in the
// order a depth-first walk meets them. f itself is not in it.
func (f *Func) Reached() []*Func {
	var out []*Func
	seen := map[*Func]bool{f: true}
	var walk func(*Func)
	walk = func(g *Func) {
		for _, c := range g.Calls {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
				walk(c)
			}
		}
	}
	walk(f)
	return out
}

// Rejection says why a function is not read: where, and what.
type Rejection struct {
	At     Pos
	Reason string
	// Via names the functions the reader went through to get there, the one it
	// was asked about first and the one the reason is in last. It has one name
	// when the reason is in the function itself.
	Via []string
}

// Error writes a rejection as `file:line: reason`, and says which function the
// reason is in when it is not the one asked about, and through which calls when
// the one asked about does not call it directly.
func (r *Rejection) Error() string {
	s := r.Reason
	if p := r.At.String(); p != "" {
		s = p + ": " + s
	}
	switch len(r.Via) {
	case 0, 1:
	case 2:
		s += fmt.Sprintf(" (in %s, which %s calls)", r.Via[1], r.Via[0])
	default:
		// Only the first call is direct: the path shows the others.
		s += fmt.Sprintf(" (in %s, reached by %s)", r.Via[len(r.Via)-1], strings.Join(r.Via, " → "))
	}
	return s
}

// Stmt is a statement that is read: an Assign, an If, a Return or a Panic.
type Stmt interface{ stmt() }

// Assign sets Targets to Values. With as many values as targets the assignment
// is parallel. With one value and several targets, the value is a Call and the
// targets take its results. A target named "_" is not kept.
type Assign struct {
	Targets []string
	Values  []Expr
	At      Pos
}

// If runs Then when Cond holds, and Else when it does not.
type If struct {
	Cond       Expr
	Then, Else []Stmt
	At         Pos
}

// Return gives the function's results. With one value that is a Call of
// several results, those are the function's results.
type Return struct {
	Values []Expr
	At     Pos
}

// Panic is a panic with a constant argument; Message is its text. Reaching it
// is an obligation.
type Panic struct {
	Message string
	At      Pos
}

func (*Assign) stmt() {}
func (*If) stmt()     {}
func (*Return) stmt() {}
func (*Panic) stmt()  {}

// Expr is an expression that is read.
type Expr interface {
	// Type is the type of the value; for a Call of several results it is the
	// first.
	Type() Type
	// Pos is where the expression is.
	Pos() Pos
}

// Lit is a constant: an integer in Int, a boolean in Bool. go/types folded it.
type Lit struct {
	Int  *big.Int
	Bool bool
	T    Type
	At   Pos
}

// Var is a parameter or a local variable, by its unique name.
type Var struct {
	Name string
	T    Type
	At   Pos
}

// Unary is - ^ or ! applied to X.
type Unary struct {
	Op string
	X  Expr
	T  Type
	At Pos
}

// Binary is X Op Y. Op is one of + - * / % & | ^ &^ << >> == != < <= > >= &&
// ||. && and || stop at X when it decides the result. T is the type of the
// result: Bool for a comparison, and for a shift the type of X, while Y is the
// count, of whatever integer type it was written; an untyped constant count is
// a uint, as Go converts it.
type Binary struct {
	Op   string
	X, Y Expr
	T    Type
	At   Pos
}

// Convert is X converted to T, between integer types or bool types. A
// conversion that narrows keeps the low bits, as Go does.
type Convert struct {
	X  Expr
	T  Type
	At Pos
}

// Call calls Func with Args, which are in the order of its parameters.
type Call struct {
	Func *Func
	Args []Expr
	// Results are the types of what it gives back.
	Results []Type
	At      Pos
}

func (e *Lit) Type() Type     { return e.T }
func (e *Var) Type() Type     { return e.T }
func (e *Unary) Type() Type   { return e.T }
func (e *Binary) Type() Type  { return e.T }
func (e *Convert) Type() Type { return e.T }
func (e *Call) Type() Type    { return e.Results[0] }

func (e *Lit) Pos() Pos     { return e.At }
func (e *Var) Pos() Pos     { return e.At }
func (e *Unary) Pos() Pos   { return e.At }
func (e *Binary) Pos() Pos  { return e.At }
func (e *Convert) Pos() Pos { return e.At }
func (e *Call) Pos() Pos    { return e.At }

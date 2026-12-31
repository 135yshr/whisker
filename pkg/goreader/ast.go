package goreader

import (
	"fmt"
	"go/types"
	"math/big"
	"slices"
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
	// String is string: a run of bytes, of a length that is an int.
	String
	// Struct is a struct of the module: Fields says what it holds.
	Struct
	// Error is error: nil, or one of the module's sentinel errors (see
	// Sentinel).
	Error
	// SliceKind is a slice, of the type Elem. It is only read: nothing in what is
	// read writes to one, so a nil slice is the empty one, and two slices that
	// share an array cannot be told apart from two that do not.
	SliceKind
	// ArrayKind is an array, of Len elements of the type Elem. It is a value,
	// as in Go: assigning one copies it, so writing to an element of one
	// changes no other. Slicing one, which would share it, is not read.
	ArrayKind
	// PointerKind is a pointer to an Elem, a struct, an integer, a bool or a
	// string: nil, or what it points at. What it points at is only read, and
	// a pointer is made only to a value of its own (&T{...}, new(T)), so a
	// pointer is the value it points at, or nil.
	PointerKind
	// MapKind is a map from strings to Elem: nil, or the keys it holds, each
	// with its value. Its keys are of a string type without methods; its
	// values are not slices or errors. A map that is written to (m[k] = v,
	// delete) is one the function made and shares with nothing (see
	// checkWrites), so a map is the value it holds, and nil.
	MapKind
	// TimeKind is time.Time: an instant, to the nanosecond, and a location
	// (see time.go). Two are not compared with == or !=, which compare the
	// location's address.
	TimeKind
	// LocationKind is *time.Location: time.UTC, a zone FixedZone makes, the
	// location of a time, or nil. It is only passed on.
	LocationKind
	// InterfaceKind is an interface of the module that has a model (see
	// Reader.Model): Key is its import path, a dot and its name. It is only
	// the type of a parameter or of a field of a struct, whose methods are
	// called (IfaceCall) and which is compared with nil, handed on to a
	// function that takes it or put in such a field. It is nil or the model:
	// a value of a type of the module is not read as one.
	InterfaceKind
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
	// Fields are the fields of a Struct, in order.
	Fields []Field
	// Key names a Struct apart from every other: its type with full import
	// paths.
	Key string
	// Elem is the type of the elements of a SliceKind or an ArrayKind, what
	// a PointerKind points at, and the values of a MapKind.
	Elem *Type
	// Len is the number of elements of an ArrayKind.
	Len int
	// Bytes is set, of a String, for a slice of bytes ([]byte, or a type
	// whose underlying type it is): it is read as the string of the bytes it
	// holds. It is only read: nothing that is read writes to one, appends to
	// one, makes one or compares one with nil, so a nil slice of bytes is the
	// empty one, as for a SliceKind. It is not read where Whisker hands one to
	// Go or Go one to Whisker, which keeps no difference between a nil one and
	// an empty one, as Go does.
	Bytes bool
}

// Field is a field of a struct. Tag is its tag, as the source wrote it;
// Embedded is set for an embedded field, and Exported for one whose name is
// exported.
type Field struct {
	Name     string
	Type     Type
	Tag      string
	Embedded bool
	Exported bool
}

// Sentinel is a sentinel error of the module: a package variable declared
// `var ErrX = errors.New("message")`, with a constant message, that nothing in
// the module assigns. It is the one package variable that is read: it never
// changes.
type Sentinel struct {
	// Pkg is the import path of its package, Name its name, and Qualified how
	// a message names it.
	Pkg, Name, Qualified string
	Message              string
	At                   Pos
	// ID tells it apart from every other sentinel the reader read: a Go error
	// is nil (0) or one of them. It is never 0.
	ID int
}

func (t Type) String() string { return t.Go }

// Param is a parameter or a result. Name is "_" for a parameter that has none,
// and "" for a result that is not named.
type Param struct {
	Name string
	Type Type
	// Appended is set for a slice the function appends to (p = append(p, a)):
	// Go may write past the end of the slice it is given, so it is called, from
	// Go, only with a slice that shares its elements with nothing.
	Appended bool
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
	// Context is set for a function whose first parameter is a
	// context.Context, which Params leaves out: the function only hands it on,
	// to a function read the same way or to a method of an interface with a
	// model, so nothing it does depends on it.
	Context bool
	// CallsModel is set for a function that calls a method of an interface
	// that has a model, itself or through what it calls.
	CallsModel bool
	// Body is what the function does. It ends in a Return or a Panic on
	// every path, as Go requires.
	Body []Stmt
	// Calls are the functions this one calls directly, once each, in the order
	// they are first called.
	Calls []*Func
	// Recv is the receiver of a method, which is also its first parameter;
	// it is nil for a function. Name is then the type's name, a dot, and the
	// method's.
	Recv *Param
	// WritesRecv reports that the method, an UnmarshalJSON or UnmarshalText
	// of a pointer receiver that encoding/json calls, is read as writing
	// what its receiver points at: Recv is then of the type the receiver
	// points at, holding what it points at when the method is called, and
	// the first result is what it points at when the method returns. Nothing
	// but encoding/json calls a method read so.
	WritesRecv bool
	// InOut are the parameters the function writes through, the receiver
	// among them: each is a pointer in Go, of which Params has the type it
	// points at. The function takes what the pointer points at, and its first
	// len(InOut) results are what each then holds, in this order, before the
	// results Go declares. Only Go calls such a function (see pointer.go).
	InOut []int
	// Sentinels are the sentinel errors the function names, once each.
	Sentinels []*Sentinel
	// Tables are the package variables the function reads as what is written
	// for them, once each (see Table).
	Tables []*Table
	// Imports are the import paths of the packages other than its own whose
	// names the function uses, in its signature or its body: a function, a
	// type, a constant or a variable. Sorted.
	Imports []string
	// Loops reports whether the function, or one it calls, has a loop.
	Loops bool
	// Recursive reports whether the function calls itself, directly or
	// through others: it is then in a cycle of Calls. It may have loops, and
	// call itself in one.
	Recursive bool
	// Hard reports whether the function itself has a form a proof is often
	// not found through (see HardToProve).
	Hard bool
	// New reports whether the function itself has a form that was not read
	// before (see fn.newForm and ReadsNew).
	New bool
}

// ReadsNew reports whether f, or a function it calls, is read with a form
// that was not read before: a contract over it was left out, so one that is
// not decided still is, and does not start to fail.
func (f *Func) ReadsNew() bool {
	return f.New || slices.ContainsFunc(f.Reached(), func(g *Func) bool { return g.New })
}

// HardToProve reports whether f, or a function it calls, is read with a form
// that verify may have to leave unproved: a loop that neither counts up to a
// bound nor is one with only a condition outside any other, a loop with a
// label, a range whose body assigns its variables, a break that leaves a
// switch, a fallthrough, a call in a loop of a function that has one or calls
// itself, a loop in a function that calls itself, a package variable, or any
// form that was not read before (see ReadsNew). What
// a contract over it that is not proved comes to is then what it comes to over
// Go that is not read: it is tried, and named as not proved.
func (f *Func) HardToProve() bool {
	return slices.ContainsFunc(append(f.Reached(), f), func(g *Func) bool {
		return g.Hard || g.New || g.Loops && g.Recursive
	})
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

// Stmt is a statement that is read: an Assign, an If, a Return, a Panic, a
// For, a While, or a Break or a Continue in the body of one of those two.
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

// For is a loop: Body runs with Var (a name of its own, "_" when it has none)
// at From, From+1, ... up to To, To left out, stopping at the first iteration
// that returns, panics or breaks. To is worked out once, before the loop: nothing in
// the body changes what it reads (a bound that reads a variable the body
// assigns is not read).
//
// Accs are the variables declared outside the loop that its body assigns, in
// the order the body first assigns them, and the flags of the jumps out of the
// loop (see jump.go). With none, nothing lives on after an
// iteration, and the loop is a search: the first index where its body returns,
// or none (a break ends it with none). With some, the loop is a fold: each
// iteration starts from what the one before left in them, and a break leaves
// them as they are where it is.
type For struct {
	Var      string
	VarType  Type
	From, To Expr
	Body     []Stmt
	Accs     []string
	// Strings is set when the loop reads an element of a slice that is a
	// string, or holds one: a loop the solver is not given quantifiers for when
	// it evaluates the model (see #159).
	Strings bool
	At      Pos
}

// While is `for Cond { Body }`: Cond is worked out before each iteration, and
// the loop ends where it is false, or at an iteration that returns, panics or
// breaks. It has no index of its own. Accs are the variables declared outside
// the loop that its body assigns, as in For, which the next iteration starts
// from and which Cond reads. Nothing bounds how many times it runs: whether it
// ends is for whoever reads it to show (see the verify package). Strings is as
// in For. Visible are the variables of the function in scope where the body
// starts, which an invariant of the loop may name. `for { Body }` is a While
// whose Cond is true, with NoCond set.
//
// `for init; cond; post { Body }` that is not a For is one too: init comes
// before it, and post at the end of the body and before each Continue of it.
type While struct {
	Cond    Expr
	NoCond  bool
	Body    []Stmt
	Accs    []string
	Strings bool
	At      Pos
	Visible []Visible
}

// WhileAt is the loop with only a condition of the function that starts at at,
// a file and line as "lib/lib.go:12", or nil where none does.
func (f *Func) WhileAt(at string) *While {
	var find func([]Stmt) *While
	find = func(stmts []Stmt) *While {
		for _, s := range stmts {
			switch s := s.(type) {
			case *While:
				if s.At.String() == at {
					return s
				}
				if w := find(s.Body); w != nil {
					return w
				}
			case *For:
				if w := find(s.Body); w != nil {
					return w
				}
			case *If:
				if w := find(s.Then); w != nil {
					return w
				}
				if w := find(s.Else); w != nil {
					return w
				}
			}
		}
		return nil
	}
	return find(f.Body)
}

// Visible is a variable of a function in scope at a point of it: Go, the name
// Go gives it, Name, the name the reader knows what it holds by (see Var), which
// is that of a pointer of the function's own where one was given its address,
// and Var, what
// go/types has of it. Where two of a name are in scope, the innermost one is,
// as Go reads the name there.
type Visible struct {
	Go, Name string
	Var      *types.Var
}

// Break ends the loop it is in, the innermost; what the variables the loop
// carries hold there is what they hold after it.
type Break struct{ At Pos }

// Continue ends the iteration it is in, of the innermost loop: the next one
// starts from what the variables the loop carries hold there.
type Continue struct{ At Pos }

func (*Assign) stmt()   {}
func (*Break) stmt()    {}
func (*Continue) stmt() {}
func (*For) stmt()      {}
func (*While) stmt()    {}
func (*If) stmt()       {}
func (*Return) stmt()   {}
func (*Panic) stmt()    {}

// Expr is an expression that is read.
type Expr interface {
	// Type is the type of the value; for a Call of several results it is the
	// first.
	Type() Type
	// Pos is where the expression is.
	Pos() Pos
}

// Lit is a constant: an integer in Int, a boolean in Bool, a string in Str.
// go/types folded it. An Error is nil, with Int 0, or a sentinel, with Int its
// ID.
type Lit struct {
	Int      *big.Int
	Bool     bool
	Str      string
	Sentinel *Sentinel
	T        Type
	At       Pos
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

// Runes is []rune(X) of a string X: its UTF-8 decoded as Go decodes it, a
// slice of int32 of its own. A byte that does not start a valid encoding
// (a stray continuation byte, an encoding cut short, an overlong one, a
// surrogate or one above U+10FFFF) is U+FFFD, and takes one byte. A range over
// a string is a range over Runes of it.
type Runes struct {
	X  Expr
	T  Type
	At Pos
}

// RunesString is string(X) of a slice X of int32: each rune's UTF-8, one after
// another. A rune that is no code point (negative, a surrogate or above
// U+10FFFF) is U+FFFD's.
type RunesString struct {
	X  Expr
	T  Type
	At Pos
}

// RuneWidth is how many bytes the rune that starts at the byte At of the
// string X takes, as a range over X has it: 1 to 4, and 1 for a byte that
// starts no encoding, which the range reads as U+FFFD. At is below len(X).
type RuneWidth struct {
	X, At Expr
	T     Type
	Loc   Pos
}

// Type implements Expr.
func (e *RuneWidth) Type() Type { return e.T }

// Pos implements Expr.
func (e *RuneWidth) Pos() Pos { return e.Loc }

// ByteString is the string of the one byte X, a uint8: what WriteByte appends
// to a buffer (see buffer.go). It is not string(X), which is the UTF-8 of the
// code point.
type ByteString struct {
	X  Expr
	T  Type
	At Pos
}

// Type implements Expr.
func (e *ByteString) Type() Type { return e.T }

// Pos implements Expr.
func (e *ByteString) Pos() Pos { return e.At }

// Call calls Func with Args, which are in the order of its parameters.
type Call struct {
	Func *Func
	Args []Expr
	// Results are the types of what it gives back.
	Results []Type
	At      Pos
}

// Len is len(X) of a string, its length in bytes, of a slice or an array,
// its number of elements, or of a map, its number of keys: an int.
type Len struct {
	X  Expr
	T  Type
	At Pos
}

// Index is X[I] of a string, the byte at I, or of a slice or an array, the
// element at I: I has to be in range. Of a map, it is the value under the
// key I, or the zero value of the map's values where it holds none.
type Index struct {
	X, I Expr
	T    Type
	At   Pos
}

// Slice is X[Lo:Hi] of a string or a slice; Lo or Hi is nil when it is left
// out. Of a slice, Hi is at most len(X): see goreader's doc.
type Slice struct {
	X, Lo, Hi Expr
	T         Type
	At        Pos
}

// Composite is a struct written out, T{...} or &T{...}: Fields has a value for
// each field, in order, the zero value where none is written. Of a SliceKind, it is
// the slice written out, []T{...}, and Fields are its elements, in order: none
// for the zero value, which is the empty slice. Zero is set, of a SliceKind,
// for the zero value, nil, which encoding/json tells from a slice written out
// with no elements. Of an ArrayKind, Fields are its Len elements, the zero
// value where none is written. Of a MapKind, it is the map written out,
// map[string]T{k: v, ...}, or made with make, which is empty and not nil:
// Keys are its keys and Fields their values, in order, each entry
// replacing one of the same key before it; Zero is set for nil.
//
// Of a struct, Order is the indexes of Fields in the order they are written,
// which Go evaluates them in; the fields not written come last, as their zero
// values. It is nil where the order is that of the fields.
type Composite struct {
	Fields []Expr
	Keys   []Expr
	Order  []int
	T      Type
	Zero   bool
	At     Pos
}

// Append is append(X, Elems...): the slice X with Elems after its last
// element. It is read only as xs = append(xs, ...) of a slice made in the
// function that shares its elements with nothing (see checkWrites).
type Append struct {
	X     Expr
	Elems []Expr
	T     Type
	At    Pos
}

// Make is make([]T, N) or make([]T, N, Cap): N copies of Zero, the zero value
// of the element type. N has to be zero or more, and Cap, which is nil where
// none is written, at least N, as Go panics otherwise; each is at most Max.
// What the capacity is, nothing that is read tells: cap is not read, and a
// slice past the length is not (see checkWrites).
type Make struct {
	N, Zero, Cap Expr
	T            Type
	// Grow is set where the Make is not Go's: it says what Grow(Cap) of a
	// buffer asks of its argument, which is not negative where it is
	// reached, as a Panic before it has seen (see buffer.go).
	Grow bool
	// Held is, of a Grow of a buffer that may have held or grown
	// something, the bytes the buffer holds: Go then makes an array of
	// under 2*len(Held) + 3*Cap bytes, where it makes one at all. It is nil
	// where the buffer is as it was made, and Go makes at most Cap.
	Held Expr
	// Max is the longest slice of these elements Go allocates on every
	// target of the architecture: past what it may allocate, Go panics.
	Max uint64
	// Most is the longest slice of these elements Go makes on the target
	// itself, at least Max: past it, Go panics.
	Most uint64
	At   Pos
}

func (e *Make) Type() Type { return e.T }
func (e *Make) Pos() Pos   { return e.At }

// Update is the slice X with the element at I replaced by V: what xs[i] = v
// leaves in xs, of a slice made in the function that shares its elements with
// nothing (see checkWrites), or of an array. I has to be in range; X, I and V are evaluated
// before it is checked, as Go does. Of a map, made in the function and shared
// with nothing, it is the map with V under the key I: X has to be not nil, as
// Go panics on a write to a nil map.
type Update struct {
	X, I, V Expr
	T       Type
	At      Pos
}

// Ref is a pointer to X, a value of its own: &T{...}, new(T) or new(v). It is not
// nil.
type Ref struct {
	X  Expr
	T  Type
	At Pos
}

// Deref is what the pointer X points at: *p, or p in p.f. X has to be not
// nil, as Go panics on a nil one.
type Deref struct {
	X  Expr
	T  Type
	At Pos
}

// Lookup is v, ok := X[K] of a map X: the value under the key K, or the zero
// value, and whether the map holds the key. It is read only as the value of
// an assignment to two targets.
type Lookup struct {
	X, K Expr
	T    Type
	At   Pos
}

// Delete is delete(X, K) of a map X: the map without the key K. It is nil
// where X is.
type Delete struct {
	X, K Expr
	T    Type
	At   Pos
}

func (e *Lookup) Type() Type { return e.T }
func (e *Delete) Type() Type { return e.T }
func (e *Lookup) Pos() Pos   { return e.At }
func (e *Delete) Pos() Pos   { return e.At }

// Nil is the nil pointer, or the nil map, of the type T.
type Nil struct {
	T  Type
	At Pos
}

// IsNil is X == nil of a pointer or a map X: a Bool.
type IsNil struct {
	X  Expr
	T  Type
	At Pos
}

func (e *Ref) Type() Type   { return e.T }
func (e *Deref) Type() Type { return e.T }
func (e *Nil) Type() Type   { return e.T }
func (e *IsNil) Type() Type { return e.T }
func (e *Ref) Pos() Pos     { return e.At }
func (e *Deref) Pos() Pos   { return e.At }
func (e *Nil) Pos() Pos     { return e.At }
func (e *IsNil) Pos() Pos   { return e.At }

// Select is the field at Field of X, a struct.
type Select struct {
	X     Expr
	Field int
	T     Type
	At    Pos
}

func (e *Lit) Type() Type     { return e.T }
func (e *Var) Type() Type     { return e.T }
func (e *Unary) Type() Type   { return e.T }
func (e *Binary) Type() Type  { return e.T }
func (e *Convert) Type() Type { return e.T }
func (e *Call) Type() Type    { return e.Results[0] }

func (e *Runes) Type() Type       { return e.T }
func (e *RunesString) Type() Type { return e.T }
func (e *Runes) Pos() Pos         { return e.At }
func (e *RunesString) Pos() Pos   { return e.At }

func (e *Len) Type() Type       { return e.T }
func (e *Index) Type() Type     { return e.T }
func (e *Slice) Type() Type     { return e.T }
func (e *Composite) Type() Type { return e.T }
func (e *Select) Type() Type    { return e.T }
func (e *Append) Type() Type    { return e.T }
func (e *Update) Type() Type    { return e.T }

func (e *Len) Pos() Pos       { return e.At }
func (e *Index) Pos() Pos     { return e.At }
func (e *Slice) Pos() Pos     { return e.At }
func (e *Composite) Pos() Pos { return e.At }
func (e *Select) Pos() Pos    { return e.At }
func (e *Append) Pos() Pos    { return e.At }
func (e *Update) Pos() Pos    { return e.At }

func (e *Lit) Pos() Pos     { return e.At }
func (e *Var) Pos() Pos     { return e.At }
func (e *Unary) Pos() Pos   { return e.At }
func (e *Binary) Pos() Pos  { return e.At }
func (e *Convert) Pos() Pos { return e.At }
func (e *Call) Pos() Pos    { return e.At }

// IfaceCall calls the method Method, as Go spells it, of Recv, a parameter or
// a field of InterfaceKind. What the method does is not Go that is read: a
// model of the interface says it.
type IfaceCall struct {
	Recv   Expr
	Method string
	// Args leaves out a leading context.Context, which a model is not given.
	Args []Expr
	// Results are the types of what it gives back, none for a method that
	// returns nothing.
	Results []Type
	At      Pos
}

// Type implements Expr: the first result, or no type where there is none.
func (e *IfaceCall) Type() Type {
	if len(e.Results) == 0 {
		return Type{}
	}
	return e.Results[0]
}

// Pos implements Expr.
func (e *IfaceCall) Pos() Pos { return e.At }

// Package verify turns a pure function and its contract into SMT-LIB 2.
//
// The question put to a solver is the negation of what the function promises:
// is there an input that satisfies every `requires` and still breaks an
// `ensures`? If not, the contract holds for every input, which no number of
// test runs can say. Integers are 64-bit vectors that wrap around on overflow.
// A program's int does not wrap — an overflow is a defect — so each addition,
// subtraction, multiplication, negation and signed division is also an
// obligation: that it does not overflow, wherever it is reached. Once one has
// been met on a path, what comes after it assumes that it did not, since a run
// that overflowed stopped there; so a contract is never broken only by a value
// that wrapped.
//
// Only a small, exact part of the language is translated: integers (signed and
// unsigned), floats (IEEE binary64 with NaN and infinities, no obligations) and
// bools,
// tuples of them (one symbol per element) and lists (an algebraic datatype per
// element type), arithmetic and comparison, `if` (also as a value, in an
// operand, a binding, an argument or a `match` arm, which may be a block),
// `len` of a list (a recursive function over the datatype, assumed to lie
// between 0 and 2^62, since no list of more elements fits in memory), `map`,
// `filter` and `fold` over a list (see builtins.go), `match`
// over literals, ranges,
// lists and tuples, tuple bindings, and calls to other pure functions — which
// are not expanded but replaced by their contracts: the callee's `requires`
// becomes something to prove at the call, and its `ensures` something to
// assume of what it returns, which is an uninterpreted function of the callee
// applied to the arguments, so two calls with equal arguments are the same
// value. A function may call itself on a part a pattern took off one of its
// parameters, the rest or an element of a list, or a field of a tree: that
// call is replaced by its own contract too, which is a proof by induction on
// the size of the parameter. A dict is an array of the solver's (see
// dict.go). Anything else (other recursion, floats, the size of a dict) is
// reported as out of scope, with the reason, and no script is produced.
//
// A counterexample that rests on the contract of a callee may not be a real
// one, since the solver was given what the callee promises and not what it
// does. Run confirms it by asking again with the parameters fixed to the values
// found and the callees' bodies in place of their contracts (see confirm.go):
// satisfiable is a counterexample, anything else leaves it unknown.
//
// An obligation assumes the divisors of the function's own met before it on its
// path are not zero, since a run that divided by zero stopped there.
package verify

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// Verification is everything there is to ask a solver about one function.
type Verification struct {
	// Func is the function's name.
	Func string
	// Params are its parameters, which a counterexample assigns. A tuple
	// parameter is one Param per element, each with the parameter's name and
	// the element's Path.
	Params []Param
	// Calls names the functions whose contracts stand in for their bodies, in
	// the order they are first called. The proof rests on them: the function is
	// proved only if they are proved too, and a counterexample that uses what
	// they promise may not be a real one. The function's own contract, which
	// stands in for a call of itself on a part of a parameter, is not one of them:
	// it is what is being proved.
	Calls []string
	// Group names the other functions of a group of mutually recursive ones
	// proved together (see TranslateGroup) that this function calls. Their
	// contracts stand in for the calls, as the function's own does for a
	// self-call, so the function is proved only if the whole group is; they
	// are not in Calls, which are the functions proved on their own.
	Group []string
	// treeInduction is set when the function calls itself, or one of its
	// group, on a part of a value of a type that contains itself.
	treeInduction bool
	// selfCalls is set when the function calls itself, so that what it
	// returned is known by its own contract alone: a counterexample of it is
	// confirmed with those calls expanded (see confirm.go).
	selfCalls bool
	// Obligations are the questions, each a complete SMT-LIB script. The
	// function's contract holds when every one of them is unsatisfiable.
	Obligations []Obligation
	// branches are those of the body, branchScript the script that asks
	// whether one is taken, and requiresReached how much of what has to be
	// true to get somewhere holds before the body (see deadbranch.go).
	branches        []branch
	branchScript    func(path string, reached int, proved bool) string
	requiresReached int
	// ReadsGo names the Go functions the proof expanded (see gocall.go), each
	// with where it is, `calc.Add (calc/calc.go:3)`, in the order met. The
	// proof rests on what they do, not on a contract.
	ReadsGo []string
	// GoFuncs are the functions ReadsGo names, as they were read: verify
	// compares each with Go compiled (see DiffGo).
	GoFuncs []*goreader.Func
	// Models names the models of Go interfaces the proof reads, each
	// `pkg.Iface for State (file:line)`. Nothing checks that an
	// implementation behaves as its model does.
	Models []string
	// Unicode is the unicode.Version of the tables the proof rests on, or ""
	// when it rests on none: what it proved holds of a Go whose unicode
	// package is of that version (see UnicodeVersionOf).
	Unicode string
	// Newly says that something is translated that was left out before: a
	// builtin of convbuiltins.go, or Go read with a form that was not read
	// (see goreader.Func.ReadsNew). What is not decided here is then no
	// failure.
	Newly bool
	// Unsaid says that the translation has a value of which nothing is said
	// (strconv.Quote of a text that is not plain, whether an error the
	// standard library made is another): a counterexample may rest on a
	// value no run gives, so it is one only when a run breaks too.
	Unsaid bool
	// Lemmas names the lemmas whose requires and ensures stand in for calls
	// of a Go function that calls itself, `depth (of lib.Depth)`: they are
	// in Calls too (see gorec.go). Induction is set when the function is a
	// lemma of one, proved by induction on Measure.
	Lemmas []string
	// direct are the Calls the function makes itself, not through a lemma.
	direct    []string
	Induction string
	Measure   string

	// What it takes to translate the function again with its callees expanded:
	// a counterexample that rests on the contracts of Calls is confirmed by
	// asking again with the input found fixed.
	prog *ast.Program
	info *checker.TypeInfo
	fn   *ast.FuncStmt
	// Types are the structs with requires clauses the function makes or reads
	// a value of. The proof rests on their clauses stopping on no value (see
	// TranslateClauses), as it rests on a callee's proof.
	Types []ClauseType
	// paramSorts are the sorts of Params, and clauseOf is set when what is
	// verified is the clauses of a type, of that sort.
	paramSorts []sort
	clauseOf   *sort
	// dictKeys are the keys the function reads or writes a dict under, as terms.
	dictKeys []string
	// bytesArgs are the strings toBytes is taken of, as terms (see bytesAgree).
	bytesArgs []string
	// bytesLoose is set when toBytes or toRunes is taken in a function given
	// to map, filter or fold, of what it is given: a model's bytes of those are not
	// checked, so no model of the script is a counterexample.
	bytesLoose bool
	// byteRoots are the strings Go reads a byte of, as terms, and
	// byteLoopRead says Go reads a byte of a string that changes with the
	// index of a loop (see tieBytes): a counterexample states every byte of
	// the first, and cannot of the second.
	byteRoots    []string
	byteLoopRead bool
	// jsonSide are the proofs of the lemmas of encoding/json the
	// obligations say (see jsonlemma.go).
	jsonSide []jsonSideProof
	// property is set for a property (see property.go). assertions is how
	// many it makes, and reach asks of each whether some input gets to it.
	property   bool
	assertions int
	// again translates the function on an order of its parameters, or, with
	// none, to look for one (see order.go), and falls is how many calls the
	// measure was shown to fall at when it was last run. unordered is why no
	// measure was read off the source, where none was, and member is set for
	// one of a group, whose measure is found for all of them.
	again     func(order []component) (*Verification, error)
	falls     int
	unordered string
	member    bool
	reach     []string
	// regexpSamples are strings the patterns matched with match, tried as
	// inputs for a counterexample (see candidateStrings).
	regexpSamples []string
	// candidatesTried are the obligations no candidate input broke, and whether
	// a question on one had run out of steps (see tryCandidatesOnce).
	candidatesTried map[string]bool
	// triedFirst says that v had a first try (see Limit.Early), and undecided
	// which obligations it did not prove, by their keys.
	triedFirst bool
	undecided  map[string]bool
	// readsJSON says that Go reads or writes JSON, and jsonSamples are texts of
	// the types it reads, tried as inputs (see candidates).
	readsJSON   bool
	jsonSamples []string
	// byInput says that an input tried broke an obligation where the solver may
	// have found another, or none (see Report.ByInput), and withoutInputs that
	// none is tried so (see WithoutInputs).
	byInput, withoutInputs bool
	// inductions are what the obligations may be shown by, nil for a function
	// with no map, filter or fold (see induction.go).
	inductions *inductions
}

// Param is a parameter, or one element of a tuple parameter, and its SMT-LIB
// sort.
type Param struct {
	Name   string // as written in the program
	Sym    string // as written in the script
	Sort   string
	Bits   int  // the width of a bit vector; 0 for a bool or a list
	Signed bool // whether a bit vector is read as a signed number
	Float  bool // whether the value is a Float, an IEEE 754 binary64
	Rune   bool // whether the value is a Rune, a code point written 'a'
	// Path is where the element sits in a tuple parameter, outermost first,
	// and nil for a parameter that is not a tuple.
	Path []int
	// Elem says how to read an element of a list, and is nil for anything
	// that is not a list.
	Elem *Param
	// Fields says how to read each element of a tuple that is an element of
	// a list, and is nil for anything that is not such a tuple.
	Fields []Param
	// Data says how to read a struct or a sum type, and is nil for anything
	// else.
	Data *DataParam
	// Dict says how to read a Dict, and is nil for anything else.
	Dict *DictParam
}

// Obligation is one thing to prove.
type Obligation struct {
	// Kind is "ensures", "divisor", "index", "overflow" or "call"; or, in a
	// Go function that is expanded, "shift", "panic", "slice", "make", "nil"
	// for a pointer Go reads what it points at, or
	// "argument" for a Whisker number handed to a narrower Go parameter; or
	// "allocation" or "capacity", where the model asks more than Go does (a
	// make longer than every target allocates, a slice past the length but
	// perhaps not past the capacity), which no run of Go confirms.
	Kind string
	// Description says what is to be proved, in the program's own terms.
	Description string
	// Script asks whether the obligation can be broken; `unsat` proves it.
	Script string

	// head is the script up to its goal, and goal what it asks for: Script is
	// the two put together. Confirming a counterexample adds assertions between.
	head, goal string
	// traces are the returns of expanded Go functions the obligation may run
	// through, which a counterexample names when it does.
	traces []goTrace
	// rests is set when what it asks reads what a Go function that calls
	// itself returns, which only its lemmas say: a counterexample to it may
	// not be a real one.
	rests bool
	// rec is what is asked of the call it is about to find an order.
	rec *recCall
	// ind is what an induction over a list takes of it (see induction.go).
	ind *inductive
	// brief is set when it is given UnboundedSteps at most (see there).
	brief bool
}

// Unsupported is the answer for a function this package does not translate.
type Unsupported struct {
	Func   string
	Reason string
}

func (u *Unsupported) Error() string {
	return fmt.Sprintf("error: cannot verify %s: %s", u.Func, u.Reason)
}

// sort is the SMT-LIB sort of a value: Bool, a bit vector of some width that is
// read as signed or unsigned, a list of some sort, or a tuple, which has no
// sort of its own and is its elements.
type sort struct {
	isBool  bool
	isFloat bool // a Float: (_ FloatingPoint 11 53), which has no bits of its own here
	isStr   bool // a String
	isRune  bool // a Rune: a signed 32-bit vector, any int32 as Go's rune is
	bits    int
	signed  bool
	elem    *sort     // the element of a list
	elems   []sort    // the elements of a tuple
	data    *dataSort // a struct or a sum type (see adt.go)
	// dict is, for a Dict, the sort a key maps to: the Option of the value
	// (see dict.go).
	dict *sort
}

var boolSort = sort{isBool: true}

// runeSort is a Rune: 32 bits, signed, with no more known of it than that. A
// rune from Go may be -1 or a surrogate, so a Rune is not assumed to be a code
// point; a proof that needs one says so in a requires.
var runeSort = sort{isRune: true, bits: 32, signed: true}
var stringSort = sort{isStr: true}

func (s sort) isList() bool  { return s.elem != nil }
func (s sort) isTuple() bool { return s.elems != nil }
func (s sort) isDict() bool  { return s.dict != nil }

// scalar reports whether the sort is a bool, a string or a bit vector.
func (s sort) scalar() bool { return !s.isList() && !s.isTuple() && s.data == nil && !s.isDict() }

// isInt reports whether the sort is an integer, signed or unsigned: a bit
// vector, the only sort a lower bound and a decreasing measure are said of.
func (s sort) isInt() bool { return s.scalar() && !s.isBool && !s.isStr && !s.isFloat && !s.isRune }

// holdsDict reports whether a dict is the sort, or anywhere in a value of it:
// in a list, a tuple, a field of a struct or a variant, at any depth. Such a
// value is not one the program compares, and the solver's = on it would
// compare the arrays.
func (s sort) holdsDict() bool {
	return s.findsDict(map[*dataSort]bool{})
}

func (s sort) findsDict(seen map[*dataSort]bool) bool {
	switch {
	case s.isDict():
		return true
	case s.isList():
		return s.elem.findsDict(seen)
	case s.data != nil && !seen[s.data]:
		seen[s.data] = true
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				if f.sort.findsDict(seen) {
					return true
				}
			}
		}
	}
	return slices.ContainsFunc(s.elems, func(e sort) bool { return e.findsDict(seen) })
}

// sortsDiffer reports whether got is not of the sort want. The checker does not
// know the type of every value, as of what a dict literal holds, so one can
// stand where another sort is declared, an Int for a UInt, which the solver
// would take for the other: it is one to refuse.
func sortsDiffer(got, want sort) bool {
	return !got.equal(want)
}

// hasGoStruct reports whether a value of the sort holds a Go struct of the
// module (see goData), which a program cannot compare: the runtime holds it
// as a record of Go's, not as a Whisker value.
func (s sort) hasGoStruct() bool {
	return s.holdsGoStruct(map[*dataSort]bool{})
}

func (s sort) holdsGoStruct(seen map[*dataSort]bool) bool {
	switch {
	case s.elem != nil:
		return s.elem.holdsGoStruct(seen)
	case s.dict != nil:
		return s.dict.holdsGoStruct(seen)
	case s.data != nil:
		if seen[s.data] {
			return false
		}
		seen[s.data] = true
		if strings.HasPrefix(s.data.same, "go:") {
			return true
		}
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				if f.sort.holdsGoStruct(seen) {
					return true
				}
			}
		}
	}
	for _, e := range s.elems {
		if e.holdsGoStruct(seen) {
			return true
		}
	}
	return false
}

func (s sort) equal(o sort) bool {
	return s.equalUnder(o, map[[2]*dataSort]bool{})
}

func (s sort) equalUnder(o sort, seen map[[2]*dataSort]bool) bool {
	if s.isBool != o.isBool || s.isFloat != o.isFloat || s.isStr != o.isStr || s.isRune != o.isRune || s.bits != o.bits || s.signed != o.signed || s.isList() != o.isList() || len(s.elems) != len(o.elems) || s.isTuple() != o.isTuple() || s.isDict() != o.isDict() {
		return false
	}
	if (s.data == nil) != (o.data == nil) || s.data != nil && !s.data.equalUnder(o.data, seen) {
		return false
	}
	if s.isDict() && !s.dict.equalUnder(*o.dict, seen) {
		return false
	}
	if s.isList() && !s.elem.equalUnder(*o.elem, seen) {
		return false
	}
	for i := range s.elems {
		if !s.elems[i].equalUnder(o.elems[i], seen) {
			return false
		}
	}
	return true
}

// hasFloat reports whether a Float is anywhere in the sort, which the solver's =
// would compare as bit patterns.
func hasFloat(s sort) bool {
	switch {
	case s.isFloat:
		return true
	case s.isList():
		return hasFloat(*s.elem)
	}
	return slices.ContainsFunc(s.elems, hasFloat)
}

// smt writes the sort of a value that is not a tuple.
func (s sort) smt() string {
	switch {
	case s.isBool:
		return "Bool"
	case s.isFloat:
		return "(_ FloatingPoint 11 53)"
	case s.isStr:
		return "String"
	case s.isList(), s.isTuple():
		return s.tag()
	case s.data != nil:
		return s.data.name
	case s.isDict():
		return "(Array String " + s.dict.smt() + ")"
	}
	return fmt.Sprintf("(_ BitVec %d)", s.bits)
}

// tag is the sort as part of a symbol: the name of the datatype of a list of
// it is List_ and its tag.
func (s sort) tag() string {
	switch {
	case s.isBool:
		return "Bool"
	case s.isFloat:
		return "fp64"
	case s.isStr:
		return "String"
	case s.isList():
		return "List_" + s.elem.tag()
	case s.isTuple():
		// The count first makes the tag unambiguous when tuples nest.
		tags := make([]string, len(s.elems))
		for i, e := range s.elems {
			tags[i] = e.tag()
		}
		return fmt.Sprintf("Tup%d_%s", len(s.elems), strings.Join(tags, "_"))
	case s.data != nil:
		return s.data.name
	case s.isDict():
		return "Dict_" + s.dict.tag()
	}
	return fmt.Sprintf("bv%d", s.bits)
}

// same is tag with the signedness of each bit vector, at any depth: two sorts
// with the same tag are one sort in the script, and two with the same same
// are also read alike.
func (s sort) same() string {
	switch {
	case s.isBool, s.isFloat, s.isStr:
		return s.tag()
	case s.isList():
		return "List_" + s.elem.same()
	case s.isTuple():
		tags := make([]string, len(s.elems))
		for i, e := range s.elems {
			tags[i] = e.same()
		}
		return fmt.Sprintf("Tup%d_%s", len(s.elems), strings.Join(tags, "_"))
	case s.data != nil:
		return s.data.same
	case s.isDict():
		return "Dict_" + s.dict.same()
	}
	if s.isRune {
		return "Rune"
	}
	if s.signed {
		return fmt.Sprintf("i%d", s.bits)
	}
	return fmt.Sprintf("u%d", s.bits)
}

func sortOf(t types.Type) (s sort, reason string) {
	return sortIn(t)
}

// sortIn is sortOf, naming a type in a reason the way Whisker writes it.
func sortIn(t types.Type) (s sort, reason string) {
	return sortPath(nil, t, nil)
}

// sortPath is sortIn, given the datatypes being read, so that a type that
// contains itself is refused and not read for ever. With the checker's types
// (info), a struct or a sum type is read as it is declared: a field names a
// type declared later by what the checker held of it then, which may be empty.
func sortPath(info *checker.TypeInfo, t types.Type, path []string) (s sort, reason string) {
	return newSortReader(info).of(t, path)
}

// sortReader reads the sorts of types. It builds a struct or a sum type once
// for its name and type arguments and gives the same sort for it after that,
// so a type that names another twice (Pair{left T, right T}) does not build T
// twice, and a chain of such types is read in time and memory linear in its
// length, not exponential.
type sortReader struct {
	info  *checker.TypeInfo
	built map[string]sort
	// order is the keys of built, in the order they were built, and
	// building holds the datatypes being built (see data).
	order    []string
	building map[string]*dataSort
	// goStructs counts the datatypes of Go structs built, to name each.
	goStructs int
	// metGo is set once a Go type is asked for (see contractOf).
	metGo bool
}

func newSortReader(info *checker.TypeInfo) *sortReader {
	return &sortReader{info: info, built: map[string]sort{}, building: map[string]*dataSort{}}
}

// of is sortPath with the reader's checker types and the datatypes it built
// already.
func (r *sortReader) of(t types.Type, path []string) (s sort, reason string) {
	switch t := types.Unwrap(t).(type) {
	case types.IntType:
		return sort{bits: 64, signed: true}, ""
	case types.UIntType:
		return sort{bits: 64}, ""
	case types.RuneType:
		return runeSort, ""
	case types.BoolType:
		return boolSort, ""
	case types.FloatType:
		return sort{isFloat: true}, ""
	case types.StringType:
		return stringSort, ""
	case nil:
		return sort{}, "a type is unknown"
	case types.ListType:
		el, why := r.of(t.Elem, path)
		if why != "" {
			return sort{}, "a list whose elements are not supported: " + why
		}
		if el.holdsDict() {
			what := "dicts"
			if el.data != nil {
				what = "values that hold a dict"
			}
			return sort{}, fmt.Sprintf("the type %s is not supported: a list of %s (%s) is not something a contract can say yet", spellType(t), what, spellType(t.Elem))
		}
		if hasFloat(el) {
			// The solver's = on a list compares its elements as bit patterns,
			// where a program's == on a NaN is false.
			return sort{}, fmt.Sprintf("the type %s is not supported: a list of Floats is not something a contract can say yet", spellType(t))
		}
		return sort{elem: &el}, ""
	case types.TupleType:
		elems := make([]sort, len(t.Elems))
		for i, et := range t.Elems {
			el, why := r.of(et, path)
			if why != "" {
				return sort{}, fmt.Sprintf("a tuple %s whose elements are not supported: %s", spellType(t), why)
			}
			elems[i] = el
		}
		return sort{elems: elems}, ""
	case types.StructType, types.SumType:
		return r.data(t, path)
	case types.GoType:
		r.metGo = true
		if t.Repr == nil {
			return r.goType(t)
		}
		if types.IsHeldError(t) {
			// A Go error held from Go is the String of its message; which
			// error it is goes with the value (val.goErr).
			return stringSort, ""
		}
		return sort{}, fmt.Sprintf("the type %s is not supported (only integers, unsigned integers, runes, floats, bools, strings, lists, tuples, structs, sum types and dicts of them are)", spellType(t))
	case types.UnitType:
		if r.info != nil && len(r.info.GoModels) > 0 {
			return unitSort, ""
		}
		return sort{}, fmt.Sprintf("the type %s is not supported (only integers, unsigned integers, runes, floats, bools, strings, lists, tuples, structs, sum types and dicts of them are)", spellType(t))
	case types.MapType:
		return r.dict(t, path)
	default:
		return sort{}, fmt.Sprintf("the type %s is not supported (only integers, unsigned integers, runes, floats, bools, strings, lists, tuples, structs, sum types and dicts of them are)", spellType(t))
	}
}

// spellType writes t the way Whisker does: Dict[Int] for what the types
// package holds as Dict[int], a declared type under its own name.
func spellType(t types.Type) string {
	return types.Spell(t)
}

// val is a translated value: a term, or for a tuple its elements.
type val struct {
	term  string
	sort  sort
	elems []val
	// made is set on a value of a struct or a sum type that is made right
	// here, and exists is, of one read out of a list or a dict, the condition
	// under which it is there, "" for one that always is (see typeclause.go).
	made   bool
	exists string
	// param names the parameter the value is, when it is one.
	param string
	// suffixOf names the parameter this value is a proper part of: the rest
	// a list pattern took at least one element off it, an element it took,
	// or a field a constructor pattern named, and so on down. A call of the
	// function itself on such a value is on a smaller one (see partOf).
	suffixOf string
	// fn is set when the value is a function, not a term: see fnVal.
	fn *fnVal
	// isNil is, of a Go slice, a Bool term that holds when the slice is nil,
	// "" when that is not known (see goData).
	isNil string
	// goErr is, of a String that is a Go error held from Go (types.HeldError),
	// the GoError term of that error, and of the Result of a Go call that
	// fails, the GoError of its Err; "" when it is not known. Only where it
	// is known can == with a sentinel, errors.Is, be translated.
	goErr string
}

// fnVal is a function used as a value, which is known where it is applied: a
// lambda with the scope it was written in, a named pure function, or a
// parameter of the function being verified that is of a function type.
// A function value has no term of its own, so it reaches only a binding, an
// alias and a call (applyFn); every other use of one is refused.
type fnVal struct {
	// lam is the lambda and env the scope it was written in: what its body
	// reads of the locals and parameters around it is the value they had there.
	lam *ast.LambdaExpr
	env scope
	// named is a top-level pure function, applied by its contract as a call is.
	named *ast.FuncStmt
	// ctor is the type of a struct with requires clauses whose constructor is
	// used as a function.
	ctor *sort
	// uf is the symbol of a function-typed parameter, declared as an
	// uninterpreted function of params to ret: it is pure, so the same
	// arguments give the same result, and nothing else is known of it.
	uf     string
	params []sort
	ret    sort
}

// resultKey is where a scope keeps the returned value, under a name no program
// can write, so a binding the program calls result is never taken for it.
const resultKey = "\x00result"

type scope map[string]val

func (s scope) with(name string, v val) scope {
	out := make(scope, len(s)+1)
	maps.Copy(out, s)
	out[name] = v
	return out
}

// binding is a name a pattern binds and the value it stands for.
type binding struct {
	name string
	v    val
}

func (s scope) withAll(bs []binding) scope {
	out := make(scope, len(s)+len(bs))
	maps.Copy(out, s)
	for _, b := range bs {
		out[b.name] = b.v
	}
	return out
}

// pending is an obligation whose script is written once the whole function has
// been translated.
type pending struct {
	kind, desc string
	// goal is what makes the obligation fail: the script asks for it to hold.
	goal string
	// assume is how many of the function's requires clauses the obligation may
	// assume; -1 is all of them.
	assume int
	// reached is how many of the translator's reached facts hold where the
	// obligation is met: the divisors of the function's own met before it, and
	// when callees are expanded, what they require and ensure.
	reached int
	// path is, for an assertion, the path condition it is met under.
	path string
	// rec is what is asked of a call to find an order (see order.go).
	rec *recCall
	// ind is set for an obligation met in a function given to map, filter or
	// fold (see induction.go).
	ind *inductive
	// repeat is what strings.Repeat is given where its length is asked about.
	repeat *repeated
}

func assumed(reqs []string, n int) []string {
	if n < 0 || n > len(reqs) {
		return reqs
	}
	return reqs[:n]
}

type translator struct {
	// newly is Verification.Newly, and unsaid Verification.Unsaid.
	newly  bool
	unsaid bool
	// textSizes is how long the text each symbol defined holds is written
	// out, where it is more than one part, and longText is set once one is
	// longer than maxTextSize (see textSize).
	textSizes map[string]int
	longText  bool
	// doubled is why a loop met doubles a text, "" when none does (see
	// noteDoubles).
	doubled string
	// printed is set while a literal that assertEq compares is translated:
	// what is compared is what each side prints, which is the same for 1 and
	// 1u, so the literal takes the sort of the other side.
	printed bool
	// requiresOnly translates the requires clauses alone, into one obligation
	// whose models are the inputs that satisfy them (see Inputs).
	requiresOnly bool
	// reqTerms are then the terms of the clauses.
	reqTerms []string
	prog     map[string]*ast.FuncStmt
	// property is set where fn is a property, whose assertions are its
	// obligations (see property.go).
	property bool
	// program is the program prog is the functions of.
	program *ast.Program
	// consts are the program's top-level bindings, by name; a name bound twice
	// is not a constant. constVals holds the ones read so far (a read that
	// failed is kept as the nil it was), and reading marks the ones being read.
	consts    map[string]*ast.VarStmt
	constVals map[string]*val
	reading   map[string]bool
	info      *checker.TypeInfo
	// sorts reads the sorts of the program's types, each datatype once.
	sorts *sortReader
	fn    *ast.FuncStmt
	decls []string
	defs  []string
	// defRecs are the defs in the order made, as a name, sort and term, so
	// that those made while a lambda body was read can be written into a
	// function of its parameters (see builtins.go).
	defRecs []defRec
	// datatypes are the declarations of the list datatypes the script uses,
	// each after the ones it is built from; declared holds their names.
	datatypes []string
	declared  map[string]bool
	// funs are the recursive functions the script defines over the datatypes,
	// the length of a list, each after the datatype it reads.
	funs []string
	// assumptions are what the contracts of the functions called say of what
	// they returned.
	assumptions []string
	// lemmas are facts of every list that the recursive functions over them
	// make true, which the solver finds only by induction: see lemmaMark.
	lemmas []string
	// instances are lemmas said of terms of the script, which the solver
	// takes without searching for them: see instanceMark.
	instances []string
	// lenFacts are those of the instances that are about the length of a
	// string, which are said only where stringLenAsked: the program calls len
	// on one.
	lenFacts       map[string]bool
	stringLenAsked bool
	// appended holds the sorts of list the program's append adds to, each
	// with the sort of its elements.
	appended map[string]string
	// listFuns are the functions made for map, filter and fold.
	listFuns []listFun
	// folds are the folds, and lists what the maps and filters are of, that an
	// induction may be made over (see induction.go).
	folds []foldOf
	lists []listOf
	// listOps are the list terms made by set, snoc, rep or sub, with what
	// they were made of, for the instances of their lemmas (see nthFacts).
	listOps map[string]listOp
	// lenBounds are the assumptions that bound the length of a list (see
	// lengthOf), which hold of every list a run is given: see boundMark.
	lenBounds map[string]bool
	// loopForalls are the assumptions that say, with a quantifier, what the
	// search loop over a slice of strings is (see goFor and loopMark).
	loopForalls map[string]bool
	// goStrLoop counts the loops over a slice of strings being translated (see
	// goFor): the bound on the length of a string made in one is a length
	// bound (lenBounds), which the evaluation of the model leaves out.
	goStrLoop int
	// strBounds are the other assumptions about the length of a string (see
	// stringLength). They hold of every string, so the evaluation of a model
	// of what is newly read, which has the strings, leaves them out too:
	// asked to satisfy one of a string a loop builds, it searches for what it
	// could work out. That of other Go keeps them, without which the solver
	// does not evaluate some it does with them.
	strBounds map[string]bool
	pendings  []pending
	// used holds every symbol the script has declared or defined, so that a
	// parameter called x_1 and a local called x do not both become x_1.
	used map[string]bool
	// active holds the callees whose contracts are being read, to refuse a
	// contract that comes back to itself.
	active      map[string]bool
	assume      int               // how many requires clauses may be assumed: all but -1 means that many
	pc          string            // the path condition at the point being translated
	usesStrings bool              // the script uses the theory of strings, which QF_BV does not have
	concats     map[string][2]val // the two parts of each concatenation translated, by its term (see stringLength)
	bytesArgs   []string          // the strings toBytes is taken of, as terms
	bytesTaken  int               // how many times toBytes or toRunes of a string not written out is translated
	bytesLoose  bool              // toBytes is taken in a function given to map, filter or fold (see Verification.bytesLoose)
	dictKeys    []string          // the keys the script reads or writes a dict under (see finiteTemplate)
	inContract  bool              // a callee's clause is being translated: it adds no obligations
	names       map[string]int
	applied     map[string]string // the uninterpreted function of each callee result, by base
	retSort     sort
	usesFloat   bool // a Float literal is in the script, which then needs a logic with floats
	calls       []string
	// expand makes a call of another function stand for its body, not its
	// contract; see confirm.go. depth is how many callee bodies are open, and
	// reached holds what has to be true for a run to get as far as the point
	// being translated: the divisors of the function's own that are not zero,
	// and, when callees are expanded, their requires and ensures and the
	// divisors in them, each under the path condition it was met on. A run that
	// divides by zero stops there, so what is met later assumes it did not.
	expand  bool
	depth   int
	reached []string
	// ufs is set when a function-typed parameter was declared, which takes a
	// logic with uninterpreted functions.
	ufs bool
	// lamDepth is how many lambda bodies are open, to refuse one that applies
	// itself.
	lamDepth int
	// perElement is how many functions given to map, filter or fold are being
	// translated: their body is said once, for every element, so a Go loop,
	// whose symbols are global, is refused there (see goFor).
	perElement int
	// enclosing are the parameters of those functions, the outermost first,
	// openMark is where the definitions of the outermost start, and
	// boundConsts are the constants that stand as such parameters or for some
	// index (see builtins.go).
	enclosing   []lamParam
	openMark    int
	boundConsts map[string]bool
	// unfold is how many times a callee that calls itself is opened inside
	// itself when callees are expanded (0 allows none); bodies counts the
	// bodies open of each callee, and opened every body opened so far, which
	// maxOpened caps so that a callee that calls itself twice cannot grow
	// without end.
	unfold, opened int
	bodies         map[string]int
	// standalone is set where the translation only asks whether a function
	// translates on its own: a callee without a contract is then not opened
	// (see translates). inlined counts the bodies of callees without a
	// contract opened, which maxInlined caps.
	standalone bool
	inlined    int

	// params are the function's own parameters as translated, by position.
	params []val
	// measure is the integer parameter the function's self-calls decrease, once
	// the first one chose it (-1 before); listRec is set once a self-call on the
	// rest of a list was accepted, and listAt is one more than the position of
	// that list, which every such call has to make shorter. A function recurses
	// on one measure only: two measures that each decrease on their own calls
	// do not make the pair terminate (f(r, xs) and f(ys, s) take turns).
	measure int
	// order is the measure where one was looked for, and probe is set on the
	// translation that looks; unordered is why none was read off the source.
	order     []component
	probe     bool
	unordered string
	listRec   bool
	listAt    int

	// group holds the names of the functions proved together with fn, fn
	// included, when it is one of a group of mutually recursive functions; a
	// call of any of them, in the body, must decrease the measure, which is
	// then the parameter at position measure of every one of them. groupCalls
	// lists the other members called; inBody is set while the body is read.
	group      map[string]bool
	groupCalls []string
	inBody     bool

	// treeInduction is set once a call is accepted on a part of a type that
	// contains itself (see noteTreeInduction); openSelf is set on the
	// translation that confirms a counterexample of one.
	treeInduction, openSelf bool
	// selfCalls is set once a call of the function on itself is accepted.
	selfCalls bool

	// goReads names the Go functions expanded (see gocall.go), and goTraces
	// the returns of them met in the function's own body.
	goReads []string
	goFuncs []*goreader.Func
	// models names the models the proof reads; modelRun is the call of Go
	// with a model being expanded, and modelDepth how many model functions
	// are open (see ifacemodel.go).
	models     []string
	modelRun   *modelRun
	modelDepth int
	// unicode is set once the proof rests on the tables of the unicode
	// package (see VC.Unicode).
	unicode bool
	// stringLemmas is set once lemmas of the functions of strings are said
	// (see strlemmas.go).
	stringLemmas bool
	goTraces     []goTrace
	// goExpanded counts the Go calls expanded, which maxGoExpanded caps.
	goExpanded int
	// goLoopVars are the symbols of the indexes of the Go loops open (see
	// goloop.go). byteRoots are the strings Go reads a byte of, whose first
	// bytes are tied to their characters (see tieBytes); byteLoopRead says
	// Go reads a byte of one that changes with a loop's index, which is not
	// tied; and byteFilters are the lemmas of filters of bytes, stated when a
	// byte is read (see byteFilterLemma).
	goLoopVars []string
	// goLoopSorts are the sorts of goLoopVars, and goLoopMarks where the
	// definitions of the body of each loop open start, the outermost first:
	// a loop inside a loop is said of them (see goNest).
	goLoopSorts []sort
	goLoopMarks []int
	// goWhiles counts those of them with only a condition (goreader.While).
	goWhiles int
	// boundRunes are the runes a function given to a function of strings
	// is expanded for (see stdFuncArg): what reads one is no constant.
	boundRunes []string
	goLoops    []goLoop
	// recursion says, of each function asked about, whether it reaches
	// itself (see inline.go).
	recursion map[string]bool
	// alone says, of each callee asked about, whether it translates on its own.
	alone        map[string]bool
	byteRoots    []string
	byteLoopRead bool
	// jsonSamples are texts of the types JSON is read as (see jsonSamplesOf).
	jsonSamples []string
	// regexpSamples are strings the patterns matched with match, tried as
	// inputs for a counterexample (see candidateStrings).
	regexpSamples []string
	byteFilters   []string
	runeFilters   []runeFilter
	// regexpMatched are the strings matched with a pattern anchored at both
	// ends (see regexp.go).
	regexpMatched []regexpMatched
	// stdFuncs are the functions of the module given to functions of
	// strings, by their name, defined as functions of a rune (see
	// stdFuncArg).
	stdFuncs map[string]string
	// json keeps what the model of encoding/json has put in the script (see
	// jsonenc.go).
	json *jsonState
	// timeOrigins are the Strings read from Go times, by their terms, each
	// with the term of the time (see time.go).
	timeOrigins map[string]string
	// unmarshalNil is whether the slice the last json.Unmarshal read
	// into is nil, "" when it reads into no slice; goStd hands it on.
	unmarshalNil string

	// proving is the Go function that calls itself whose lemma fn is, being
	// proved by induction (see gorec.go); provingOpen is set once its body is
	// expanded, from measureFrom, and goMeasure is the parameter that falls
	// at each call of it, -1 until one is chosen, named by measureName.
	proving     *goreader.Func
	provingOpen bool
	measureFrom []val
	goMeasure   int
	measureName string
	// goOpen counts the bodies open of each Go function that calls itself.
	goOpen map[*goreader.Func]int
	// goUnroll is, in a comparison with Go, how deep such a function is
	// expanded, and goDeep the path condition of the paths cut there.
	goUnroll int
	goDeep   string
	// goModel is set where a Go function is translated alone, for the
	// comparison with Go to evaluate (see modelGo).
	goModel bool
	// goPassed are the Go panics met outside a loop, each as the fact that
	// it does not happen where it is met (see goObligation).
	goPassed []string
	// tableVals are the Go tables read, each as the symbol that is its value,
	// and tables what is in them, by symbol (see gotable.go).
	tableVals map[*goreader.Table]val
	tables    map[string]*goTable
	// goHoisted are the values of the nodes of the Go expression being
	// translated that Go evaluates first (see goGroup).
	goHoisted map[goOrdKey]val
	// goAbstract are the functions that stand for what such a function
	// returns, and lemmasUsed the lemmas that say what that is.
	goAbstract []string
	// direct are the calls of t.calls made directly, not through a lemma
	// (see byLemmas).
	direct []string
	// clauseOf is set when fn is the clauses of a struct, of this sort (see
	// TranslateClauses), and inputs are the values of structs with clauses
	// that the parameters hold, whose clauses are said (see checkInput).
	clauseOf *sort
	inputs   []inputValue
	// types are the structs with clauses a value of which is made or read,
	// facts where the clauses of one were said, and factOpen and factDepth
	// bound the clauses read while others are said.
	types     []ClauseType
	facts     map[string]saidFact
	factOpen  map[string]bool
	factDepth int
	// paramSorts are the sorts of the parameters as param declared them.
	paramSorts []sort
	// lemmaClauses counts the lemma requires and ensures being translated
	// (see clauses).
	lemmaClauses int
	lemmasUsed   []string

	// branches are the branches met in the body, inBranch one more than the
	// index of the one being translated (0 in none), and elseIfs the ifs
	// written after an else (see deadbranch.go).
	branches []branch
	inBranch int
	elseIfs  map[*ast.IfStmt]bool
}

// dictWord names a dict in a reason: Whisker's Dict.
func (t *translator) dictWord() string {
	return "a Dict"
}

// guard says that term holds wherever the path condition does.
func (t *translator) guard(term string) string {
	if t.pc == "true" {
		return term
	}
	return fmt.Sprintf("(=> %s %s)", t.pc, term)
}

// Translate writes the verification conditions of fn, a function of prog that
// the checker has accepted. It returns an *Unsupported for a function outside
// what is translated.
func Translate(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt) (*Verification, error) {
	return translateFunc(prog, info, fn, false, nil, -1)
}

// TranslateGroup translates the functions of a group of mutually recursive ones
// (a strongly connected component of the call graph), to be proved together by
// induction on a measure they share: the parameter at one position, an integer
// with a lower bound in each member's requires, or a list. A call of any member
// from the body of a member is replaced by the callee's contract, as a call of
// itself is, and has an obligation that the argument at that position falls
// (an integer decreases and stays at or above the caller's bound; a list is the
// rest a list pattern took an element off). The group is proved only when every
// obligation of every member is; the caller must see to that. It returns an
// *Unsupported when no position works for all the members.
func TranslateGroup(prog *ast.Program, info *checker.TypeInfo, fns []*ast.FuncStmt) ([]*Verification, error) {
	if len(fns) == 0 {
		return nil, nil
	}
	names := map[string]bool{}
	for _, fn := range fns {
		names[fn.Name] = true
	}
	var firstErr error
	for pos := 0; pos < len(fns[0].Params); pos++ {
		var out []*Verification
		var failed error
		for _, fn := range fns {
			v, err := translateFunc(prog, info, fn, false, names, pos)
			if err != nil {
				failed = err
				break
			}
			out = append(out, v)
		}
		if failed == nil {
			return out, nil
		}
		if firstErr == nil {
			firstErr = failed
		}
	}
	if firstErr == nil {
		firstErr = &Unsupported{Func: fns[0].Name, Reason: "the functions that call each other have no parameter to recurse on"}
	}
	return nil, firstErr
}

// translateFunc is Translate, optionally with every call of another function
// replaced by that function's body.
func translateFunc(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt, expand bool, group map[string]bool, measure int) (*Verification, error) {
	return translateUnfolding(prog, info, fn, expand, 0, group, measure)
}

// translateUnfolding is translateFunc with a recursive callee opened inside
// itself unfold times when callees are expanded.
func translateUnfolding(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt, expand bool, unfold int, group map[string]bool, measure int) (*Verification, error) {
	return translateIn(prog, info, fn, expand, unfold, group, measure, false)
}

// translateIn is translateUnfolding; with standalone, a callee without a
// contract is not opened (see translates).
func translateIn(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt, expand bool, unfold int, group map[string]bool, measure int, standalone bool) (*Verification, error) {
	t := newTranslator(prog, info, fn, expand, unfold, group, measure, standalone)
	if expand {
		return t.run()
	}
	t.proving = t.lemmaTarget(fn)
	v, err := t.run()
	if err != nil {
		return nil, err
	}
	v.member = group != nil
	v.again = func(order []component) (*Verification, error) {
		return translateOn(prog, info, fn, unfold, group, order, standalone)
	}
	return v, nil
}

// translateOn is translateIn on the given order, or, with none, to look for
// one (see order.go).
func translateOn(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt, unfold int, group map[string]bool, order []component, standalone bool) (*Verification, error) {
	t := newTranslator(prog, info, fn, false, unfold, group, -1, standalone)
	t.proving = t.lemmaTarget(fn)
	t.order, t.probe = order, len(order) == 0
	v, err := t.run()
	if err != nil {
		return nil, err
	}
	v.member = group != nil
	return v, nil
}

// newTranslator is the translator of fn, a function of prog, as translateIn
// makes it.
func newTranslator(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt, expand bool, unfold int, group map[string]bool, measure int, standalone bool) *translator {
	t := &translator{
		standalone: standalone,
		program:    prog,
		unfold:     unfold,
		bodies:     map[string]int{},
		measure:    measure,
		group:      group,
		expand:     expand,
		prog:       map[string]*ast.FuncStmt{},
		consts:     map[string]*ast.VarStmt{},
		constVals:  map[string]*val{},
		reading:    map[string]bool{},
		info:       info,
		sorts:      newSortReader(info),
		fn:         fn,
		pc:         "true",
		assume:     -1,
		names:      map[string]int{},
		applied:    map[string]string{},
		used:       map[string]bool{"result": true},
		active:     map[string]bool{},
		declared:   map[string]bool{},
		goMeasure:  -1,
	}
	for _, s := range prog.Stmts {
		switch s := s.(type) {
		case *ast.FuncStmt:
			t.prog[s.Name] = s
		case *ast.VarStmt:
			if _, dup := t.consts[s.Name]; dup {
				t.consts[s.Name] = nil
			} else {
				t.consts[s.Name] = s
			}
		}
	}
	return t
}

// run translates the translator's function.
func (t *translator) run() (*Verification, error) {
	v, err := t.translate()
	if err != nil {
		if u, ok := err.(*unsupported); ok {
			return nil, &Unsupported{Func: t.fn.Name, Reason: u.reason}
		}
		return nil, err
	}
	if why := t.refuseDoubled(); why != "" {
		return nil, &Unsupported{Func: t.fn.Name, Reason: why}
	}
	v.prog, v.info, v.fn = t.program, t.info, t.fn
	return v, nil
}

type unsupported struct{ reason string }

func (u *unsupported) Error() string { return u.reason }

func unsup(format string, args ...any) error {
	return &unsupported{reason: fmt.Sprintf(format, args...)}
}

var reserved = map[string]bool{
	"and": true, "or": true, "not": true, "ite": true, "true": true, "false": true,
	"distinct": true, "let": true, "assert": true, "check-sat": true, "xor": true,
	"bvadd": true, "bvsub": true, "bvmul": true, "bvneg": true, "forall": true, "exists": true,
}

func sym(name string) string {
	if reserved[name] || strings.HasPrefix(name, "bv") || strings.HasPrefix(name, "_") {
		return "v_" + name
	}
	return name
}

// fresh makes a symbol of the given base that nothing else in the script has.
func (t *translator) fresh(base string) string {
	for {
		t.names[base]++
		name := fmt.Sprintf("%s_%d", sym(base), t.names[base])
		if !t.used[name] {
			t.used[name] = true
			return name
		}
	}
}

// sortOf answers the sort of a type, and declares the datatype of every list
// in it.
func (t *translator) sortOf(ty types.Type) (s sort, reason string) {
	s, why := t.sorts.of(ty, nil)
	if why == "" {
		t.need(s)
	}
	return s, why
}

// need declares the datatypes a sort is built from, each once and after the
// ones it is built from. Types that contain one another, a tree and the list
// of trees it holds among them, are declared together.
func (t *translator) need(s sort) {
	d := declarer{t: t, index: map[string]int{}, ctors: map[string]string{}}
	d.visit(s, false)
}

// declarer finds, by Tarjan's algorithm, the datatypes that contain one
// another among those a sort is built from.
type declarer struct {
	t     *translator
	index map[string]int
	ctors map[string]string // the constructors of each datatype on stack
	stack []string
}

// visit declares what s is built from and s itself. held is set for a sort
// that is held in a datatype: a tuple that is the element of a list is a
// datatype of its own, one field per element. It answers the least index of a
// datatype still to be declared that s holds, or -1.
func (d *declarer) visit(s sort, held bool) int {
	switch {
	case isTimeSort(s):
		d.t.useTime()
	case s.isList():
		n := s.smt()
		return d.node(n, []sort{*s.elem}, func() string {
			return fmt.Sprintf("(nil_%s) (cons_%s (hd_%s %s) (tl_%s %s))", n, n, n, s.elem.smt(), n, n)
		})
	case s.isTuple():
		if !held {
			low := -1
			for _, e := range s.elems {
				low = lower(low, d.visit(e, false))
			}
			return low
		}
		n := s.smt()
		return d.node(n, s.elems, func() string {
			fields := make([]string, len(s.elems))
			for i, e := range s.elems {
				fields[i] = fmt.Sprintf("(f%d_%s %s)", i, n, e.smt())
			}
			return fmt.Sprintf("(mk_%s %s)", n, strings.Join(fields, " "))
		})
	case s.data != nil:
		var fields []sort
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				fields = append(fields, f.sort)
			}
		}
		return d.node(s.data.name, fields, func() string {
			ctors := make([]string, len(s.data.variants))
			for i, v := range s.data.variants {
				parts := []string{v.ctor}
				for _, f := range v.fields {
					parts = append(parts, fmt.Sprintf("(%s %s)", f.sel, f.sort.smt()))
				}
				ctors[i] = "(" + strings.Join(parts, " ") + ")"
			}
			return strings.Join(ctors, " ")
		})
	case s.isDict():
		d.t.usesStrings = true
		return d.visit(*s.dict, false)
	}
	return -1
}

// node visits the datatype name, whose fields are of the sorts given and whose
// constructors ctors writes.
func (d *declarer) node(name string, fields []sort, ctors func() string) int {
	if d.t.declared[name] {
		return -1
	}
	if i, ok := d.index[name]; ok {
		return i
	}
	i := len(d.index)
	d.index[name] = i
	at := len(d.stack)
	d.stack = append(d.stack, name)
	low := i
	for _, f := range fields {
		low = lower(low, d.visit(f, true))
	}
	d.ctors[name] = ctors()
	if low < i {
		return low
	}
	group := d.stack[at:]
	d.stack = d.stack[:at]
	sorts := make([]string, len(group))
	bodies := make([]string, len(group))
	for j, n := range group {
		d.t.declared[n] = true
		sorts[j] = fmt.Sprintf("(%s 0)", n)
		bodies[j] = "(" + d.ctors[n] + ")"
	}
	d.t.datatypes = append(d.t.datatypes, fmt.Sprintf("(declare-datatypes (%s) (%s))", strings.Join(sorts, " "), strings.Join(bodies, " ")))
	return -1
}

// lower is the less of two indexes of a declarer's, -1 being none.
func lower(a, b int) int {
	if a < 0 || b >= 0 && b < a {
		return b
	}
	return a
}

// held reads a term of a datatype's element as a value: a tuple is the fields
// of the term, one value each.
func held(s sort, term string) val {
	if !s.isTuple() {
		return val{term: term, sort: s}
	}
	out := val{sort: s, elems: make([]val, len(s.elems))}
	for i, e := range s.elems {
		out.elems[i] = held(e, fmt.Sprintf("(f%d_%s %s)", i, s.smt(), term))
	}
	return out
}

// holding is held's opposite: the term a datatype is given for a value, a tuple
// put together from its elements.
func holding(v val) string {
	if !v.sort.isTuple() {
		return v.term
	}
	parts := make([]string, len(v.elems))
	for i, e := range v.elems {
		parts[i] = holding(e)
	}
	return fmt.Sprintf("(mk_%s %s)", v.sort.smt(), strings.Join(parts, " "))
}

// List terms: the empty list, the tests of which constructor built a list, and
// what a cons holds.
func nilOf(s sort) string            { return "nil_" + s.smt() }
func isNil(s sort, l string) string  { return fmt.Sprintf("((_ is nil_%s) %s)", s.smt(), l) }
func isCons(s sort, l string) string { return fmt.Sprintf("((_ is cons_%s) %s)", s.smt(), l) }
func hd(s sort, l string) string     { return fmt.Sprintf("(hd_%s %s)", s.smt(), l) }
func tl(s sort, l string) string     { return fmt.Sprintf("(tl_%s %s)", s.smt(), l) }

// declare declares a constant of the sort, a constant per element for a tuple,
// under fresh symbols made from base.
func (t *translator) declare(base string, s sort) val {
	if s.isTuple() {
		out := val{sort: s, elems: make([]val, len(s.elems))}
		for i, e := range s.elems {
			out.elems[i] = t.declare(fmt.Sprintf("%s.%d", base, i), e)
		}
		return out
	}
	name := t.fresh(base)
	t.decls = append(t.decls, fmt.Sprintf("(declare-const %s %s)", name, s.smt()))
	return val{term: name, sort: s}
}

// define names a value under fresh symbols made from base, a symbol per element
// for a tuple.
func (t *translator) define(base string, v val) val {
	if v.sort.isTuple() {
		out := val{sort: v.sort, elems: make([]val, len(v.elems))}
		for i, e := range v.elems {
			out.elems[i] = t.define(fmt.Sprintf("%s.%d", base, i), e)
		}
		return out
	}
	name := t.fresh(base)
	isNil := v.isNil
	if !isAtom(isNil) {
		isNil = t.define(base+".nil", val{term: isNil, sort: boolSort}).term
	}
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s () %s %s)", name, v.sort.smt(), v.term))
	t.defRecs = append(t.defRecs, defRec{name: name, sort: v.sort.smt(), term: v.term})
	t.sizeText(name, v)
	if op, ok := t.listOps[v.term]; ok {
		// The name is the list, made as the term was (see nthFacts).
		t.listOps[name] = op
	}
	t.bindOrigin(name, v.term)
	return val{term: name, sort: v.sort, isNil: isNil, goErr: v.goErr, exists: v.exists}
}

// defineAs defines a value under the symbol given, or for a tuple under the
// symbol and the path to each element.
func (t *translator) defineAs(name string, v val) val {
	if v.sort.isTuple() {
		out := val{sort: v.sort, elems: make([]val, len(v.elems))}
		for i, e := range v.elems {
			out.elems[i] = t.defineAs(fmt.Sprintf("%s.%d", name, i), e)
		}
		return out
	}
	t.used[name] = true
	t.defs = append(t.defs, fmt.Sprintf("(define-fun %s () %s %s)", name, v.sort.smt(), v.term))
	t.defRecs = append(t.defRecs, defRec{name: name, sort: v.sort.smt(), term: v.term})
	t.sizeText(name, v)
	if op, ok := t.listOps[v.term]; ok {
		// The name is the list, made as the term was (see nthFacts).
		t.listOps[name] = op
	}
	t.bindOrigin(name, v.term)
	return val{term: name, sort: v.sort, goErr: v.goErr, exists: v.exists}
}

// ite chooses between two values of one sort, element by element for a tuple.
func ite(cond string, a, b val) val {
	if a.sort.isTuple() {
		out := val{sort: a.sort, elems: make([]val, len(a.elems))}
		for i := range a.elems {
			out.elems[i] = ite(cond, a.elems[i], b.elems[i])
		}
		return out
	}
	out := val{term: fmt.Sprintf("(ite %s %s %s)", cond, a.term, b.term), sort: a.sort}
	if a.isNil != "" && b.isNil != "" {
		out.isNil = iteTerm(cond, a.isNil, b.isNil)
	}
	return out
}

// eq says that two values of one sort are equal: for a tuple, that every
// element is.
func eq(a, b val) string {
	if a.sort.isTuple() {
		parts := make([]string, len(a.elems))
		for i := range a.elems {
			parts[i] = eq(a.elems[i], b.elems[i])
		}
		return and(parts...)
	}
	if a.sort.isFloat {
		// IEEE equality, as a program's ==: NaN is not equal to itself, and
		// -0.0 is equal to 0.0.
		return fmt.Sprintf("(fp.eq %s %s)", a.term, b.term)
	}
	return fmt.Sprintf("(= %s %s)", a.term, b.term)
}

// finishVerification writes what the translator met into v.
func (t *translator) finishVerification(v *Verification) {
	t.noteInductions(v)
	v.Calls, v.Group, v.dictKeys, v.ReadsGo, v.GoFuncs = t.calls, t.groupCalls, t.dictKeys, t.goReads, t.goFuncs
	v.Models, v.Newly, v.Unsaid = t.models, t.newly, t.unsaid
	v.Types, v.paramSorts, v.clauseOf = t.types, t.paramSorts, t.clauseOf
	if t.unicode {
		v.Unicode = unicodeVersion
	}
	v.Lemmas, v.direct = t.lemmasUsed, t.direct
	v.treeInduction, v.selfCalls = t.treeInduction, t.selfCalls
	v.unordered = t.unordered
	if t.proving != nil && t.provingOpen {
		v.Induction, v.Measure = t.proving.Qualified, t.measureName
	}
	v.bytesArgs, v.bytesLoose = t.bytesArgs, t.bytesLoose
	v.byteRoots, v.byteLoopRead = t.byteRoots, t.byteLoopRead
	v.regexpSamples = t.regexpSamples
	v.readsJSON, v.jsonSamples = t.json != nil, t.jsonSamples
	if set := t.jsonLemmas(); set != nil {
		v.jsonSide = set.proofs
	}
}

func (t *translator) translate() (*Verification, error) {
	fn := t.fn
	if t.clauseOf != nil {
		return t.translateClauses()
	}
	if fn.Effect {
		return nil, unsup("it has side effects, so it is not a pure function")
	}
	if len(fn.TypeParams) > 0 {
		return nil, unsup("it is generic, and a proof is about one type at a time")
	}
	ft, ok := t.info.FuncTypes[fn.Name]
	if !ok {
		return nil, unsup("its type is unknown")
	}
	var ret sort
	if t.property {
		// A property returns nothing: what is proved are its assertions.
		if why := propertyRefusal(fn); why != "" {
			return nil, unsup("%s", why)
		}
	} else {
		var why string
		ret, why = t.sortOf(ft.Return)
		if why != "" && !t.requiresOnly {
			return nil, unsup("its result: %s", why)
		}
	}
	t.retSort = ret

	v := &Verification{Func: fn.Name}
	defer t.finishVerification(v)
	env := scope{}
	for i, p := range fn.Params {
		if fty, ok := types.Unwrap(ft.Params[i]).(types.FuncType); ok {
			if t.property {
				return nil, unsup("parameter %s: whisker test cannot generate a function", p.Name)
			}
			fv, err := t.declareFn(p.Name, fty)
			if err != nil {
				return nil, err
			}
			env[p.Name] = val{fn: fv}
			t.params = append(t.params, val{})
			continue
		}
		s, why := t.sortOf(ft.Params[i])
		if why != "" {
			return nil, unsup("parameter %s: %s", p.Name, why)
		}
		if s.hasGoStruct() {
			// What a caller passes may be a nil pointer from Go, which the
			// datatype of a Go struct does not hold: Go would panic where the
			// model reads a struct of zeros.
			return nil, unsup("parameter %s: a value of a Go struct from a caller may be a nil pointer from Go, which is not read", p.Name)
		}
		// A parameter is given a symbol nothing else has, the returned
		// value's `result` included; its own name stays in Param.Name.
		name := sym(p.Name)
		if t.used[name] {
			name = t.fresh(p.Name)
		}
		pv := t.param(p.Name, name, s, nil, &v.Params)
		pv.param = p.Name
		env[p.Name] = pv
		t.params = append(t.params, pv)
	}

	if err := t.sayInputs(); err != nil {
		return nil, err
	}

	// The clauses are read first, in the scope of the parameters alone.
	// A division in a clause is as much a failure at run time as one in the
	// body, so it is an obligation too. A requires clause is evaluated before
	// the ones after it, so only the ones before it may be assumed for it.
	var requires []val
	for i, e := range fn.Requires {
		t.assume = i
		r, err := t.expr(e, env, &boolSort)
		if err != nil {
			return nil, err
		}
		requires = append(requires, r)
	}
	t.assume = -1
	if t.requiresOnly {
		terms := make([]string, len(requires))
		for i, r := range requires {
			terms[i] = r.term
		}
		t.requiresObligation(v, terms)
		return v, nil
	}

	if t.property {
		v.requiresReached = len(t.reached)
		t.inBody = true
		err := t.propBlock(fn.Body, env)
		t.inBody = false
		if err != nil {
			return nil, err
		}
		v.property = true
		t.obligations(v, nil)
		v.branches, v.branchScript = t.branches, t.branchScripts(nil)
		return v, nil
	}

	v.requiresReached = len(t.reached)
	t.inBody = true
	body, err := t.block(fn.Body, env, nil)
	t.inBody = false
	if err != nil {
		return nil, err
	}
	if sortsDiffer(body.sort, ret) {
		return nil, unsup("its result is of another type than the one it declares")
	}
	result := t.forgetOrigin(t.defineAs("result", body))

	envR := env.with(resultKey, result)
	type clause struct {
		desc string
		term string
	}
	var ensures []clause
	for _, e := range fn.Ensures {
		r, err := t.expr(e, envR, &boolSort)
		if err != nil {
			return nil, err
		}
		ensures = append(ensures, clause{"ensures " + ast.ExprString(e), r.term})
	}

	reqTerms := make([]string, len(requires))
	for i, r := range requires {
		reqTerms[i] = r.term
	}
	for _, c := range ensures {
		goal := fmt.Sprintf("(not %s)", c.term)
		head := t.head(fn.Name, c.desc, reqTerms, t.reached)
		v.Obligations = append(v.Obligations, Obligation{
			Kind: "ensures", Description: c.desc,
			Script: finish(head, goal), head: head, goal: goal,
			traces: t.goTraces, rests: t.rests(goal),
		})
	}
	t.obligations(v, reqTerms)
	v.branches, v.branchScript = t.branches, t.branchScripts(reqTerms)
	return v, nil
}

// requiresObligation writes the one obligation of a translation of the
// requires clauses alone, terms: what meets them all is what satisfies it.
func (t *translator) requiresObligation(v *Verification, terms []string) {
	t.reqTerms = terms
	head := t.head(t.fn.Name, "requires", terms, t.reached)
	v.Obligations = []Obligation{{Kind: "requires", Description: "requires", Script: finish(head, "true"), head: head, goal: "true"}}
}

// obligations writes the obligations met while the function was read, after
// its requires clauses reqTerms.
func (t *translator) obligations(v *Verification, reqTerms []string) {
	for i, p := range t.pendings {
		head := t.head(t.fn.Name, p.desc, assumed(reqTerms, p.assume), t.reached[:p.reached])
		var traces []goTrace
		for _, tr := range t.goTraces {
			if tr.after <= i {
				traces = append(traces, tr)
			}
		}
		v.Obligations = append(v.Obligations, Obligation{
			Kind: p.kind, Description: p.desc,
			Script: finish(head, p.goal), head: head, goal: p.goal,
			traces: traces, rests: t.rests(p.goal), rec: p.rec, ind: p.ind, brief: p.repeat != nil && p.repeat.unbounded(head, t.defs, t.strBounds, v.Params),
		})
		if p.kind == assertKind {
			v.assertions++
			// An assertion met on every path, after nothing that could
			// stop a run, is reached without asking.
			if p.path == "true" && p.reached == 0 {
				v.reach = append(v.reach, "")
			} else {
				v.reach = append(v.reach, finish(head, p.path))
			}
		}
	}
}

// param declares a parameter, or an element of a tuple parameter at path, as
// the symbol name, and records how a counterexample reads it.
func (t *translator) param(progName, name string, s sort, path []int, params *[]Param) val {
	if s.isTuple() {
		out := val{sort: s, elems: make([]val, len(s.elems))}
		for i, e := range s.elems {
			out.elems[i] = t.param(progName, fmt.Sprintf("%s.%d", name, i), e, append(slices.Clone(path), i), params)
		}
		return out
	}
	t.used[name] = true
	t.decls = append(t.decls, fmt.Sprintf("(declare-const %s %s)", name, s.smt()))
	p := readAs(s)
	p.Name, p.Sym, p.Path = progName, name, path
	*params = append(*params, p)
	t.paramSorts = append(t.paramSorts, s)
	return val{term: name, sort: s}
}

// readAs says how a counterexample reads a value of the sort.
func readAs(s sort) Param { return paramReader{}.as(s) }

// paramReader reads each datatype once: a type that names another more than
// once, and so on down a chain, shares one DataParam per type instead of
// building it again at every field.
type paramReader map[*dataSort]*DataParam

func (r paramReader) as(s sort) Param {
	p := Param{Sort: s.smt(), Bits: s.bits, Signed: s.signed, Float: s.isFloat, Rune: s.isRune}
	if s.isBool || s.isStr {
		p.Bits = 0
	}
	if s.isList() {
		el := r.as(*s.elem)
		p.Elem = &el
	}
	if s.isTuple() {
		for _, e := range s.elems {
			p.Fields = append(p.Fields, r.as(e))
		}
	}
	if s.data != nil {
		p.Bits, p.Data = 0, r.data(s)
	}
	if s.isDict() {
		p.Bits, p.Dict = 0, r.dict(s)
	}
	return p
}

// head writes an obligation up to its goal: the declarations and definitions,
// the function's requires clauses, what its callees promise as assumptions, and
// what has to be true for a run to reach the point: the divisors met before it
// are not zero, and, with callees expanded, what they require and ensure.
func (t *translator) head(fn, desc string, requires, reached []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "; %s: %s\n", fn, desc)
	if t.hasStrings() {
		// A string is a sequence of bytes: with the 8-bit alphabet each
		// character the solver has is one (see strings.go). It is set before
		// anything else.
		b.WriteString("(set-option :encoding ascii)\n")
	}
	switch {
	case len(t.datatypes) > 0 || t.hasStrings() || t.usesFloat || strings.Contains(strings.Join(t.decls, "\n"), "FloatingPoint") || len(t.goLoops) > 0:
		// Bit vectors with datatypes, strings or floats are in no logic
		// narrower than ALL, and a Go loop is said with quantifiers (see
		// goFor), which no QF_ logic has.
		b.WriteString("(set-logic ALL)\n")
	case len(t.applied) > 0 || t.ufs:
		// A callee, or a parameter that is a function, is an uninterpreted
		// function of its arguments.
		b.WriteString("(set-logic QF_UFBV)\n")
	default:
		b.WriteString("(set-logic QF_BV)\n")
	}
	// This declares what the lemmas are of, so it comes first.
	appendLemmas := t.appendLemmas()
	for _, d := range t.datatypes {
		b.WriteString(d + "\n")
	}
	jsonSet := t.jsonLemmas()
	if jsonSet != nil && len(jsonSet.lines) == 0 {
		jsonSet = nil
	}
	for _, d := range t.funs {
		if jsonSet != nil {
			if o, ok := jsonSet.jsonOpaque(d); ok {
				b.WriteString(o)
				continue
			}
		}
		if t.stringLemmas {
			d = opaqueStrings(d)
		}
		b.WriteString(t.opaqueAppend(d) + "\n")
	}
	if jsonSet != nil {
		// The lemmas of encoding/json (see jsonlemma.go).
		b.WriteString(jsonStop + lemmaMark + "\n")
		for _, l := range jsonSet.lines {
			b.WriteString(l + "\n")
		}
	}
	for _, d := range t.decls {
		b.WriteString(d + "\n")
	}
	for _, d := range t.defs {
		b.WriteString(d + "\n")
	}
	for _, r := range requires {
		fmt.Fprintf(&b, "(assert %s)\n", r)
	}
	for _, a := range t.assumptions {
		// Those of a string are left out only of what was not read before:
		// a model that was compared with them is compared with them.
		if t.lenBounds[a] || t.newly && t.strBounds[a] {
			fmt.Fprintf(&b, "(assert %s)%s\n", a, boundMark)
			continue
		}
		if t.loopForalls[a] {
			fmt.Fprintf(&b, "(assert %s)%s\n", a, loopMark)
			continue
		}
		fmt.Fprintf(&b, "(assert %s)\n", a)
	}
	for _, l := range append(slices.Clone(t.lemmas), appendLemmas...) {
		fmt.Fprintf(&b, "(assert %s)%s\n", l, lemmaMark)
	}
	for _, l := range t.instances {
		if t.lenFacts[l] && !t.stringLenAsked {
			continue
		}
		fmt.Fprintf(&b, "(assert %s)%s\n", l, instanceMark)
	}
	if t.declared["byte_at"] {
		for _, a := range t.byteFilters {
			fmt.Fprintf(&b, "(assert %s)\n", a)
		}
	}
	for _, a := range t.runeFilters {
		// Stated only where the script reads an element at an index.
		if t.declared["nth_"+a.sort.smt()] {
			fmt.Fprintf(&b, "(assert %s)\n", a.lemma)
		}
	}
	for _, a := range t.regexpMapInstances() {
		fmt.Fprintf(&b, "(assert %s)%s\n", a, instanceMark)
	}
	for _, a := range reached {
		fmt.Fprintf(&b, "(assert %s)\n", a)
	}
	return b.String()
}

// runeFilter is the lemma of a filter of the runes of a string, of the list
// sort (see listBuiltin).
type runeFilter struct {
	sort  sort
	lemma string
}

// finish puts the goal whose satisfiability would break the obligation at the
// end of its head.
func finish(head, goal string) string {
	return head + fmt.Sprintf("(assert %s)\n(check-sat)\n", goal)
}

func and(terms ...string) string {
	var kept []string
	for _, x := range terms {
		if x != "true" {
			kept = append(kept, x)
		}
	}
	switch len(kept) {
	case 0:
		return "true"
	case 1:
		return kept[0]
	}
	return "(and " + strings.Join(kept, " ") + ")"
}

// block translates a run of statements to the value it returns, as one term.
// An `if` becomes an `ite` over its two branches, so that every path is one
// expression.
//
// A statement list that runs out falls through to tail, the value of whatever
// comes after it; with no tail, running out is an error. A path ends in its
// return, so an `if` that returns is the last statement of its block and
// nothing follows it.
func (t *translator) block(stmts []ast.Stmt, env scope, tail *val) (val, error) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.ReturnStmt:
			if s.Value == nil {
				return val{}, unsup("a bare return, in a function that must return a value")
			}
			return t.expr(s.Value, env, &t.retSort)
		case *ast.VarStmt, *ast.DestructStmt:
			var err error
			if env, err = t.bind(stmt, env); err != nil {
				return val{}, err
			}
		case *ast.IfStmt:
			cond, err := t.expr(s.Condition, env, &boolSort)
			if err != nil {
				return val{}, err
			}
			saved := t.pc
			notCond := fmt.Sprintf("(not %s)", cond.term)
			if !ast.ContainsReturn(s.Body) && !ast.ContainsReturn(s.ElseBody) {
				// Nothing in it can change what is returned. What it divides by
				// still has to be nonzero, so its statements are read, and the
				// value thrown away.
				none := val{term: "true", sort: boolSort}
				for _, br := range []struct {
					pc   string
					body []ast.Stmt
					then bool
				}{{and(saved, cond.term), s.Body, true}, {and(saved, notCond), s.ElseBody, false}} {
					t.pc = br.pc
					leave := t.noteIf(s, br.then)
					_, berr := t.block(br.body, env, &none)
					leave()
					t.pc = saved
					if berr != nil {
						return val{}, berr
					}
				}
				continue
			}
			// An `if` with a return in it ends its path: a return is the last
			// statement of whatever block it is in, so nothing follows the `if`
			// and each branch that runs out falls through to the tail.
			branch := func(pc string, body []ast.Stmt, isThen bool) (val, error) {
				t.pc = pc
				defer func() { t.pc = saved }()
				defer t.noteIf(s, isThen)()
				return t.block(body, env, tail)
			}
			then, err := branch(and(saved, cond.term), s.Body, true)
			if err != nil {
				return val{}, err
			}
			other, err := branch(and(saved, notCond), s.ElseBody, false)
			if err != nil {
				return val{}, err
			}
			if sortsDiffer(then.sort, other.sort) {
				return val{}, unsup("the branches of an if give values of different types")
			}
			return t.choose(cond.term, then, other), nil
		case *ast.ExprStmt:
			// Nothing here can have an effect, but what it divides by still
			// has to be nonzero.
			if _, err := t.expr(s.Expr, env, nil); err != nil {
				return val{}, err
			}
		default:
			return val{}, unsup("it has a statement (%T) that is not supported", stmt)
		}
	}
	if tail != nil {
		return *tail, nil
	}
	return val{}, unsup("a path through it ends without returning a value")
}

// bind translates a binding statement, a name or a tuple pattern given a value,
// and answers the scope that has what it bound.
func (t *translator) bind(stmt ast.Stmt, env scope) (scope, error) {
	switch s := stmt.(type) {
	case *ast.VarStmt:
		if s.Name != "_" {
			// A function bound to a local is kept as it is, to be applied.
			fv, ok, err := t.fnValue(s.Value, env)
			if err != nil {
				return nil, err
			}
			if ok {
				return env.with(s.Name, val{fn: fv}), nil
			}
		}
		// The type written on the binding is what a value that does not say
		// all of its own type stands for (`o Option[Int] := None`).
		var hint *sort
		if ty, ok := t.info.BindingTypes[s]; ok {
			if hs, why := t.sortOf(ty); why == "" {
				hint = &hs
			}
		}
		v, err := t.expr(s.Value, env, hint)
		if err != nil {
			return nil, err
		}
		if s.Name == "_" {
			// A discarded value binds nothing and cannot change what a
			// pure function returns; it was read for what it divides by.
			return env, nil
		}
		d := t.define(s.Name, v)
		// A local that stands for a shorter list is still a shorter list.
		d.suffixOf = v.suffixOf
		if ty, ok := t.info.BindingTypes[s]; ok && !types.IsHeldError(ty) {
			// A name written String holds a Go error's message as text,
			// with no Go error behind it.
			d = withoutGoErr(d)
		}
		return env.with(s.Name, d), nil
	case *ast.DestructStmt:
		v, err := t.expr(s.Value, env, nil)
		if err != nil {
			return nil, err
		}
		_, binds, err := t.pattern(s.Pattern, v, env)
		if err != nil {
			return nil, err
		}
		for i, b := range binds {
			d := t.define(b.name, b.v)
			d.suffixOf = b.v.suffixOf
			binds[i].v = d
		}
		return env.withAll(binds), nil
	}
	return env, nil
}

// valueBlock translates the statements of a block that gives a value: its last
// statement is an expression, which is the value. What comes before it is read
// as in a function's body, for the names it binds and for what it divides by.
func (t *translator) valueBlock(stmts []ast.Stmt, env scope, hint *sort) (val, error) {
	none := val{term: "true", sort: boolSort}
	for i, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.VarStmt, *ast.DestructStmt:
			var err error
			if env, err = t.bind(stmt, env); err != nil {
				return val{}, err
			}
		case *ast.ExprStmt:
			if i == len(stmts)-1 {
				return t.expr(s.Expr, env, hint)
			}
			if _, err := t.expr(s.Expr, env, nil); err != nil {
				return val{}, err
			}
		case *ast.IfStmt:
			if ast.ContainsReturn(s.Body) || ast.ContainsReturn(s.ElseBody) {
				return val{}, unsup("a block that gives a value has a return in it")
			}
			if _, err := t.block([]ast.Stmt{s}, env, &none); err != nil {
				return val{}, err
			}
		default:
			return val{}, unsup("it has a statement (%T) that is not supported", stmt)
		}
	}
	return val{}, unsup("a block that gives a value does not end in one")
}

// ifValue translates an `if` used as a value to an ite over its two branches.
// Each branch is reached under its own side of the condition, so a division in
// it is something to prove only where that branch runs.
func (t *translator) ifValue(e *ast.IfStmt, env scope, hint *sort) (val, error) {
	if len(e.ElseBody) == 0 {
		return val{}, unsup("an if without else has no value")
	}
	if ast.ContainsReturn(e.Body) || ast.ContainsReturn(e.ElseBody) {
		return val{}, unsup("an if that gives a value has a return in it")
	}
	cond, err := t.expr(e.Condition, env, &boolSort)
	if err != nil {
		return val{}, err
	}
	saved := t.pc
	defer func() { t.pc = saved }()
	t.pc = and(saved, cond.term)
	leave := t.noteIf(e, true)
	then, err := t.valueBlock(e.Body, env, hint)
	leave()
	if err != nil {
		return val{}, err
	}
	t.pc = and(saved, fmt.Sprintf("(not %s)", cond.term))
	leave = t.noteIf(e, false)
	other, err := t.valueBlock(e.ElseBody, env, hint)
	leave()
	if err != nil {
		return val{}, err
	}
	if !then.sort.equal(other.sort) {
		return val{}, unsup("the branches of an if give values of different types")
	}
	return t.choose(cond.term, then, other), nil
}

// isLiteral reports whether e is an integer literal, possibly negated, whose
// type is whatever its neighbour's is.
func isLiteral(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.IntLit, *ast.UIntLit:
		return true
	case *ast.UnaryExpr:
		_, ok := e.Right.(*ast.IntLit)
		return ok && e.Op == token.MINUS
	}
	return false
}

// takesItsSort reports whether e has no sort of its own and takes the one of
// what it stands beside: an integer literal, or an empty list.
func takesItsSort(e ast.Expr) bool {
	if l, ok := e.(*ast.ListLit); ok {
		return len(l.Items) == 0
	}
	return isLiteral(e)
}

// fpLit writes a Float as its exact bit pattern, which is what the program's
// constant is.
func fpLit(f float64) string {
	b := math.Float64bits(f)
	return fmt.Sprintf("(fp #b%d #b%011b #b%052b)", b>>63, b>>52&0x7ff, b&(1<<52-1))
}

// nonZeroFloat reports whether a divisor is a Float literal other than zero,
// negated or not, by which a division cannot stop.
func nonZeroFloat(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.MINUS {
		e = u.Right
	}
	lit, ok := e.(*ast.FloatLit)
	return ok && lit.Value != 0
}

// floatBinary translates the operators of Float: round to nearest even, as Go
// does, and nothing to prove of the result, since a float that overflows becomes
// an infinity, never a failure. Whether a divisor can be zero, on which a run
// stops, is asked where it is called.
func floatBinary(e *ast.BinaryExpr, l, r val) (val, error) {
	cmp := map[token.TokenType]string{
		token.LT: "fp.lt", token.GT: "fp.gt", token.LTE: "fp.leq", token.GTE: "fp.geq",
	}
	if op, ok := cmp[e.Op]; ok {
		return val{term: fmt.Sprintf("(%s %s %s)", op, l.term, r.term), sort: boolSort}, nil
	}
	arith := map[token.TokenType]string{
		token.PLUS: "fp.add", token.MINUS: "fp.sub", token.STAR: "fp.mul", token.SLASH: "fp.div",
	}
	if op, ok := arith[e.Op]; ok {
		return val{term: fmt.Sprintf("(%s RNE %s %s)", op, l.term, r.term), sort: l.sort}, nil
	}
	return val{}, unsup("the operator in %s is not supported on a Float", ast.ExprString(e))
}

func bvLit(v int64, s sort) string {
	u := uint64(v)
	if s.bits < 64 {
		u &= uint64(1)<<s.bits - 1
	}
	return fmt.Sprintf("(_ bv%d %d)", u, s.bits)
}

func (t *translator) litSort(e ast.Expr, hint *sort) sort {
	if hint != nil && !hint.isBool && !hint.isStr && !hint.isFloat && !hint.isRune && hint.scalar() {
		return *hint
	}
	if ty, ok := t.info.ExprTypes[e]; ok {
		if s, why := sortOf(ty); why == "" && !s.isBool && !s.isStr && !s.isFloat && s.scalar() {
			return s
		}
	}
	return sort{bits: 64, signed: true}
}

// ownLitSort is litSort for a literal that is translated. In a run an integer
// literal is an Int and one with u a UInt, whatever stands beside it, and the
// two are never mixed. The checker refuses the mixture where it knows the
// types, so one that gets here is of a type it does not know (the result of
// unwrapOr with a literal default, for one), and a run stops on it. A narrower
// sort is of a value of Go's, whose width does not tell the kind (a uint of 32
// bits is a UInt, a uint32 an Int), so it is left as it is.
func (t *translator) ownLitSort(e ast.Expr, hint *sort, unsigned bool) (sort, error) {
	s := t.litSort(e, hint)
	if otherKind(s, unsigned) && !t.printed {
		is, wanted := "an Int", "a UInt"
		if unsigned {
			is, wanted = "a UInt", "an Int"
		}
		return sort{}, unsup("the literal %s is %s in a run, and %s is wanted where it stands: the checker does not know the type there, and a run does not turn one into the other", ast.ExprString(e), is, wanted)
	}
	return s, nil
}

// expr translates an expression. hint is the sort a literal takes when it
// stands by itself, as an untyped constant does beside a typed value. A value
// of a struct with clauses that was not made here meets them (see read).
func (t *translator) expr(e ast.Expr, env scope, hint *sort) (val, error) {
	v, err := t.exprTerm(e, env, hint)
	if err != nil {
		return val{}, err
	}
	if err := t.read(v); err != nil {
		return val{}, err
	}
	return v, nil
}

// exprTerm is expr without what reading the value says.
func (t *translator) exprTerm(e ast.Expr, env scope, hint *sort) (val, error) {
	if t.property && constantFloat(e) {
		return val{}, unsup("%s is constant Float arithmetic, which a run may work out otherwise than the solver does", ast.ExprString(e))
	}
	switch e := e.(type) {
	case *ast.IntLit:
		s, err := t.ownLitSort(e, hint, false)
		if err != nil {
			return val{}, err
		}
		return val{term: bvLit(e.Value, s), sort: s}, nil
	case *ast.UIntLit:
		s, err := t.ownLitSort(e, hint, true)
		if err != nil {
			return val{}, err
		}
		return val{term: bvLit(int64(e.Value), s), sort: s}, nil
	case *ast.RuneLit:
		return val{term: bvLit(int64(e.Value), runeSort), sort: runeSort}, nil
	case *ast.BoolLit:
		return val{term: fmt.Sprintf("%t", e.Value), sort: boolSort}, nil
	case *ast.ResultExpr:
		v, ok := env[resultKey]
		if !ok {
			return val{}, unsup("the returned value is used where there is none")
		}
		return v, nil
	case *ast.Ident:
		v, ok := env[e.Name]
		if ok && v.fn != nil {
			return val{}, unsup("the function %s is used other than where it is applied: %s", e.Name, onlyApplied)
		}
		if !ok {
			if t.info.FuncRefs[e] || t.info.CtorRefs[e] && t.info.ClauseTypes[e.Name] {
				return val{}, unsup("the function %s is used other than where it is applied: %s", e.Name, onlyApplied)
			}
			if cv, found, err := t.ident(e, hint); found || err != nil {
				return cv, err
			}
			return t.constant(e.Name)
		}
		return v, nil
	case *ast.UnaryExpr:
		if e.Op == token.MINUS {
			if lit, ok := e.Right.(*ast.IntLit); ok {
				s, err := t.ownLitSort(e, hint, false)
				if err != nil {
					return val{}, err
				}
				return val{term: bvLit(-lit.Value, s), sort: s}, nil
			}
			r, err := t.expr(e.Right, env, hint)
			if err != nil {
				return val{}, err
			}
			if r.sort.isBool || !r.sort.scalar() {
				return val{}, unsup("only a number can be negated with -")
			}
			if r.sort.isFloat {
				return val{term: fmt.Sprintf("(fp.neg %s)", r.term), sort: r.sort}, nil
			}
			t.noOverflow(e, fmt.Sprintf("(bvnego %s)", r.term))
			return val{term: fmt.Sprintf("(bvneg %s)", r.term), sort: r.sort}, nil
		}
		r, err := t.expr(e.Right, env, &boolSort)
		if err != nil {
			return val{}, err
		}
		if !r.sort.scalar() {
			return val{}, unsup("only a bool can be negated with !")
		}
		return val{term: fmt.Sprintf("(not %s)", r.term), sort: boolSort}, nil
	case *ast.BinaryExpr:
		if t.info.GoErrorIs[e] {
			return t.errorIs(e, env)
		}
		return t.binary(e, env, hint)
	case *ast.CallExpr:
		return t.call(e, e, env, hint)
	case *ast.PipeExpr:
		return t.pipe(e, env, hint)
	case *ast.MatchExpr:
		return t.match(e, env, hint)
	case *ast.UnitLit:
		if !t.hasModels() {
			return val{}, notSupported(e)
		}
		s, why := t.sortOf(types.UnitType{})
		if why != "" {
			return val{}, unsup("%s", why)
		}
		return val{term: "unit_value", sort: s}, nil
	case *ast.TupleLit:
		var hs []sort
		if hint != nil && hint.isTuple() && len(hint.elems) == len(e.Elems) {
			hs = hint.elems
		}
		out := val{sort: sort{elems: make([]sort, len(e.Elems))}, elems: make([]val, len(e.Elems))}
		for i, el := range e.Elems {
			var h *sort
			if hs != nil {
				h = &hs[i]
			}
			v, err := t.expr(el, env, h)
			if err != nil {
				return val{}, err
			}
			out.elems[i] = v
			out.sort.elems[i] = v.sort
		}
		return out, nil
	case *ast.ListLit:
		return t.list(e, env, hint)
	case *ast.MemberExpr:
		return t.member(e, env)
	case *ast.UpdateExpr:
		return t.update(e, env, hint)
	case *ast.FloatLit:
		t.usesFloat = true
		return val{term: fpLit(e.Value), sort: sort{isFloat: true}}, nil
	case *ast.StringLit:
		t.usesStrings = true
		return val{term: stringLit(e.Value), sort: stringSort}, nil
	case *ast.MapLit:
		return t.dictLit(e, env, hint)
	case *ast.LambdaExpr:
		return val{}, unsup("it uses a lambda (%s) other than where it is applied: %s", "fn", onlyApplied)
	case *ast.IfStmt:
		return t.ifValue(e, env, hint)
	case *ast.BlockExpr:
		return t.valueBlock(e.Stmts, env, hint)
	case *ast.IndexExpr:
		return t.index(e, env)
	}
	return val{}, notSupported(e)
}

// constant translates a top-level binding the name stands for, as a definition
// with no parameters. Only a constant expression is: literals, and arithmetic,
// comparison and boolean operators over other such bindings. A binding whose
// value calls a function, or whose computation can overflow or divide by zero
// (it would end the program before it started), is not read, and the name is
// reported as not supported.
func (t *translator) constant(name string) (val, error) {
	if v, done := t.constVals[name]; done {
		if v == nil {
			return val{}, t.notConstant(name)
		}
		return *v, nil
	}
	decl := t.consts[name]
	if decl == nil || decl.Name == "_" || t.reading[name] {
		return val{}, t.notConstant(name)
	}
	t.reading[name] = true
	defer func() { t.reading[name] = false }()

	// The value is read apart from the function being translated: on no path,
	// in no clause, and it must add no obligation and no fact.
	pc, assume, inContract := t.pc, t.assume, t.inContract
	pendings, reached := len(t.pendings), len(t.reached)
	t.pc, t.assume, t.inContract = "true", -1, false
	v, err := t.expr(decl.Value, scope{}, nil)
	t.pc, t.assume, t.inContract = pc, assume, inContract
	// The obligations the arithmetic added, and the facts it assumed, are
	// dropped once the value is known to be computed without a failure.
	_, clean := t.constValue(decl.Value)
	clean = clean && err == nil
	t.pendings, t.reached = t.pendings[:pendings], t.reached[:reached]
	if !clean {
		t.constVals[name] = nil
		var u *unsupported
		if err != nil && !errors.As(err, &u) {
			return val{}, err
		}
		return val{}, t.notConstant(name)
	}
	d := t.define(name, v)
	t.constVals[name] = &d
	return d, nil
}

func (t *translator) notConstant(name string) error {
	return unsup("the name %s is not a parameter or a local (a top-level binding is read only when it is a constant: a literal, or arithmetic over other such bindings, with no call and no overflow)", name)
}

// constValue computes a constant expression the way a run does and reports
// whether it got a value: a number is checked against the range of its type at
// every operation, so a computation that would overflow or divide by zero is
// not a value (the program would end before it started). It is what lets the
// obligations the translation made for the arithmetic be dropped: they cannot
// fail. The value is a *big.Int, a bool or a string.
func (t *translator) constValue(e ast.Expr) (any, bool) {
	inRange := func(n *big.Int) bool {
		s := t.litSort(e, nil)
		if s.signed {
			lim := new(big.Int).Lsh(big.NewInt(1), uint(s.bits-1))
			return n.Cmp(new(big.Int).Neg(lim)) >= 0 && n.Cmp(lim) < 0
		}
		return n.Sign() >= 0 && n.Cmp(new(big.Int).Lsh(big.NewInt(1), uint(s.bits))) < 0
	}
	switch e := e.(type) {
	case *ast.IntLit:
		return big.NewInt(e.Value), true
	case *ast.UIntLit:
		return new(big.Int).SetUint64(e.Value), true
	case *ast.BoolLit:
		return e.Value, true
	case *ast.StringLit:
		return e.Value, true
	case *ast.Ident:
		decl := t.consts[e.Name]
		if decl == nil || t.reading[e.Name] {
			return nil, false
		}
		t.reading[e.Name] = true
		defer func() { t.reading[e.Name] = false }()
		return t.constValue(decl.Value)
	case *ast.UnaryExpr:
		x, ok := t.constValue(e.Right)
		if !ok {
			return nil, false
		}
		switch x := x.(type) {
		case bool:
			return !x, e.Op == token.NOT
		case *big.Int:
			n := new(big.Int).Neg(x)
			return n, e.Op == token.MINUS && inRange(n)
		}
	case *ast.BinaryExpr:
		l, ok := t.constValue(e.Left)
		if !ok {
			return nil, false
		}
		r, ok := t.constValue(e.Right)
		if !ok {
			return nil, false
		}
		if lb, ok := l.(bool); ok {
			rb, ok := r.(bool)
			switch {
			case !ok:
			case e.Op == token.AND:
				return lb && rb, true
			case e.Op == token.OR:
				return lb || rb, true
			case e.Op == token.EQ:
				return lb == rb, true
			case e.Op == token.NEQ:
				return lb != rb, true
			}
			return nil, false
		}
		if ls, ok := l.(string); ok {
			rs, ok := r.(string)
			switch {
			case !ok:
			case e.Op == token.PLUS:
				return ls + rs, true
			case e.Op == token.EQ:
				return ls == rs, true
			case e.Op == token.NEQ:
				return ls != rs, true
			}
			return nil, false
		}
		x, ok1 := l.(*big.Int)
		y, ok2 := r.(*big.Int)
		if !ok1 || !ok2 {
			return nil, false
		}
		c := x.Cmp(y)
		var n *big.Int
		switch e.Op {
		case token.EQ:
			return c == 0, true
		case token.NEQ:
			return c != 0, true
		case token.LT:
			return c < 0, true
		case token.LTE:
			return c <= 0, true
		case token.GT:
			return c > 0, true
		case token.GTE:
			return c >= 0, true
		case token.PLUS:
			n = new(big.Int).Add(x, y)
		case token.MINUS:
			n = new(big.Int).Sub(x, y)
		case token.STAR:
			n = new(big.Int).Mul(x, y)
		case token.SLASH, token.PERCENT:
			if y.Sign() == 0 {
				return nil, false
			}
			if e.Op == token.SLASH {
				n = new(big.Int).Quo(x, y)
			} else {
				n = new(big.Int).Rem(x, y)
			}
		default:
			return nil, false
		}
		return n, inRange(n)
	}
	return nil, false
}

// notSupported says that an expression is not translated, writing it out when
// it can be and naming the construct that cannot be written out when it cannot:
// ast.ExprString shows such a construct as `…`, which tells the reader nothing.
func notSupported(e ast.Expr) error {
	kind, unwritten := unwrittenKind(e)
	if !unwritten {
		return unsup("the expression %s is not supported", ast.ExprString(e))
	}
	return unsup("the expression (%s) is not supported", kind)
}

// unwrittenKind finds the first construct in e, outermost first, that
// ast.ExprString cannot write out, and names it in the spec's words for it (see
// docs/spec.md). The second result is false when every construct in e is
// written out, so a string literal that happens to contain `…` is not one.
func unwrittenKind(e ast.Expr) (string, bool) {
	for n := range ast.Preorder(e) {
		x, ok := n.(ast.Expr)
		if !ok || ast.ExprString(x) != "…" {
			continue
		}
		switch x.(type) {
		case *ast.UpdateExpr:
			return "a record update", true
		case *ast.TryExpr:
			return "a try (?)", true
		case *ast.MemberExpr:
			return "a member access", true
		case *ast.IndexExpr:
			return "an index", true
		case *ast.PipeExpr:
			return "a pipe expression", true
		case *ast.LambdaExpr:
			return "a function literal", true
		case *ast.MapLit:
			return "a dict", true
		case *ast.MatchExpr:
			return "a match", true
		case *ast.IfStmt:
			return "an if", true
		case *ast.BlockExpr:
			return "a block", true
		}
		return "an expression of a kind it does not translate", true
	}
	return "", false
}

// list builds a list literal from its constructors. Its sort is the checker's,
// or for an empty list, whose elements the checker leaves unknown, the one it
// stands beside.
func (t *translator) list(e *ast.ListLit, env scope, hint *sort) (val, error) {
	s, why := t.sortOf(t.info.ExprTypes[e])
	if why != "" || !s.isList() {
		if hint == nil || !hint.isList() {
			return val{}, unsup("the type of the list %s is not known", ast.ExprString(e))
		}
		s = *hint
		t.need(s)
	}
	items := make([]val, len(e.Items))
	for i, it := range e.Items {
		v, err := t.expr(it, env, s.elem)
		if err != nil {
			return val{}, err
		}
		if !v.sort.equal(*s.elem) {
			return val{}, unsup("the elements of the list %s are not of one type", ast.ExprString(e))
		}
		items[i] = v
	}
	term := nilOf(s)
	for i := len(items) - 1; i >= 0; i-- {
		term = fmt.Sprintf("(cons_%s %s %s)", s.smt(), holding(items[i]), term)
	}
	return val{term: term, sort: s}, nil
}

func (t *translator) binary(e *ast.BinaryExpr, env scope, hint *sort) (val, error) {
	if v, ok, err := t.noKeys(e, env); ok || err != nil {
		return v, err
	}
	switch e.Op {
	case token.AND, token.OR:
		l, err := t.expr(e.Left, env, &boolSort)
		if err != nil {
			return val{}, err
		}
		// The right side is reached only when the left does not decide it.
		saved := t.pc
		if e.Op == token.AND {
			t.pc = and(saved, l.term)
		} else {
			t.pc = and(saved, fmt.Sprintf("(not %s)", l.term))
		}
		r, err := t.expr(e.Right, env, &boolSort)
		t.pc = saved
		if err != nil {
			return val{}, err
		}
		op := "and"
		if e.Op == token.OR {
			op = "or"
		}
		return val{term: fmt.Sprintf("(%s %s %s)", op, l.term, r.term), sort: boolSort}, nil
	}

	// A literal takes the sort of the operand beside it, so that one is
	// translated first.
	var l, r val
	var err error
	if takesItsSort(e.Left) && !takesItsSort(e.Right) {
		if r, err = t.expr(e.Right, env, nil); err != nil {
			return val{}, err
		}
		if l, err = t.expr(e.Left, env, &r.sort); err != nil {
			return val{}, err
		}
	} else {
		var h *sort
		switch e.Op {
		case token.PLUS, token.MINUS, token.STAR, token.SLASH, token.PERCENT:
			h = hint
		}
		if l, err = t.expr(e.Left, env, h); err != nil {
			return val{}, err
		}
		if r, err = t.expr(e.Right, env, &l.sort); err != nil {
			return val{}, err
		}
	}
	if !l.sort.equal(r.sort) {
		return val{}, unsup("the operands of %s have different types", ast.ExprString(e))
	}
	s := l.sort
	if s.isStr {
		t.usesStrings = true
	}

	if (e.Op == token.EQ || e.Op == token.NEQ) && s.holdsDict() {
		what := t.dictWord()
		if !s.isDict() && !s.isTuple() {
			what += " held in a value"
		}
		return val{}, unsup("comparing %s with %s is not supported: a program cannot compare dicts, it is a defect", what, ast.ExprString(e))
	}
	if s.hasGoStruct() && (e.Op == token.EQ || e.Op == token.NEQ) {
		return val{}, unsup("comparing values of a Go struct with %s is not supported: a program cannot compare them, it is a defect", ast.ExprString(e))
	}
	switch e.Op {
	case token.EQ:
		return val{term: eq(l, r), sort: boolSort}, nil
	case token.NEQ:
		return val{term: fmt.Sprintf("(not %s)", eq(l, r)), sort: boolSort}, nil
	}
	if s.isStr {
		return t.stringOp(e, l, r)
	}
	if s.isBool || !s.scalar() {
		return val{}, unsup("the operator in %s applies only to numbers", ast.ExprString(e))
	}
	if s.isFloat {
		// A run stops on a zero divisor, 0.0 or -0.0, as it does on an Int's,
		// where IEEE 754 has an infinity or a NaN.
		if e.Op == token.SLASH && !nonZeroFloat(e.Right) {
			t.defect("divisor", fmt.Sprintf("the divisor in %s is not zero", ast.ExprString(e)),
				fmt.Sprintf("(fp.isZero %s)", r.term))
		}
		return floatBinary(e, l, r)
	}
	pick := func(signed, unsigned string) string {
		if s.signed {
			return signed
		}
		return unsigned
	}
	cmp := map[token.TokenType][2]string{
		token.LT: {"bvslt", "bvult"}, token.GT: {"bvsgt", "bvugt"},
		token.LTE: {"bvsle", "bvule"}, token.GTE: {"bvsge", "bvuge"},
	}
	if ops, ok := cmp[e.Op]; ok {
		return val{term: fmt.Sprintf("(%s %s %s)", pick(ops[0], ops[1]), l.term, r.term), sort: boolSort}, nil
	}
	switch e.Op {
	case token.PLUS:
		t.noOverflow(e, fmt.Sprintf("(%s %s %s)", pick("bvsaddo", "bvuaddo"), l.term, r.term))
		return val{term: fmt.Sprintf("(bvadd %s %s)", l.term, r.term), sort: s}, nil
	case token.MINUS:
		t.noOverflow(e, fmt.Sprintf("(%s %s %s)", pick("bvssubo", "bvusubo"), l.term, r.term))
		return val{term: fmt.Sprintf("(bvsub %s %s)", l.term, r.term), sort: s}, nil
	case token.STAR:
		t.noOverflow(e, fmt.Sprintf("(%s %s %s)", pick("bvsmulo", "bvumulo"), l.term, r.term))
		return val{term: fmt.Sprintf("(bvmul %s %s)", l.term, r.term), sort: s}, nil
	case token.SLASH, token.PERCENT:
		// Dividing by zero is a failure at run time, so it is something to
		// prove cannot happen, wherever the division is reached.
		if !t.inContract {
			t.pendings = append(t.pendings, pending{
				kind: "divisor", desc: fmt.Sprintf("the divisor in %s is not zero", ast.ExprString(e)),
				goal:   and(t.pc, fmt.Sprintf("(= %s %s)", r.term, bvLit(0, s))),
				assume: t.assume, reached: len(t.reached),
			})
			// A run that divides by zero stops there, so whatever is met
			// after it assumes the divisor was not zero. The obligation above
			// was recorded first, so it does not assume itself.
			t.reached = append(t.reached, t.guard(fmt.Sprintf("(not (= %s %s))", r.term, bvLit(0, s))))
		} else if t.expand {
			// A callee that divides by zero stops the run before it gets any
			// further.
			t.reached = append(t.reached, t.guard(fmt.Sprintf("(not (= %s %s))", r.term, bvLit(0, s))))
		}
		if s.signed {
			// The smallest number divided by -1 does not fit.
			t.noOverflow(e, fmt.Sprintf("(bvsdivo %s %s)", l.term, r.term))
		}
		op := pick("bvsdiv", "bvudiv")
		if e.Op == token.PERCENT {
			op = pick("bvsrem", "bvurem")
		}
		t.dividedFacts(s, l.term, r.term)
		return val{term: fmt.Sprintf("(%s %s %s)", op, l.term, r.term), sort: s}, nil
	}
	return val{}, unsup("the operator in %s is not supported", ast.ExprString(e))
}

// noOverflow records that the arithmetic e, which overflows when the condition
// over holds, must not: an Int or UInt does not wrap in a program, an overflow
// ends it with a defect. In the function itself that is an obligation to prove,
// and, as a run that overflows stops there, what the obligations met later on
// the path may assume. In a callee being expanded it is only the assumption,
// since the callee's body is run, not proved. In a callee's contract that is
// only read nothing is added.
func (t *translator) noOverflow(e ast.Expr, over string) {
	fact := t.guard(fmt.Sprintf("(not %s)", over))
	if !t.inContract {
		t.pendings = append(t.pendings, pending{
			kind: "overflow", desc: ast.ExprString(e) + " does not overflow",
			goal:   and(t.pc, over),
			assume: t.assume, reached: len(t.reached),
		})
		t.reached = append(t.reached, fact)
	} else if t.expand {
		t.reached = append(t.reached, fact)
	}
}

// defect records, as noOverflow does, that the condition bad must not hold:
// it stops a program with a defect, of kind, which desc says.
func (t *translator) defect(kind, desc, bad string) {
	fact := t.guard(fmt.Sprintf("(not %s)", bad))
	if !t.inContract {
		t.pendings = append(t.pendings, pending{
			kind: kind, desc: desc,
			goal:   and(t.pc, bad),
			assume: t.assume, reached: len(t.reached),
		})
		t.reached = append(t.reached, fact)
	} else if t.expand {
		t.reached = append(t.reached, fact)
	}
}

// call replaces a call of another pure function by that function's contract:
// what it requires is proved at the call, what it ensures is assumed of the
// value it returns, which is the callee's uninterpreted function applied to the
// arguments (see apply). Its body is never read, so a callee's own proof is all it
// takes to rely on it.
//
// A call of the function itself is replaced the same way when it is on a
// smaller value: a part that a pattern took off the parameter in the same
// position, the rest or an element of a list, or a field of a constructor.
// Assuming the contract of such a call is the step of an induction on the
// size of that parameter.
func (t *translator) call(e *ast.CallExpr, shown ast.Expr, env scope, hint *sort) (val, error) {
	if fv, ok, err := t.calledFn(e.Fn, env); err != nil {
		return val{}, err
	} else if ok {
		args := make([]val, len(e.Args))
		for i, a := range e.Args {
			av, err := t.fnArg(fv, i, a, env)
			if err != nil {
				return val{}, err
			}
			args[i] = av
		}
		return t.applyFn(fv, args, shown)
	}
	id, ok := e.Fn.(*ast.Ident)
	if !ok {
		if _, unwritten := unwrittenKind(e.Fn); unwritten {
			// A pipe into something that cannot be written out is named by
			// what it is, not shown as `…`.
			return val{}, notSupported(e.Fn)
		}
		if m, isMember := e.Fn.(*ast.MemberExpr); isMember {
			// A method of a Go value of the module, read completely, is
			// expanded as a function of its receiver.
			if member, read := t.info.GoReadMethods[m]; read {
				return t.goMethodCall(e, m, member, shown, env)
			}
			if pkg, isIdent := m.Object.(*ast.Ident); isIdent {
				if _, bound := env[pkg.Name]; !bound {
					// A Go type written as a call is a conversion, which is
					// not read: it keeps the reason any call has.
					if _, imported := t.info.ImportNames[pkg.Name]; imported && !t.info.GoConversions[e] {
						// A Go function read completely is expanded into
						// what it does (see gocall.go).
						if member, read := t.info.GoReadFuncs[m]; read {
							return t.goCall(e, m, member, shown, env)
						}
					}
				}
			}
		}
		if m, isMember := e.Fn.(*ast.MemberExpr); isMember {
			if mc, uses := t.info.GoModelCalls[m]; uses {
				return val{}, unsup("a call of %s, with the model of %s, is not supported: %s",
					ast.ExprString(e.Fn), mc.Model.Stmt.Target(), t.notRead(mc))
			}
		}
		if m, isMember := e.Fn.(*ast.MemberExpr); isMember {
			if member, runs := t.info.GoRun[m]; runs {
				return val{}, unsup("it calls %s, %s", ast.ExprString(e.Fn), t.info.NotRead(member))
			}
		}
		return val{}, unsup("a call of %s is not supported", ast.ExprString(e.Fn))
	}
	if id.Name == "len" && !t.info.FuncRefs[id] && !t.info.TakenByBinding[id] {
		return t.length(e, shown, env)
	}
	if id.Name == "toBytes" && !t.info.FuncRefs[id] && !t.info.TakenByBinding[id] {
		return t.toBytes(e, shown, env)
	}
	if !t.info.FuncRefs[id] && !t.info.TakenByBinding[id] {
		switch id.Name {
		case "runeToInt":
			return t.runeToInt(e, shown, env)
		case "intToRune":
			return t.intToRune(e, shown, env)
		case "toRunes":
			return t.toRunes(e, shown, env)
		case "runesToString":
			return t.runesToString(e, shown, env)
		}
		if isStringBuiltin(id.Name) {
			return t.stringBuiltin(id.Name, e, shown, env)
		}
		// A function of the program's own may have one of these names.
		if isConvBuiltin(id.Name) && t.prog[id.Name] == nil {
			return t.convBuiltin(id.Name, e, shown, env, hint)
		}
	}
	if isListBuiltin(id.Name) && !t.info.FuncRefs[id] && !t.info.TakenByBinding[id] {
		return t.listBuiltin(id.Name, e, env)
	}
	if !t.info.FuncRefs[id] && !t.info.TakenByBinding[id] {
		switch id.Name {
		case "append":
			return t.appendBuiltin(e, shown, env, hint)
		case "get":
			return t.dictGet(e, shown, env)
		case "put", "remove":
			return t.dictChange(id.Name, e, shown, env, hint)
		case "keys":
			return val{}, unsup("%s of %s is not supported: the keys come back in order, a list as long as the dict, and a proof about it needs the size of a dict, which an array does not have", id.Name, t.dictWord())
		}
	}
	if v, built, err := t.construct(e, id, shown, env, hint); built || err != nil {
		return v, err
	}
	callee, ok := t.prog[id.Name]
	if t.property && !t.info.FuncRefs[id] && !t.info.TakenByBinding[id] {
		switch {
		case isAssertion(id.Name):
			return val{}, unsup("%s is used where it is not a statement of the property", id.Name)
		case id.Name == "assertViolates":
			return val{}, unsup("it uses assertViolates, which is not supported")
		case id.Name == "print":
			return val{}, unsup("it calls print, which has side effects")
		}
	}
	if t.property && ok && t.info.FuncRefs[id] && isTestName(id.Name) {
		return val{}, unsup("it calls %s, a function the test runner runs, whose assertions are not read", id.Name)
	}
	if !ok || !t.info.FuncRefs[id] {
		return val{}, unsup("it calls %s, which is not a function it can look through (of the builtins, only len, toBytes, toRunes, runesToString, runeToInt, intToRune, upper, lower, trim, replace, pad, contains, indexOf, split, join, slice, toString, parseInt, toInt, toUInt, reverse, append, map, parMap, filter and fold are supported)", id.Name)
	}
	if callee.Effect {
		return val{}, unsup("it calls %s, which has side effects", id.Name)
	}
	ft, ret, err := t.signature(callee, len(e.Args), shown)
	if err != nil {
		return val{}, err
	}

	args := make([]val, len(callee.Params))
	for i, p := range callee.Params {
		ps, why := t.sortOf(ft.Params[i])
		if why != "" {
			return val{}, paramRefusal(callee.Name, p.Name, ft.Params[i], why)
		}
		a, err := t.expr(e.Args[i], env, &ps)
		if err != nil {
			return val{}, err
		}
		args[i] = a
	}
	return t.callNamed(callee, ret, args, shown)
}

// signature is the type of a callee called with n arguments and the sort it
// returns.
func (t *translator) signature(callee *ast.FuncStmt, n int, shown ast.Expr) (types.FuncType, sort, error) {
	ft, ok := t.info.FuncTypes[callee.Name]
	if !ok || n != len(callee.Params) || len(callee.TypeParams) > 0 {
		return ft, sort{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	ret, why := t.sortOf(ft.Return)
	if why != "" {
		return ft, sort{}, unsup("the result of %s: %s", callee.Name, why)
	}
	return ft, ret, nil
}

func paramRefusal(callee, param string, ty types.Type, why string) error {
	if _, ok := types.Unwrap(ty).(types.FuncType); ok {
		return unsup("parameter %s of %s is a function, and passing a function to another function is not supported", param, callee)
	}
	return unsup("parameter %s of %s: %s", param, callee, why)
}

// callNamed is the call of callee with its arguments read: its requires is
// proved here, and its ensures taken of what it returns (or its body stood in
// for it, see confirm.go).
func (t *translator) callNamed(callee *ast.FuncStmt, ret sort, args []val, shown ast.Expr) (val, error) {
	inGroup := t.group[callee.Name]
	// With callees expanded to confirm a counterexample of an induction on a
	// type (t.openSelf), the function is a callee like any other.
	self := callee == t.fn && !t.openSelf || inGroup
	if self && t.depth > 0 {
		return val{}, unsup("it and %s call each other", callee.Name)
	}
	for i, p := range callee.Params {
		ps, why := t.sortOf(t.info.FuncTypes[callee.Name].Params[i])
		if why != "" {
			return val{}, paramRefusal(callee.Name, p.Name, t.info.FuncTypes[callee.Name].Params[i], why)
		}
		if sortsDiffer(args[i].sort, ps) {
			return val{}, unsup("parameter %s of %s is given a value of another type", p.Name, callee.Name)
		}
	}
	// falls is where the measure falls at this call, the only place the
	// callee's contract is assumed of it when it is the function itself or
	// one of its group: that is the induction.
	falls := "true"
	if inGroup {
		var err error
		if falls, err = t.groupDecreasing(shown, callee, args); err != nil {
			return val{}, err
		}
		if callee != t.fn && !contains(t.groupCalls, callee.Name) {
			t.groupCalls = append(t.groupCalls, callee.Name)
		}
	} else if self {
		t.selfCalls = true
		var err error
		if falls, err = t.selfFalls(callee, args, shown); err != nil {
			if !t.noMeasure(err, args, "the call "+ast.ExprString(shown)) {
				return val{}, err
			}
			falls = "false"
		}
	}

	cenv := scope{}
	for i, p := range callee.Params {
		cenv[p.Name] = t.forgetOrigin(t.define(callee.Name+"_"+p.Name, args[i]))
	}

	saved := t.inContract
	t.inContract = true
	defer func() { t.inContract = saved }()

	if !self && !contains(t.direct, callee.Name) {
		t.direct = append(t.direct, callee.Name)
	}
	if !self && !contains(t.calls, callee.Name) {
		t.calls = append(t.calls, callee.Name)
	}
	// The callee is marked once its arguments are read, so half(half(n)) is
	// two calls, and before any of its clauses, so that a requires or an
	// ensures that comes back to it is refused rather than read for ever.
	// A callee reached again from its own body, with callees expanded, is
	// unfolded up to t.unfold times; past that the path is cut, which is
	// taken to be one no run reaches, so nothing is confirmed through it.
	again := t.expand && !self && t.bodies[callee.Name] > 0
	if t.active[callee.Name] && !again {
		return val{}, unsup("the contract of %s depends on itself", callee.Name)
	}
	if !t.active[callee.Name] {
		t.active[callee.Name] = true
		defer delete(t.active, callee.Name)
	}
	if again && (t.bodies[callee.Name] > t.unfold || t.opened >= maxOpened) {
		t.reached = append(t.reached, t.guard("false"))
		return t.declare(callee.Name+"_result", ret), nil
	}

	var holds []string
	for _, r := range callee.Requires {
		rv, err := t.expr(r, cenv, &boolSort)
		if err != nil {
			return val{}, err
		}
		holds = append(holds, rv.term)
		if !saved {
			t.pendings = append(t.pendings, pending{
				kind: "call", desc: fmt.Sprintf("the call %s satisfies requires %s of %s", ast.ExprString(shown), ast.ExprString(r), callee.Name),
				goal:   and(t.pc, fmt.Sprintf("(not %s)", rv.term)),
				assume: t.assume, reached: len(t.reached),
			})
		}
		if t.expand && !self {
			t.reached = append(t.reached, t.guard(rv.term))
		}
	}
	if t.expand && !self {
		return t.expandCall(callee, cenv, ret)
	}
	if !self && !inGroup && t.opensBody(callee) {
		// A callee with no contract is what it does (see inline.go).
		t.inlined++
		return t.expandCall(callee, cenv, ret)
	}
	retVal := t.apply(callee.Name+"_result", args, ret)
	// The callee returns only where its requires holds.
	if c := and(append([]string{falls}, holds...)...); c != "true" {
		retVal.exists = c
	}
	cenv = cenv.with(resultKey, retVal)
	for _, en := range callee.Ensures {
		ev, err := t.expr(en, cenv, &boolSort)
		if err != nil {
			return val{}, err
		}
		t.assumptions = append(t.assumptions, fmt.Sprintf("(=> %s %s)", and(append([]string{t.pc, falls}, holds...)...), ev.term))
	}
	return retVal, nil
}

// selfFalls accepts a call of the function on itself, and answers where the
// measure falls at it.
func (t *translator) selfFalls(callee *ast.FuncStmt, args []val, shown ast.Expr) (string, error) {
	if !t.inContract && len(t.params) == len(args) {
		if falls, ok, err := t.stepOf("the call "+ast.ExprString(shown), t.params, args, paramNames(callee)); ok {
			return falls, err
		}
	}
	at := shorter(callee, args)
	if at < 0 {
		return t.decreasing(shown, args)
	}
	if t.measure >= 0 {
		return "", unsup("it calls itself (recursion) on a part of %s and on an integer, and a proof by induction has one measure", callee.Params[at].Name)
	}
	if t.listAt == 0 {
		t.listAt = at + 1
	}
	if args[t.listAt-1].suffixOf != callee.Params[t.listAt-1].Name {
		word := "a part"
		if args[at].sort.isList() {
			word = "the rest"
		}
		return "", unsup("it calls itself (recursion) on %s of %s and on %s of %s, and a proof by induction has one measure", word, callee.Params[t.listAt-1].Name, word, callee.Params[at].Name)
	}
	t.listRec = true
	t.noteTreeInduction(t.params[t.listAt-1].sort)
	return "true", nil
}

// apply stands for what a callee returns on the arguments: an application of an
// uninterpreted function of the callee, one per callee (and per element of a
// tuple result), not a constant per call. Two calls with equal arguments are
// therefore the same value, and what the callee's contract says of one is said
// of the other.
func (t *translator) apply(base string, args []val, ret sort) val {
	return t.applyAs(base, base, args, ret)
}

// applyAs is apply with the function named key, which tells it from others,
// and its symbol made from base.
func (t *translator) applyAs(key, base string, args []val, ret sort) val {
	if ret.isTuple() {
		out := val{sort: ret, elems: make([]val, len(ret.elems))}
		for i, e := range ret.elems {
			out.elems[i] = t.applyAs(fmt.Sprintf("%s.%d", key, i), fmt.Sprintf("%s.%d", base, i), args, e)
		}
		return out
	}
	var leaves []val
	var flatten func(v val)
	flatten = func(v val) {
		if v.sort.isTuple() {
			for _, e := range v.elems {
				flatten(e)
			}
			return
		}
		leaves = append(leaves, v)
	}
	for _, a := range args {
		flatten(a)
	}
	name, ok := t.applied[key]
	if !ok {
		sorts := make([]string, len(leaves))
		for i, l := range leaves {
			sorts[i] = l.sort.smt()
		}
		name = t.fresh(base)
		t.applied[key] = name
		t.decls = append(t.decls, fmt.Sprintf("(declare-fun %s (%s) %s)", name, strings.Join(sorts, " "), ret.smt()))
	}
	if len(leaves) == 0 {
		return val{term: name, sort: ret}
	}
	terms := make([]string, len(leaves))
	for i, l := range leaves {
		terms[i] = l.term
	}
	return val{term: fmt.Sprintf("(%s %s)", name, strings.Join(terms, " ")), sort: ret}
}

// bound is a lower bound a requires clause gives a parameter: the least value
// it can have, as a bit vector literal, and how the clause wrote it.
type bound struct{ term, text string }

// bounds finds, for each parameter of fn that is an integer, the lower bound
// its requires clauses give: a clause (or a conjunct of one) of the form
// `p >= c`, `p > c`, `c <= p` or `c < p` with a literal c, the first one for
// the parameter. An unsigned parameter with no such clause is bounded by 0. A
// parameter with no bound has the zero bound.
func bounds(fn *ast.FuncStmt, sorts []sort) []bound {
	out := make([]bound, len(fn.Params))
	for i, s := range sorts {
		if s.isInt() && !s.signed {
			out[i] = bound{bvLit(0, s), ">= 0"}
		}
	}
	explicit := make([]bool, len(out))
	var visit func(e ast.Expr)
	visit = func(e ast.Expr) {
		b, ok := e.(*ast.BinaryExpr)
		if !ok {
			return
		}
		if b.Op == token.AND {
			visit(b.Left)
			visit(b.Right)
			return
		}
		name, lit, strict := lowerBound(b)
		if name == "" {
			return
		}
		for i, p := range fn.Params {
			s := sorts[i]
			if p.Name != name || explicit[i] || !s.isInt() {
				continue
			}
			if v, ok := literalBound(lit, s, strict); ok {
				text := ">= "
				if strict {
					text = "> "
				}
				out[i], explicit[i] = bound{v, text + ast.ExprString(lit)}, true
			}
		}
	}
	for _, r := range fn.Requires {
		visit(r)
	}
	return out
}

// lowerBound reads `p >= c`, `p > c`, `c <= p` and `c < p`: the parameter's
// name, the literal and whether the bound is strict.
func lowerBound(b *ast.BinaryExpr) (name string, lit ast.Expr, strict bool) {
	switch b.Op {
	case token.GTE, token.GT:
		if id, ok := b.Left.(*ast.Ident); ok {
			return id.Name, b.Right, b.Op == token.GT
		}
	case token.LTE, token.LT:
		if id, ok := b.Right.(*ast.Ident); ok {
			return id.Name, b.Left, b.Op == token.LT
		}
	}
	return "", nil, false
}

// literalBound is the bit vector literal that is the least value a parameter of
// sort s can have given `p >= lit`, or `p > lit` when strict; false when lit is
// not an integer literal or the bound would not fit.
func literalBound(lit ast.Expr, s sort, strict bool) (string, bool) {
	var v int64
	switch l := lit.(type) {
	case *ast.IntLit:
		if !s.signed {
			return "", false
		}
		v = l.Value
	case *ast.UnaryExpr:
		n, ok := l.Right.(*ast.IntLit)
		if !ok || l.Op != token.MINUS || !s.signed || n.Value == math.MinInt64 {
			return "", false
		}
		v = -n.Value
	case *ast.UIntLit:
		if s.signed {
			return "", false
		}
		if strict {
			if l.Value == math.MaxUint64 {
				return "", false
			}
			return bvLit(int64(l.Value+1), s), true
		}
		return bvLit(int64(l.Value), s), true
	default:
		return "", false
	}
	if strict {
		if v == math.MaxInt64 {
			return "", false
		}
		v++
	}
	return bvLit(v, s), true
}

// decreaseKind is the kind of an obligation that the measure of an induction
// falls at a call.
const decreaseKind = "decrease"

// decreasing accepts a call of the function on itself that is not on the rest
// of a list when an integer parameter with a lower bound is passed a smaller
// value: the argument a' satisfies bound <= a' < a on the path to the call, as
// bit vectors, so a - bound is a natural number that falls at every call. That
// is an obligation like any other, proved by the solver, not read off the
// source, and a subtraction that would wrap is ruled out by it (a' < a). The
// call is then replaced by the function's own contract, the step of an
// induction on that measure.
//
// The measure is one parameter for the whole function: the first one with a
// bound whose argument at the first such call is not itself. Another call that
// does not decrease it fails its obligation. It answers where the measure
// falls.
func (t *translator) decreasing(shown ast.Expr, args []val) (string, error) {
	refuse := unsup("it calls itself (recursion) on something other than a part that a pattern took off a parameter, in that parameter's place (the rest of a list, or a field), an integer that falls or rises at every call, or a list or a string whose length falls at every call")
	if t.inContract || t.listRec || len(t.params) != len(args) {
		return "", refuse
	}
	if t.measure < 0 {
		for i, b := range bounds(t.fn, paramSorts(t.params)) {
			if b.term != "" && args[i].term != t.params[i].term {
				t.measure = i
				break
			}
		}
		if t.measure < 0 {
			return "", refuse
		}
	}
	i := t.measure
	s := t.params[i].sort
	lo := bounds(t.fn, paramSorts(t.params))[i]
	pick := func(signed, unsigned string) string {
		if s.signed {
			return signed
		}
		return unsigned
	}
	a, next := t.params[i].term, args[i].term
	ok := fmt.Sprintf("(and (%s %s %s) (%s %s %s))", pick("bvsle", "bvule"), lo.term, next, pick("bvslt", "bvult"), next, a)
	t.pendings = append(t.pendings, pending{
		kind: decreaseKind, desc: fmt.Sprintf("the call %s decreases %s and stays %s", ast.ExprString(shown), t.fn.Params[i].Name, lo.text),
		goal:   and(t.pc, fmt.Sprintf("(not %s)", ok)),
		assume: t.assume, reached: len(t.reached),
	})
	return ok, nil
}

// groupDecreasing accepts a call, in the body of a member of a group, of a
// member of the group (itself included) when the argument at the group's
// measure position falls. For an integer it is an obligation, as in decreasing,
// with the caller's own bound; otherwise the argument is a part that a pattern
// took off the caller's parameter at that position (see partOf), so every call
// round the group is on a smaller value. It answers where the measure falls.
func (t *translator) groupDecreasing(shown ast.Expr, callee *ast.FuncStmt, args []val) (string, error) {
	refuse := unsup("it and %s call each other (recursion), and a call must be on a part that a pattern took off a parameter (the rest of a list, or a field) or on an integer that decreases from a lower bound, in the same parameter of every function that calls the others", callee.Name)
	if t.inBody && !t.inContract && len(t.params) == len(args) {
		if falls, ok, err := t.stepOf("the call "+ast.ExprString(shown), t.params, args, paramNames(t.fn)); ok {
			return falls, err
		}
	}
	i := t.measure
	if !t.inBody || t.inContract || i < 0 || i >= len(args) || i >= len(t.params) {
		return "", refuse
	}
	s := t.params[i].sort
	// A part of the caller's parameter may be of another type than it, as
	// the Stmt an Expr holds is.
	if args[i].suffixOf != "" && args[i].suffixOf == t.fn.Params[i].Name {
		t.noteTreeInduction(s)
		return "true", nil
	}
	if !s.isInt() || !s.equal(args[i].sort) || len(t.params) != len(args) {
		return "", refuse
	}
	lo := bounds(t.fn, paramSorts(t.params))[i]
	if lo.term == "" {
		return "", refuse
	}
	pick := func(signed, unsigned string) string {
		if s.signed {
			return signed
		}
		return unsigned
	}
	a, next := t.params[i].term, args[i].term
	ok := fmt.Sprintf("(and (%s %s %s) (%s %s %s))", pick("bvsle", "bvule"), lo.term, next, pick("bvslt", "bvult"), next, a)
	t.pendings = append(t.pendings, pending{
		kind: decreaseKind, desc: fmt.Sprintf("the call %s decreases %s and stays %s", ast.ExprString(shown), t.fn.Params[i].Name, lo.text),
		goal:   and(t.pc, fmt.Sprintf("(not %s)", ok)),
		assume: t.assume, reached: len(t.reached),
	})
	return ok, nil
}

// noteTreeInduction records that the function calls itself on a part of a
// parameter of the sort s, when that is or holds a type that contains itself:
// a counterexample of it is confirmed with those calls expanded (see
// confirm.go).
func (t *translator) noteTreeInduction(s sort) {
	if holdsRecursive(s, map[*dataSort]bool{}) {
		t.treeInduction = true
	}
}

// holdsRecursive reports whether a type that contains itself is s or is in it.
// open holds the datatypes being looked into, and those looked into already,
// which are false: the first one met again while open is true.
func holdsRecursive(s sort, open map[*dataSort]bool) bool {
	switch {
	case s.isList():
		return holdsRecursive(*s.elem, open)
	case s.isTuple():
		return slices.ContainsFunc(s.elems, func(e sort) bool { return holdsRecursive(e, open) })
	case s.data != nil:
		if in, seen := open[s.data]; seen {
			return in
		}
		open[s.data] = true
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				if holdsRecursive(f.sort, open) {
					return true
				}
			}
		}
		open[s.data] = false
	}
	return false
}

func paramSorts(vs []val) []sort {
	out := make([]sort, len(vs))
	for i, v := range vs {
		out[i] = v.sort
	}
	return out
}

// pipe translates `a |> f` as the call f(a) and `a |> f(b, c)` as f(a, b, c),
// the value on the left taking the first place, as codegen and the interpreter
// have it. It goes through call, so a callee's contract, len, recursion and the
// refusal of builtins are the same for both spellings; the checker records the
// identifier on the right the same way for either.
func (t *translator) pipe(e *ast.PipeExpr, env scope, hint *sort) (val, error) {
	fn := e.Right
	var rest []ast.Expr
	if c, ok := e.Right.(*ast.CallExpr); ok {
		fn, rest = c.Fn, c.Args
	}
	args := append([]ast.Expr{e.Left}, rest...)
	return t.call(&ast.CallExpr{Token: e.Token, Fn: fn, Args: args}, e, env, hint)
}

// maxLen is the longest list the translation allows, 2^62 elements: a list of
// more does not fit in memory, so a length the solver could pick above it is
// not one a program can have.
const maxLen = 1 << 62

// length translates len(xs) of a list to a call of a recursive function over the
// list's datatype, defined once for each sort of list. The length is a signed
// 64-bit number, and every length term is assumed to lie between 0 and maxLen,
// which is what lets a count over a list be proved not to wrap.
func (t *translator) length(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 1 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	a, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if a.sort.isStr {
		// A character of the solver's is a byte (see strings.go), so its
		// length is the number of bytes.
		t.stringLenAsked = true
		return t.stringLength(a), nil
	}
	if a.sort.isDict() {
		return val{}, unsup("the length of %s (%s) is not supported: an array has no count of its keys, and a proof about it would be a guess", t.dictWord(), ast.ExprString(shown))
	}
	if !a.sort.isList() {
		return val{}, unsup("the length of something that is not a list (%s) is not supported", ast.ExprString(shown))
	}
	return t.lengthOf(a), nil
}

// stringLength is the length of a string already translated, in bytes. Like a
// list's, it is assumed to lie between 0 and maxLen.
func (t *translator) stringLength(a val) val {
	n := sort{bits: 64, signed: true}
	term := fmt.Sprintf("((_ int2bv 64) (str.len %s))", a.term)
	// The conversion back to a number is stated as well: the solver does not
	// find that a length this small survives it, and a proof about the length
	// waits for it.
	bound := fmt.Sprintf("(and (<= (str.len %s) %d) (= (bv2nat %s) (str.len %s)))", a.term, maxLen, term, a.term)
	if !t.declared[bound] {
		t.declared[bound] = true
		t.assumptions = append(t.assumptions, bound)
		if t.strBounds == nil {
			t.strBounds = map[string]bool{}
		}
		t.strBounds[bound] = true
		if t.goStrLoop > 0 {
			if t.lenBounds == nil {
				t.lenBounds = map[string]bool{}
			}
			t.lenBounds[bound] = true
		}
		if parts, ok := t.concats[a.term]; ok {
			// The length of a concatenation is the sum of the lengths. The
			// solver knows it of the numbers it counts in, but is slow to
			// carry it over to bit vectors.
			l, r := t.stringLength(parts[0]), t.stringLength(parts[1])
			sum := fmt.Sprintf("(= %s (bvadd %s %s))", term, l.term, r.term)
			t.strBounds[sum] = true
			t.assumptions = append(t.assumptions, sum)
		}
	}
	return val{term: term, sort: n}
}

// lenFun is the recursive function that counts the elements of a list of the
// sort, defined once for each sort of list.
func (t *translator) lenFun(s sort) string {
	name := "len_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s)) (_ BitVec 64) (ite %s (_ bv0 64) (bvadd (_ bv1 64) (%s %s))))",
			name, s.smt(), isNil(s, "l"), name, tl(s, "l")))
	}
	return name
}

// lengthOf is the length of a list already translated.
func (t *translator) lengthOf(a val) val {
	name := t.lenFun(a.sort)
	n := sort{bits: 64, signed: true}
	term := fmt.Sprintf("(%s %s)", name, a.term)
	if _, made := t.listOps[a.term]; made {
		// Its length is said exactly, of what it was made of (see
		// lengthFact): a bound would only have the solver unfold it.
		return val{term: term, sort: n}
	}
	if bound := fmt.Sprintf("(and (bvsge %s %s) (bvsle %s %s))", term, bvLit(0, n), term, bvLit(maxLen, n)); !t.declared[bound] {
		t.declared[bound] = true
		t.assumptions = append(t.assumptions, bound)
		if t.lenBounds == nil {
			t.lenBounds = map[string]bool{}
		}
		t.lenBounds[bound] = true
	}
	return val{term: term, sort: n}
}

// nthFun is the recursive function that reads the i-th element of a list of
// the sort, defined once for each sort of list. It stops at the end of the
// list, so that it is defined in finitely many steps at any index: past the
// end, or at a negative index, it is the head of the empty list, a value of
// the solver's choosing, which no run reads, as an index there is a defect
// (or a panic in Go). Walking down the index alone, it would not stop on an
// index past the end, and a model that names one could not be checked.
func (t *translator) nthFun(s sort) string {
	name := "nth_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s) (i (_ BitVec 64))) %s (ite (or %s (= i (_ bv0 64))) %s (%s %s (bvsub i (_ bv1 64)))))",
			name, s.smt(), s.elem.smt(), isNil(s, "l"), hd(s, "l"), name, tl(s, "l")))
	}
	return name
}

// snocFun is the recursive function that adds an element at the end of a list
// of the sort, what append does in Go, defined once for each sort of list.
// What it gives is stated of every list as well, as lemmas, as the solver does
// not find it by itself, which would take an induction: the list is one
// longer, and has the element at the index that was its length and the list's
// elements before.
func (t *translator) snocFun(s sort) string {
	name := "snoc_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.lenFun(s)

		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s) (v %s)) %s (ite %s (cons_%s v l) (cons_%s %s (%s %s v))))",
			name, s.smt(), s.elem.smt(), s.smt(), isNil(s, "l"), s.smt(), s.smt(), hd(s, "l"), name, tl(s, "l")))
		nth := t.nthFun(s)
		t.lemmas = append(t.lemmas,
			fmt.Sprintf("(forall ((l %s) (v %s)) (! (= (len_%s (%s l v)) (bvadd (len_%s l) (_ bv1 64))) :pattern ((%s l v))))",
				s.smt(), s.elem.smt(), s.smt(), name, s.smt(), name),
			fmt.Sprintf("(forall ((l %s) (v %s) (i (_ BitVec 64))) (! (=> (and %s (bvsle (_ bv0 64) i) (bvsle i (len_%s l))) (= (%s (%s l v) i) (ite (= i (len_%s l)) v (%s l i)))) :pattern ((%s (%s l v) i))))",
				s.smt(), s.elem.smt(), t.shortList(s), s.smt(), nth, name, s.smt(), nth, nth, name))
	}
	return name
}

// setFun is the recursive function that replaces the element at an index of a
// list of the sort, what xs[i] = v leaves in xs in Go, defined once for each
// sort of list. At an index outside the list it is the list unchanged, which
// no run reads, as Go panics there. What it gives is stated of every list as
// well, as lemmas: the list is as long, and has the element at the index and
// the list's elements elsewhere.
func (t *translator) setFun(s sort) string {
	name := "set_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.lenFun(s)

		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s) (i (_ BitVec 64)) (v %s)) %s (ite %s l (ite (= i (_ bv0 64)) (cons_%s v %s) (cons_%s %s (%s %s (bvsub i (_ bv1 64)) v)))))",
			name, s.smt(), s.elem.smt(), s.smt(), isNil(s, "l"), s.smt(), tl(s, "l"), s.smt(), hd(s, "l"), name, tl(s, "l")))
		nth := t.nthFun(s)
		t.lemmas = append(t.lemmas,
			fmt.Sprintf("(forall ((l %s) (i (_ BitVec 64)) (v %s)) (! (= (len_%s (%s l i v)) (len_%s l)) :pattern ((%s l i v))))",
				s.smt(), s.elem.smt(), s.smt(), name, s.smt(), name),
			fmt.Sprintf("(forall ((l %s) (i (_ BitVec 64)) (v %s) (j (_ BitVec 64))) (! (=> (and %s (bvsle (_ bv0 64) i) (bvslt i (len_%s l)) (bvsle (_ bv0 64) j) (bvslt j (len_%s l))) (= (%s (%s l i v) j) (ite (= j i) v (%s l j)))) :pattern ((%s (%s l i v) j))))",
				s.smt(), s.elem.smt(), t.shortList(s), s.smt(), s.smt(), nth, name, nth, nth, name))
	}
	return name
}

// repFun is the recursive function that makes a list of the sort of n copies
// of a value, what make([]T, n) holds in Go, defined once for each sort of
// list. Past maxMake it is empty, which no run reads, as make is asked not to
// go so far (see goExpr): a model is then worked out quickly on any n. What it
// gives is stated of every list as well, as lemmas, where 0 <= n <= maxMake:
// the list is n long, and every element is the value.
func (t *translator) repFun(s sort) string {
	name := "rep_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.lenFun(s)
		nth := t.nthFun(s)
		// The solver unfolds it as far as n may go before it looks at what
		// the lemmas say: with them, it is left undefined (see opaqueMark).
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((n (_ BitVec 64)) (v %s)) %s (ite (or (bvsle n (_ bv0 64)) (bvsgt n %s)) %s (cons_%s v (%s (bvsub n (_ bv1 64)) v))))%s",
			name, s.elem.smt(), s.smt(), bvLit(maxMake, sort{bits: 64, signed: true}), nilOf(s), s.smt(), name, definitionMark),
			fmt.Sprintf("(declare-fun %s ((_ BitVec 64) %s) %s)%s", name, s.elem.smt(), s.smt(), opaqueMark))
		in := fmt.Sprintf("(bvsle (_ bv0 64) n) (bvsle n %s)", bvLit(maxMake, sort{bits: 64, signed: true}))
		t.lemmas = append(t.lemmas,
			fmt.Sprintf("(forall ((n (_ BitVec 64)) (v %s)) (! (=> (and %s) (= (len_%s (%s n v)) n)) :pattern ((%s n v))))",
				s.elem.smt(), in, s.smt(), name, name),
			fmt.Sprintf("(forall ((n (_ BitVec 64)) (v %s) (i (_ BitVec 64))) (! (=> (and %s (bvsle (_ bv0 64) i) (bvslt i n)) (= (%s (%s n v) i) v)) :pattern ((%s (%s n v) i))))",
				s.elem.smt(), in, nth, name, nth, name))
	}
	return name
}

// maxMake is the longest slice make is ever asked to make: the reader asks
// for no more than 2^32 elements, and fewer where Go could not allocate them.
const maxMake = 1 << 32

// subFun is the recursive function that takes the elements of a list of the
// sort from an index up to another, what xs[lo:hi] holds in Go, defined once
// for each sort of list. Past the end it stops. What it gives is stated of
// every list as well, as lemmas, where 0 <= lo <= hi <= len(l): the list is
// hi - lo long, and its element at i is the list's at lo + i.
func (t *translator) subFun(s sort) string {
	name := "sub_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.lenFun(s)
		nth := t.nthFun(s)
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s) (lo (_ BitVec 64)) (hi (_ BitVec 64))) %s (ite (or %s (bvsle hi (_ bv0 64))) %s (ite (bvsgt lo (_ bv0 64)) (%s %s (bvsub lo (_ bv1 64)) (bvsub hi (_ bv1 64))) (cons_%s %s (%s %s (_ bv0 64) (bvsub hi (_ bv1 64)))))))",
			name, s.smt(), s.smt(), isNil(s, "l"), nilOf(s), name, tl(s, "l"), s.smt(), hd(s, "l"), name, tl(s, "l")))
		in := fmt.Sprintf("%s (bvsle (_ bv0 64) lo) (bvsle lo hi) (bvsle hi (len_%s l))", t.shortList(s), s.smt())
		t.lemmas = append(t.lemmas,
			fmt.Sprintf("(forall ((l %s) (lo (_ BitVec 64)) (hi (_ BitVec 64))) (! (=> (and %s) (= (len_%s (%s l lo hi)) (bvsub hi lo))) :pattern ((%s l lo hi))))",
				s.smt(), in, s.smt(), name, name),
			fmt.Sprintf("(forall ((l %s) (lo (_ BitVec 64)) (hi (_ BitVec 64)) (i (_ BitVec 64))) (! (=> (and %s (bvsle (_ bv0 64) i) (bvslt i (bvsub hi lo))) (= (%s (%s l lo hi) i) (%s l (bvadd lo i)))) :pattern ((%s (%s l lo hi) i))))",
				s.smt(), in, nth, name, nth, nth, name))
	}
	return name
}

// lengthFact says of the list term what length it has, where it holds, as
// an instance of a lemma: true of every list, so of this one, which the
// solver uses at once where it might not find the lemma's instance itself.
// The symbols in it are those of the script: a term of a loop's body names
// the symbols that stand for any iteration.
func (t *translator) lengthFact(s sort, term, guard, length string) {
	fact := fmt.Sprintf("(= (%s %s) %s)", t.lenFun(s), term, length)
	if guard != "" {
		fact = fmt.Sprintf("(=> %s %s)", guard, fact)
	}
	if !t.declared[fact] {
		t.declared[fact] = true
		t.instances = append(t.instances, fact)
	}
}

// listOp is how a list term was made: by the function fun (set, snoc, rep or
// sub) of the sort, from args.
type listOp struct {
	fun  string
	s    sort
	args []string
}

// madeBy records that term is fun of args.
func (t *translator) madeBy(term, fun string, s sort, args ...string) {
	if t.listOps == nil {
		t.listOps = map[string]listOp{}
	}
	t.listOps[term] = listOp{fun, s, args}
}

// nthFacts says, as instances of the lemmas, what the element at j of the
// list term is, when term was made by set, snoc, rep or sub, and so on down
// what it was made of. The instances are of lists the program has, which are
// shorter than maxLen as every one is (see lengthOf): they need not say so.
func (t *translator) nthFacts(term, j string) {
	for depth := 0; depth < 64; depth++ {
		op, ok := t.listOps[term]
		if !ok {
			return
		}
		s := op.s
		nth, length := t.nthFun(s), t.lenFun(s)
		var guard, value, next, nextJ string
		switch op.fun {
		case "set":
			l, i, v := op.args[0], op.args[1], op.args[2]
			guard = fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvslt %s (%s %s)) (bvsle (_ bv0 64) %s) (bvslt %s (%s %s)))", i, i, length, l, j, j, length, l)
			value = fmt.Sprintf("(ite (= %s %s) %s (%s %s %s))", j, i, v, nth, l, j)
			next, nextJ = l, j
		case "snoc":
			l, v := op.args[0], op.args[1]
			guard = fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s (%s %s)))", j, j, length, l)
			value = fmt.Sprintf("(ite (= %s (%s %s)) %s (%s %s %s))", j, length, l, v, nth, l, j)
			next, nextJ = l, j
		case "rep":
			n, v := op.args[0], op.args[1]
			guard = fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s %s) (bvsle (_ bv0 64) %s) (bvslt %s %s))", n, n, bvLit(maxMake, sort{bits: 64, signed: true}), j, j, n)
			value = v
		case "sub":
			l, lo, hi := op.args[0], op.args[1], op.args[2]
			guard = fmt.Sprintf("(and (bvsle (_ bv0 64) %s) (bvsle %s %s) (bvsle %s (%s %s)) (bvsle (_ bv0 64) %s) (bvslt %s (bvsub %s %s)))", lo, lo, hi, hi, length, l, j, j, hi, lo)
			nextJ = fmt.Sprintf("(bvadd %s %s)", lo, j)
			value = fmt.Sprintf("(%s %s %s)", nth, l, nextJ)
			next = l
		}
		fact := fmt.Sprintf("(=> %s (= (%s %s %s) %s))", guard, nth, term, j, value)
		if t.declared[fact] {
			return
		}
		t.declared[fact] = true
		t.instances = append(t.instances, fact)
		if next == "" {
			return
		}
		term, j = next, nextJ
	}
}

// shortList says that the list l of the sort has no more than maxLen
// elements, counted as a number of the solver's, which does not wrap: len_ is
// a 64-bit count, which a list of 2^64 elements would wrap to 0, and a lemma
// guarded by it would be false of such a list. Every list a program has is
// that short; a lemma says so of every list, so it has to say it this way.
func (t *translator) shortList(s sort) string {
	name := "count_" + s.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s)) Int (ite %s 0 (+ 1 (%s %s))))",
			name, s.smt(), isNil(s, "l"), name, tl(s, "l")))
	}
	return fmt.Sprintf("(<= (%s l) %d)", name, maxLen)
}

// index translates xs[i] of a list to a call of a recursive function over the
// list's datatype, defined once for each sort of list. An index outside the
// list, a negative one included, is a defect at run time, so it is something to
// prove cannot happen, wherever it is reached, as a division by zero is. A run
// that indexes out of range stops there, so whatever is met after it assumes the
// index was in range. In a contract that is read, nothing is added.
func (t *translator) index(e *ast.IndexExpr, env scope) (val, error) {
	l, err := t.expr(e.Left, env, nil)
	if err != nil {
		return val{}, err
	}
	if l.sort.isDict() {
		return t.dictIndex(e, l, env)
	}
	if !l.sort.isList() {
		return val{}, notSupported(e)
	}
	n := sort{bits: 64, signed: true}
	i, err := t.expr(e.Index, env, &n)
	if err != nil {
		return val{}, err
	}
	if i.sort.isBool || !i.sort.scalar() || i.sort.bits != 64 {
		return val{}, unsup("the index in %s is not an integer", ast.ExprString(e))
	}
	// The runtime takes only an Int as a list's index and stops on a UInt one,
	// whatever its value. The checker refuses one it can see, but a lambda's
	// parameter or an element of map has no type there and has one here.
	if !i.sort.signed {
		return val{}, unsup("the index in %s is a UInt, on which the program stops, as a list's index is an Int", ast.ExprString(e))
	}
	s := l.sort
	name := t.nthFun(s)
	length := t.lengthOf(l).term
	// What a list that append made holds at the index. A script that adds to
	// no list is left as it was.
	if _, added := t.appended[s.smt()]; added {
		t.nthFacts(l.term, i.term)
	}
	out := fmt.Sprintf("(or (bvslt %s %s) (bvsge %s %s))", i.term, bvLit(0, n), i.term, length)
	t.requireIndex(e, out, fmt.Sprintf("%s is in range", ast.ExprString(e)))
	// A tuple element is held in a datatype of its own: read it back as one
	// value per element.
	elem := held(*s.elem, fmt.Sprintf("(%s %s %s)", name, l.term, i.term))
	elem.exists = and(orTrue(l.exists), fmt.Sprintf("(not %s)", out))
	return elem, nil
}

// maxOpened caps the callee bodies opened in one translation with callees
// expanded.
const maxOpened = 400

// expandCall stands the body of a callee in for the call, with its parameters
// bound to the arguments, and takes it that the callee's ensures hold of what
// the body returns: a run that broke one would have stopped there.
func (t *translator) expandCall(callee *ast.FuncStmt, cenv scope, ret sort) (val, error) {
	savedRet := t.retSort
	t.retSort = ret
	t.depth++
	t.opened++
	t.bodies[callee.Name]++
	defer func() { t.retSort = savedRet; t.depth--; t.bodies[callee.Name]-- }()
	// Which Go error a value holds is not carried into a callee nor out of
	// it: a function whose types are known holds a String as plain text, and
	// one that is not holds the Go error, so a run may answer either way.
	// A model function's error is the one Go code is given, so there it is
	// followed (see ifacemodel.go).
	cenv = maps.Clone(cenv)
	for _, p := range callee.Params {
		if v, ok := cenv[p.Name]; ok && t.modelDepth == 0 {
			cenv[p.Name] = withoutGoErr(v)
		}
	}
	body, err := t.block(callee.Body, cenv, nil)
	if err != nil {
		return val{}, err
	}
	if sortsDiffer(body.sort, ret) {
		return val{}, unsup("the result of %s is of another type than the one it declares", callee.Name)
	}
	result := t.forgetOrigin(t.define(callee.Name+"_result", body))
	if t.modelDepth == 0 {
		result = withoutGoErr(result)
	}
	cenv = cenv.with(resultKey, result)
	for _, en := range callee.Ensures {
		ev, err := t.expr(en, cenv, &boolSort)
		if err != nil {
			return val{}, err
		}
		t.reached = append(t.reached, t.guard(ev.term))
	}
	return result, nil
}

// withoutGoErr is v with no Go error known to be behind it (see val.goErr).
func withoutGoErr(v val) val {
	v.goErr = ""
	if len(v.elems) > 0 {
		elems := make([]val, len(v.elems))
		for i, e := range v.elems {
			elems[i] = withoutGoErr(e)
		}
		v.elems = elems
	}
	return v
}

// partOf is v, a value a pattern took out of the value from, marked as a
// proper part of the parameter from is, or is already a part of. A value of
// Whisker's is finite, so a part is smaller than what holds it: that is what
// makes a call on it a step of an induction.
func partOf(v, from val) val {
	p := from.param
	if p == "" {
		p = from.suffixOf
	}
	if p == "" {
		return v
	}
	v.suffixOf = p
	if len(v.elems) > 0 {
		elems := make([]val, len(v.elems))
		for i, e := range v.elems {
			elems[i] = partOf(e, from)
		}
		v.elems = elems
	}
	return v
}

// shorter answers the first position at which a call of fn with args is on a
// smaller value, an argument that is a proper part of the parameter it is
// passed for, or -1.
func shorter(fn *ast.FuncStmt, args []val) int {
	for i, p := range fn.Params {
		if args[i].suffixOf == p.Name {
			return i
		}
	}
	return -1
}

// fits reports whether an integer literal bound, written in a pattern, is a
// value the sort of what is matched can hold. It is compared with exactly at
// run time, where a bit vector would wrap it into range, so a bound that does
// not fit is refused rather than narrowed.
func fits(e ast.Expr, s sort) bool {
	var v int64
	neg := false
	switch e := e.(type) {
	case *ast.IntLit:
		v = e.Value
	case *ast.UnaryExpr:
		lit, ok := e.Right.(*ast.IntLit)
		if !ok || e.Op != token.MINUS {
			// -(-128) is 128 at run time and -128 in eight bits.
			return s.isBool
		}
		v, neg = lit.Value, true
	default:
		return true
	}
	if s.isBool || !s.scalar() {
		return true
	}
	if neg {
		if !s.signed {
			return v == 0
		}
		return s.bits == 64 || v <= int64(1)<<(s.bits-1)
	}
	if s.bits == 64 {
		return !s.signed || v >= 0
	}
	if s.signed {
		return v < int64(1)<<(s.bits-1)
	}
	return v < int64(1)<<s.bits
}

// otherKind reports whether a literal, unsigned if it is written with u, is of
// the other kind than a value of the sort s: an Int is signed and a UInt
// unsigned, both of 64 bits.
func otherKind(s sort, unsigned bool) bool {
	return s.isInt() && s.bits == 64 && s.signed == unsigned
}

// otherKindPattern reports whether the pattern value e is an integer literal of
// the other kind than what is matched. It does not match in a run, which goes on
// to the next arm.
func otherKindPattern(e ast.Expr, s sort) bool {
	_, unsigned := e.(*ast.UIntLit)
	return isLiteral(e) && otherKind(s, unsigned)
}

// pattern translates what a pattern asks of a value — the condition under which
// it matches — and what it binds. A list pattern tests the constructors and
// names what it takes off with the selectors: those are total, so a condition
// that reads past the end of a list is false by its own tests before what it
// read matters.
func (t *translator) pattern(p ast.Pattern, v val, env scope) (string, []binding, error) {
	switch p := p.(type) {
	case *ast.WildcardPattern:
		return "true", nil, nil
	case *ast.BindPattern:
		b := v
		b.param = ""
		return "true", []binding{{p.Name, b}}, nil
	case *ast.LiteralPattern:
		if otherKindPattern(p.Value, v.sort) {
			return "false", nil, nil
		}
		if v.sort.holdsDict() {
			// A variant with no fields (None) is asked which variant built
			// the value; any other literal would compare the dicts.
			if id, ok := p.Value.(*ast.Ident); ok && v.sort.data != nil {
				if vr, found := v.sort.data.variant(id.Name); found && len(vr.fields) == 0 {
					return v.sort.data.tester(vr, v.term), nil, nil
				}
			}
			return "", nil, unsup("a match pattern %s compares %s, which a program cannot", ast.ExprString(p.Value), t.dictWord())
		}
		if !fits(p.Value, v.sort) {
			return "", nil, unsup("a match pattern %s does not fit the type of what is matched", ast.ExprString(p.Value))
		}
		lit, err := t.expr(p.Value, env, &v.sort)
		if err != nil {
			return "", nil, err
		}
		if !lit.sort.equal(v.sort) {
			return "", nil, unsup("a match pattern %s is not of the type of what is matched", ast.ExprString(p.Value))
		}
		return eq(v, lit), nil, nil
	case *ast.RangePattern:
		if v.sort.isStr || v.sort.isBool || v.sort.isFloat || !v.sort.scalar() {
			return "", nil, unsup("a match range %s..%s over something that is not a number", ast.ExprString(p.Low), ast.ExprString(p.High))
		}
		if otherKindPattern(p.Low, v.sort) || otherKindPattern(p.High, v.sort) {
			return "false", nil, nil
		}
		if !fits(p.Low, v.sort) || !fits(p.High, v.sort) {
			return "", nil, unsup("a match range %s..%s has a bound that does not fit the type of what is matched", ast.ExprString(p.Low), ast.ExprString(p.High))
		}
		lo, err := t.expr(p.Low, env, &v.sort)
		if err != nil {
			return "", nil, err
		}
		hi, err := t.expr(p.High, env, &v.sort)
		if err != nil {
			return "", nil, err
		}
		ge, le := "bvuge", "bvule"
		if v.sort.signed {
			ge, le = "bvsge", "bvsle"
		}
		return fmt.Sprintf("(and (%s %s %s) (%s %s %s))", ge, v.term, lo.term, le, v.term, hi.term), nil, nil
	case *ast.TuplePattern:
		if !v.sort.isTuple() || len(v.elems) != len(p.Elems) {
			return "", nil, unsup("a tuple pattern of %d does not fit what is matched", len(p.Elems))
		}
		var conds []string
		var binds []binding
		for i, el := range p.Elems {
			c, bs, err := t.pattern(el, v.elems[i], env)
			if err != nil {
				return "", nil, err
			}
			conds = append(conds, c)
			binds = append(binds, bs...)
		}
		return and(conds...), binds, nil
	case *ast.ConstructorPattern:
		return t.ctorPattern(p, v, env)
	case *ast.ListPattern:
		if !v.sort.isList() {
			return "", nil, unsup("a list pattern does not fit what is matched")
		}
		s := v.sort
		var conds []string
		var binds []binding
		cur := v.term
		for _, el := range p.Elems {
			conds = append(conds, isCons(s, cur))
			c, bs, err := t.subPattern(el, partOf(held(*s.elem, hd(s, cur)), v), env, v.exists, conds)
			if err != nil {
				return "", nil, err
			}
			conds = append(conds, c)
			binds = append(binds, bs...)
			cur = tl(s, cur)
		}
		if p.Rest == nil {
			conds = append(conds, isNil(s, cur))
			return and(conds...), binds, nil
		}
		rest := val{term: cur, sort: s}
		if len(p.Elems) > 0 {
			// What is left once an element is taken off is shorter than the
			// parameter, or than the list the parameter's rest already was.
			rest.suffixOf = v.param
			if rest.suffixOf == "" {
				rest.suffixOf = v.suffixOf
			}
		} else {
			rest.suffixOf = v.suffixOf
		}
		_, bs, err := t.pattern(p.Rest, rest, env)
		if err != nil {
			return "", nil, err
		}
		return and(conds...), append(binds, bs...), nil
	}
	return "", nil, unsup("a match pattern (%T) that is not a literal, a range, a list, a tuple or _ is not supported", p)
}

// subPattern is pattern of a part of a value: the part is there only where
// the value is (exists) and what is matched so far (conds) holds.
func (t *translator) subPattern(p ast.Pattern, v val, env scope, exists string, conds []string) (string, []binding, error) {
	saved := t.pc
	defer func() { t.pc = saved }()
	t.pc = and(saved, orTrue(exists), and(conds...))
	return t.pattern(p, v, env)
}

// match translates a match. An arm is reached only when no earlier one was.
//
// A match over a number or a bool has to end with an arm that matches
// everything. One that takes a list or a tuple apart covers every value
// without its guards, as the checker made sure, so its last arm is what is
// left when no earlier one matches: of the arms that cover, the first to match
// is taken, and if none before the last did, the last is it.
func (t *translator) match(e *ast.MatchExpr, env scope, hint *sort) (val, error) {
	subj, err := t.expr(e.Subject, env, nil)
	if err != nil {
		return val{}, err
	}
	structured := !subj.sort.scalar()
	type arm struct {
		cond string
		body val
	}
	var arms []arm
	err = t.eachArm(subj, e.Arms, env, func(a ast.MatchArm, armEnv scope, cond string) error {
		body, bodyErr := t.expr(a.Body, armEnv, hint)
		if bodyErr != nil {
			return bodyErr
		}
		arms = append(arms, arm{cond, body})
		return nil
	})
	if err != nil {
		return val{}, err
	}
	if len(arms) == 0 || (!structured && arms[len(arms)-1].cond != "true") {
		return val{}, unsup("its match must end with an arm that matches everything (_)")
	}
	out := arms[len(arms)-1].body
	for _, a := range arms {
		if sortsDiffer(a.body.sort, out.sort) {
			return val{}, unsup("the arms of a match give values of different types")
		}
	}
	for i := len(arms) - 2; i >= 0; i-- {
		out = t.choose(arms[i].cond, arms[i].body, out)
	}
	return out, nil
}

// eachArm reads the arms of a match of subj in order, calling body on the path
// that takes each, with what its pattern binds and the condition under which
// it matches.
func (t *translator) eachArm(subj val, arms []ast.MatchArm, env scope, body func(a ast.MatchArm, armEnv scope, cond string) error) error {
	saved := t.pc
	defer func() { t.pc = saved }()
	notBefore := "true"
	for _, a := range arms {
		// The pattern is reached when no earlier arm was taken.
		t.pc = and(saved, notBefore)
		cond, binds, err := t.pattern(a.Pattern, subj, env)
		if err != nil {
			return err
		}
		armEnv := env.withAll(binds)
		if a.Guard != nil {
			// The guard is tested once its own pattern has matched.
			t.pc = and(saved, notBefore, cond)
			g, gerr := t.expr(a.Guard, armEnv, &boolSort)
			if gerr != nil {
				return gerr
			}
			cond = and(cond, g.term)
		}
		t.pc = and(saved, notBefore, cond)
		leave := func() {}
		if a.Guard != nil {
			leave = t.noteBranch(a.Guard.Pos(), "match guard "+ast.ExprString(a.Guard))
		}
		err = body(a, armEnv, cond)
		leave()
		if err != nil {
			return err
		}
		notBefore = and(notBefore, fmt.Sprintf("(not %s)", cond))
	}
	return nil
}

func contains(xs []string, x string) bool {
	return slices.Contains(xs, x)
}

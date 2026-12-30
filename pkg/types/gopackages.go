package types

import (
	"errors"
	"fmt"
	"strings"
)

// GoMemberKind says what a name on a Go package is.
type GoMemberKind int

// The kinds of member a Go package exports.
const (
	GoFuncMember GoMemberKind = iota + 1
	GoVarMember
	GoConstMember
	GoTypeMember
	// GoFieldMember and GoMethodMember are what a name on a GoType's value is.
	GoFieldMember
	GoMethodMember
)

// GoMember is a name a program wrote on a Go package, settled to the one Go
// knows.
type GoMember struct {
	Kind GoMemberKind
	// Path is the import path of the package.
	Path string
	// Name is the member's name as Go spells it (RFC3339 for time.rfc3339).
	Name string
	// Type is the type of a variable or constant, and the GoType a type
	// member declares. It is nil for a function: that has Func.
	Type Type
	// Func is the signature of a function. It is nil for anything else, and
	// for a function that is not checked (a generic one).
	Func *GoFunc
	// Sentinel is set for a sentinel error of the user's module, a variable
	// declared `var ErrX = errors.New("message")` that nothing assigns: its
	// Type is String, and its value is Message, what its Error method says.
	Sentinel bool
	// Effect says why reading a variable may have effects, and is "" when it
	// has none: what reads it as a Whisker value may run Go of it.
	Effect string
	// SentinelPkg, SentinelPkgName and SentinelName are the import path and
	// the name of the package, and the name, of the sentinel a Sentinel is
	// where it is another name of one of the standard library's
	// (var ErrX = io.EOF), and "" otherwise.
	SentinelPkg, SentinelPkgName, SentinelName string
	Message                                    string
	// Value is the value of a constant, written exactly.
	Value string
}

// GoPackages is what the checker can ask about the Go packages a program
// imports with `import go`. It is neutral on purpose: the checker does not know
// how the packages were read, so a program checked with no Go packages (the
// playground, verify, export) needs none of it.
type GoPackages interface {
	// Member finds the member of the package imported as path that the program
	// meant by written, in the program's spelling, by the rule the generator
	// uses: Go's own spelling first, then one name that differs in case alone.
	//
	// The error is a *GoMemberError when the package has no such member or
	// several, and wraps ErrGoUnavailable when the package could not be read at
	// all.
	Member(path, written string) (GoMember, error)
}

// ErrGoUnavailable marks a package that could not be read, as opposed to one
// that was read and lacks a name. The checker leaves what comes from such a
// package undetermined, and the build reports the real cause.
var ErrGoUnavailable = errors.New("the Go package could not be read")

// GoMemberError says a Go package has no member, or several, of the name
// written.
type GoMemberError struct {
	Path    string
	Written string
	// Candidates are the names that matched in case alone, sorted. It is empty
	// when nothing matched.
	Candidates []string
}

func (e *GoMemberError) Error() string {
	if len(e.Candidates) > 0 {
		return fmt.Sprintf("Go package %q has several names for %s (%s)", e.Path, e.Written, strings.Join(e.Candidates, ", "))
	}
	return fmt.Sprintf("Go package %q has no member for %s", e.Path, e.Written)
}

// GoInterfaces is what a GoPackages may also offer: the methods of an
// interface, which a model of it stands for. It is optional: a checker without
// it does not check a model.
type GoInterfaces interface {
	// Interface answers the interface name of the package path (name is how Go
	// spells it), or why no model of it can be made.
	Interface(path, name string) (*GoInterface, error)
}

// GoModelReader is what a GoPackages may also offer: it is told that an
// interface has a model, so that a function that takes it is read.
type GoModelReader interface {
	// ModelInterface is given the Key of a GoInterface.
	ModelInterface(key string)
}

// GoInterface is an interface of a Go package, as much of it as a model and
// the Go that implements it need.
type GoInterface struct {
	// Key is what a GoParam of this interface has as its Iface.
	Key string
	// Methods are all of its methods, the embedded ones too, sorted by name.
	Methods []GoMethod
	// Imports are the packages the Go spellings of the methods name, by the
	// name each is written with.
	Imports map[string]string
}

// GoMethod is a method of a GoInterface.
type GoMethod struct {
	// Name is how Go spells it.
	Name string
	// Context is how Go spells the type of a leading context.Context, which a
	// model is not given, and "" when there is none.
	Context string
	// Variadic says the last parameter repeats.
	Variadic bool
	// Params and Results are the types Whisker reads them as; ParamGo and
	// ResultGo are how Go spells them. A trailing error is not among the
	// results: Fails says there is one.
	Params   []Type
	ParamGo  []string
	Results  []Type
	ResultGo []string
	Fails    bool
	// Unsupported says why a model cannot stand for the method, and is ""
	// when it can.
	Unsupported string
}

// GoLoops is what a GoPackages may also offer: the variables an invariant of a
// loop of a Go function may name. It is optional: a checker without it does not
// check an invariant's condition.
type GoLoops interface {
	// LoopScope answers the variables in scope where the loop with only a
	// condition of the function name of the package path (name is how Go
	// spells it) starts at at, a Go file and line as "lib/lib.go:12", by
	// their Go names, with their types; or why there is no such loop.
	LoopScope(path, name, at string) (map[string]Type, error)
}

// GoPurity is what a GoPackages may also offer: whether a Go function is read
// completely, and so is pure. It is optional: a checker without it takes every
// member of a Go package to have effects, as it always did.
type GoPurity interface {
	// Pure says whether the function name of the package path (name is how Go
	// spells it) is read completely, everything it calls too, so that a pure
	// function may call it.
	//
	// When it is not, why says where and why as `file:line: reason`, with the
	// file named from the root of the user's module. why is empty when the
	// function is not in a package that is read at all (the standard library,
	// another module): nothing is known of what it does.
	Pure(path, name string) (pure bool, why string)
}

// GoHard is what a GoPackages may also offer: whether a Go function that is
// read completely is one a proof is often not found through. A contract over it
// that is not proved is then taken as one over Go that is not read is.
type GoHard interface {
	// HardToProve is asked of a function that GoPurity.Pure says is read.
	HardToProve(path, name string) bool
}

// GoEffects is what a GoPackages may also offer: whether a Go function that is
// not read completely is known all the same to do nothing but give a result,
// the same one for the same arguments. A pure function may call it; what it
// gives is found by running it, so no proof goes through it.
type GoEffects interface {
	// NoEffect is asked of a function as GoPurity.Pure is. When it answers
	// false, why says where and why, or is empty when the function is not in a
	// package that is looked at (the standard library).
	NoEffect(path, name string) (free bool, why string)
}

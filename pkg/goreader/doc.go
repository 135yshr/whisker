// Package goreader reads a function of the user's own Go module, to say
// whether Whisker can see all of what it does.
//
// A Go function that is read completely has no effects Whisker cannot see: it
// is pure, and a pure `fn` may call it. A function that is not read stays
// callable from `effect fn` only, and the reader says where and why it stopped,
// as a Go file, a line and a reason.
//
// The reader works from source, with go/parser and go/types, so every name,
// width and constant is the one Go settled. It reads the stage-1 subset of
// Go:
//
//   - functions: non-generic, top-level, with no receiver, returning one result
//     or several (named results and a bare return included)
//   - types: int, int8 ... int64, uint8 ... uint32, uint, uint64, bool, and the
//     named types whose underlying type is one of these
//   - statements: if/else (with an init statement), return, a value switch
//     without fallthrough, a tagless switch, :=, var and =, x op= y, x++ and
//     x--, blocks, and panic with a constant argument of a basic type (an
//     alias of one included; a constant of a named type is refused, since
//     printing it would run its Error or String method)
//   - expressions: integer and bool values, + - * / % & | ^ &^ << >>, unary - ^
//     !, comparisons, && and || (short-circuit), conversions between integer
//     types, and constants and iota, which are folded to the value go/types
//     computed
//   - calls: functions of the same module, in any of its packages, read in turn
//     rather than assumed. A function is read only if everything it calls is.
//
// Everything else is refused with a reason: loops, strings, structs, methods,
// pointers, slices, maps, functions returning error, recursion, floating point,
// goroutines, channels, select, defer, recover, function values and closures,
// type switches, fallthrough, goto and labels, interface calls, generics,
// package variables, cgo (a package with a file that imports "C" is not read
// at all, nor is a package that imports it), and a call of anything outside
// the module (the standard library included).
//
// # The representation
//
// What is read is a Func: an AST of the accepted subset after go/types has
// resolved it, which a later stage turns into the model verify proves things
// about. It is small on purpose.
//
//   - Every expression has a Type that says its kind, its width and whether it
//     is signed. Constants are Lit values with the value go/types folded.
//   - Every local variable has a name that is unique in its function: a variable
//     that shadows another, or is declared in another block, gets a distinct
//     name (x, x#2, ...). A reassigned variable is still one name, assigned
//     more than once; a consumer makes it SSA by versioning the Assign
//     statements, in order, which is possible because scoping is gone.
//   - Statements are Assign, If, Return and Panic. Blocks are flattened, an if's
//     init statement is hoisted in front of it, x op= y, x++ and x-- are
//     ordinary Assigns, a switch is an if chain over a temporary that holds the
//     tag, and a bare return names the results.
//   - An Assign with several targets and several values is parallel (a, b = b,
//     a); with several targets and one Call it unpacks that call's tuple. A
//     target named "_" discards its value.
//
// # What Go means here
//
// The representation records the operations; the consumer gives them their
// meaning, which is Go's.
//
//   - Arithmetic wraps at the width of the type, signed or not. It is no
//     obligation: MinInt64 / -1 is MinInt64.
//   - Obligations are: a division or remainder whose divisor is zero, a shift
//     whose count is negative, and reaching a Panic.
//   - At the boundary, an Int passed to a narrower integer parameter that does
//     not hold it is a defect, as the bridge's OverflowInt says.
package goreader

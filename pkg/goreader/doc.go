// Package goreader reads a function of the user's own Go module, to say
// whether Whisker can see all of what it does.
//
// A Go function that is read completely has no effects Whisker cannot see: it
// is pure, and a pure `fn` may call it. A function that is not read stays
// callable from `effect fn` only, and the reader says where and why it stopped,
// as a Go file, a line and a reason.
//
// The reader works from source, with go/parser and go/types, so every name,
// width and constant is the one Go settled. It reads this subset of Go:
//
//   - functions: non-generic, top-level, returning one result or several
//     (named results and a bare return included), and methods of a struct type
//     of the module, with a value receiver or a pointer receiver, and methods
//     with a value receiver of a type whose underlying type is a string, an
//     integer, a bool or an array; an
//     UnmarshalJSON or UnmarshalText that encoding/json calls is read as
//     writing what its receiver points at (see Func.WritesRecv)
//   - types: int, int8 ... int64, uint8 ... uint32, uint, uint64, bool, string,
//     the named types whose underlying type is one of these, structs of the
//     module whose fields are of types that are read, pointers to them and
//     to integers, bools and strings (nil, or the value they point at, which
//     nothing writes through but as below), slices and arrays (of at most 64 elements,
//     and 4096 in all) of these but errors, bytes and strings (not yet)
//     and, in an array, slices of bytes, outside a type with methods, maps
//     from strings (of a type without methods) to any of these but slices
//     and errors, outside a type with methods, and error as the last result
//   - statements: if/else (with an init statement), return, a value switch
//     and a tagless switch, with fallthrough, :=, var and =, x op= y, x++ and
//     x--, blocks, panic with a constant argument of a basic type (an alias of
//     one included; a constant of a named type is refused, since printing it
//     would run its Error or String method), break and continue, with a
//     label of a loop or a switch or without one, and a loop. One that counts
//     is a For:
//     for i := a; i < b; i++ { ... }, for i := range n over an integer or
//     for i, x := range xs over a slice (xs is held once, before it; of an
//     array with no x written, the loop runs up to len(xs), which is all Go
//     evaluates of it: a constant, with xs not evaluated, where xs holds no
//     call), or
//     for _, r := range s over a string, read as a range over []rune(s),
//     whose bound does not read i and whose body assigns neither i nor x. A
//     body that assigns nothing declared outside it may return (a search); one
//     that assigns variables declared outside it carries them from one
//     iteration to the next (a fold, see For). Any other loop,
//     for init; cond; post { ... } with any of the three left out, is a
//     While, which nothing says ends: init is before it, cond is in it, and
//     post is at the end of its body and before each continue of it (see
//     whileStmt). A loop may be inside any loop. A break that leaves a
//     switch, and a break or continue of a loop around the innermost one, are
//     taken out: what they skip is put under the other branches, and an inner
//     loop that one leaves sets a bool that is looked at after it (see
//     jump.go). for i, r := range s over a string is such a For too, which
//     carries the byte offset of the next rune, i being it at the start of
//     an iteration (see RuneWidth and rangeString).
//   - expressions: integer and bool values, + - * / % & | ^ &^ << >>, unary - ^
//     !, comparisons, && and || (short-circuit), conversions between integer
//     types, and constants and iota, which are folded to the value go/types
//     computed; for strings, len(s), s[i], s[i:j] and the comparisons; for
//     structs, T{...}, &T{...}, p.f and *p; for slices, len(xs), xs[i],
//     xs[i:j], []T{...}, make([]T, n) and make([]T, n, c) (Make; a slice
//     made with a capacity counts as written) and the zero value or nil,
//     which is empty, but not xs == nil; xs[i] = v (Update)
//     and xs = append(xs, ...) (Append) of a slice made in the function that
//     shares its elements with nothing, and the append of a parameter too (see
//     checkWrites); for arrays, len(a),
//     a[i], [n]T{...}, the zero value, a range and a[i] = v (Update), an
//     array being a value that assigning copies; for maps, map[string]T{...}
//     with no constant key after one that is not a constant, and make
//     (Composite), the zero value and nil (Nil), m[k] (Index), v, ok
//     := m[k] (Lookup), len(m), m == nil (IsNil), and m[k] = v (Update) and
//     delete(m, k) (Delete) of a map made in the function that is shared with
//     nothing (see checkWrites); for errors, nil and
//     sentinels; a rune, an int32, a rune literal, []rune(s) (Runes) and
//     string(rs) of a []rune (RunesString); s + t
//   - writes through a pointer that nothing else reaches: a parameter *T that
//     is written through is read as taking the T and giving it back as one
//     more result (Func.InOut), and so is a pointer receiver that writes. The
//     call is a statement, an assignment, a var declaration or a return, given
//     &x of a local variable or a pointer of the function's own, and may be
//     the only operand of a conversion there; &v of a local
//     variable may be returned (see pointer.go, which lists the rules)
//   - a local pointer that is only ever nil or &x of a local variable, and is
//     only compared with nil and read, as *p and p.F (see localptr.go, which
//     lists the rules)
//   - a local variable of a function type that is only ever set to functions
//     named there and only called, where a call of it is the whole of what is
//     computed: a choice among the calls of them all (see funcvar.go)
//   - buffers: a strings.Builder or bytes.Buffer of the function's own, which
//     is read as a String variable that writing assigns to, ByteString being
//     the one byte WriteByte writes (see buffer.go, which lists the uses)
//   - errors made in the body: errors.New(e) and fmt.Errorf (see text.go).
//     A comparison of two errors is read only where one is nil or a sentinel
//   - formats: fmt.Sprintf, and fmt.Fprintf into a buffer of the function, of
//     a constant format with %s, %v, %d and %% alone, and %q in fmt.Errorf
//   - strconv: Itoa, FormatInt and FormatUint in base 10, FormatBool,
//     ParseBool, Atoi, and ParseInt and ParseUint in base 10 with a constant
//     bit size
//   - sentinels: a package variable declared var ErrX = errors.New("message"),
//     with a constant message, that nothing in the module assigns, takes the
//     address of or ranges into. Each has an ID of its own, so two with the
//     same message are told apart. A package variable that is another name of
//     such an error of the standard library (var ErrX = path.ErrBadPattern) is
//     that error, with its ID (see stdsentinel.go).
//   - tables: a package variable, of a type that is read but string, declared
//     with a value written out of constants alone, of at most 1024 of them, that
//     nothing in the module writes or shares with what could; an exported one
//     only where its type holds nothing to write through (see table.go).
//     These two are the package variables that are read.
//   - a context.Context that is the first parameter, only to hand it on as the
//     first argument of a call that is read (Func.Context).
//   - calls: functions and methods of the same module, in any of its packages,
//     read in turn rather than assumed. A function is read only if everything
//     it calls is. A call of a function still being read is recursion: the
//     call is of that function, whose body is filled in once its read ends,
//     and every function of the cycle is Recursive. One read while a function
//     it calls back was still being read is rejected with that function.
//
// Everything else is refused with a reason: a range that assigns variables
// declared before it (for i = range n), conversions to
// or from a string other than []rune(s) and string(rs), writing an element of a slice from outside or to a slice
// that could share its elements, other forms of append, a slice with a
// capacity (xs[i:j:k]), cap, any use of a buffer but those above (Bytes,
// Truncate, handing it on but to a buffer pointer of the module's), slicing or comparing an array, a range over a map,
// writing to a map from outside or one that could be shared, clear, pointers to anything
// but a struct, an integer, a bool or a string, the address of a variable and
// assignments to fields or through pointers but as above, comparing two
// pointers but with nil, comparing structs,
// methods of what is not a struct with a pointer receiver or of a slice or a
// map type, method values, comparing two errors made in
// a function, wrapping, error types of the module,
// floating point, goroutines, channels, select, defer, recover,
// closures, function values but those local variables, type switches, goto and a label on anything
// but a loop or a switch,
// interface calls, generics, other package variables, cgo (a
// package with a file that imports "C" is not read at all, nor is a package
// that imports it), and a call of anything outside the module (the standard
// library included, but for the methods of a buffer and the calls of text.go).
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
//   - Statements are Assign, If, Return, Panic, For, While, Break and Continue,
//     the last two of the innermost loop. Blocks are flattened,
//     an if's init statement is hoisted in front of it, x op= y, x++ and x--
//     are ordinary Assigns, a switch is an if chain over a temporary that
//     holds the tag, a range over n is a For from 0 to n, and a bare return
//     names the results.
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
//     whose count is negative, an index or a slice of a string out of range,
//     and reaching a Panic.
//   - A string is its bytes: len is the number of bytes and s[i] a byte.
//   - An error is nil or a sentinel; a function whose last result is an error
//     crosses to Whisker as a Result, Err of the sentinel's message.
//   - A For is the first index at which its body returns, or none.
//   - At the boundary, an Int passed to a narrower integer parameter that does
//     not hold it is a defect, as the bridge's OverflowInt says.
package goreader

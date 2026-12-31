package goeffect

import (
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strings"
)

// stdPackage is what is known of a package of the standard library.
type stdPackage struct {
	// only are the functions, methods ("Type.Method") and variables known to
	// have no effect, and not those known of a package otherwise free of them,
	// which are not. Nothing in either says that all of the package is.
	only, not []string
	// changes are the functions that change what an argument leads to.
	changes func(name string) bool
}

func (p *stdPackage) knows(name string) bool {
	return p != nil && !slices.Contains(p.not, name) && (p.only == nil || slices.Contains(p.only, name))
}

func none(string) bool { return false }

func all(string) bool { return true }

func starting(prefixes ...string) func(string) bool {
	return func(name string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) })
	}
}

// stdPackages are the packages of the standard library a function without
// effects may use. None of what is listed reads or changes anything but its
// arguments, or gives another result for the same ones.
var stdPackages = map[string]*stdPackage{
	"bufio":            {changes: all},
	"bytes":            {changes: starting("NewBuffer", "NewReader", "Append")},
	"cmp":              {changes: none},
	"container/heap":   {changes: all},
	"container/list":   {changes: all},
	"container/ring":   {changes: all},
	"crypto/md5":       {only: []string{"Sum", "New", "Size", "BlockSize"}, changes: none},
	"crypto/sha1":      {only: []string{"Sum", "New", "Size", "BlockSize"}, changes: none},
	"crypto/sha256":    {only: []string{"Sum256", "Sum224", "New", "New224"}, changes: none},
	"crypto/sha512":    {only: []string{"Sum512", "Sum384", "Sum512_224", "Sum512_256", "New", "New384", "New512_224", "New512_256"}, changes: none},
	"encoding/ascii85": {changes: all},
	"encoding/base32":  {changes: all},
	"encoding/base64":  {changes: all},
	"encoding/binary":  {only: []string{"BigEndian", "LittleEndian", "PutUvarint", "PutVarint", "Uvarint", "Varint", "AppendUvarint", "AppendVarint", "littleEndian.*", "bigEndian.*"}, changes: all},
	"encoding/hex":     {changes: all},
	"errors":           {changes: starting("As")},
	"fmt":              {only: []string{"Append", "Appendf", "Appendln", "Errorf", "Fprint", "Fprintf", "Fprintln", "Sprint", "Sprintf", "Sprintln"}, changes: starting("Append", "Fprint")},
	"hash":             {changes: all},
	"hash/adler32":     {changes: none},
	"hash/crc32":       {changes: none},
	"hash/crc64":       {changes: none},
	"hash/fnv":         {changes: none},
	"html":             {changes: none},
	"io":               {not: []string{"Pipe"}, changes: all},
	"io/fs":            {only: []string{"SkipDir", "SkipAll", "ErrInvalid", "ErrPermission", "ErrExist", "ErrNotExist", "ErrClosed", "ValidPath"}, changes: none},
	"maps":             {only: []string{"Clone", "Copy", "Equal"}, changes: starting("Copy")},
	"math":             {changes: none},
	"math/big":         {not: []string{"Int.Rand", "Int.ProbablyPrime"}, changes: all},
	"math/bits":        {changes: none},
	"math/cmplx":       {changes: none},
	"net/url":          {not: []string{"URL.UnmarshalBinary"}, changes: none},
	"path":             {changes: none},
	"regexp":           {not: []string{"Regexp.SubexpNames", "Regexp.Longest", "Regexp.UnmarshalText"}, changes: starting("Append", "Expand", "MatchReader")},
	"regexp/syntax":    {changes: none},
	"slices":           {changes: starting("Sort", "Reverse", "Insert", "Delete", "Compact", "Grow", "Clip", "Replace", "Append")},
	"sort":             {changes: starting("Sort", "Stable", "Slice", "Ints", "Strings", "Float64s", "Reverse")},
	"strconv":          {changes: starting("Append")},
	"strings":          {changes: none},
	// Local, and a time made in it, are what the machine is set to.
	"time": {only: []string{"Date", "ParseDuration", "UTC", "FixedZone",
		"Duration.*", "Month.*", "Weekday.*", "Time.Add", "Time.AddDate", "Time.After", "Time.Before", "Time.Clock", "Time.Compare",
		"Time.Date", "Time.Day", "Time.Equal", "Time.Format", "Time.Hour", "Time.In", "Time.IsZero", "Time.Minute", "Time.Month",
		"Time.Nanosecond", "Time.Round", "Time.Second", "Time.String", "Time.Sub", "Time.Truncate", "Time.UTC", "Time.Unix", "Time.UnixMicro",
		"Time.UnixMilli", "Time.UnixNano", "Time.Weekday", "Time.Year", "Time.YearDay", "Time.ISOWeek", "Time.Zone"}, changes: none},
	"unicode":       {changes: none},
	"unicode/utf16": {changes: none},
	"unicode/utf8":  {changes: starting("Encode", "Append")},
}

// stillMethods are methods of an interface that do not change the value they
// are called on, as a type of the standard library has them.
var stillMethods = []string{"Error", "String", "GoString", "Is", "As", "Unwrap", "Len", "Less"}

// sliceMethods are the methods by which a type of the standard library that is a
// slice or a map changes what it holds.
var sliceMethods = []string{"Swap", "Sort", "Add", "Set", "Del"}

// staying are the types of the standard library whose methods with a pointer
// receiver do not change what it points at. None has a field that others reach.
var staying = []string{"regexp.Regexp", "strings.Replacer", "time.Location", "encoding/base64.Encoding",
	"encoding/base32.Encoding", "net/url.Userinfo"}

// looking are methods with a pointer receiver that only look at it, and do not
// give what it holds.
var looking = []string{"String", "Len", "Cap", "Available", "Size", "Cmp", "CmpAbs", "Sign", "IsInt64", "IsUint64", "Int64", "Uint64", "BitLen", "Text"}

// lookingAll are the types of the standard library whose methods with a pointer
// receiver only look at it, though its fields can be reached.
var lookingAll = []string{"net/url.URL", "net/url.Error", "strconv.NumError"}

// changesArgument reports whether the function or method name of p may change
// what an argument leads to.
func (p *stdPackage) changesArgument(name string) bool {
	_, method, isMethod := strings.Cut(name, ".")
	if !isMethod {
		return p.changes(name)
	}
	return p.changes(method) || fillsArgument(method)
}

// fillsArgument reports whether a method so named, of any type of the standard
// library that has it, may write to a slice, a writer or a reader it is given.
var fillsArgument = starting("Read", "Sum", "Append", "Put", "Encode", "Decode", "Fill", "Expand",
	"WriteTo", "WriteString", "MatchReader", "FindReader")

// readingMethods are methods of a type of the standard library that is a slice
// or a map, and that do not change it.
var readingMethods = []string{"Get", "Has", "Encode", "Len", "Less", "Search", "String", "ToLower", "ToTitle", "ToUpper"}

// IsStdPath reports whether path is one of the standard library: a module whose
// path starts as one is taken for it, and then refused.
func IsStdPath(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return stdRoots[first]
}

// stdRoots are the first parts of the paths of the standard library.
var stdRoots = map[string]bool{
	"archive": true, "bufio": true, "bytes": true, "cmp": true, "compress": true, "container": true, "context": true,
	"crypto": true, "database": true, "debug": true, "embed": true, "encoding": true, "errors": true, "expvar": true,
	"flag": true, "fmt": true, "go": true, "hash": true, "html": true, "image": true, "index": true, "io": true,
	"iter": true, "log": true, "maps": true, "math": true, "mime": true, "net": true, "os": true, "path": true,
	"plugin": true, "reflect": true, "regexp": true, "runtime": true, "slices": true, "sort": true, "strconv": true,
	"strings": true, "structs": true, "sync": true, "syscall": true, "testing": true, "text": true, "time": true,
	"unicode": true, "unique": true, "unsafe": true, "weak": true,
}

func stdStays(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && slices.Contains(staying, pkgPath(n)+"."+n.Obj().Name())
}

func stdVarKnown(v *types.Var) bool {
	return stdPackages[v.Pkg().Path()].knows(v.Name())
}

// stdKeeps reports whether fn, a method with a pointer receiver, leaves what
// that points at as it is.
func stdKeeps(fn *types.Func) bool {
	recv := deref(fn.Type().(*types.Signature).Recv().Type())
	n, ok := types.Unalias(recv).(*types.Named)
	return stdStays(recv) || slices.Contains(looking, fn.Name()) || ok && slices.Contains(lookingAll, pkgPath(n)+"."+n.Obj().Name())
}

// stdName is how fn is written in stdPackages, and how it is shown.
func stdName(fn *types.Func) (name, shown string) {
	name = fn.Name()
	recv := fn.Type().(*types.Signature).Recv()
	if recv != nil {
		if n, ok := types.Unalias(deref(recv.Type())).(*types.Named); ok {
			name = n.Obj().Name() + "." + name
		}
	}
	return name, fn.Pkg().Name() + "." + name
}

func stdKnown(fn *types.Func) bool {
	p := stdPackages[fn.Pkg().Path()]
	name, _ := stdName(fn)
	if p.knows(name) {
		return true
	}
	typ, _, isMethod := strings.Cut(name, ".")
	return p != nil && isMethod && !slices.Contains(p.not, name) && slices.Contains(p.only, typ+".*")
}

// givesKept reports whether fn gives memory that its package keeps, which others
// are given too: hash/crc32 and hash/crc64 make each table once.
func givesKept(fn *types.Func) bool { return fn.Name() == "MakeTable" }

// stdValue looks at fn, of the standard library, where it is not called by
// name: what it will be given is not known.
func (w *walk) stdValue(fn *types.Func, at string) {
	_, shown := stdName(fn)
	if !stdKnown(fn) {
		w.odd(at, "it uses %s, which is not known to have no side effects", shown)
		return
	}
	if givesKept(fn) {
		w.odd(at, "it uses %s as a value, and what is done with the table it gives is not known", shown)
		return
	}
	sig := fn.Type().(*types.Signature)
	name, _ := stdName(fn)
	for v := range sig.Params().Variables() {
		if foreignType(v.Type()) != "" || stdPackages[fn.Pkg().Path()].changesArgument(name) && holds(v.Type(), isReference) {
			w.odd(at, "it uses %s as a value, and what it is given is not known", shown)
			return
		}
	}
}

// stdCall looks at a call of fn, of the standard library: what it may do with
// its arguments.
func (w *walk) stdCall(it *item, fn *types.Func, call *ast.CallExpr) {
	at := it.p.at(call.Pos())
	_, shown := stdName(fn)
	known := stdKnown(fn)
	if !known {
		w.odd(at, "it calls %s, which is not known to have no side effects", shown)
		if !w.writesOnly {
			return
		}
	}
	path := fn.Pkg().Path()
	sig := fn.Type().(*types.Signature)
	if path == "fmt" {
		w.formatted(it, fn, call)
	}
	if givesKept(fn) && !it.lent[call] {
		w.roots.add(sig.Results().At(0).Type())
	}
	if path == "hash/crc32" || path == "hash/crc64" {
		for _, arg := range call.Args {
			it.lent[ast.Unparen(arg)] = true
		}
	}
	w.stdGiven(it, fn, call)
}

// stdGiven looks at what a call gives fn, of the standard library, which may be a
// method of what is in an interface.
func (w *walk) stdGiven(it *item, fn *types.Func, call *ast.CallExpr) {
	at := it.p.at(call.Pos())
	name, shown := stdName(fn)
	path := fn.Pkg().Path()
	sig := fn.Type().(*types.Signature)
	known := stdKnown(fn)
	changes := !known || stdPackages[path].changesArgument(name)
	for i, arg := range call.Args {
		var param types.Type
		switch last := sig.Params().Len() - 1; {
		case sig.Variadic() && i >= last && !call.Ellipsis.IsValid():
			param = sig.Params().At(last).Type().(*types.Slice).Elem()
		case i <= last:
			param = sig.Params().At(i).Type()
		default:
			// f(g()), where g gives more than one value.
			w.fail(at, "it gives %s the results of a call", shown)
			return
		}
		t := typeOf(it.p, arg)
		if _, isTuple := t.(*types.Tuple); isTuple {
			w.fail(at, "it gives %s the results of a call", shown)
			return
		}
		if holds(param, types.IsInterface) {
			w.handed(at, shown, t, methodsUsedBy(path))
		}
		if changes && !readsArgument(fn, i) && (path != "fmt" || i == 0) && isReference(t) && !isFuncOrChan(t) {
			if _, isPtr := t.Underlying().(*types.Interface); !isPtr {
				w.changes(it, arg)
			} else {
				if w.opaque == nil {
					w.opaque = &Effect{At: at, What: "it calls " + shown}
				}
				w.opaqueAny = w.opaqueAny || path == "sort" || path == "container/heap" || !known
				if path == "sort" && strings.HasPrefix(fn.Name(), "Slice") && w.swaps == nil {
					w.swaps = &Effect{At: at, What: "it calls " + shown}
				}
				w.assigns = w.assigns || !known && decodes(path, name)
			}
		}
	}
}

// decodes reports whether the function or method name of the package path may
// give what a pointer it is handed in an interface points at another value, of
// any type: one of reflect, or one that decodes into it.
func decodes(path, name string) bool {
	return path == "reflect" || slices.ContainsFunc([]string{"Unmarshal", "Decode", "Scan", "TextVar", "Swap"}, func(s string) bool { return strings.Contains(name, s) })
}

// methodsUsedBy are the methods the functions of a package call of a value of
// an interface they are given, or nil for any.
func methodsUsedBy(path string) []string {
	switch path {
	case "fmt":
		return []string{"Error", "String", "GoString", "Format", "Write", "Unwrap"}
	case "errors":
		return []string{"Error", "Is", "As", "Unwrap"}
	case "sort":
		return []string{"Len", "Less", "Swap"}
	case "container/heap":
		return []string{"Len", "Less", "Swap", "Push", "Pop"}
	}
	return nil
}

// handed notes that a value of type t is given to a function that may call the
// methods named of it, and of what it holds.
func (w *walk) handed(at, to string, t types.Type, names []string) {
	seen := map[types.Type]bool{}
	var hand func(t types.Type)
	hand = func(t types.Type) {
		if seen[t] || w.effect != nil {
			return
		}
		seen[t] = true
		if tp, ok := types.Unalias(t).(*types.TypeParam); ok {
			if !basicOnly(tp) {
				w.odd(at, "it gives %s a value whose type is not told", to)
			}
			return
		}
		if n, ok := types.Unalias(t).(*types.Named); ok {
			if iface, isIface := n.Underlying().(*types.Interface); isIface {
				w.mayCall(iface, names)
				if iface.NumMethods() == 0 {
					w.odd(at, "it gives %s a value whose type is not told", to)
				}
				return
			}
			if n.Obj().Pkg() != nil && w.isStd(n.Obj().Pkg()) {
				if stdPackages[pkgPath(n)] == nil {
					w.odd(at, "it gives %s a %s, which is not known to have no side effects", to, types.TypeString(t, (*types.Package).Name))
				}
				return
			}
			w.reachMethods(n, names)
		}
		switch u := t.Underlying().(type) {
		case *types.Interface:
			if u.NumMethods() == 0 {
				w.odd(at, "it gives %s a value whose type is not told", to)
				return
			}
			w.mayCall(u, names)
		case *types.Pointer:
			hand(u.Elem())
		case *types.Slice:
			hand(u.Elem())
		case *types.Array:
			hand(u.Elem())
		case *types.Map:
			hand(u.Key())
			hand(u.Elem())
		case *types.Struct:
			for f := range u.Fields() {
				hand(f.Type())
			}
		}
	}
	hand(t)
}

// basicOnly reports whether a type parameter stands for numbers and texts only,
// none of which has a method that is called.
func basicOnly(tp *types.TypeParam) bool {
	iface, ok := tp.Constraint().Underlying().(*types.Interface)
	if !ok || iface.NumEmbeddeds() == 0 {
		return false
	}
	for e := range iface.EmbeddedTypes() {
		u, ok := e.(*types.Union)
		if !ok {
			return false
		}
		for t := range u.Terms() {
			if _, ok := t.Type().(*types.Basic); !ok || t.Tilde() {
				return false
			}
		}
	}
	return true
}

// formatted looks at a call of a function of fmt for an address it would
// write, which differs from run to run.
func (w *walk) formatted(it *item, fn *types.Func, call *ast.CallExpr) {
	at := it.p.at(call.Pos())
	args := call.Args
	if strings.HasPrefix(fn.Name(), "Fprint") || strings.HasPrefix(fn.Name(), "Append") {
		args = args[1:]
	}
	var verbs []rune
	exact := true
	if strings.HasSuffix(fn.Name(), "f") && len(args) > 0 {
		format := it.p.info.Types[args[0]].Value
		args = args[1:]
		if format == nil || format.Kind() != constant.String {
			exact = false
		} else {
			verbs, exact = verbsOf(constant.StringVal(format))
		}
	} else {
		verbs = slices.Repeat([]rune{'v'}, len(args))
	}
	for i, arg := range args {
		t := typeOf(it.p, arg)
		if _, isBasic := t.Underlying().(*types.Basic); isBasic {
			continue
		}
		verb := '?'
		if exact && i < len(verbs) {
			verb = verbs[i]
		}
		if verb == '?' || verb == 'p' || verb == '#' || !tellsItself(t, verb) {
			w.odd(at, "it writes a %s with fmt.%s, which may write an address", types.TypeString(t, (*types.Package).Name), fn.Name())
			return
		}
	}
}

// tellsItself reports whether fmt writes a value of type t by verb without an
// address, and the same each time: a value with none in it, or one that says
// what it is written as. fmt sorts the keys of a map, which leaves those that
// are NaN in any order.
func tellsItself(t types.Type, verb rune) bool {
	hidden := holds(t, func(t types.Type) bool {
		switch u := t.Underlying().(type) {
		case *types.Pointer, *types.Interface:
			return true
		case *types.Map:
			return holds(u.Key(), isFloat)
		case *types.Struct:
			n, ok := types.Unalias(t).(*types.Named)
			return ok && IsStdPath(pkgPath(n))
		}
		return isFuncOrChan(t)
	})
	return !hidden || strings.ContainsRune("vsqwxXT", verb) && hasText(t)
}

func isFloat(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&(types.IsFloat|types.IsComplex) != 0
}

// hasText reports whether t has the method Error or String.
func hasText(t types.Type) bool {
	for _, name := range []string{"Error", "String"} {
		m, _, _ := types.LookupFieldOrMethod(t, false, nil, name)
		fn, ok := m.(*types.Func)
		if !ok {
			continue
		}
		sig := fn.Type().(*types.Signature)
		if sig.Params().Len() == 0 && sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type(), types.Typ[types.String]) {
			return true
		}
	}
	return false
}

// verbsOf reads the verbs of a format, one for each argument; '#' stands for
// one with that flag. ok is false for a format that takes its arguments in
// another way.
func verbsOf(format string) (verbs []rune, ok bool) {
	rs := []rune(format)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '%' {
			continue
		}
		sharp := false
		i++
		for i < len(rs) && strings.ContainsRune("+-# 0123456789.", rs[i]) {
			sharp = sharp || rs[i] == '#'
			i++
		}
		switch {
		case i == len(rs):
			return verbs, true
		case rs[i] == '*' || rs[i] == '[':
			return nil, false
		case rs[i] == '%':
		case sharp && rs[i] == 'v':
			verbs = append(verbs, '#')
		default:
			verbs = append(verbs, rs[i])
		}
	}
	return verbs, true
}

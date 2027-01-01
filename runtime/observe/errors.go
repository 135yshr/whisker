package observe

import (
	"reflect"
	"slices"
	"strings"
)

// Errors are what a caller can ask of an error besides its text: whether it is
// one of the sentinels, and whether one of the types is in its chain.
type Errors struct {
	// Sentinels are the exported error variables that both versions have.
	Sentinels []Sentinel
	// Types are, by import path, a dot and name, the exported error types that
	// both versions have, and what each is called.
	Types map[string]string
	// Opened are the types of the module, named as in Types, whose Is and
	// Unwrap may be called. Those of another module always may, since a
	// function that may lead to one that leaves the memory is not run, and those
	// of a type with no name never.
	Opened []string
}

// Sentinel is an exported error variable.
type Sentinel struct {
	Name string
	Err  error
}

// maxChain is how many errors of one chain are looked at.
const maxChain = 32

// which are the names of Errors that err is, sorted.
func which(err error, own Own) (names []string) {
	defer func() {
		if recover() != nil {
			names = nil
		}
	}()
	left := []error{err}
	for n := 0; len(left) > 0 && n < maxChain; n++ {
		e := left[0]
		left = left[1:]
		if e == nil {
			continue
		}
		t := reflect.TypeOf(e)
		compares := t.Comparable()
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		declared, args, generic := strings.Cut(strings.TrimSuffix(t.Name(), "]"), "[")
		key := t.PkgPath() + "." + declared
		if name, ok := own.Errors.Types[key]; ok {
			names = append(names, name)
		}
		// A type with no name may have the methods of one of the module.
		// One of a generic type is judged for type arguments that have no
		// method, as those of the language have none.
		open := own.Module == "" || t.PkgPath() != "" && t.PkgPath() != own.Module && !strings.HasPrefix(t.PkgPath(), own.Module+"/") ||
			slices.Contains(own.Errors.Opened, key) && (!generic || predeclared(args))
		is, _ := e.(interface{ Is(error) bool })
		for _, s := range own.Errors.Sentinels {
			if compares && reflect.TypeOf(s.Err) == reflect.TypeOf(e) && e == s.Err || open && is != nil && is.Is(s.Err) {
				names = append(names, s.Name)
			}
		}
		if !open {
			continue
		}
		switch x := e.(type) {
		case interface{ Unwrap() error }:
			left = append(left, x.Unwrap())
		case interface{ Unwrap() []error }:
			left = append(left, x.Unwrap()...)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// predeclared reports whether args, as reflect writes the arguments of a type,
// are all types of the language that hold nothing but themselves.
func predeclared(args string) bool {
	for arg := range strings.SplitSeq(args, ",") {
		switch arg {
		case "bool", "string", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "complex64", "complex128":
		default:
			return false
		}
	}
	return true
}

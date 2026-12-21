package rt

import (
	"fmt"
	"reflect"
	"runtime/debug"
	"strings"
	"sync"
)

// The Result the language predeclares: Ok(value) and Err(error), an ordinary
// sum like Option. Generated code and the interpreter build one of a program's
// own sums by the name of its variant, and these build the predeclared one the
// same way, so that a builtin or a Go call can answer with a value a match
// takes apart.

// Ok is the Result that holds v.
func Ok(v Value) Value {
	return NewVariant(SumResult, VariantOk, []string{"value"}, v)
}

// Err is the Result that holds the error e.
func Err(e Value) Value {
	return NewVariant(SumResult, VariantErr, []string{"error"}, e)
}

// HeldError is the Go error err held as a Whisker value: a String, its
// message, that keeps err, so that Go is handed err where it wants an error
// and ErrorIs compares err itself.
func HeldError(err error) Value {
	return &String{Val: err.Error(), origin: origin{err}, held: true}
}

// ErrorIs reports whether the Go error v holds is the one target holds, or
// wraps it: == of a Go error and a sentinel error. A value that holds no Go
// error is no error at all, and is not.
func ErrorIs(v, target Value) Value {
	err, ok := heldError(v)
	want, wok := heldError(target)
	return NewBool(ok && wok && errorIs(err, want))
}

// errorIs is errors.Is, but it calls the Is and Unwrap methods of the
// standard library's errors only (fmt.Errorf's %w, errors.Join, json's
// MarshalerError): an error of any other type, the program's own module
// included, is the target only when it is the target. A pure function runs
// no Go that was not read, and such a method was not; and verify reads the
// module's Go as wrapping no error.
func errorIs(err, target error) bool {
	for err != nil {
		if t := reflect.TypeOf(err); t.Comparable() && err == target {
			return true
		}
		if !fromStd(err) {
			return false
		}
		if x, ok := err.(interface{ Is(error) bool }); ok && x.Is(target) {
			return true
		}
		switch u := err.(type) {
		case interface{ Unwrap() error }:
			err = u.Unwrap()
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				if errorIs(e, target) {
					return true
				}
			}
			return false
		default:
			return false
		}
	}
	return false
}

// modules are the module paths the program was built from, its own first.
var modules = sync.OnceValue(func() []string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return nil
	}
	out := []string{info.Main.Path}
	for _, d := range info.Deps {
		out = append(out, d.Path)
	}
	return out
})

// fromStd reports whether err is of a type of the standard library: a named
// type of a package that is in no module the program was built from.
func fromStd(err error) bool {
	t := reflect.TypeOf(err)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	pkg := t.PkgPath()
	if pkg == "" || pkg == "main" {
		return false
	}
	mods := modules()
	if mods == nil {
		// Without build information, the standard library's paths are the
		// ones whose first element has no dot.
		first, _, _ := strings.Cut(pkg, "/")
		return !strings.Contains(first, ".")
	}
	for _, m := range mods {
		if m != "" && (pkg == m || strings.HasPrefix(pkg, m+"/")) {
			return false
		}
	}
	return true
}

// Text is v as text: a Go error held from Go becomes its message, with no Go
// error behind it, as a binding written String holds it.
func Text(v Value) Value {
	if s, ok := v.(*String); ok && s.held {
		return NewString(s.Val)
	}
	return v
}

// isHeldError reports whether s is a Go error HeldError made, rather than a
// value of a named Go string type that is an error, which is held as itself.
// It is marked where it is made: a Go error of a named string type returned
// as an error is held by HeldError, and its message need not be its text.
func isHeldError(s *String) bool {
	_, ok := s.from.(error)
	return ok && s.held
}

// heldError is the Go error v holds, if it holds one.
func heldError(v Value) (error, bool) {
	o, ok := v.(Origin)
	if !ok {
		return nil, false
	}
	err, ok := o.Origin().(error)
	return err, ok
}

// ErrOf is the Result of a failure that came from outside the program and has
// no type of its own: an Err that holds the text of the failure as a string.
// The error a Go function returned is held whole instead (HeldError).
func ErrOf(format string, args ...any) Value {
	return Err(NewString(fmt.Sprintf(format, args...)))
}

// tryStruct reads v as a variant of the predeclared Result or Option: the two
// things `?` is applied to.
func tryStruct(v Value) (*Struct, bool) {
	k, ok := v.(*Struct)
	if !ok {
		return nil, false
	}
	switch {
	case k.Sum == SumResult && (k.TypeName == VariantOk || k.TypeName == VariantErr) && len(k.FieldNames) == 1,
		k.Sum == SumOption && k.TypeName == VariantSome && len(k.FieldNames) == 1,
		k.Sum == SumOption && k.TypeName == VariantNone && len(k.FieldNames) == 0:
		return k, true
	}
	return nil, false
}

// IsErr reports whether v is an Err.
func IsErr(v Value) bool {
	k, ok := v.(*Struct)
	return ok && k.Sum == SumResult && k.TypeName == VariantErr && len(k.FieldNames) == 1
}

// TryIsErr is the test `?` makes of the value it is applied to: it is an Err or
// a None, the failure to pass on. A value that is neither a Result nor an
// Option is a defect, since `?` takes one of them.
func TryIsErr(v Value) bool {
	k, ok := tryStruct(v)
	if !ok {
		Defectf("error: %s needs %s or %s (%s, %s, %s or %s), got %s", "?", withArticle("Result"), withArticle("Option"),
			"Ok", "Err", "Some", "None", v.Type())
		return false
	}
	return k.TypeName == VariantErr || k.TypeName == VariantNone
}

// TryValue is the value inside the Ok or the Some that `?` was applied to.
func TryValue(v Value) Value {
	k, ok := tryStruct(v)
	if !ok || (k.TypeName != VariantOk && k.TypeName != VariantSome) {
		return Defectf("error: %s needs %s or %s to take the value out of, got %s", "?", withArticle("Ok"), withArticle("Some"), v.Type())
	}
	return k.Fields[k.FieldNames[0]]
}

// TryError is the error inside the Err that `?` was applied to; a None has none
// to give, and is handed on as it is.
func TryError(v Value) Value {
	k, ok := tryStruct(v)
	if !ok || (k.TypeName != VariantErr && k.TypeName != VariantNone) {
		return Defectf("error: %s needs %s or %s to take the error out of, got %s", "?", withArticle("Err"), withArticle("None"), v.Type())
	}
	if k.TypeName == VariantNone {
		return k
	}
	return k.Fields[k.FieldNames[0]]
}

// TryMapped is the error that `x ? f` passes on: f of the error an Err holds,
// and, for a None, which has none, what f makes with no arguments. A value that
// is not a function, such as a constructor with no fields, is the error itself.
func TryMapped(v, f Value) Value {
	k, ok := tryStruct(v)
	if !ok {
		return Defectf("error: %s needs %s or %s to take the error out of, got %s", "?", withArticle("Err"), withArticle("None"), v.Type())
	}
	if k.TypeName == VariantNone {
		if _, isFunc := f.(*Func); isFunc {
			return Call(f)
		}
		return f
	}
	return Call(f, k.Fields[k.FieldNames[0]])
}

// TryEnd is what `?` does to an Err or a None where there is no function to
// return it from, the top level of a program and a test: it ends the program,
// or fails the test, with the error reported. It reports as a failed assertion
// does, since both are the program saying that what it expected did not hold.
func TryEnd(e Value) Value {
	var msg string
	switch e := e.(type) {
	case *String:
		msg = "error: " + e.Val
	case *Struct:
		if e.Sum == SumOption && e.TypeName == VariantNone {
			msg = "error: ? met " + "None" + ", with no reason to give"
			break
		}
		msg = structuredMessage(e)
	default:
		msg = structuredMessage(e)
	}
	panic(AssertionFailure{Message: msg})
}

// withArticle puts "a" or "an" before a word: an Ok, a Result.
func withArticle(w string) string {
	if w != "" && strings.ContainsRune("AEIOUaeiou", rune(w[0])) {
		return "an " + w
	}
	return "a " + w
}

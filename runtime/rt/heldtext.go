package rt

import (
	"fmt"
	"hash/fnv"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The text of a Go value held whole.
//
// A pure function may ask for it (toString), so it runs no method of the value
// that was not found free of side effects: the String of a type named with
// ShownByString, and no other. The text of any other value is made of its type
// and its fields by reflection, so two values that differ in one do not read
// the same, and a contract that says they do is broken by a run.
//
// It is made when it is asked for, not when the value is read: most values held
// are never shown, and a large one costs as much as it holds.

// shownByString are the types, by their import path, a dot and their name,
// whose String is run to show a value of one: those the compiler judged (see
// package goeffect), and these of the standard library, whose String reads
// nothing but the value.
var shownByString = map[string]bool{
	"net/netip.Addr":     true,
	"net/netip.AddrPort": true,
	"net/netip.Prefix":   true,
	"crypto/x509.OID":    true,
}

// ShownByString says that the String method of each type named, by its import
// path, a dot and its name, has no side effect, so that it is what a value of
// the type held whole is shown as. The compiler writes a call of it for the types
// it judged, which runs before the program starts. It answers nothing of use.
func ShownByString(types ...string) struct{} {
	for _, t := range types {
		shownByString[t] = true
	}
	return struct{}{}
}

const (
	// maxHeldText is how many bytes of the text of a value are made at most,
	// and maxHeldDepth how deep it is read.
	maxHeldText  = 1 << 20
	maxHeldDepth = 20000
	// maxHeldShown is how much of it is shown.
	maxHeldShown = 400
)

// heldString is what v, held whole, is shown as within < and >.
func heldString(v any) string {
	t := reflect.TypeOf(v)
	name := t.String()
	if said, ok := saysItself(v, t); ok {
		return name + " " + said
	}
	fields := heldFields(v)
	switch {
	case fields == strings.TrimPrefix(name, "*"):
		return name
	case t.Kind() == reflect.Pointer && isHandle(t):
		// A client, a connection: what it keeps to itself is not written
		// out, as it may be a password or most of the program's memory.
		return name + " #" + digest(fields)
	case len(fields) > maxHeldShown:
		return name + " " + strings.ToValidUTF8(fields[:maxHeldShown], "") + "… #" + digest(fields)
	}
	return name + " " + fields
}

// HeldDigest tells apart the Go values held whole in v: it is made of their
// types and fields by reflection, and runs no method.
func HeldDigest(v *Opaque) string {
	if v.V == nil {
		return ""
	}
	return reflect.TypeOf(v.V).String() + " #" + digest(heldFields(v.V))
}

func digest(s string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%016x", h.Sum64())
}

// saysItself is what the String of v says, where it is known to have no side
// effect. A String that stops with a panic says nothing.
func saysItself(v any, t reflect.Type) (said string, ok bool) {
	if t.Kind() == reflect.Pointer {
		if reflect.ValueOf(v).IsNil() {
			return "", false
		}
		t = t.Elem()
	}
	if t.Name() == "" || !shownByString[t.PkgPath()+"."+t.Name()] {
		return "", false
	}
	s, isStringer := v.(fmt.Stringer)
	if !isStringer {
		return "", false
	}
	defer func() {
		if recover() != nil {
			said, ok = "", false
		}
	}()
	return s.String(), true
}

// heldFields is the text of the fields of v, or of the value it is.
func heldFields(v any) string {
	w := heldWriter{left: new(maxHeldText), path: map[container]int{}}
	w.write(reflect.ValueOf(v))
	return w.String()
}

type heldWriter struct {
	strings.Builder
	depth int
	// left is how many bytes may still be written, shared with the writers of
	// the entries of a map. Once it is below zero nothing more is read.
	left *int
	// path is the pointers, maps and slices being written, and how deep each
	// is: one met again within itself is written as how far up it is.
	path map[container]int
}

func (w *heldWriter) put(s string) {
	*w.left -= len(s)
	w.WriteString(s)
}

// enter notes that what the reference rv leads to is being written, unless it
// is already.
func (w *heldWriter) enter(rv reflect.Value) (leave func(), entered bool) {
	key := container{t: rv.Type(), p: rv.Pointer()}
	if rv.Kind() == reflect.Slice {
		key.n = rv.Len()
	}
	if at, open := w.path[key]; open {
		w.put("^" + strconv.Itoa(w.depth-at))
		return nil, false
	}
	w.path[key] = w.depth
	return func() { delete(w.path, key) }, true
}

func (w *heldWriter) write(rv reflect.Value) {
	if *w.left < 0 || w.depth >= maxHeldDepth {
		w.put("…")
		return
	}
	w.depth++
	defer func() { w.depth-- }()
	switch rv.Kind() {
	case reflect.Invalid:
		w.put("nil")
	case reflect.Bool:
		w.put(strconv.FormatBool(rv.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		w.put(strconv.FormatInt(rv.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		w.put(strconv.FormatUint(rv.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		w.put(strconv.FormatFloat(rv.Float(), 'g', -1, rv.Type().Bits()))
	case reflect.Complex64, reflect.Complex128:
		w.put(strconv.FormatComplex(rv.Complex(), 'g', -1, rv.Type().Bits()))
	case reflect.String:
		w.text(rv.String())
	case reflect.Interface:
		if rv.IsNil() {
			w.put("nil")
			return
		}
		// What it holds is not told by the type of the field.
		w.put(rv.Elem().Type().String() + " ")
		w.write(rv.Elem())
	case reflect.Pointer:
		w.pointer(rv)
	case reflect.Slice, reflect.Array:
		w.elements(rv)
	case reflect.Map:
		w.entries(rv)
	case reflect.Struct:
		w.fields(rv)
	default:
		// A function, a channel, or an address, which differs from run to
		// run: its type, or that there is none.
		if k := rv.Kind(); (k == reflect.Func || k == reflect.Chan) && rv.IsNil() {
			w.put("nil")
			return
		}
		w.put(rv.Type().String())
	}
}

func (w *heldWriter) text(s string) {
	if len(s) > *w.left {
		s = s[:max(*w.left, 0)]
		*w.left = -1
	}
	w.put(strconv.Quote(s))
}

func (w *heldWriter) pointer(rv reflect.Value) {
	if rv.IsNil() {
		w.put("nil")
		return
	}
	switch t := rv.Type().Elem(); {
	case t == locationType && rv.Pointer() == reflect.ValueOf(time.Local).Pointer():
		// It is read when it is first used, so its fields change.
		w.text("Local")
		return
	case t.PkgPath() == "internal/abi" || t.PkgPath() == "reflect":
		// A type, as the program that was built has it.
		w.put(rv.Type().String())
		return
	}
	leave, ok := w.enter(rv)
	if !ok {
		return
	}
	defer leave()
	w.write(rv.Elem())
}

func (w *heldWriter) elements(rv reflect.Value) {
	if rv.Kind() == reflect.Slice {
		if rv.Len() == 0 {
			w.put("[]") // a nil one holds what an empty one does
			return
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			w.text(string(rv.Slice(0, min(rv.Len(), maxHeldText+1)).Bytes()))
			return
		}
		leave, ok := w.enter(rv)
		if !ok {
			return
		}
		defer leave()
	}
	w.put("[")
	for i := 0; i < rv.Len() && *w.left >= 0; i++ {
		if i > 0 {
			w.put(", ")
		}
		w.write(rv.Index(i))
	}
	w.put("]")
}

// entries writes a map with its entries in the order of their text, which is
// the same on every run. Go gives them in any order, so where not all of them
// can be written none is: whether they can does not depend on the order.
func (w *heldWriter) entries(rv reflect.Value) {
	if rv.Len() == 0 {
		w.put("{}")
		return
	}
	leave, ok := w.enter(rv)
	if !ok {
		return
	}
	defer leave()
	entries := make([]string, 0, min(rv.Len(), 1024))
	for it := rv.MapRange(); it.Next() && *w.left >= 0; {
		one := heldWriter{depth: w.depth, left: w.left, path: w.path}
		one.write(it.Key())
		one.put(": ")
		one.write(it.Value())
		entries = append(entries, one.String())
	}
	if *w.left < 0 {
		w.put(fmt.Sprintf("{… %d entries}", rv.Len()))
		return
	}
	slices.Sort(entries)
	w.WriteString("{" + strings.Join(entries, ", ") + "}") // counted already
}

func (w *heldWriter) fields(rv reflect.Value) {
	t := rv.Type()
	if guarded(t) {
		w.put(t.String())
		return
	}
	if t == bigIntType {
		if n := bigIntOf(rv); n != nil {
			w.put(n.String())
			return
		}
	}
	w.put("{")
	for i := 0; i < t.NumField() && *w.left >= 0; i++ {
		if i > 0 {
			w.put(", ")
		}
		w.put(t.Field(i).Name + ": ")
		w.write(rv.Field(i))
	}
	w.put("}")
}

var (
	locationType = reflect.TypeFor[time.Location]()
	bigIntType   = reflect.TypeFor[big.Int]()
)

// guarded reports whether a struct has a lock, an atomic or a channel among its
// fields: another goroutine may then be changing the rest, and reading a map
// that is changed ends the program. It is shown as its type.
func guarded(t reflect.Type) bool {
	shared := func(t reflect.Type) bool {
		p := t.PkgPath()
		return t.Kind() == reflect.Chan || p == "sync" || p == "sync/atomic"
	}
	if shared(t) {
		return true
	}
	for f := range t.Fields() {
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Array {
			ft = ft.Elem()
		}
		if shared(ft) {
			return true
		}
	}
	return false
}

// bigIntOf is the number the fields of a big.Int spell, whose words are as wide
// as the system's, or nil where they are not the fields known here.
func bigIntOf(rv reflect.Value) *big.Int {
	neg, abs := rv.FieldByName("neg"), rv.FieldByName("abs")
	if neg.Kind() != reflect.Bool || abs.Kind() != reflect.Slice || abs.Type().Elem() != reflect.TypeFor[big.Word]() ||
		abs.Len() > maxHeldText/64 {
		return nil // the text of a long one takes time in the square of it
	}
	words := make([]big.Word, abs.Len())
	for i := range words {
		words[i] = big.Word(abs.Index(i).Uint())
	}
	n := new(big.Int).SetBits(words)
	if neg.Bool() {
		n.Neg(n)
	}
	return n
}

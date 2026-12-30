package rt

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"io"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"time"
)

// The text of a Go value held whole.
//
// A pure function may ask for it (toString), so it runs no method of the value
// that was not found free of side effects: the String of a type named with
// ShownByString, and no other. Any other value is shown as its type and a digest
// of its fields, which are read by reflection: two values that differ in one do
// not read the same, so a contract that says they do is broken by a run. What
// the fields hold is not shown, since a value may keep a secret in them, and may
// have the String to hide it.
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
	// maxHeldRead is how many bytes of what a value holds are read at most, and
	// maxHeldDepth how deep it is read.
	maxHeldRead  = 1 << 20
	maxHeldDepth = 20000
)

// heldString is what v, held whole, is shown as within < and >.
func heldString(v any) string {
	t := reflect.TypeOf(v)
	if said, ok := saysItself(v, t); ok {
		return t.String() + " " + said
	}
	return digested(v)
}

// HeldDigest tells apart the Go values held whole in v: it is made of their
// types and fields by reflection, and runs no method.
func HeldDigest(v *Opaque) string {
	if v.V == nil {
		return ""
	}
	return digested(v.V)
}

// digested is the type of v and a digest of what it holds, or the type alone
// where that is not to be read (see heldReader.shared) or is nothing that can be.
func digested(v any) string {
	name := reflect.TypeOf(v).String()
	switch reflect.TypeOf(v).Kind() {
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return name
	}
	r := heldReader{Hash: sha256.New(), left: new(maxHeldRead), shared: new(false), path: map[container]int{}, guards: map[reflect.Type]bool{}}
	r.read(reflect.ValueOf(v))
	if *r.shared {
		return name
	}
	return fmt.Sprintf("%s #%x", name, r.Sum(nil)[:8])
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

// heldReader writes what a value holds to a digest. Each part is written so that
// where it ends is known, and the same on every run and system.
type heldReader struct {
	hash.Hash
	depth int
	// pointed says that a pointer or an interface led to what is read.
	pointed bool
	// left is how many bytes may still be read, shared with the readers of the
	// entries of a map. Once it is below zero nothing more is read.
	left *int
	// shared says that the value has no digest: it holds what another goroutine
	// may be changing, or a map with more in it than is read (see entries).
	// Reading a map that is being changed ends the program, and no recover
	// stops that, so nothing more is read.
	shared *bool
	// path is the pointers, maps and slices being read, and how deep each is:
	// one met again within itself is written as how far up it is.
	path map[container]int
	// guards are the types looked through for a lock.
	guards map[reflect.Type]bool
}

func (r *heldReader) done() bool { return *r.left < 0 || *r.shared }

// put writes s, after what it is and how long.
func (r *heldReader) put(what, s string) {
	if len(s) > *r.left {
		s = s[:max(*r.left, 0)]
		*r.left = -1
	} else {
		*r.left -= len(what) + 8 + len(s)
	}
	_, _ = io.WriteString(r, what)
	r.number(uint64(len(s)))
	_, _ = io.WriteString(r, s)
}

func (r *heldReader) number(n uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], n)
	_, _ = r.Write(b[:])
}

// enter notes that what the reference rv leads to is being read, unless it is
// already.
func (r *heldReader) enter(rv reflect.Value) (leave func(), entered bool) {
	key := container{t: rv.Type(), p: rv.Pointer()}
	if rv.Kind() == reflect.Slice {
		key.n = rv.Len()
	}
	if at, open := r.path[key]; open {
		r.put("^", fmt.Sprint(r.depth-at))
		return nil, false
	}
	r.path[key] = r.depth
	return func() { delete(r.path, key) }, true
}

func (r *heldReader) read(rv reflect.Value) {
	if r.done() || r.depth >= maxHeldDepth {
		r.put("…", "")
		return
	}
	r.depth++
	defer func() { r.depth-- }()
	switch rv.Kind() {
	case reflect.Invalid:
		r.put("nil", "")
	case reflect.String:
		r.put("text", rv.String())
	case reflect.Interface, reflect.Pointer:
		r.pointer(rv)
	case reflect.Slice, reflect.Array:
		r.elements(rv)
	case reflect.Map:
		r.entries(rv)
	case reflect.Struct:
		r.fields(rv)
	case reflect.Uintptr, reflect.UnsafePointer:
		// An address, which differs from run to run.
		r.put("address", "")
	case reflect.Func, reflect.Chan:
		r.put(rv.Type().String(), fmt.Sprint(rv.IsNil()))
	default:
		r.put("is", plainText(rv))
	}
}

// plainText is the text of a number or a Bool, whatever methods its type has.
func plainText(rv reflect.Value) string {
	switch {
	case rv.CanInt():
		return fmt.Sprint(rv.Int())
	case rv.CanUint():
		return fmt.Sprint(rv.Uint())
	case rv.CanFloat():
		return fmt.Sprint(rv.Float())
	case rv.CanComplex():
		return fmt.Sprint(rv.Complex())
	}
	return fmt.Sprint(rv.Bool())
}

// pointer reads what a pointer or an interface leads to.
func (r *heldReader) pointer(rv reflect.Value) {
	if rv.IsNil() {
		r.put("nil", "")
		return
	}
	if rv.Kind() == reflect.Interface {
		// What it holds is not told by the type of the field.
		r.put("type", rv.Elem().Type().String())
	} else {
		switch t := rv.Type().Elem(); {
		case t == locationType && rv.Pointer() == reflect.ValueOf(time.Local).Pointer():
			// It is read when it is first used, so its fields change.
			r.put("local", "")
			return
		case ofTypes(t):
			// A type, as the program that was built has it.
			r.put("types", "")
			return
		}
		leave, ok := r.enter(rv)
		if !ok {
			return
		}
		defer leave()
	}
	was := r.pointed
	r.pointed = true
	r.read(rv.Elem())
	r.pointed = was
}

func (r *heldReader) elements(rv reflect.Value) {
	if rv.Kind() == reflect.Slice && rv.Len() > 0 { // a nil one holds what an empty one does
		if rv.Type().Elem() == wordType {
			r.put("number", string(numberOf(rv)))
			return
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			r.put("text", string(rv.Slice(0, min(rv.Len(), maxHeldRead+1)).Bytes()))
			return
		}
		leave, ok := r.enter(rv)
		if !ok {
			return
		}
		defer leave()
	}
	r.put("list", "")
	r.number(uint64(rv.Len()))
	for i := 0; i < rv.Len() && !r.done(); i++ {
		r.read(rv.Index(i))
	}
}

// entries reads a map, with its entries in the order of their digests, which is
// the same on every run. Go gives them in any order, so where not all of them
// can be read the value has no digest: which were read, and whether one of them
// is shared, would turn on the order.
func (r *heldReader) entries(rv reflect.Value) {
	if r.pointed || r.guarded(rv.Type()) {
		// What a pointer leads to may be known to another goroutine, which
		// keeps to a lock that is not seen from here.
		*r.shared = true
		return
	}
	r.put("map", "")
	r.number(uint64(rv.Len()))
	if rv.Len() == 0 {
		return
	}
	leave, ok := r.enter(rv)
	if !ok {
		return
	}
	defer leave()
	entries := make([]string, 0, min(rv.Len(), 1024))
	for it := rv.MapRange(); it.Next() && !r.done(); {
		one := *r
		one.Hash = sha256.New()
		one.read(it.Key())
		one.read(it.Value())
		entries = append(entries, string(one.Sum(nil)))
	}
	if r.done() {
		*r.shared = true
		return
	}
	slices.Sort(entries)
	for _, e := range entries {
		_, _ = io.WriteString(r, e)
	}
}

func (r *heldReader) fields(rv reflect.Value) {
	t := rv.Type()
	if r.guarded(t) {
		*r.shared = true
		return
	}
	r.put("struct", "")
	for i := 0; i < t.NumField() && !r.done(); i++ {
		f := rv.Field(i)
		if t == floatType && f.Kind() == reflect.Slice && f.Type().Elem() == wordType {
			// Its digits begin at the first word, so where a word is wider
			// more zeros are after them.
			r.put("digits", strings.TrimRight(string(numberOf(f)), "\x00"))
			continue
		}
		r.read(f)
	}
}

var (
	locationType = reflect.TypeFor[time.Location]()
	floatType    = reflect.TypeFor[big.Float]()
	wordType     = reflect.TypeFor[big.Word]()
)

// ofTypes reports whether t is of the packages that say what a type is.
func ofTypes(t reflect.Type) bool { return t.PkgPath() == "internal/abi" || t.PkgPath() == "reflect" }

// guarded reports whether a value of type t has a lock, an atomic or a channel,
// in it or where a pointer in it leads: another goroutine may then be changing the
// rest. What an interface holds is looked at when it is read.
func (r *heldReader) guarded(t reflect.Type) bool {
	if known, ok := r.guards[t]; ok {
		return known // or being looked at
	}
	r.guards[t] = false
	r.guards[t] = r.hasGuard(t)
	return r.guards[t]
}

func (r *heldReader) hasGuard(t reflect.Type) bool {
	if p := t.PkgPath(); p == "sync" || p == "sync/atomic" {
		return true
	}
	if ofTypes(t) {
		return false
	}
	switch t.Kind() {
	case reflect.Chan:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return r.guarded(t.Elem())
	case reflect.Map:
		return r.guarded(t.Key()) || r.guarded(t.Elem())
	case reflect.Struct:
		for f := range t.Fields() {
			if r.guarded(f.Type) {
				return true
			}
		}
	}
	return false
}

// numberOf is the bytes of a number that a slice of words holds, the highest
// first, whatever the width of a word is.
func numberOf(rv reflect.Value) []byte {
	words := make([]big.Word, rv.Len())
	for i := range words {
		words[i] = big.Word(rv.Index(i).Uint())
	}
	return new(big.Int).SetBits(words).Bytes()
}

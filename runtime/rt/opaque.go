package rt

import (
	"fmt"
	"reflect"
)

// Opaque carries a Go value that Whisker has no shape for.
//
// A Go library is rarely a set of functions over plain data. It hands back a
// client, a connection, a handle — something to call the next function on. With
// nowhere to put such a thing, every library had to be wrapped by hand, in Go,
// before Whisker could reach it. Held opaquely it can be passed straight back into
// the next call, and the wrapping stops being necessary.
//
// Whisker can do nothing with what is inside but carry it. That is the point: it
// does not have to understand a *sts.Client to hold one.
type Opaque struct {
	// What names the thing for a reader, since its own type name is Go's and
	// often says little.
	What string
	V    any
	// told says that V is what the value is, not a part of one that is read,
	// so that its text tells it from another of its type (see heldString).
	told bool
}

// NewOpaque wraps a Go value so Whisker can hold it.
func NewOpaque(what string, v any) *Opaque { return &Opaque{What: what, V: v} }

// held is a Go value read whole from Go.
func held(v any) *Opaque { return &Opaque{What: reflect.TypeOf(v).String(), V: v, told: true} }

func (o *Opaque) Type() string { return "Opaque" }

func (o *Opaque) String() string {
	if o.told && o.V != nil {
		return "<" + heldString(o.V) + ">"
	}
	return o.name()
}

// name names the value by its type, for a message: it does not read it.
func (o *Opaque) name() string {
	if o.What != "" {
		return fmt.Sprintf("<%s>", o.What)
	}
	return fmt.Sprintf("<%T>", o.V)
}

// IsTruthy reports whether anything is being held. A handle that failed to be
// made is nothing, and reads as false.
func (o *Opaque) IsTruthy() bool { return o.V != nil }

// AsOpaque reads v as a held Go value.
func AsOpaque(v Value) (*Opaque, bool) {
	o, ok := v.(*Opaque)
	return o, ok
}

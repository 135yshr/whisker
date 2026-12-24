package rt

import (
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// ModelState is the state of a model of a Go interface, held by the Go value
// that implements the interface with the model's functions, while a Go
// function calls it.
//
// It is the first field of that value's struct, which heldModel relies on.
type ModelState struct {
	// calls is held while a call that was given the state runs, so that two at
	// once of one value (parMap) each have their own; caller is the goroutine
	// that holds it.
	calls  sync.Mutex
	caller atomic.Uint64

	mu    sync.Mutex
	state Value
	// running is set while such a call runs.
	running bool
	// ended is the first panic of a method that ends the program.
	ended any
}

// Keep is deferred by each method of a model. A broken contract, a defect, a
// failed assertion or an exit ends the program even when the Go that called
// the method recovers it, so the panic is noted for CallGoModel to raise again.
func (m *ModelState) Keep() {
	r := recover()
	switch r.(type) {
	case nil:
		return
	case *Violation, AssertionFailure, ExitSignal:
		m.mu.Lock()
		if m.ended == nil {
			m.ended = r
		}
		m.mu.Unlock()
	}
	panic(r)
}

// Step calls fn, the model function named what, with the state and args. The
// state it gives replaces the one held, and its result is answered. Go that
// calls it when no call was given the state, as a method of a struct that holds
// a struct that holds the interface does, ends the program: there is no state.
func (m *ModelState) Step(what string, fn Value, args ...Value) Value {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.running {
		Defectf("error: Go called the model function %s outside a call that was given the state of the model", what)
	}
	out, ok := Call(fn, append([]Value{m.state}, args...)...).(*Tuple)
	if !ok || len(out.Elems) != 2 {
		Defectf("error: the model function %s did not answer (state, result)", what)
	}
	m.state = out.Elems[0]
	return out.Elems[1]
}

// CallGoModel calls a Go function that takes a modeled interface: args[at] is
// the state the model starts from, and impl, which keeps it in m, is passed in
// its place. It answers (the state afterwards, what the call answered). shape
// is where that answer holds a Rune (see Runes), and "" when it holds none.
func CallGoModel(what string, fn, impl any, m *ModelState, at int, shape string, args ...Value) Value {
	state := args[at]
	args[at] = NewOpaque("model", impl)
	return m.during(what, state, shape, func() Value { return CallGo(what, fn, args...) })
}

// CallHeldModel calls a Go function or method given a struct that holds a
// modeled interface in a field: args[at] is the state the model starts from,
// which Go is not given, and args[at-1] the struct, the receiver of a method.
// call makes the call with the other arguments. iface is the interface, its
// import path, a dot and its name, and impl a nil of the type that implements
// it with the model. It answers what CallGoModel does; where the field is nil,
// the state is as it was.
func CallHeldModel(what string, impl any, iface string, at int, shape string, call func(args []Value) Value, args ...Value) Value {
	state := args[at]
	m := heldModel(what, args[at-1], iface, reflect.TypeOf(impl))
	args = slices.Delete(args, at, at+1)
	if m == nil {
		out := call(args)
		if shape != "" {
			out = Runes(out, shape)
		}
		return NewTuple(state, out)
	}
	return m.during(what, state, shape, func() Value { return call(args) })
}

// heldModel finds the state of the model in the field of the Go struct v that
// is the interface iface: the value there is of the type impl, which starts
// with it. It is nil where the field is.
func heldModel(what string, v Value, iface string, impl reflect.Type) *ModelState {
	var from any
	if o, ok := AsOpaque(v); ok {
		from = o.V
	} else if o, ok := v.(Origin); ok {
		from = o.Origin()
	}
	rv := reflect.ValueOf(from)
	for rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil
	}
	for i := range rv.NumField() {
		f := rv.Field(i)
		if t := f.Type(); f.Kind() != reflect.Interface || t.PkgPath()+"."+t.Name() != iface || f.IsNil() {
			continue
		}
		if f.Elem().Type() != impl {
			Defectf("error: %s was given a state, but the field %s of %s holds a %s, not the model of %s: a struct is made with the model by a function that takes the interface and keeps it as it is",
				what, rv.Type().Field(i).Name, rv.Type(), f.Elem().Type(), f.Type())
		}
		return (*ModelState)(f.Elem().UnsafePointer())
	}
	return nil
}

// during runs call with state as the one the model functions are given, and
// answers (the state afterwards, what call answered).
func (m *ModelState) during(what string, state Value, shape string, call func() Value) Value {
	me := goroutineID()
	if !m.calls.TryLock() {
		if m.caller.Load() == me {
			Defectf("error: %s was called while a call with the same model runs, from a function that call reached: there is one state for each", what)
		}
		m.calls.Lock()
	}
	m.caller.Store(me)
	defer m.calls.Unlock()
	defer m.caller.Store(0)
	m.mu.Lock()
	m.state, m.running, m.ended = state, true, nil
	m.mu.Unlock()
	// Deferred, so that it also stands in for what Go panics with after
	// recovering.
	defer func() {
		m.mu.Lock()
		ended := m.ended
		m.running = false
		m.mu.Unlock()
		if ended != nil {
			panic(ended)
		}
	}()
	out := call()
	if shape != "" {
		out = Runes(out, shape)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return NewTuple(m.state, out)
}

// goroutineID is the number of the goroutine that calls it, which a stack
// trace starts with ("goroutine 7 [running]:"). It only tells a call that
// would wait for itself from one that waits for another goroutine.
func goroutineID() uint64 {
	var buf [64]byte
	line := strings.TrimPrefix(string(buf[:runtime.Stack(buf[:], false)]), "goroutine ")
	number, _, _ := strings.Cut(line, " ")
	id, err := strconv.ParseUint(number, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// ModelValue is the Go value of v, a result of the model function what.
func ModelValue[T any](what string, v Value) T {
	var out T
	gv, err := toGo(v, reflect.TypeFor[T]())
	if err != nil {
		Defectf("error: the result of the model function %s: %v", what, err)
	}
	reflect.ValueOf(&out).Elem().Set(gv)
	return out
}

// ModelResult takes apart the Result the model function what answered: the
// value of an Ok, or the Go error an Err holds.
func ModelResult(what string, v Value) (Value, error) {
	s, ok := v.(*Struct)
	if !ok || s.Sum != SumResult || len(s.FieldNames) != 1 {
		Defectf("error: the model function %s did not answer a Result", what)
	}
	held := s.Fields[s.FieldNames[0]]
	if s.TypeName == VariantOk {
		return held, nil
	}
	err, isError := heldError(held)
	// An error variable of a package outside the program's module is held as
	// the Go value it is.
	if o, opaque := held.(*Opaque); opaque {
		err, isError = o.V.(error)
	}
	if !isError {
		Defectf("error: the model function %s answered an Err that is not a Go error: %s", what, held)
	}
	return nil, err
}

// ModelElem is the element at i of the tuple the model function what answered
// for a method with several results.
func ModelElem(what string, v Value, i int) Value {
	t, ok := v.(*Tuple)
	if !ok || i >= len(t.Elems) {
		Defectf("error: the model function %s did not answer a tuple", what)
	}
	return t.Elems[i]
}

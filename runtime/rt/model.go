package rt

import (
	"reflect"
	"sync"
)

// ModelState is the state of a model of a Go interface, held by the Go value
// that implements the interface with the model's functions, while a Go
// function calls it.
type ModelState struct {
	mu    sync.Mutex
	state Value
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
// state it gives replaces the one held, and its result is answered.
func (m *ModelState) Step(what string, fn Value, args ...Value) Value {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	m.state = args[at]
	args[at] = NewOpaque("model", impl)
	// Deferred, so that it also stands in for what Go panics with after
	// recovering.
	defer func() {
		m.mu.Lock()
		ended := m.ended
		m.mu.Unlock()
		if ended != nil {
			panic(ended)
		}
	}()
	out := CallGo(what, fn, args...)
	if shape != "" {
		out = Runes(out, shape)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return NewTuple(m.state, out)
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

package rt

import (
	"iter"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
)

// sortedKeys returns a basket's keys in order.
//
// Go randomizes map iteration, so walking a basket in its own order would make
// a program's output differ run to run. Sorting costs a little and buys a
// program that can be tested.
func sortedKeys(m *Map) []string {
	keys := make([]string, 0, len(m.Items))
	for k := range m.Items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Keys lists a basket's keys as strings, in sorted order, so that a program
// walks a basket the same way twice. The value of a key is one lookup away.
func Keys(v Value) Value {
	m, ok := v.(*Map)
	if !ok {
		return Defect("Hiss! %s requires a Basket, got %s, nya~", "keys", v.Type())
	}
	keys := sortedKeys(m)
	out := make([]Value, len(keys))
	for i, k := range keys {
		out[i] = NewString(k)
	}
	return NewList(out...)
}

// Iter returns an iterator over the list items.
func (l *List) Iter() iter.Seq[Value] {
	return func(yield func(Value) bool) {
		for _, item := range l.Items {
			if !yield(item) {
				return
			}
		}
	}
}

// requireList returns the value as *List, or a defect if it's not a list. A
// failure is not a list: it has to be handled before it is used as one.
func requireList(name string, v Value) *List {
	l, ok := v.(*List)
	if !ok {
		Defect("Hiss! %s requires a List, got %s, nya~", name, v.Type())
	}
	return l
}

// requireFunc returns the value as *Func, or a defect if it's not callable.
func requireFunc(name string, v Value) *Func {
	fn, ok := v.(*Func)
	if !ok {
		Defect("Hiss! %s requires a Func, got %s, nya~", name, v.Type())
	}
	return fn
}

// MapList maps a function over a list (like map).
func MapList(lst, fn Value) Value { return mapAs("map", lst, fn) }

// ParMapInOrder is ParMap one element after another, on the calling goroutine:
// the same answer, the same defect at the same position. The interpreter runs
// parMap with it, since what it walks is not shared between goroutines.
func ParMapInOrder(lst, fn Value) Value { return mapAs(parMapWord, lst, fn) }

// mapAs is map, with its messages naming the builtin by the given word.
func mapAs(word string, lst, fn Value) Value {
	l := requireList(word, lst)
	f := requireFunc(word, fn)
	result := make([]Value, 0, l.Len())
	for v := range l.Iter() {
		// A failure the function answers with is an element like any other:
		// each is a result of its own, to be handled where it is used.
		result = append(result, callWithArity(word, f, v))
	}
	return NewList(result...)
}

// parMapWord is the name parMap's messages give.
const parMapWord = "parMap"

// ParMap maps a function over a list as MapList does, with the elements shared
// among up to GOMAXPROCS goroutines. It answers exactly what MapList answers,
// element by element, in order: each result is written to its own index, and a
// failure the function answers with is an element like any other.
//
// A defect in a worker does not end the program from that goroutine. The
// worker recovers it and records the index, and when every worker is done the
// function is called again here, on the calling goroutine, for the lowest index
// that failed. The function is pure, so that call raises the same defect — the
// one MapList would have raised first — with its position and the usual exit.
func ParMap(lst, fn Value) Value {
	l := requireList(parMapWord, lst)
	f := requireFunc(parMapWord, fn)
	n := l.Len()
	if n == 0 {
		return NewList()
	}
	items := l.Items
	from := Where()
	result := make([]Value, n)

	var (
		next    atomic.Int64 // the next index to hand out
		mu      sync.Mutex
		failed  = n // the lowest index that failed; n while none has
		problem any // what that index's panic carried
		wg      sync.WaitGroup
	)
	run := func(i int) {
		defer func() {
			if r := recover(); r != nil {
				mu.Lock()
				if i < failed {
					failed, problem = i, r
				}
				mu.Unlock()
			}
		}()
		result[i] = callWithArity(parMapWord, f, items[i])
	}
	for range min(runtime.GOMAXPROCS(0), n) {
		wg.Go(func() {
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				mu.Lock()
				// Indices are handed out in order, so once one has failed
				// every index after it is past the defect that will be raised.
				skip := i > failed
				mu.Unlock()
				if skip {
					return
				}
				run(i)
			}
		})
	}
	wg.Wait()

	Here(from)
	if failed < n {
		callWithArity(parMapWord, f, items[failed])
		// The function is pure, so the call above panics as the worker's did.
		// Should it not, the worker's own panic is still the answer.
		panic(problem)
	}
	return NewList(result...)
}

// Filter filters a list (like filter).
func Filter(lst, fn Value) Value {
	l := requireList("filter", lst)
	f := requireFunc("filter", fn)
	result := make([]Value, 0)
	for v := range l.Iter() {
		r := callWithArity("filter", f, v)
		if rf, ok := r.(*Failure); ok {
			return Defect("Hiss! %s needs the function to answer true or false, but it failed with: %s", "filter", rf.Msg())
		}
		if Cond(r) {
			result = append(result, v)
		}
	}
	return NewList(result...)
}

// FlatMap maps a function that answers a list over a list and joins the
// answers, in order.
func FlatMap(lst, fn Value) Value {
	l := requireList("flatMap", lst)
	f := requireFunc("flatMap", fn)
	result := make([]Value, 0, l.Len())
	for v := range l.Iter() {
		r := callWithArity("flatMap", f, v)
		rl, ok := r.(*List)
		if !ok {
			return Defect("Hiss! %s needs the function to answer a List, got %s, nya~", "flatMap", r.Type())
		}
		for x := range rl.Iter() {
			result = append(result, x)
		}
	}
	return NewList(result...)
}

// Each calls a function on every element of a list, in order, for what the
// function does. It gives back nil.
func Each(lst, fn Value) Value {
	l := requireList("each", lst)
	f := requireFunc("each", fn)
	for v := range l.Iter() {
		callWithArity("each", f, v)
	}
	return NewUnit()
}

// Range lists the integers from start up to, but not including, end. It is
// empty when end is not above start.
func Range(start, end Value) Value {
	s, ok := start.(*Int)
	if !ok {
		return Defect("Hiss! %s requires an Int, got %s, nya~", "range", start.Type())
	}
	e, ok := end.(*Int)
	if !ok {
		return Defect("Hiss! %s requires an Int, got %s, nya~", "range", end.Type())
	}
	if e.Val <= s.Val {
		return NewList()
	}
	result := make([]Value, 0, min(uint64(e.Val)-uint64(s.Val), 1<<16))
	for i := s.Val; i < e.Val; i++ {
		result = append(result, NewInt(i))
	}
	return NewList(result...)
}

// Fold reduces a list (like fold/reduce).
func Fold(lst, init, fn Value) Value {
	l := requireList("fold", lst)
	f := requireFunc("fold", fn)
	acc := init
	for v := range l.Iter() {
		acc = callWithArity("fold", f, acc, v)
	}
	return acc
}

// Append appends a value to a list, returning a new list.
func Append(lst, v Value) Value {
	l := requireList("append", lst)
	items := make([]Value, len(l.Items)+1)
	copy(items, l.Items)
	items[len(l.Items)] = v
	return NewList(items...)
}

// Head returns the first element of a list as an Option: Some(first), or None
// for an empty list.
func Head(lst Value) Value {
	l := requireList("head", lst)
	if l.Len() == 0 {
		return None()
	}
	return Some(l.Items[0])
}

// Find returns the first element of a list the function answers true for, as
// an Option: Some(element), or None when there is none.
func Find(lst, fn Value) Value {
	l := requireList("find", lst)
	f := requireFunc("find", fn)
	for v := range l.Iter() {
		r := callWithArity("find", f, v)
		if rf, ok := r.(*Failure); ok {
			return Defect("Hiss! %s needs the function to answer true or false, but it failed with: %s", "find", rf.Msg())
		}
		if Cond(r) {
			return Some(v)
		}
	}
	return None()
}

// Tail returns all elements except the first.
func Tail(lst Value) Value {
	l := requireList("tail", lst)
	if l.Len() <= 1 {
		return NewList()
	}
	return NewList(l.Items[1:]...)
}

// callWithArity calls f from a higher-order builtin. A function whose arity is
// known must take exactly as many arguments as the builtin supplies: a lambda
// reads its parameters straight out of the argument slice, so a mismatch would
// otherwise surface as a Go runtime panic or be silently ignored.
func callWithArity(what string, f *Func, args ...Value) Value {
	if f.Arity >= 0 && f.Arity != len(args) {
		return Defect("Hiss! %s expects a function taking %d %s, but this one takes %d, nya~",
			what, len(args), plural(len(args), "argument"), f.Arity)
	}
	return f.Call(args...)
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

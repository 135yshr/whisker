package observe

import (
	"encoding/json"
	"reflect"
	"runtime"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// What a value says of itself, what its methods give and what is read once a
// call was made are all asked after the call and what it gave were read, so that
// asking can change nothing of those. And each is believed only where asking
// again gives the same: one that does not, does not end, leaves a goroutine
// running or ends in no time is dropped for its type, and decides nothing.

const (
	// lookSteps is how many steps one method has that is called to see what a
	// value holds, and lookTime the time, after which it is taken not to end.
	lookSteps = rttesting.TrialInputSteps
	lookTime  = time.Second
	// lookMemory is how much a call may have asked for that is followed by any of
	// them: whether one ends in time on a value larger than that is for the machine
	// to say.
	lookMemory = 64 << 20
	// A method that changes nothing is asked lookAgain times, so that one that
	// follows the order of a map is found out, and no more than lookFew times
	// once lookLong passed.
	lookAgain, lookFew = 64, 32
	lookLong           = 100 * time.Millisecond
)

// pending is a held value that is still to be asked about.
type pending struct {
	v reflect.Value
	// key is its type, and stringer says that its String is asked.
	key      string
	stringer bool
	looks    []string
}

// asking is what asks methods, which keeps what it dropped from one call to the
// next.
type asking struct {
	// bad are the methods that are asked no more, by their type and name.
	bad map[string]bool
	// spoiled are the methods that did not end or left a goroutine running,
	// after which the program is no longer to be called.
	spoiled []string
	meter   *meter
}

// tried is what ask gives of the method key of the value recv, and false where
// it is not to be believed. ask runs in a goroutine of its own.
func (a *asking) tried(key string, recv reflect.Value, ask func() []Node) (out []Node, ok bool) {
	if a.bad[key] || len(a.spoiled) > 0 {
		return nil, false
	}
	left := steps.Left()
	defer func() {
		steps.Give(left)
		if !ok {
			a.bad[key] = true
		}
	}()
	before := runtime.NumGoroutine()
	held := digest(recv)
	start := time.Now()
	out, ok = a.once(key, ask)
	if !ok {
		return nil, false
	}
	// One that changes what it is called on gives something else when asked
	// again, as it may.
	if digest(recv) == held {
		first, err := json.Marshal(out)
		if err != nil {
			return nil, false
		}
		for i := 1; i < lookAgain && (i < lookFew || time.Since(start) < lookLong); i++ {
			again, ran := a.once(key, ask)
			if text, err := json.Marshal(again); !ran || err != nil || string(text) != string(first) {
				return nil, false
			}
		}
	}
	if !settled(before) {
		a.spoiled = append(a.spoiled, key)
		return nil, false
	}
	return out, true
}

// once runs ask with the steps of a look, and false where it did not end.
func (a *asking) once(key string, ask func() []Node) (out []Node, ok bool) {
	steps.Give(lookSteps)
	done := make(chan []Node, 1)
	go func() { done <- ask() }()
	timer := time.NewTimer(lookTime)
	defer timer.Stop()
	select {
	case out = <-done:
	case <-timer.C:
		a.spoiled = append(a.spoiled, key)
		return nil, false
	}
	// A method stopped for its steps may hold a lock it has not given back.
	if steps.Spent() {
		a.spoiled = append(a.spoiled, key)
		return nil, false
	}
	return out, true
}

// digest is what v holds, to tell whether a call changed it.
func digest(v reflect.Value) (text string) {
	if !v.CanInterface() {
		return ""
	}
	return rt.HeldDigest(rt.NewOpaque("", v.Interface()))
}

// see asks what is still to be asked of what o holds, and reads what reads give
// of recv, which is valid where the call gives nothing.
func (e *encoder) see(o *Obs, a *asking, reads []Read, recv reflect.Value) {
	// What was read is asked about first, since the reads may change what is
	// held.
	var after []Node
	for _, read := range reads {
		after = append(after, e.read(a, read, recv)...)
	}
	var walk func(nodes []Node)
	walk = func(nodes []Node) {
		for i := range nodes {
			n := &nodes[i]
			walk(n.Parts)
			if n.look > 0 {
				e.ask(a, n, e.pending[n.look-1])
			}
		}
	}
	walk(o.Values)
	walk(o.After)
	o.After = append(o.After, after...)
}

// read is what the method read of recv gives once the call was made, and that
// it panics where it does.
func (e *encoder) read(a *asking, read Read, recv reflect.Value) []Node {
	depth, count := e.depth, e.nodes
	out, ok := a.tried(recv.Type().String()+"."+read.Name, recv, func() (out []Node) {
		defer func() {
			if recover() != nil {
				out = []Node{{Value: aPanic, Of: read.Name, Asked: recv.Type().String()}}
			}
		}()
		inner := &encoder{said: e.said, unplaced: e.unplaced, asking: true, path: map[uintptr]bool{}, own: e.own, depth: depth, nodes: count}
		for i, v := range reflect.ValueOf(read.Fn).Call([]reflect.Value{recv}) {
			out = append(out, inner.encode(v))
			if i == 0 {
				out[0].Of, out[0].Asked = read.Name, recv.Type().String()
			} else {
				out[i].More = true
			}
		}
		return out
	})
	if !ok {
		return nil
	}
	return out
}

// aPanic is the Value of what a method that panics gives.
const aPanic = "a panic"

// ask fills in what the held value p says of itself and what its methods give.
func (e *encoder) ask(a *asking, n *Node, p pending) {
	// A method on the pointer may be the one asked.
	n.Asked = p.key
	at := p.v
	if at.Kind() != reflect.Pointer {
		at = reflect.New(p.v.Type())
		at.Elem().Set(p.v)
	}
	if s, ok := at.Interface().(interface{ String() string }); ok && p.stringer {
		out, ok := a.tried(p.key+".String", at, func() []Node {
			said := say(s)
			if said == nil {
				return nil
			}
			return []Node{{Value: *said}}
		})
		if ok && len(out) == 1 {
			said := e.text(withoutAddresses(out[0].Value, inMemory))
			n.Said = &said
		}
	}
	for _, name := range p.looks {
		method := at.MethodByName(name)
		if !method.IsValid() {
			continue
		}
		depth, count := e.depth, e.nodes
		out, ok := a.tried(p.key+"."+name, at, func() []Node { return []Node{e.lookAt(name, method, depth, count)} })
		if ok {
			n.Seen = append(n.Seen, out...)
		}
	}
}

// lookAt is what the method name of a value gives. A parameter of one is given
// the first value of its type that the call was given, or else the zero one.
func (e *encoder) lookAt(name string, method reflect.Value, depth, count int) (out Node) {
	defer func() {
		if recover() != nil {
			out = Node{Value: aPanic, Of: name}
		}
	}()
	t := method.Type()
	in := make([]reflect.Value, t.NumIn())
	for i := range in {
		in[i] = reflect.Zero(t.In(i))
		for _, arg := range e.args {
			if arg.Type() == t.In(i) {
				in[i] = arg
				break
			}
		}
	}
	// What is inside what it gives is not looked at in turn.
	inner := &encoder{said: e.said, unplaced: e.unplaced, asking: true, path: map[uintptr]bool{}, own: e.own, depth: depth, nodes: count}
	var parts []Node
	for _, r := range method.Call(in) {
		parts = append(parts, inner.encode(r))
	}
	out = Node{Kind: List, Parts: parts}
	if len(parts) == 1 {
		out = parts[0]
	}
	out.Of = name
	return out
}

package observe

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
	"github.com/135yshr/whisker/runtime/steps"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

const (
	// maxDepth is how deep a result is read, and maxNodes how much of it.
	maxDepth = 32
	maxNodes = 10_000
	// maxWritten is how many bytes a result may be written as.
	maxWritten = 64 << 10
)

// encoder reads one result. It runs no method of it but the String of the types
// named in said.
type encoder struct {
	said map[string]bool
	say  bool
	// unplaced leaves the addresses of variables and functions out of texts,
	// and placed says that there were some.
	unplaced, placed bool
	depth, nodes     int
	// path are the pointers, maps and slices being read.
	path map[uintptr]bool
	// own is the path of the module compared, looks the methods by their type
	// that may be called on a value of it to see what it holds, and args what
	// the call was given.
	own   string
	looks map[string][]string
	args  []reflect.Value
}

var errorType = reflect.TypeFor[error]()

// encode is what v is, as a Node.
func (e *encoder) encode(v reflect.Value) Node {
	if !v.IsValid() {
		return Node{Kind: Nil}
	}
	e.depth++
	e.nodes++
	defer func() { e.depth-- }()
	if e.depth > maxDepth || e.nodes > maxNodes {
		return Node{Kind: Opaque, Type: v.Type().String()}
	}
	if text, ok := stdText(v); ok {
		return Node{Value: e.text(text), Type: v.Type().String()}
	}
	switch v.Kind() {
	case reflect.Bool:
		return Node{Value: strconv.FormatBool(v.Bool())}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Node{Value: strconv.FormatInt(v.Int(), 10)}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if v.Kind() == reflect.Uintptr && e.unplaced && inImage(v.Uint()) {
			e.placed = true
			return Node{Value: "0x…"}
		}
		return Node{Value: strconv.FormatUint(v.Uint(), 10)}
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		return Node{Value: floatText(f), Negative: f == 0 && math.Signbit(f)}
	case reflect.Complex64, reflect.Complex128:
		c := v.Complex()
		return Node{Value: "(" + floatText(real(c)) + ", " + floatText(imag(c)) + "i)"}
	case reflect.String:
		return Node{Value: strconv.Quote(e.text(v.String()))}
	case reflect.Func, reflect.Chan:
		if v.IsNil() {
			return Node{Kind: Nil}
		}
	case reflect.Interface:
		if v.IsNil() {
			return Node{Kind: Nil}
		}
		if v.Type() == errorType {
			return Node{Kind: Error}
		}
		el := v.Elem()
		n := e.encode(el)
		n.Type = el.Type().String()
		return n
	case reflect.Pointer:
		if v.IsNil() {
			return Node{Kind: Nil}
		}
		if t := v.Type().Elem(); t.Kind() == reflect.Struct && holdsAll(t) && !hasText(t) {
			return e.held(v)
		}
		p := v.Pointer()
		if e.path[p] {
			return Node{Kind: Opaque, Type: v.Type().String()}
		}
		e.path[p] = true
		defer delete(e.path, p)
		return e.encode(v.Elem())
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			b := make([]byte, v.Len())
			for i := range b {
				b[i] = byte(v.Index(i).Uint())
			}
			return Node{Value: strconv.Quote(e.text(string(b))), Empty: v.Kind() == reflect.Slice && v.IsNil()}
		}
		if v.Kind() == reflect.Slice && v.Len() > 0 {
			p := v.Pointer()
			if e.path[p] {
				return Node{Kind: Opaque, Type: v.Type().String()}
			}
			e.path[p] = true
			defer delete(e.path, p)
		}
		out := Node{Kind: List, Empty: v.Kind() == reflect.Slice && v.IsNil()}
		for i := 0; i < v.Len(); i++ {
			if e.nodes > maxNodes {
				return Node{Kind: Opaque, Type: v.Type().String()}
			}
			out.Parts = append(out.Parts, e.encode(v.Index(i)))
		}
		return out
	case reflect.Map:
		if v.Len() > maxNodes {
			return Node{Kind: Opaque, Type: v.Type().String()}
		}
		if v.Len() > 0 {
			p := v.Pointer()
			if e.path[p] {
				return Node{Kind: Opaque, Type: v.Type().String()}
			}
			e.path[p] = true
			defer delete(e.path, p)
		}
		// The entries are read in the order of what their keys are written as,
		// which is the same on every run.
		type entry struct {
			written    string
			key, value reflect.Value
		}
		var entries []entry
		for it := v.MapRange(); it.Next(); {
			k := (&encoder{said: e.said, say: e.say, unplaced: e.unplaced, path: map[uintptr]bool{}, own: e.own}).encode(it.Key())
			text, _ := json.Marshal(k)
			entries = append(entries, entry{string(text), it.Key(), it.Value()})
		}
		slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(a.written, b.written) })
		out := Node{Kind: Map, Empty: v.IsNil()}
		for _, en := range entries {
			out.Parts = append(out.Parts, Node{Kind: List, Parts: []Node{e.encode(en.key), e.encode(en.value)}})
		}
		return out
	case reflect.Struct:
		t := v.Type()
		if holdsAll(t) {
			return e.held(v)
		}
		out := Node{Kind: Struct, Type: t.String()}
		if !exportsAll(t) && v.CanInterface() {
			out.Hidden, out.Layout = rt.HeldDigest(rt.NewOpaque("", v.Interface())), layout(t)
		}
		for i := range t.NumField() {
			if t.Field(i).IsExported() {
				out.Names = append(out.Names, t.Field(i).Name)
				out.Parts = append(out.Parts, e.encode(v.Field(i)))
			}
		}
		return out
	}
	return Node{Kind: Opaque, Type: v.Type().String()}
}

// hasText reports whether a value of the type t of the standard library is
// shown and compared by what its String says, which has no side effect and
// tells what it holds.
func hasText(t reflect.Type) bool {
	switch t.PkgPath() + "." + t.Name() {
	case "time.Time", "time.Location", "math/big.Int", "math/big.Float", "math/big.Rat", "net/url.Userinfo",
		"regexp.Regexp", "net/netip.Addr", "net/netip.AddrPort", "net/netip.Prefix",
		"bytes.Buffer", "bytes.Reader", "strings.Reader", "strings.Builder":
		return true
	}
	return false
}

// stdText is what v says, where it is such a value.
func stdText(v reflect.Value) (text string, ok bool) {
	t := v.Type()
	if t.Kind() != reflect.Struct || !hasText(t) || !v.CanInterface() {
		return "", false
	}
	defer func() {
		if recover() != nil {
			text, ok = "", false
		}
	}()
	// A method on the pointer may be the String. It is a copy that is asked, so
	// that reading what a reader has left takes none of it.
	at := reflect.New(t)
	at.Elem().Set(v)
	switch x := at.Interface().(type) {
	case *bytes.Buffer:
		return t.String() + " holding " + strconv.Quote(x.String()), true
	case *bytes.Reader:
		left, _ := io.ReadAll(x)
		return t.String() + " with " + strconv.Quote(string(left)) + " left", true
	case *strings.Reader:
		left, _ := io.ReadAll(x)
		return t.String() + " with " + strconv.Quote(string(left)) + " left", true
	case *strings.Builder:
		return t.String() + " holding " + strconv.Quote(x.String()), true
	case *time.Time:
		// Without the reading of the clock, which differs from run to run.
		return "time " + x.Round(0).String(), true
	case fmt.Stringer:
		return t.String() + " " + strconv.Quote(x.String()), true
	}
	return "", false
}

// text is s as it is told of.
func (e *encoder) text(s string) string {
	if e.unplaced {
		var found bool
		s, found = unplaced(s)
		e.placed = e.placed || found
	}
	return s
}

// holdsAll reports whether a struct of type t has fields and none is exported.
func holdsAll(t reflect.Type) bool {
	for i := range t.NumField() {
		if t.Field(i).IsExported() {
			return false
		}
	}
	return t.NumField() > 0
}

// exportsAll reports whether every field of t is exported.
func exportsAll(t reflect.Type) bool {
	for i := range t.NumField() {
		if !t.Field(i).IsExported() {
			return false
		}
	}
	return true
}

// held is a value that keeps its state to itself, or a pointer to one.
func (e *encoder) held(v reflect.Value) Node {
	t := v.Type()
	out := Node{Kind: Held, Type: t.String()}
	if !v.CanInterface() {
		return Node{Kind: Opaque, Type: t.String()}
	}
	named := t
	if t.Kind() == reflect.Pointer {
		named = t.Elem()
	}
	typeName, _, _ := strings.Cut(named.Name(), "[")
	key := named.PkgPath() + "." + typeName
	out.Own = e.own != "" && (named.PkgPath() == e.own || strings.HasPrefix(named.PkgPath(), e.own+"/"))
	stringer := e.said[named.PkgPath()+"."+named.Name()]
	out.Sayable = stringer || len(e.looks[key]) > 0
	if stringer && e.say {
		// A method on the pointer may be the String.
		at := v
		if at.Kind() != reflect.Pointer {
			at = reflect.New(t)
			at.Elem().Set(v)
		}
		if s, ok := at.Interface().(fmt.Stringer); ok {
			if out.Said = say(s); out.Said != nil {
				*out.Said = e.text(*out.Said)
			}
		}
	}
	// The digest of a value read through a pointer is that of the value.
	digest := rt.HeldDigest(rt.NewOpaque("", v.Interface()))
	if digest != t.String() {
		out.Value = strings.TrimPrefix(digest, t.String()+" ")
	}
	out.Layout = layout(named)
	// The methods may change what they are called on, so they come last.
	if e.say && len(e.looks[key]) > 0 {
		out.Seen = e.look(v, e.looks[key])
	}
	if out.Value == "" && !out.Sayable && !out.Own {
		return Node{Kind: Opaque, Type: t.String()}
	}
	return out
}

// lookSteps is how many steps one method has that is called to see what a value
// holds.
const lookSteps = rttesting.TrialInputSteps

// look is what the methods names of v give, in their order. A parameter of one
// is given the first value of its type that the call was given, or else the
// zero one.
func (e *encoder) look(v reflect.Value, names []string) (out []Node) {
	if steps.Spent() {
		return nil
	}
	if v.Kind() != reflect.Pointer {
		p := reflect.New(v.Type())
		p.Elem().Set(v)
		v = p
	}
	left := steps.Left()
	defer func() { steps.Give(left) }()
	for _, name := range names {
		method := v.MethodByName(name)
		if !method.IsValid() {
			continue
		}
		steps.Give(lookSteps)
		out = append(out, e.lookAt(name, method))
	}
	return out
}

func (e *encoder) lookAt(name string, method reflect.Value) (out Node) {
	defer func() {
		if r := recover(); r != nil {
			out = Node{Value: "a panic", Of: name}
		}
		if steps.Spent() {
			out = Node{Value: "no end", Of: name}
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
	inner := &encoder{said: e.said, unplaced: e.unplaced, path: map[uintptr]bool{}, own: e.own, depth: e.depth, nodes: e.nodes}
	var parts []Node
	for _, r := range method.Call(in) {
		parts = append(parts, inner.encode(r))
	}
	e.nodes, e.placed = inner.nodes, e.placed || inner.placed
	out = Node{Kind: List, Parts: parts}
	if len(parts) == 1 {
		out = parts[0]
	}
	out.Of = name
	return out
}

// say is what s says, and nil where asking it panics.
func say(s fmt.Stringer) (said *string) {
	defer func() {
		if recover() != nil {
			said = nil
		}
	}()
	text := s.String()
	return &text
}

// layout tells apart the ways the type t is laid out: the names and the types of
// its fields, and of the fields of those.
func layout(t reflect.Type) string {
	var b strings.Builder
	seen := map[reflect.Type]bool{}
	var write func(t reflect.Type)
	write = func(t reflect.Type) {
		b.WriteString(t.String())
		if seen[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			b.WriteString(" of ")
			write(t.Elem())
		case reflect.Map:
			b.WriteString(" of ")
			write(t.Key())
			write(t.Elem())
		case reflect.Struct:
			b.WriteString("{")
			for i := range t.NumField() {
				b.WriteString(t.Field(i).Name + " ")
				write(t.Field(i).Type)
				b.WriteString(";")
			}
			b.WriteString("}")
		default:
			b.WriteString(" " + t.Kind().String())
		}
	}
	write(t)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))[:16]
}

func floatText(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case f == 0:
		return "0" // -0 is the same number
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// bounded is o, with results too large to write out as a digest of them.
func bounded(o Obs) Obs {
	if after, err := json.Marshal(o.After); err == nil && len(after) > maxWritten {
		o.After = []Node{{Kind: Big, Value: fmt.Sprintf("%d bytes written, #%x", len(after), sha256.Sum256(after))[:40]}}
	}
	text, err := json.Marshal(o.Values)
	if err != nil {
		return Obs{Kind: Broken, Text: err.Error(), Steps: o.Steps}
	}
	if len(text) > maxWritten {
		o.Values = []Node{{Kind: Big, Value: fmt.Sprintf("%d bytes written, #%x", len(text), sha256.Sum256(text))[:40]}}
	}
	if len(o.Text) > maxWritten {
		o.Text = o.Text[:maxWritten]
	}
	return o
}

package compare

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/runtime/observe"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// written is the call of f on args, as it is shown: a value a function makes is
// written as the call of it.
func (f Func) written(args []rt.Value) string {
	var operands []string
	next := 0
	values := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			if s := f.shape(next); s != nil {
				out[i] = s.written(args[next])
			} else {
				out[i] = rttesting.Shown(args[next])
			}
			next++
		}
		return out
	}
	for i, o := range f.Operands {
		switch {
		case o.History:
			// The calls made on the receiver are written after it.
			operands[len(operands)-1] += values(1)[0]
		case f.Variadic && i == len(f.Operands)-1 && o.Maker == "":
			operands = append(operands, spread(f.shape(next), args[next])...)
			next++
		case o.Maker == "":
			operands = append(operands, values(1)...)
		default:
			operands = append(operands, o.Maker+"("+strings.Join(values(o.N), ", ")+")")
		}
	}
	name := f.Key
	if f.Method && len(operands) > 0 {
		_, method, _ := strings.Cut(f.Key, ".")
		name, operands = operands[0]+"."+method, operands[1:]
	}
	return name + "(" + strings.Join(operands, ", ") + ")"
}

// spread are the values of a list given to the parameter that repeats, one by
// one.
func spread(s *Shape, v rt.Value) []string {
	tag, _ := untagged(v)
	list, ok := v.(*rt.List)
	switch {
	case tag == recipeNil:
		return nil
	case !ok:
		if s != nil {
			return []string{s.written(v) + "..."}
		}
		return []string{rttesting.Shown(v) + "..."}
	}
	out := make([]string, len(list.Items))
	for i, item := range list.Items {
		if s != nil && s.Elem != nil {
			out[i] = s.Elem.written(item)
		} else {
			out[i] = rttesting.Shown(item)
		}
	}
	return out
}

// maxShown is how many bytes of what a call did are shown.
const maxShown = 200

// given is what each side did, as it is shown. Where both are long, each is
// shown from a little before where they part.
func given(a, b observe.Obs) (olderGave, newerGave string) {
	// Of what the methods of a value show, only what differs is told.
	a.Values, b.Values = telling(a.Values, b.Values)
	a.After, b.After = telling(a.After, b.After)
	x, y := did(a, false), did(b, false)
	// What they leave of what they were given is shown where that differs, or
	// is all that does.
	if left, right := leaving(a, false), leaving(b, false); left != right {
		x, y = x+left, y+right
	}
	x, y = x+wrote(a.Out, b.Out, "output"), y+wrote(b.Out, a.Out, "output")
	x, y = x+wrote(a.Err, b.Err, "error"), y+wrote(b.Err, a.Err, "error")
	// Two that are written alike differ in their types.
	if x == y {
		x, y = did(a, true)+leaving(a, true), did(b, true)+leaving(b, true)
	}
	if len(x) <= maxShown && len(y) <= maxShown {
		return x, y
	}
	at := 0
	for at < len(x) && at < len(y) && x[at] == y[at] {
		at++
	}
	from := max(at-maxShown/4, 0)
	cut := func(s string) string {
		start := min(from, len(s))
		for start > 0 && start < len(s) && !utf8.RuneStart(s[start]) {
			start--
		}
		end := min(start+maxShown, len(s))
		for end < len(s) && !utf8.RuneStart(s[end]) {
			end--
		}
		out := s[start:end]
		if start > 0 {
			out = "…" + out
		}
		if end < len(s) {
			out += "…"
		}
		return out
	}
	return cut(x), cut(y)
}

// telling is a and b with what the methods of each held value show cut down to
// the first that differs, and to nothing where none does.
func telling(a, b []observe.Node) (x, y []observe.Node) {
	x, y = slices.Clone(a), slices.Clone(b)
	for i := range min(len(x), len(y)) {
		tellingNode(&x[i], &y[i])
	}
	return x, y
}

func tellingNode(l, r *observe.Node) {
	if l.Kind != observe.Held || r.Kind != observe.Held {
		l.Parts, r.Parts = slices.Clone(l.Parts), slices.Clone(r.Parts)
		for _, at := range partners(*l, *r) {
			tellingNode(&l.Parts[at[0]], &r.Parts[at[1]])
		}
		return
	}
	var keptL, keptR []observe.Node
	if at := shownBy(*l, *r); len(at) > 0 {
		seen := l.Seen[at[0]]
		keptL = []observe.Node{seen}
		keptR = []observe.Node{r.Seen[slices.IndexFunc(r.Seen, func(n observe.Node) bool { return n.Of == seen.Of })]}
	}
	// What the two say of themselves tells it, where that differs.
	if l.Said != nil && r.Said != nil && *l.Said != *r.Said {
		keptL, keptR = nil, nil
	}
	l.Seen, r.Seen = keptL, keptR
}

// leaving is what o left of what it was given that it may change.
func leaving(o observe.Obs, typed bool) string {
	if len(o.After) == 0 {
		return ""
	}
	// What methods called afterwards give comes first, each after its name.
	var read, left []string
	for _, n := range o.After {
		switch {
		case n.Of != "":
			read = append(read, n.Of+"() gives "+node(n, typed))
		case len(read) > 0 && len(left) == 0 && n.More:
			read = append(read, node(n, typed))
		default:
			left = append(left, node(n, typed))
		}
	}
	var out string
	if len(read) > 0 {
		out = ", after which " + strings.Join(read, ", ")
	}
	if len(left) > 0 {
		out += ", leaving what it was given as " + strings.Join(left, ", ")
	}
	return out
}

// address is an address as fmt writes one.
var address = regexp.MustCompile(`0x[0-9a-f]{6,}`)

// unaddressed is s, what an error or a panic says, with the addresses in it left
// out, which differ from run to run.
func unaddressed(s string) string { return address.ReplaceAllString(s, "0x…") }

// aTime is a time of the clock as packages log and time write one.
var aTime = regexp.MustCompile(`(\d{4}[-/]\d\d[-/]\d\d[ T]|\b)\d\d:\d\d:\d\d([.,]\d+)?(Z|[+-]\d\d:?\d\d)?`)

// untimed is s, what a call that reads the clock writes out, with the times in it
// left out.
func untimed(s string) string { return aTime.ReplaceAllString(s, "…:…") }

// wrote says what a call wrote to a standard stream, where the other side wrote
// something else.
func wrote(this, other, stream string) string {
	switch this {
	case other:
		return ""
	case "":
		return ", writing nothing to standard " + stream
	}
	return ", writing " + quoted(this) + " to standard " + stream
}

// did is what a call did. typed has each part named by its type.
func did(o observe.Obs, typed bool) string {
	switch o.Kind {
	case observe.OK:
		parts := make([]string, len(o.Values))
		for i, n := range o.Values {
			parts[i] = node(n, typed)
		}
		if o.Nothing {
			return "nothing, leaving what it was given as " + strings.Join(parts, ", ")
		}
		return strings.Join(parts, ", ")
	case observe.Failed:
		said := "the error " + quoted(unaddressed(o.Text))
		if len(o.Is) > 0 {
			said += " (which is " + strings.Join(o.Is, ", ") + ")"
		}
		if len(o.Values) == 0 {
			return said
		}
		parts := make([]string, len(o.Values))
		for i, n := range o.Values {
			parts[i] = node(n, typed)
		}
		return strings.Join(parts, ", ") + " and " + said
	case observe.Panicked:
		return "a panic: " + strings.ReplaceAll(unaddressed(o.Text), "\n", " ")
	case observe.Slow:
		return fmt.Sprintf("no end within %d steps and the memory of a call", observe.LongTimes*rttesting.TrialInputSteps)
	case observe.Crashed:
		return "the end of the program"
	case observe.Unmade:
		return "no value to call it with: making one gives " + map[string]string{"error": "an error", "panic": "a panic", "nil": "nil"}[o.Text]
	}
	return o.Kind
}

func node(n observe.Node, typed bool) string {
	if typed && n.Type != "" {
		bare := n
		bare.Type = ""
		return "a " + n.Type + " " + node(bare, typed)
	}
	list := func(open, closing string, parts []string) string {
		return open + strings.Join(parts, ", ") + closing
	}
	switch n.Kind {
	case observe.Nil:
		return "nil"
	case observe.List:
		parts := make([]string, len(n.Parts))
		for i, p := range n.Parts {
			parts[i] = node(p, typed)
		}
		return list("[", "]", parts)
	case observe.Map:
		parts := make([]string, len(n.Parts))
		for i, p := range n.Parts {
			parts[i] = node(p.Parts[0], typed) + ": " + node(p.Parts[1], typed)
		}
		return list("map[", "]", parts)
	case observe.Struct:
		parts := make([]string, len(n.Parts))
		for i, p := range n.Parts {
			parts[i] = n.Names[i] + ": " + node(p, typed)
		}
		return n.Type + list("{", "}", parts)
	case observe.Error:
		return "an error"
	case observe.Held:
		if len(n.Seen) > 0 {
			see := n.Seen[0]
			of := see.Of
			see.Of = ""
			return "a " + n.Type + " whose " + of + "() gives " + node(see, typed)
		}
		if n.Said != nil {
			return n.Type + " that says " + quoted(*n.Said)
		}
		if n.Own {
			return "<" + n.Type + ">" // what it holds is not compared
		}
		return "<" + n.Type + " " + n.Value + ">"
	case observe.Opaque:
		return "<" + n.Type + ">"
	}
	return n.Value
}

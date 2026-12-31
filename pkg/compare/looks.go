package compare

import (
	"slices"

	"github.com/135yshr/whisker/runtime/observe"
)

// What the methods of a value give, and what is read once a call was made, is
// asked besides what the call gave. A method either side dropped, having not
// given the same each time or not ended, is not compared, and nor is one that
// panics on one side alone: none of them decides anything.

// matched is a and b with what one of the two cannot be compared by left out.
func matched(a, b observe.Obs) (older, newer observe.Obs) {
	a.Values, b.Values = matchedHeld(a.Values, b.Values)
	a.After, b.After = matchedHeld(a.After, b.After)
	x, y := reads(a.After), reads(b.After)
	x, y = common(x, y), common(y, x)
	a.After = append(unread(a.After), x...)
	b.After = append(unread(b.After), y...)
	return a, b
}

func matchedHeld(a, b []observe.Node) (older, newer []observe.Node) {
	a, b = slices.Clone(a), slices.Clone(b)
	for i := range min(len(a), len(b)) {
		l, r := &a[i], &b[i]
		if l.Kind == observe.Held && r.Kind == observe.Held {
			l.Seen, r.Seen = common(l.Seen, r.Seen), common(r.Seen, l.Seen)
			continue
		}
		l.Parts, r.Parts = matchedHeld(l.Parts, r.Parts)
	}
	return a, b
}

// reads are the nodes of after that methods gave, each with the further ones of
// its method, and unread the others.
func reads(after []observe.Node) []observe.Node {
	return slices.DeleteFunc(slices.Clone(after), func(n observe.Node) bool { return n.Of == "" && !n.More })
}

func unread(after []observe.Node) []observe.Node {
	return slices.DeleteFunc(slices.Clone(after), func(n observe.Node) bool { return n.Of != "" || n.More })
}

// common are the nodes of a whose method gave something in b too, and did not
// panic in one of the two alone.
func common(a, b []observe.Node) (out []observe.Node) {
	kept := false
	for _, n := range a {
		if n.Of != "" {
			j := slices.IndexFunc(b, func(m observe.Node) bool { return m.Of == n.Of })
			kept = j >= 0 && panics(n) == panics(b[j])
		}
		if kept {
			out = append(out, n)
		}
	}
	return out
}

func panics(n observe.Node) bool { return n.Kind == observe.Scalar && n.Value == "a panic" }

// again reports whether the call made once more, which gave y, gave what it gave
// before, x. What a value says of itself and what its methods give is left out,
// as is what is read on one of the two times alone.
func again(x, y observe.Obs) bool {
	strip := func(o observe.Obs, other observe.Obs) string {
		o.Values, o.After = unasked(o.Values), unasked(o.After)
		o.After = append(unread(o.After), common(reads(o.After), reads(other.After))...)
		return outcome(o)
	}
	return strip(x, y) == strip(y, x)
}

func unasked(nodes []observe.Node) []observe.Node {
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Seen, out[i].Said, out[i].Parts = nil, nil, unasked(out[i].Parts)
	}
	return out
}

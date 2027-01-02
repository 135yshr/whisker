package compare

import (
	"slices"
	"time"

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
		matchedNode(&a[i], &b[i])
	}
	return a, b
}

func matchedNode(l, r *observe.Node) {
	if l.Kind == observe.Held && r.Kind == observe.Held {
		l.Seen, r.Seen = common(l.Seen, r.Seen), common(r.Seen, l.Seen)
		return
	}
	l.Parts, r.Parts = slices.Clone(l.Parts), slices.Clone(r.Parts)
	for _, at := range partners(*l, *r) {
		matchedNode(&l.Parts[at[0]], &r.Parts[at[1]])
	}
}

// partners are the places of the parts of a and of b that are compared with each
// other: fields by their names, since one side may have more or another order,
// and all else by its place.
func partners(a, b observe.Node) (out [][2]int) {
	if a.Kind == observe.Struct && b.Kind == observe.Struct {
		for i, name := range a.Names {
			if j := slices.Index(b.Names, name); j >= 0 {
				out = append(out, [2]int{i, j})
			}
		}
		return out
	}
	for i := range min(len(a.Parts), len(b.Parts)) {
		out = append(out, [2]int{i, i})
	}
	return out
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

// steady is again of what differs, for which what methods show counts too: where one
// was asked both times, it gave the same.
func (c comparison) steady(x, y observe.Obs) bool {
	return again(x, y) && len(unsteadyAsked(x, y)) == 0
}

// unsteadyAsked are the methods, as observe.Drop names them, that gave something
// else in y than in x, where these are the same call made twice.
func unsteadyAsked(x, y observe.Obs) (methods []string) {
	add := func(of, name string) {
		if of != "" && !slices.Contains(methods, of+"."+name) {
			methods = append(methods, of+"."+name)
		}
	}
	other := func(a, b observe.Node) bool {
		n := &nodes{}
		n.compare(a, b)
		return n.differ
	}
	var walk func(a, b []observe.Node)
	walk = func(a, b []observe.Node) {
		for i := range min(len(a), len(b)) {
			l, r := a[i], b[i]
			if l.Kind != observe.Held || r.Kind != observe.Held {
				walk(l.Parts, r.Parts)
				continue
			}
			if l.Said != nil && r.Said != nil && *l.Said != *r.Said {
				add(l.Asked, "String")
			}
			for _, at := range shownBy(l, r) {
				add(l.Asked, l.Seen[at].Of)
			}
		}
	}
	walk(x.Values, y.Values)
	walk(unread(x.After), unread(y.After))
	a, b := reads(x.After), reads(y.After)
	a, b = common(a, b), common(b, a)
	var of, name string
	for i := range min(len(a), len(b)) {
		if a[i].Of != "" {
			of, name = a[i].Asked, a[i].Of
		}
		if other(a[i], b[i]) {
			add(of, name)
		}
	}
	return methods
}

// asked reports whether a and b hold what methods asked after the call gave.
func asked(a, b observe.Obs) bool {
	var in func(nodes []observe.Node) bool
	in = func(nodes []observe.Node) bool {
		return slices.ContainsFunc(nodes, func(n observe.Node) bool { return n.Asked != "" || in(n.Parts) })
	}
	return in(a.Values) || in(a.After) || in(b.Values) || in(b.After)
}

// maxVetted is how many inputs that differ are called twice more, each time by a
// program that made no call, to find the methods that do not show the same of the
// same value.
const maxVetted = 5

// vet makes the call of tokens so, and has the methods that show something else the
// second time asked no more, since a value that holds when it was made, or where
// it is, tells nothing of the version by it. It reports whether there were any.
func (c comparison) vet(tokens []string) bool {
	c.restart()
	a, b, _ := c.both(tokens)
	if c.chancy() {
		time.Sleep(timeStep)
	}
	c.restart()
	x, y, _ := c.both(tokens)
	bad := slices.Concat(unsteadyAsked(a, x), unsteadyAsked(b, y))
	slices.Sort(bad)
	c.dropped.add(slices.Compact(bad))
	c.restart()
	return len(bad) > 0
}

func unasked(nodes []observe.Node) []observe.Node {
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Seen, out[i].Said, out[i].Asked, out[i].Parts = nil, nil, "", unasked(out[i].Parts)
	}
	return out
}

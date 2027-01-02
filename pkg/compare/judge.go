package compare

import (
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/runtime/observe"
)

type verdict int

const (
	same verdict = iota + 1
	differs
	// textOnly is two errors that say different things.
	textOnly
	// dropped is an input that is none on either side: no value it takes could
	// be made.
	dropped
	// undecided is an input that ran into a limit that says nothing of it, or
	// whose results cannot be compared.
	undecided
)

// judge compares what the two sides did with one input, and says what else is
// to be noted of the function.
func judge(a, b observe.Obs) (said verdict, notes []string) {
	for _, k := range []string{a.Kind, b.Kind} {
		if k == observe.TooMuch || k == observe.Stopped || k == observe.Broken {
			return undecided, nil
		}
	}
	switch {
	case a.Kind != b.Kind:
		return differs, nil
	case a.Kind == observe.Slow:
		return undecided, nil
	case a.Kind != observe.Unmade && (a.Out != b.Out || a.Err != b.Err):
		return differs, nil
	case a.Kind == observe.Unmade:
		if a.Text != b.Text {
			return differs, nil
		}
		return dropped, nil
	case a.Kind == observe.Panicked:
		if unaddressed(a.Text) != unaddressed(b.Text) {
			return same, []string{"on some inputs both panic and say different things"}
		}
		return same, nil
	case a.Kind != observe.OK && a.Kind != observe.Failed:
		return same, nil
	}
	if len(a.Values) != len(b.Values) {
		return differs, nil
	}
	n := &nodes{}
	if a.Placed || b.Placed {
		n.note("on some inputs what it gives names an address or a line of the code, which is not compared")
	}
	for i := range a.Values {
		n.compare(a.Values[i], b.Values[i])
	}
	if !n.differ && len(a.After) == len(b.After) {
		// What a call leaves of what it was given is compared where it can be:
		// a part that cannot says nothing of the results.
		after := &nodes{}
		for i := range a.After {
			after.compare(a.After[i], b.After[i])
		}
		n.differ = after.differ
		if after.differ && !a.Nothing {
			n.note("on some inputs only what it leaves in what it was given differs, and what it gives is the same")
		}
		for _, note := range after.notes {
			n.note(note)
		}
	}
	switch {
	case n.differ, a.Kind == observe.Failed && !slices.Equal(a.Is, b.Is):
		return differs, n.notes
	case a.Kind == observe.Failed && a.Text != b.Text:
		return textOnly, n.notes
	case n.unknown && !n.known && a.Kind == observe.OK:
		return undecided, n.notes
	}
	return same, n.notes
}

// judge is judge of two calls of the function. Code that uses package unsafe may
// break memory, which then ends the program on one side, or not, for how each was
// built: that says nothing of what the function gives.
func (c comparison) judge(a, b observe.Obs) (said verdict, notes []string) {
	said, notes = c.judged(a, b)
	if c.chancy() {
		// Whether what two values keep to themselves differs is by chance then.
		notes = slices.DeleteFunc(notes, func(n string) bool { return strings.Contains(n, holdsElse) || strings.Contains(n, keepsElse) })
		if keptInside(a.Values) || keptInside(b.Values) || keptInside(a.After) || keptInside(b.After) {
			notes = append(notes, keptNotCompared)
		}
	}
	return said, notes
}

// neitherEnds and keptNotCompared are notes of a function.
const (
	neitherEnds     = "on some inputs neither version ends the call, so nothing is said of them"
	keptNotCompared = "what it keeps to itself is not compared, as it may hold a time or a random number"
)

// keptInside reports whether some of nodes keeps something to itself.
func keptInside(nodes []observe.Node) bool {
	return slices.ContainsFunc(nodes, func(n observe.Node) bool {
		return n.Kind == observe.Held || n.Hidden != "" || keptInside(n.Parts)
	})
}

// holdsElse and keepsElse are in the notes of what differs only inside.
const (
	holdsElse = " holds something else"
	keepsElse = " keeps to itself differ,"
)

func (c comparison) judged(a, b observe.Obs) (said verdict, notes []string) {
	if c.f.Unsafe == "" || (a.Kind == observe.Crashed) == (b.Kind == observe.Crashed) {
		return judge(a, b)
	}
	side := "newer"
	if a.Kind == observe.Crashed {
		side = "older"
	}
	return undecided, []string{"on some inputs the program ended in the " + side + " version alone, which is not counted as a difference, since it may come of memory that unsafe broke: " + c.f.Unsafe}
}

// sayWanted reports whether the two hold values that keep their state to
// themselves whose digests do not show them equal, and whose String may be
// asked. Of what may hold a time or a random number they may be equal by chance, and
// each is asked.
func sayWanted(a, b observe.Obs, chancy bool) bool {
	var wanted func(l, r observe.Node) bool
	wanted = func(l, r observe.Node) bool {
		if l.Kind == observe.Held && r.Kind == observe.Held {
			return l.Sayable && r.Sayable && l.Said == nil && l.Seen == nil && (chancy || !alike(l, r))
		}
		return slices.ContainsFunc(partners(l, r), func(at [2]int) bool { return wanted(l.Parts[at[0]], r.Parts[at[1]]) })
	}
	// What a call gives, and what it leaves, is as a value made of them.
	return wanted(observe.Node{Parts: a.Values}, observe.Node{Parts: b.Values}) || wanted(observe.Node{Parts: a.After}, observe.Node{Parts: b.After})
}

// shownBy are the places in a.Seen of the methods that give something else on
// b than on a.
func shownBy(a, b observe.Node) (out []int) {
	for i, x := range a.Seen {
		j := slices.IndexFunc(b.Seen, func(y observe.Node) bool { return y.Of == x.Of })
		if j < 0 {
			continue
		}
		n := &nodes{}
		n.compare(x, b.Seen[j])
		if n.differ {
			out = append(out, i)
		}
	}
	return out
}

// alike reports whether two held values are laid out alike and hold the same.
func alike(a, b observe.Node) bool {
	return a.Type == b.Type && a.Layout == b.Layout && a.Value != "" && a.Value == b.Value
}

// nodes is the comparing of two results, part by part.
type nodes struct {
	// differ says that a part differs, known that a part was compared, and
	// unknown that one could not be.
	differ, known, unknown bool
	notes                  []string
}

func (n *nodes) note(s string) {
	if !slices.Contains(n.notes, s) {
		n.notes = append(n.notes, s)
	}
}

func (n *nodes) cannot(why string) {
	n.unknown = true
	n.note(why)
}

func (n *nodes) compare(a, b observe.Node) {
	switch {
	case a.Kind == observe.Opaque && b.Kind == observe.Opaque && a.Type == b.Type:
		n.cannot("a " + a.Type + " it gives cannot be compared")
		return
	case a.Kind != b.Kind || a.Type != b.Type:
		n.differ = true
		return
	}
	if a.Empty != b.Empty && len(a.Parts) == 0 && len(b.Parts) == 0 {
		n.note("on some inputs one side gives nil and the other an empty slice or map, which is not counted as a difference")
	}
	if a.Negative != b.Negative {
		n.note("on some inputs one side gives 0 and the other -0, which is not counted as a difference")
	}
	switch a.Kind {
	case observe.Held:
		switch {
		case a.Seen != nil && b.Seen != nil:
			// What a value of the module keeps to itself is seen from outside.
			n.known = true
			if len(shownBy(a, b)) > 0 || a.Said != nil && b.Said != nil && *a.Said != *b.Said {
				n.differ = true
			} else if !alike(a, b) {
				n.note("on some inputs a " + a.Type + " it gives" + holdsElse + " inside, which none of its methods shows, and which is not counted as a difference")
			}
		case alike(a, b):
			n.known = true
		case a.Said != nil && b.Said != nil:
			n.known = true
			n.differ = n.differ || *a.Said != *b.Said
			if *a.Said == *b.Said && a.Layout == b.Layout && a.Value != b.Value {
				n.note("on some inputs a " + a.Type + " it gives says the same on both sides and" + holdsElse)
			}
		case a.Own && b.Own && a.Layout == b.Layout:
			n.known = true
			n.note("on some inputs a " + a.Type + " it gives" + holdsElse + " inside, which no method that may be called shows, and which is not counted as a difference")
		case a.Sayable && b.Sayable:
			n.cannot("on some inputs a " + a.Type + " it gives holds something else, and was not asked what it says")
		case a.Layout == b.Layout && a.Value != "" && b.Value != "":
			n.known = true
			n.differ = n.differ || a.Value != b.Value
		default:
			n.cannot("a " + a.Type + " it gives keeps its state to itself and is laid out differently, so the two cannot be compared")
		}
	case observe.Struct:
		if a.Layout == b.Layout && a.Hidden != b.Hidden {
			n.note("on some inputs the fields a " + a.Type + keepsElse + " which is not counted as a difference")
		}
		for i, name := range a.Names {
			if j := slices.Index(b.Names, name); j >= 0 {
				n.compare(a.Parts[i], b.Parts[j])
			} else {
				n.note("the field " + name + " of " + a.Type + " is in the older one alone, and is not compared")
			}
		}
		for _, name := range b.Names {
			if !slices.Contains(a.Names, name) {
				n.note("the field " + name + " of " + b.Type + " is in the newer one alone, and is not compared")
			}
		}
		if len(a.Names) == 0 && len(b.Names) == 0 {
			n.known = true
		}
	case observe.List, observe.Map:
		n.known = true
		if len(a.Parts) != len(b.Parts) {
			n.differ = true
			return
		}
		for i := range a.Parts {
			n.compare(a.Parts[i], b.Parts[i])
		}
	default:
		n.known = true
		n.differ = n.differ || a.Value != b.Value
	}
}

// quoted writes s as Go quotes it.
func quoted(s string) string { return strconv.Quote(s) }

package compare

import (
	"slices"
	"strconv"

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
	case a.Kind == observe.Unmade:
		if a.Text != b.Text {
			return differs, nil
		}
		return dropped, nil
	case a.Kind == observe.Failed:
		if a.Text != b.Text {
			return textOnly, nil
		}
		return same, nil
	case a.Kind != observe.OK:
		return same, nil
	}
	if len(a.Values) != len(b.Values) {
		return differs, nil
	}
	n := &nodes{}
	for i := range a.Values {
		n.compare(a.Values[i], b.Values[i])
	}
	switch {
	case n.differ:
		return differs, n.notes
	case n.unknown && !n.known:
		return undecided, n.notes
	}
	return same, n.notes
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
	switch a.Kind {
	case observe.Held:
		switch {
		case a.Said != nil && b.Said != nil:
			n.known = true
			n.differ = n.differ || *a.Said != *b.Said
		case a.Layout == b.Layout && a.Value != "" && b.Value != "":
			n.known = true
			n.differ = n.differ || a.Value != b.Value
		default:
			n.cannot("a " + a.Type + " it gives keeps its state to itself and is laid out differently, so the two cannot be compared")
		}
	case observe.Struct:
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

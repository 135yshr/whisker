package compare

import (
	"testing"

	"github.com/135yshr/whisker/runtime/observe"
)

func TestOnlyWhatBothSidesCanBeAskedIsCompared(t *testing.T) {
	seen := func(nodes ...observe.Node) observe.Obs {
		return observe.Obs{
			Kind: observe.OK, Nothing: true,
			Values: []observe.Node{{Kind: observe.Held, Type: "*lib.T", Value: "1", Layout: "l", Own: true, Seen: nodes}},
		}
	}
	at := func(of, value string) observe.Node { return observe.Node{Of: of, Value: value} }
	a := seen(at("Len", "1"), at("Peek", aPanicked), at("Low", "1"))
	b := seen(at("Len", "1"), at("Peek", "2"))
	a.After = []observe.Node{at("Keys", "1"), at("Size", "2")}
	b.After = []observe.Node{at("Size", "2")}
	a, b = matched(a, b)
	if x, y := a.Values[0].Seen, b.Values[0].Seen; len(x) != 1 || len(y) != 1 || x[0].Of != "Len" || y[0].Of != "Len" {
		t.Errorf("seen: %+v, %+v", x, y)
	}
	if len(a.After) != 1 || len(b.After) != 1 || a.After[0].Of != "Size" {
		t.Errorf("read: %+v, %+v", a.After, b.After)
	}
	if said, _ := judge(a, b); said != same {
		t.Errorf("judged %v", said)
	}
}

const aPanicked = "a panic"

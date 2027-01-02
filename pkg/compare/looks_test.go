package compare

import (
	"strings"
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
	a := seen(at("Len", "1"), at("Top", aPanicked), at("Low", "1"))
	b := seen(at("Len", "1"), at("Top", "2"))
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

// Fields are matched by their names: one version may have more of them, or have
// them in another order.
func TestWhatMethodsGiveIsMatchedByTheNameOfTheField(t *testing.T) {
	held := func(give string, methods ...string) observe.Node {
		n := observe.Node{Kind: observe.Held, Type: "lib.T", Value: "#" + give, Layout: "a", Own: true, Asked: "T", Seen: []observe.Node{}}
		for _, m := range methods {
			n.Seen = append(n.Seen, observe.Node{Value: give, Of: m})
		}
		return n
	}
	record := func(names []string, parts ...observe.Node) observe.Obs {
		return gives(observe.Node{Kind: observe.Struct, Type: "lib.R", Names: names, Parts: parts})
	}
	older := record([]string{"A"}, held("1", "Get", "Only"))
	newer := record([]string{"New", "A"}, held("2", "Other"), held("1", "Get"))
	if a, b := matched(older, newer); len(a.Values[0].Parts[0].Seen) != 1 || len(b.Values[0].Parts[1].Seen) != 1 {
		t.Errorf("matched %+v and %+v", a.Values, b.Values)
	}
	got := Run(textFunc(), always(record([]string{"A"}, held("1", "Get"))), always(record([]string{"New", "A"}, held("1", "Get"), held("2", "Get"))), opt)
	if got.Status != Differs || got.Kinds[0].OldGave == got.Kinds[0].NewGave {
		t.Errorf("%+v", got)
	}
	says := func(how string, names []string, text string) observe.Obs {
		n := observe.Node{Kind: observe.Held, Type: "lib.T", Value: "#" + text, Layout: text, Sayable: true}
		if strings.Contains(how, observe.Say) {
			n.Said = &text
		}
		parts := []observe.Node{scalar("0"), n}
		return record(names, parts[len(parts)-len(names):]...)
	}
	got = Run(textFunc(), how(func(h string) observe.Obs { return says(h, []string{"A"}, "x") }), how(func(h string) observe.Obs { return says(h, []string{"New", "A"}, "y") }), opt)
	if got.Status != Differs {
		t.Errorf("what a field says is not asked: %+v", got)
	}
}

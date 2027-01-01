package compare

import (
	"bytes"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/observe"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// No test here is parallel: the generators of the process are built on the values
// of one Run (see rttesting.NewInputsOf).

// side answers a call as its function says.
type side func(tokens []string) observe.Obs

func (s side) Call(_, _ string, tokens []string) observe.Obs { return s(tokens) }

func gives(values ...observe.Node) observe.Obs {
	return observe.Obs{Kind: observe.OK, Values: values}
}

func scalar(v string) observe.Node { return observe.Node{Value: v} }

// always answers o to every call.
func always(o observe.Obs) side { return func([]string) observe.Obs { return o } }

func textFunc() Func {
	return Func{Key: "F", Operands: []Operand{{}}, Params: []suggest.Type{{Kind: suggest.String}}}
}

var opt = Options{Seed: 1, Count: 200}

func TestWhatIsTheSameAndWhatDiffers(t *testing.T) {
	said := func(s string) *string { return &s }
	held := func(digest, layout string, text *string) observe.Node {
		return observe.Node{Kind: observe.Held, Type: "lib.T", Value: digest, Layout: layout, Said: text}
	}
	record := func(names []string, parts ...observe.Node) observe.Node {
		return observe.Node{Kind: observe.Struct, Type: "lib.R", Names: names, Parts: parts}
	}
	opaque := observe.Node{Kind: observe.Opaque, Type: "func()"}
	for name, tt := range map[string]struct {
		old, new observe.Obs
		status   Status
		textOnly bool
		note     string
	}{
		"a number that is not one":    {gives(scalar("NaN")), gives(scalar("NaN")), Same, false, ""},
		"two values":                  {gives(scalar("1")), gives(scalar("2")), Differs, false, ""},
		"a value and an error":        {gives(scalar("1")), observe.Obs{Kind: observe.Failed, Text: "no"}, Differs, false, ""},
		"two errors that say alike":   {observe.Obs{Kind: observe.Failed, Text: "no"}, observe.Obs{Kind: observe.Failed, Text: "no"}, Same, false, ""},
		"two errors that say more":    {observe.Obs{Kind: observe.Failed, Text: "no"}, observe.Obs{Kind: observe.Failed, Text: "not at all"}, Same, true, ""},
		"two panics":                  {observe.Obs{Kind: observe.Panicked, Text: "a"}, observe.Obs{Kind: observe.Panicked, Text: "b"}, Same, false, ""},
		"a panic on one side":         {gives(), observe.Obs{Kind: observe.Panicked}, Differs, false, ""},
		"no end on one side":          {gives(), observe.Obs{Kind: observe.Slow}, Differs, false, ""},
		"no end on either":            {observe.Obs{Kind: observe.Slow}, observe.Obs{Kind: observe.Slow}, NotCompared, false, ""},
		"ended by the clock":          {gives(), observe.Obs{Kind: observe.Stopped}, NotCompared, false, ""},
		"too much memory":             {observe.Obs{Kind: observe.TooMuch}, gives(), NotCompared, false, ""},
		"held, saying alike":          {gives(held("#1", "a", said("x"))), gives(held("#2", "b", said("x"))), Same, false, ""},
		"held, saying otherwise":      {gives(held("#1", "a", said("x"))), gives(held("#2", "a", said("y"))), Differs, false, ""},
		"held, laid out alike":        {gives(held("#1", "a", nil)), gives(held("#2", "a", nil)), Differs, false, ""},
		"held, laid out differently":  {gives(held("#1", "a", nil)), gives(held("#2", "b", nil)), NotCompared, false, "laid out differently"},
		"a field more":                {gives(record([]string{"A"}, scalar("1"))), gives(record([]string{"A", "B"}, scalar("1"), scalar("2"))), Same, false, "the field B of lib.R is in the newer one alone"},
		"a field that differs":        {gives(record([]string{"A"}, scalar("1"))), gives(record([]string{"A", "B"}, scalar("2"), scalar("2"))), Differs, false, "the field B"},
		"a function":                  {gives(opaque), gives(opaque), NotCompared, false, "cannot be compared"},
		"a function beside a number":  {gives(scalar("1"), opaque), gives(scalar("1"), opaque), Same, false, "cannot be compared"},
		"another type in a box":       {gives(observe.Node{Type: "int", Value: "1"}), gives(observe.Node{Type: "int64", Value: "1"}), Differs, false, ""},
		"no value to call with":       {observe.Obs{Kind: observe.Unmade, Text: "error"}, observe.Obs{Kind: observe.Unmade, Text: "error"}, NotCompared, false, ""},
		"no value on one side alone":  {gives(), observe.Obs{Kind: observe.Unmade, Text: "error"}, Differs, false, ""},
		"the end of the program once": {gives(), observe.Obs{Kind: observe.Crashed}, Differs, false, ""},
	} {
		got := Run(textFunc(), always(tt.old), always(tt.new), opt)
		if got.Status != tt.status || (got.TextOnly > 0) != tt.textOnly {
			t.Errorf("%s: %+v", name, got)
		}
		if tt.note != "" && !strings.Contains(strings.Join(got.Notes, "\n"), tt.note) {
			t.Errorf("%s: notes %q", name, got.Notes)
		}
	}
}

func TestTheSmallestInputIsShown(t *testing.T) {
	hasSpace := side(func(tokens []string) observe.Obs {
		s, _ := strconv.Unquote(tokens[0])
		return gives(scalar(strconv.FormatBool(strings.Contains(s, " "))))
	})
	got := Run(textFunc(), always(gives(scalar("false"))), hasSpace, opt)
	if got.Status != Differs || len(got.Kinds) != 1 {
		t.Fatalf("%+v", got)
	}
	if k := got.Kinds[0]; k.Call != `F(" ")` || k.OldGave != "false" || k.NewGave != "true" || k.Count != got.Differing {
		t.Errorf("%+v", k)
	}
}

func TestAFunctionThatDoesNotGiveTheSameEachTimeIsNotCompared(t *testing.T) {
	calls := 0
	counts := side(func([]string) observe.Obs {
		calls++
		return gives(scalar(strconv.Itoa(calls)))
	})
	got := Run(textFunc(), always(gives(scalar("0"))), counts, opt)
	if got.Status != NotCompared || !strings.Contains(got.Why, "does not give the same each time") {
		t.Errorf("%+v", got)
	}
}

func TestAProgramThatKeepsEndingIsRunNoMore(t *testing.T) {
	calls := 0
	got := Run(textFunc(), always(gives()), side(func([]string) observe.Obs {
		calls++
		return observe.Obs{Kind: observe.Crashed}
	}), opt)
	if got.Status != Differs || got.Differing != maxEnded || calls > 3*maxEnded || len(got.Notes) != 1 {
		t.Errorf("%d calls: %+v", calls, got)
	}
}

func TestNumbersAreWithinTheirGoType(t *testing.T) {
	f := Func{Key: "F", Operands: []Operand{{}}, Params: []suggest.Type{{Kind: suggest.Int, Bits: 8, Unsigned: true}}}
	check := side(func(tokens []string) observe.Obs {
		if n, err := strconv.Atoi(tokens[0]); err != nil || n < 0 || n > 255 {
			t.Errorf("a uint8 is given %s", tokens[0])
		}
		return gives()
	})
	if got := Run(f, check, check, opt); got.Status != Same || got.Compared != opt.Count {
		t.Errorf("%+v", got)
	}
}

func TestAFunctionThatTakesNothingIsCalledOnce(t *testing.T) {
	got := Run(Func{Key: "F"}, always(gives(scalar("1"))), always(gives(scalar("2"))), opt)
	if got.Status != Differs || got.Compared != 1 || got.Kinds[0].Call != "F()" {
		t.Errorf("%+v", got)
	}
}

func TestAMethodIsWrittenOnWhatItIsCalledOn(t *testing.T) {
	f := Func{Key: "T.Less", Method: true, Operands: []Operand{{Maker: "New", N: 1}, {}},
		Params: []suggest.Type{{Kind: suggest.String}, {Kind: suggest.Bool}}}
	got := Run(f, always(gives(scalar("1"))), always(gives(scalar("2"))), opt)
	if got.Status != Differs || got.Kinds[0].Call != `New("").Less(false)` {
		t.Errorf("%+v", got.Kinds)
	}
}

func TestTheReportIsInTheOrderOfTheNames(t *testing.T) {
	r := Report{What: "example.com/lib", Old: "v1", New: "v2", Seed: 1, Count: 5, Results: []Result{
		{Key: "B", Status: SameCode}, {Key: "A", Status: Same, Compared: 1, Undecided: 2},
	}, OldOnly: []string{"D", "C"}}
	var out bytes.Buffer
	r.Write(&out)
	want := `example.com/lib: v1 and v2 (seed 1, up to 5 inputs each)

A: same on 1 input; 2 inputs ran into a limit or could not be compared
B: the same code on both sides, so it is not run

only in v1: C, D

Functions: 0 differ, 1 the same on the inputs tried, 1 with the same code, 0 not compared.
Inputs that show no difference do not say that there is none.
`
	if out.String() != want {
		t.Errorf("got:\n%s", out.String())
	}
	if r.Differs() || !r.Compared() {
		t.Error("nothing differs, and something was compared")
	}
}

func TestAnAddressIsNotShown(t *testing.T) {
	got := Run(textFunc(), always(gives()), always(observe.Obs{Kind: observe.Panicked, Text: "0xc000012345"}), opt)
	if k := got.Kinds[0]; k.NewGave != "a panic: 0x…" {
		t.Errorf("%q", k.NewGave)
	}
}

// A call that only one side does not end is made again with more, and is a
// difference only where it still does not end.
func TestASlowerFunctionIsNotOneThatDoesNotEnd(t *testing.T) {
	slower := how(func(how string) observe.Obs {
		if strings.Contains(how, observe.Long) {
			return gives(scalar("1"))
		}
		return observe.Obs{Kind: observe.Slow}
	})
	if got := Run(textFunc(), always(gives(scalar("1"))), slower, opt); got.Status != Same || got.Compared != opt.Count {
		t.Errorf("slower: %+v", got)
	}
	for _, kind := range []string{observe.Slow, observe.Crashed} {
		got := Run(textFunc(), always(gives(scalar("1"))), always(observe.Obs{Kind: kind}), opt)
		if got.Status != Differs {
			t.Errorf("%s: %+v", kind, got)
		}
	}
	var out bytes.Buffer
	Report{Old: "v1", New: "v2", Results: []Result{Run(textFunc(), always(gives()), always(observe.Obs{Kind: observe.Slow}), opt)}}.Write(&out)
	if want := "v2 did not end within 20000000 steps and the memory of a call where v1 returns"; !strings.Contains(out.String(), want) {
		t.Errorf("no %q in:\n%s", want, out.String())
	}
}

// A call that neither side ends is made again with more, and tells something only
// where both end then.
func TestBothSidesAreGivenMoreWhereNeitherEnds(t *testing.T) {
	var long atomic.Int64 // the two sides are called at once
	slow := observe.Obs{Kind: observe.Slow, Steps: rttesting.TrialInputSteps}
	then := func(o observe.Obs) Side {
		return how(func(how string) observe.Obs {
			if strings.Contains(how, observe.Long) {
				long.Add(1)
				return o
			}
			return slow
		})
	}
	for name, tt := range map[string]struct {
		older, newer observe.Obs
		want         Status
		long         int64
	}{
		"both the same":     {gives(scalar("1")), gives(scalar("1")), Same, 0},
		"both differ":       {gives(scalar("1")), gives(scalar("2")), Differs, 0},
		"one alone":         {gives(scalar("1")), slow, NotCompared, 2 * maxPatience},
		"neither":           {slow, slow, NotCompared, 2 * maxPatience},
		"one ends for good": {observe.Obs{Kind: observe.Crashed}, slow, NotCompared, 2 * maxPatience},
	} {
		long.Store(0)
		got := Run(textFunc(), then(tt.older), then(tt.newer), opt)
		if got.Status != tt.want || tt.long > 0 && long.Load() != tt.long || long.Load() > 200 {
			t.Errorf("%s: %d long calls, %+v", name, long.Load(), got)
		}
	}
}

func TestAFunctionTheClockStopsIsRunNoMore(t *testing.T) {
	calls := 0
	got := Run(textFunc(), always(gives()), side(func([]string) observe.Obs {
		calls++
		return observe.Obs{Kind: observe.Stopped}
	}), opt)
	// One more tells whether the clock ends the first again.
	if calls != maxStopped+1 || got.Status != NotCompared || !strings.Contains(strings.Join(got.Notes, "\n"), "calls were stopped") {
		t.Errorf("%d calls: %+v", calls, got)
	}
}

// What a value says is asked only where the digests of two do not show them
// equal.
func TestWhatAValueSaysIsAskedOnlyWhereDigestsDiffer(t *testing.T) {
	held := func(digest, text string) how {
		return func(h string) observe.Obs {
			n := observe.Node{Kind: observe.Held, Type: "lib.T", Value: digest, Layout: "a", Sayable: true}
			if strings.Contains(h, observe.Say) {
				n.Said = &text
			}
			return gives(n)
		}
	}
	var asked atomic.Bool // both sides are called at once
	equal := how(func(h string) observe.Obs {
		if strings.Contains(h, observe.Say) {
			asked.Store(true)
		}
		return held("#1", "x")(h)
	})
	if got := Run(textFunc(), equal, equal, opt); got.Status != Same || asked.Load() {
		t.Errorf("equal: asked %v, %+v", asked.Load(), got)
	}
	if got := Run(textFunc(), held("#1", "x"), held("#2", "y"), opt); got.Status != Differs || got.Kinds[0].NewGave != `lib.T that says "y"` {
		t.Errorf("saying otherwise: %+v", got)
	}
	got := Run(textFunc(), held("#1", "x"), held("#2", "x"), opt)
	if got.Status != Same || !strings.Contains(strings.Join(got.Notes, "\n"), "holds something else") {
		t.Errorf("saying alike: %+v", got)
	}
}

func TestWhatIsGivenBesideAnErrorIsCompared(t *testing.T) {
	failed := func(v string) side {
		return always(observe.Obs{Kind: observe.Failed, Text: "no", Values: []observe.Node{scalar(v)}})
	}
	got := Run(textFunc(), failed("0"), failed("-1"), opt)
	if got.Status != Differs || got.Kinds[0].NewGave != `-1 and the error "no"` {
		t.Errorf("%+v", got)
	}
}

// how answers a call by the way it is made.
type how func(how string) observe.Obs

func (h how) Call(way, _ string, _ []string) observe.Obs { return h(way) }

// A program that ends on one side alone is a difference, but not where the code
// uses package unsafe, which may end it for no reason of the function.
func TestAnEndThatUnsafeMayMakeIsNoDifference(t *testing.T) {
	crash := side(func(tokens []string) observe.Obs {
		if strings.Contains(tokens[0], " ") {
			return observe.Obs{Kind: observe.Crashed}
		}
		return gives(scalar("1"))
	})
	if got := Run(textFunc(), always(gives(scalar("1"))), crash, opt); got.Status != Differs {
		t.Errorf("%+v", got)
	}
	f := textFunc()
	f.Keeps, f.Unsafe = "it uses unsafe", "lib/f.go:3: F uses unsafe"
	got := Run(f, always(gives(scalar("1"))), crash, opt)
	if got.Status != Same || got.Undecided == 0 || len(got.Notes) == 0 || !strings.Contains(strings.Join(got.Notes, "\n"), "ended in the newer version alone") {
		t.Errorf("%+v", got)
	}
	// What it gives still differs.
	if got := Run(f, always(gives(scalar("2"))), crash, opt); got.Status != Differs {
		t.Errorf("%+v", got)
	}
}

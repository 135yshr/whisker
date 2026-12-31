package compare

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/observe"
)

// side answers a call as its function says.
type side func(tokens []string) observe.Obs

func (s side) Call(_ string, tokens []string) observe.Obs { return s(tokens) }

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
	t.Parallel()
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
		"held, saying otherwise":      {gives(held("#1", "a", said("x"))), gives(held("#1", "a", said("y"))), Differs, false, ""},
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	calls := 0
	got := Run(textFunc(), always(gives()), side(func([]string) observe.Obs {
		calls++
		return observe.Obs{Kind: observe.Crashed}
	}), opt)
	if got.Status != Differs || got.Differing != maxEnded || calls > 2*maxEnded || len(got.Notes) != 1 {
		t.Errorf("%d calls: %+v", calls, got)
	}
}

func TestNumbersAreWithinTheirGoType(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	got := Run(Func{Key: "F"}, always(gives(scalar("1"))), always(gives(scalar("2"))), opt)
	if got.Status != Differs || got.Compared != 1 || got.Kinds[0].Call != "F()" {
		t.Errorf("%+v", got)
	}
}

func TestAMethodIsWrittenOnWhatItIsCalledOn(t *testing.T) {
	t.Parallel()
	f := Func{Key: "T.Less", Method: true, Operands: []Operand{{Maker: "New", N: 1}, {}},
		Params: []suggest.Type{{Kind: suggest.String}, {Kind: suggest.Bool}}}
	got := Run(f, always(gives(scalar("1"))), always(gives(scalar("2"))), opt)
	if got.Status != Differs || got.Kinds[0].Call != `New("").Less(false)` {
		t.Errorf("%+v", got.Kinds)
	}
}

func TestTheReportIsInTheOrderOfTheNames(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	got := Run(textFunc(), always(gives()), always(observe.Obs{Kind: observe.Panicked, Text: "0xc000012345"}), opt)
	if k := got.Kinds[0]; k.NewGave != "a panic: 0x…" {
		t.Errorf("%q", k.NewGave)
	}
}

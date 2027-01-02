package compare

import (
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/observe"
)

// program is a Side that counts the calls its program made, and answers by it.
type program struct {
	made, starts int
	does         func(how string, n int, tokens []string) observe.Obs
}

func (p *program) Restart() { p.made = 0; p.starts++ }

func (p *program) Call(how, _ string, tokens []string) observe.Obs {
	p.made++
	return p.does(how, p.made, tokens)
}

// keepingFunc is a function that keeps something for a later call.
func keepingFunc() Func {
	f := textFunc()
	f.Keeps = "n, a variable of the package"
	return f
}

// A call that one side alone is given more steps for is not one it made twice:
// what both keep for the next call is the same.
func TestACallMadeAgainWithMoreStepsLeavesBothSidesAlike(t *testing.T) {
	counts := func(slow bool) *program {
		return &program{does: func(how string, n int, tokens []string) observe.Obs {
			if slow && len(tokens[0]) > 6 && !strings.Contains(how, observe.Long) {
				return observe.Obs{Kind: observe.Slow}
			}
			return number(n)
		}}
	}
	if got := Run(keepingFunc(), counts(false), counts(true), opt); got.Status != Same || got.Compared != opt.Count {
		t.Errorf("one side slower: %+v", got)
	}
	// Where neither ends, each is ended at another place of the call.
	never := func(counted int) *program {
		p := &program{}
		p.does = func(_ string, n int, tokens []string) observe.Obs {
			if len(tokens[0]) > 20 {
				p.made += counted
				return observe.Obs{Kind: observe.Slow}
			}
			return number(n)
		}
		return p
	}
	if got := Run(keepingFunc(), never(0), never(1), opt); got.Status != Same {
		t.Errorf("neither ends: %+v", got)
	}
}

// What a call gave stands where it is made again only to ask what a value says.
func TestAskingWhatAValueSaysDoesNotReplaceWhatTheCallGave(t *testing.T) {
	held := func(digest, says string, value func(n int) string) *program {
		return &program{does: func(how string, n int, _ []string) observe.Obs {
			h := observe.Node{Kind: observe.Held, Type: "lib.T", Value: digest, Layout: "a", Sayable: true}
			if strings.Contains(how, observe.Say) {
				h.Said = &says
			}
			return gives(scalar(value(n)), h)
		}}
	}
	first := func(n int) string { return strconv.FormatBool(n == 1) }
	later := func(int) string { return "false" }
	if got := Run(keepingFunc(), held("#1", "x", first), held("#2", "x", later), opt); got.Status != Differs || got.Kinds[0].OldGave == got.Kinds[0].NewGave {
		t.Errorf("the first call alone differs: %+v", got)
	}
	if got := Run(keepingFunc(), held("#1", "x", strconv.Itoa), held("#2", "x", strconv.Itoa), opt); got.Status != Same {
		t.Errorf("what it says is the same: %+v", got)
	}
	if got := Run(keepingFunc(), held("#1", "x", strconv.Itoa), held("#2", "y", strconv.Itoa), opt); got.Status != Differs {
		t.Errorf("what it says differs: %+v", got)
	}
}

// An input that differed, and differs no more once it is asked a few times alone,
// is counted among those nothing is said of.
func TestADifferenceThatIsNotSeenEachTimeIsNotCounted(t *testing.T) {
	var flaky string
	asked, calls := 0, 0
	seen := map[string]bool{}
	newer := side(func(tokens []string) observe.Obs {
		in := tokens[0]
		// Later than those that are all asked again (see rerun).
		calls++
		if flaky == "" && !seen[in] && calls > rerun && !strings.Contains(in, " ") {
			flaky = in
		}
		seen[in] = true
		switch {
		case strings.Contains(in, " "):
			return gives(scalar("2"))
		case in == flaky && asked < 3:
			asked++
			return observe.Obs{Kind: observe.Panicked}
		}
		return gives(scalar("1"))
	})
	got := Run(textFunc(), always(gives(scalar("1"))), newer, opt)
	if got.Status != Differs || len(got.Kinds) != 1 {
		t.Fatalf("%+v", got)
	}
	if got.Differing != got.Kinds[0].Count || got.Undecided != 1 || got.Compared != opt.Count-1 {
		t.Errorf("%d of %d differ, %d undecided, where the kind shown has %d", got.Differing, got.Compared, got.Undecided, got.Kinds[0].Count)
	}
}

// What a call gives is shown before what it only leaves in what it was given,
// though that differs more often, and where both give an error too.
func TestWhatIsGivenIsShownBeforeWhatIsLeft(t *testing.T) {
	sides := func(given, left string) side {
		return func(tokens []string) observe.Obs {
			o := gives(scalar("1"))
			if strings.Contains(tokens[0], "a") {
				o.Kind, o.Text = observe.Failed, "no"
			} else if strings.Contains(tokens[0], " ") {
				o.Values[0].Value = given
			}
			o.After = []observe.Node{scalar(left)}
			return o
		}
	}
	got := Run(textFunc(), sides("1", `"x"`), sides("3", `"y"`), opt)
	if len(got.Kinds) != 3 || got.Kinds[0].NewGave != `3, leaving what it was given as "y"` || got.Kinds[1].Old != observe.Failed || got.Kinds[2].Count < got.Kinds[0].Count {
		t.Errorf("%+v", got.Kinds)
	}
}

// A goroutine left running by a call made again is one the function started.
func TestAGoroutineLeftRunningByACallMadeAgainIsNotLost(t *testing.T) {
	starts := func(digest string) *program {
		return &program{does: func(how string, _ int, _ []string) observe.Obs {
			o := gives(observe.Node{Kind: observe.Held, Type: "lib.T", Value: digest, Layout: "a", Sayable: true})
			if strings.Contains(how, observe.Say) {
				said := "x"
				o.Values[0].Said, o.Running = &said, true
			}
			return o
		}}
	}
	if got := Run(textFunc(), starts("#1"), starts("#2"), opt); got.Status != NotCompared || !strings.Contains(got.Why, "running") {
		t.Errorf("%+v", got)
	}
}

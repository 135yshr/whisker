package rt_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

type sequence interface{ Next() int }

// countModel is a model as the generated Go declares one: its state first.
type countModel struct{ rt.ModelState }

func (m *countModel) Next() int { return int(m.Step("next", next).(*rt.Int).Val) }

var next = rt.NewFunc("next", func(args ...rt.Value) rt.Value {
	n := args[0].(*rt.Int).Val
	return rt.NewTuple(rt.NewInt(n+1), rt.NewInt(n))
})

type tickets struct{ seq sequence }

func (t *tickets) Take() int { return t.seq.Next() }

const sequenceKey = "github.com/135yshr/whisker/runtime/rt_test.sequence"

func take(held rt.Value, state int64, during func()) rt.Value {
	return rt.CallHeldModel("take", (*countModel)(nil), sequenceKey, 1, "", func(args []rt.Value) rt.Value {
		if during != nil {
			during()
		}
		return rt.CallMember(args[0], "take", args[1:]...)
	}, held, rt.NewInt(state))
}

func panicOf(f func()) (said string) {
	defer func() {
		if r := recover(); r != nil {
			said = fmt.Sprint(r)
		}
	}()
	f()
	return ""
}

// The state is what each call is given, whatever an earlier one left, one that
// ended with a panic included; a call that waits for itself says so.
func TestCallHeldModelRunsEachCallOnTheStateItIsGiven(t *testing.T) {
	t.Parallel()
	held := rt.NewOpaque("*tickets", &tickets{seq: &countModel{}})
	if got := take(held, 4, nil).String(); got != "(5, 4)" {
		t.Errorf("got %s", got)
	}
	if said := panicOf(func() { take(held, 1, func() { take(held, 2, nil) }) }); !strings.Contains(said, "take was called while a call with the same model runs") {
		t.Errorf("a call inside a call said %q", said)
	}
	if said := panicOf(func() { take(held, 1, func() { panic("no") }) }); said != "no" {
		t.Errorf("a panic of the call said %q", said)
	}
	if got := take(held, 7, nil).String(); got != "(8, 7)" {
		t.Errorf("after a panic: got %s", got)
	}
	if said := panicOf(func() { rt.CallMember(held, "take") }); !strings.Contains(said, "outside a call that was given the state") {
		t.Errorf("a call with no state said %q", said)
	}
}

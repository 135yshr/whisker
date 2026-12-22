package leandiff

import (
	"context"
	"fmt"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// strBuiltinsWhisker calls each string builtin, the model of what the runtime
// calls (see leanexport's strbuiltin.go).
const strBuiltinsWhisker = "fn up(s String) String { upper(s) }\n\n" +
	"fn low(s String) String { lower(s) }\n\n" +
	"fn bare(s String) String { trim(s) }\n\n" +
	"fn has(s String, sub String) Bool { contains(s, sub) }\n\n" +
	"fn parts(s String, sep String) List[String] { split(s, sep) }\n\n" +
	"fn glue(s String, sep String) String { join(split(s, \",\"), sep) }\n\n" +
	"fn swap(s String, old String, new String) String { replace(s, old, new) }\n\n" +
	"fn pos(s String, sub String) Int { indexOf(s, sub) }\n\n" +
	"fn cut(s String, i Int, j Int) String { slice(s, i, j) }\n\n" +
	"fn wide(s String, n Int) String { pad(s, n) }\n"

// strBuiltinRun runs each definition as the runtime does, by the function
// the builtin calls: a defect it stops on is what the runtime says of it.
func strBuiltinRun(d *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
	fns := map[string]func(a []rt.Value) rt.Value{
		"up":    func(a []rt.Value) rt.Value { return rt.Upper(a[0]) },
		"low":   func(a []rt.Value) rt.Value { return rt.Lower(a[0]) },
		"bare":  func(a []rt.Value) rt.Value { return rt.Trim(a[0]) },
		"has":   func(a []rt.Value) rt.Value { return rt.Contains(a[0], a[1]) },
		"parts": func(a []rt.Value) rt.Value { return rt.Split(a[0], a[1]) },
		"glue":  func(a []rt.Value) rt.Value { return rt.Join(rt.Split(a[0], rt.NewString(",")), a[1]) },
		"swap":  func(a []rt.Value) rt.Value { return rt.Replace(a[0], a[1], a[2]) },
		"pos":   func(a []rt.Value) rt.Value { return rt.IndexOf(a[0], a[1]) },
		"cut":   func(a []rt.Value) rt.Value { return rt.Slice(a[0], a[1], a[2]) },
		"wide":  func(a []rt.Value) rt.Value { return rt.Pad(a[0], a[1]) },
	}
	f := fns[d.Name]
	out := make([]Outcome, len(cases))
	for i, c := range cases {
		out[i] = runtimeOutcome(func() rt.Value { return f(c) })
	}
	return out, nil
}

// runtimeOutcome is what a call of the runtime comes to: its value, or the
// defect it stops on.
func runtimeOutcome(call func() rt.Value) (o Outcome) {
	defer func() {
		if r := recover(); r != nil {
			v, ok := r.(*rt.Violation)
			if !ok {
				panic(r)
			}
			o = Outcome{Stopped: true, Kind: rttesting.DefectKind(v.Message, false), Message: v.Message}
		}
	}()
	return Outcome{Value: rttesting.EncodeValue(call())}
}

// [#202 AC2, AC3] Each string builtin, written as the model of the function
// the runtime calls, agrees with the runtime on every input drawn, and on
// strings that are not valid UTF-8, empty strings and separators, and
// matches that overlap: replace with nothing to search for, and pad to a
// width past 2^20, stop as the runtime stops, with .error .panic.
func TestTheStringBuiltinsAgreeWithTheRuntime(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exported(t, strBuiltinsWhisker)
	if len(defs) != 10 {
		t.Fatalf("defs: %+v", defs)
	}
	// The inputs drawn and the chosen ones are evaluated by Leans of their
	// own, at once: pad, which takes long to pad to 2^20, by two of them.
	t.Run("drawn", func(t *testing.T) {
		t.Parallel()
		rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 11, Count: 30, Run: strBuiltinRun, Eval: eval})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Failed() {
			t.Fatalf("%s\n%v", rep.Summary(), rep.Problems())
		}
		for _, d := range rep.Defs {
			if d.Compared == 0 {
				t.Errorf("%s is compared on no input: %s", d.Def.Name, d.Left)
			}
		}
	})

	// The chosen inputs: each string with each separator, and the indexes
	// and widths at the edges of what the runtime clamps and refuses.
	strs := []string{"", "aaa", "a,b,,c", ",", " \t x \u00a0", "\u3000日本\xff語 ", "ab\xffcd", "\xe2\x82", "ǅǆǄΣ", "İıI\ufffd"}
	seps := []string{"", "a", "aa", ",", "\xff", "\ufffd", "日", "b,"}
	widths := []int64{-1 << 63, -(1 << 20) - 1, -(1 << 20), -7, 0, 3, 1 << 20, 1<<20 + 1}
	byName := map[string]*leanexport.Def{}
	for i := range defs {
		byName[defs[i].Name] = &defs[i]
	}
	// chosen holds the inputs each Lean evaluates, and what the runtime
	// gives on them, by the name of its subtest.
	type inputs struct {
		evals []evaluation
		want  []Outcome
	}
	chosen := map[string]*inputs{}
	var groups []string
	addTo := func(group, name string, args ...rt.Value) {
		d := byName[name]
		in := chosen[group]
		if in == nil {
			in = &inputs{}
			chosen[group] = in
			groups = append(groups, group)
		}
		in.evals = append(in.evals, evaluation{def: d, args: args})
		o, rerr := strBuiltinRun(d, [][]rt.Value{args})
		if rerr != nil {
			t.Fatal(rerr)
		}
		in.want = append(in.want, o[0])
	}
	add := func(name string, args ...rt.Value) { addTo("chosen", name, args...) }
	for k, s := range strs {
		v := rt.NewString(s)
		add("up", v)
		add("low", v)
		add("bare", v)
		for _, sep := range seps {
			w := rt.NewString(sep)
			add("has", v, w)
			add("parts", v, w)
			add("glue", v, w)
			add("swap", v, w, rt.NewString("<>"))
			add("swap", v, w, rt.NewString(""))
			add("pos", v, w)
		}
		for _, n := range widths {
			addTo(fmt.Sprintf("chosen pad %d", 1+2*k/len(strs)), "wide", v, rt.NewInt(n))
		}
		for _, i := range []int64{-1 << 63, -2, 0, 1, 3, 1<<63 - 1} {
			for _, j := range []int64{-1, 0, 2, 1<<63 - 1} {
				add("cut", v, rt.NewInt(i), rt.NewInt(j))
			}
		}
	}
	for _, group := range groups {
		in := chosen[group]
		t.Run(group, func(t *testing.T) {
			t.Parallel()
			c := Config{File: f, Defs: defs, Eval: eval, PerInput: InputTimeout, Start: StartTimeout}
			results, stuck, err := c.evaluate(context.Background(), in.evals)
			if err != nil || stuck >= 0 {
				t.Fatalf("lean did not evaluate them all: %v (stuck at %d)", err, stuck)
			}
			for i, e := range in.evals {
				if !agree(in.want[i], results[i]) {
					t.Errorf("%s on %s: Go %s, Lean %s", e.def.Name, showArgs(e.def, e.args), showOutcome(in.want[i]), results[i])
				}
			}
		})
	}
}

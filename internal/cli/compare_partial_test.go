package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/runtime/observe"
)

func TestCompareWritesWhatItFoundSoFar(t *testing.T) {
	t.Parallel()
	run := []compared{{f: compare.Func{Key: "A"}}, {f: compare.Func{Key: "B"}}, {f: compare.Func{Key: "C"}}}
	p := &partial{report: compare.Report{What: "example.com/m", Old: "v1", New: "v2"}, run: run}
	var out strings.Builder
	p.write(&out)
	if out.Len() != 0 {
		t.Errorf("written with nothing run:\n%s", out.String())
	}
	// One that is being compared is told, though nothing else is.
	p.start(1)
	p.write(&out)
	if want := "A: not compared: the run was interrupted while it was compared"; !strings.Contains(out.String(), want) {
		t.Errorf("no %q in:\n%s", want, out.String())
	}
	out.Reset()
	p.add(compare.Result{Key: "A", Status: compare.Same, Compared: 3})
	p.start(2)
	p.write(&out)
	for _, want := range []string{"A: same on 3 inputs", "B: not compared: the run was interrupted while it was compared",
		"C: not compared: the run was interrupted before it was reached", "2 not compared"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	// What was found with nothing run is told too.
	for name, r := range map[string]compare.Report{
		"Gone":   {OldOnly: []string{"Gone"}},
		"Added":  {NewOnly: []string{"Added"}},
		"Misses": {Results: []compare.Result{{Key: "Misses", Status: compare.NotCompared, Why: "it takes a channel"}}},
	} {
		out.Reset()
		(&partial{report: r, run: run}).write(&out)
		if !strings.Contains(out.String(), name) || !strings.Contains(out.String(), "A: not compared: the run was interrupted before it was reached") {
			t.Errorf("%s is not told:\n%s", name, out.String())
		}
	}
}

// A function that differs only in that what it takes cannot be made is said under
// the one that makes it, also where that is said under another itself, and none
// is lost where two make what the other takes.
func TestCompareSaysWhatCannotBeMadeUnderTheLastOne(t *testing.T) {
	t.Parallel()
	differs := func(key, newer string) compare.Result {
		return compare.Result{Key: key, Status: compare.Differs, Differing: 1, Kinds: []compare.Kind{{Old: observe.OK, New: newer}}}
	}
	makes := func(key string, makers ...string) compared {
		return compared{f: compare.Func{Key: key}, observed: compiler.Observed{Key: key, Makers: makers}}
	}
	results := []compare.Result{differs("A", observe.Unmade), differs("B", observe.Unmade), differs("C", observe.Panicked), differs("D", observe.Unmade), differs("E", observe.Unmade)}
	run := []compared{makes("A", "B"), makes("B", "C"), makes("C"), makes("D", "E"), makes("E", "D")}
	var keys []string
	var notes strings.Builder
	for _, r := range underMaker(results, run) {
		keys = append(keys, r.Key)
		notes.WriteString(r.Key + ": " + strings.Join(r.Notes, "") + "\n")
	}
	if !slices.Equal(keys, []string{"C", "D"}) || !strings.Contains(notes.String(), "C: what it makes is given to A, B,") || !strings.Contains(notes.String(), "D: what it makes is given to E,") {
		t.Errorf("%q\n%s", keys, notes.String())
	}
}

func TestCompareTimeout(t *testing.T) {
	t.Parallel()
	a, err := parseCompareArgs([]string{"-timeout", "90s", "example.com/m", "v1.0.0", "v1.1.0"})
	if err != nil || a.timeout.Seconds() != 90 {
		t.Errorf("got %v, %v", a.timeout, err)
	}
	if _, err := parseCompareArgs([]string{"-timeout=0", "example.com/m", "v1.0.0", "v1.1.0"}); err == nil {
		t.Error("a time of 0 was taken")
	}
}

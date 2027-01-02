package compare

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/135yshr/whisker/runtime/observe"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// Report is what a comparison of two sides came to.
type Report struct {
	// What names what is compared, and Old and New the two sides.
	What, Old, New string
	Seed           uint64
	Count          int
	// Results are the functions both sides have, and OldOnly and NewOnly name
	// those one side alone has.
	Results          []Result
	OldOnly, NewOnly []string
}

// Differs reports whether some function differs, be it only after other calls.
func (r Report) Differs() bool {
	return slices.ContainsFunc(r.Results, func(x Result) bool { return x.Status == Differs || x.Status == AfterOthers })
}

// halted is how many functions have calls that one side alone did not finish.
func (r Report) halted() (n int) {
	for _, x := range r.Results {
		if len(x.Halts) > 0 {
			n++
		}
	}
	return n
}

// Unfinished reports whether one side alone did not finish some call.
func (r Report) Unfinished() bool { return r.halted() > 0 }

// Compared reports whether anything was compared: a function run, or one whose
// code is the same.
func (r Report) Compared() bool {
	return slices.ContainsFunc(r.Results, func(x Result) bool { return x.Status != NotCompared })
}

// Write writes the report, the functions in the order of their names.
func (r Report) Write(w io.Writer) {
	fmt.Fprintf(w, "%s: %s and %s (seed %d, up to %d inputs each)\n\n", r.What, r.Old, r.New, r.Seed, r.Count)
	results := slices.Clone(r.Results)
	slices.SortStableFunc(results, func(a, b Result) int { return cmp.Compare(a.Key, b.Key) })
	count := map[Status]int{}
	for _, x := range results {
		count[x.Status]++
		r.write(w, x)
	}
	if len(r.OldOnly) > 0 {
		fmt.Fprintf(w, "\nonly in %s: %s\n", r.Old, strings.Join(slices.Sorted(slices.Values(r.OldOnly)), ", "))
	}
	if len(r.NewOnly) > 0 {
		fmt.Fprintf(w, "\nonly in %s: %s\n", r.New, strings.Join(slices.Sorted(slices.Values(r.NewOnly)), ", "))
	}
	after := ""
	if n := count[AfterOthers]; n > 0 {
		after = fmt.Sprintf(" %d only after earlier calls,", n)
	}
	fmt.Fprintf(w, "\nFunctions: %d differ,"+after+" %d the same on the inputs tried, %d with the same code, %d not compared.\n",
		count[Differs], count[Same], count[SameCode], count[NotCompared])
	if n := r.halted(); n > 0 {
		fmt.Fprintf(w, "One version alone did not finish some calls of %d %s: see above. Nothing says that these are as they were.\n", n, map[bool]string{true: "function", false: "functions"}[n == 1])
	}
	fmt.Fprintln(w, "Inputs that show no difference do not say that there is none.")
}

func (r Report) write(w io.Writer, x Result) {
	undecided := ""
	if x.Undecided > 0 {
		undecided = fmt.Sprintf("; %s ran into a limit or could not be compared", inputs(x.Undecided))
	}
	// on is how many inputs there are of something, where that is the same on
	// every machine.
	on := inputs
	if x.Clocked {
		on = func(int) string { return "some inputs" }
		undecided = "; how many were run is not told, since the clock ended some calls"
	}
	switch x.Status {
	case SameCode:
		fmt.Fprintf(w, "%s: the same code on both sides, so it is not run\n", x.Key)
	case NotCompared:
		fmt.Fprintf(w, "%s: not compared: %s\n", x.Key, x.Why)
	case Same:
		where := ""
		if len(x.Halts) > 0 {
			where = " where both ended"
		}
		fmt.Fprintf(w, "%s: same on %s%s%s\n", x.Key, on(x.Compared), where, undecided)
	case Differs:
		if x.Why != "" {
			fmt.Fprintf(w, "%s: differs: %s\n", x.Key, x.Why)
			break
		}
		if x.Clocked {
			fmt.Fprintf(w, "%s: differs on some inputs%s\n", x.Key, undecided)
		} else {
			fmt.Fprintf(w, "%s: differs on %d of %s%s\n", x.Key, x.Differing, inputs(x.Compared), undecided)
		}
		for _, k := range x.Kinds {
			if x.Clocked {
				fmt.Fprintf(w, "  %s:\n", r.way(k))
			} else {
				fmt.Fprintf(w, "  %s, on %d:\n", r.way(k), k.Count)
			}
			for _, e := range append([]Example{{k.Call, k.OldGave, k.NewGave, k.From}}, k.More...) {
				fmt.Fprintf(w, "    %s%s\n      %s: %s\n      %s: %s\n", e.Call, origin(e.From), r.Old, e.OldGave, r.New, e.NewGave)
			}
		}
		if x.MoreKinds > 0 {
			fmt.Fprintf(w, "  and in %d more ways\n", x.MoreKinds)
		}
	}
	if x.Carried != nil {
		k := x.Carried.Example
		switch {
		case x.Clocked && x.Status == AfterOthers:
			fmt.Fprintf(w, "%s: differs only after earlier calls, on some inputs%s: no call differs alone\n", x.Key, undecided)
		case x.Clocked:
			fmt.Fprintf(w, "  only after earlier calls, on some more:\n")
		case x.Status == AfterOthers:
			fmt.Fprintf(w, "%s: differs only after earlier calls, on %d of %s%s: no call differs alone\n", x.Key, x.Carried.Count, inputs(x.Compared), undecided)
		default:
			fmt.Fprintf(w, "  only after earlier calls, on %d more:\n", x.Carried.Count)
		}
		fmt.Fprintf(w, "    %s%s\n      %s: %s\n      %s: %s\n", k.Call, origin(k.From), r.Old, k.OldGave, r.New, k.NewGave)
		if x.Keeps != "" {
			fmt.Fprintf(w, "  what lasts from one call to the next: %s\n", x.Keeps)
		}
	}
	for _, h := range x.Halts {
		side := r.Old
		if h.Newer {
			side = r.New
		}
		how := "did not end within the time a call has"
		if h.Kind == observe.TooMuch {
			how = "asked for more memory than a call may"
		}
		when := ""
		if h.After {
			when = ", called after others"
		} else if h.Once {
			when = ", which ended when it was called again"
		}
		fmt.Fprintf(w, "  %s alone %s on %s, so nothing is said of them, as %s%s\n", side, how, on(h.Count), h.Call, when)
	}
	if x.TextOnly > 0 {
		fmt.Fprintf(w, "  on %s the two errors say different things, which is not counted as a difference\n", on(x.TextOnly))
	}
	for _, n := range x.Notes {
		fmt.Fprintf(w, "  note: %s\n", n)
	}
}

// origin says after a call where its input is from.
func origin(from string) string {
	if from == "" {
		return ""
	}
	return "    [" + from + "]"
}

func inputs(n int) string {
	if n == 1 {
		return "1 input"
	}
	return fmt.Sprintf("%d inputs", n)
}

// way says how the two sides differ.
func (r Report) way(k Kind) string {
	if k.Old == k.New {
		return "the results differ"
	}
	does := map[string]string{
		observe.OK: "returns", observe.Failed: "gives an error", observe.Panicked: "panics",
		observe.Slow: fmt.Sprintf("did not end within %d steps and the memory of a call", observe.LongTimes*rttesting.TrialInputSteps), observe.Unmade: "cannot be called", observe.Crashed: "ends the program",
	}
	return fmt.Sprintf("%s %s where %s %s", r.New, does[k.New], r.Old, does[k.Old])
}

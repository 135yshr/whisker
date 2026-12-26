package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

// verdicts asks each case several times, on an idle and on a busy machine, and
// compares the answers with each other and with the baseline.
type verdicts struct {
	out                  io.Writer
	whisker, baseline    string
	reps, loadReps, load int
	prove, update        bool
}

func (v verdicts) run() error {
	if v.reps < 1 || v.loadReps < 0 {
		return fmt.Errorf("-reps must be 1 or more and -load-reps 0 or more")
	}
	all, err := cases(v.prove)
	if err != nil {
		return err
	}
	var want map[string][]string
	if data, err := os.ReadFile(v.baseline); err == nil {
		want = parseResults(string(data))
	} else if !v.update {
		return fmt.Errorf("cannot read the baseline: %w", err)
	}

	got := map[string][]string{}
	unsteady := map[string]bool{}
	pass := func(label string) error {
		for _, c := range all {
			a, err := ask(v.whisker, "", c)
			if err != nil {
				return err
			}
			first, seen := got[c.name]
			switch {
			case !seen:
				got[c.name] = a.verdict
			case !slices.Equal(first, a.verdict) && !unsteady[c.name]:
				unsteady[c.name] = true
				fmt.Fprintf(v.out, "UNSTEADY %s: %s answered differently from the first run\n%s", c.name, label, difference(first, a.verdict))
			}
		}
		fmt.Fprintf(v.out, "%s: %d cases\n", label, len(all))
		return nil
	}
	for i := range v.reps {
		if err := pass(fmt.Sprintf("idle run %d", i+1)); err != nil {
			return err
		}
	}
	if v.loadReps > 0 {
		stop, err := busy(v.load)
		if err != nil {
			return err
		}
		defer stop()
		for i := range v.loadReps {
			if err := pass(fmt.Sprintf("busy run %d (%d processes)", i+1, v.load)); err != nil {
				return err
			}
		}
	}

	if v.update {
		// A run that never ends, or that was cut off before it decided, is not
		// an answer to hold later runs to.
		for _, c := range all {
			if cutOff(got[c.name]) {
				fmt.Fprintf(v.out, "%s was not decided: the baseline is not written\n", c.name)
				return errChanged
			}
		}
		if len(unsteady) > 0 {
			fmt.Fprintf(v.out, "%d cases do not answer the same every time: the baseline is not written\n", len(unsteady))
			return errChanged
		}
		// What was not asked keeps what the baseline has.
		if !v.prove {
			withProofs, err := cases(true)
			if err != nil {
				return err
			}
			for _, c := range withProofs {
				if lines, ok := want[c.name]; ok && strings.HasPrefix(c.name, "prove ") {
					got[c.name] = lines
				}
			}
		}
		if err := os.WriteFile(v.baseline, []byte(formatResults(got)), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(v.out, "wrote %s: %d cases\n", v.baseline, len(got))
		return nil
	}

	changed, added := 0, 0
	for _, c := range all {
		before, known := want[c.name]
		switch {
		case !known:
			added++
			fmt.Fprintf(v.out, "NEW %s: not in the baseline yet\n", c.name)
			// A new file with nothing to prove, as most golden tests are, does
			// not fail the watch. One with a verdict is not watched until the
			// baseline has it.
			if !slices.Equal(got[c.name], []string{"exit 0"}) {
				changed++
			}
		case !slices.Equal(before, got[c.name]):
			changed++
			fmt.Fprintf(v.out, "CHANGED %s\n%s", c.name, difference(before, got[c.name]))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(want)) {
		if _, asked := got[name]; !asked && (v.prove || !strings.HasPrefix(name, "prove ")) {
			changed++
			fmt.Fprintf(v.out, "GONE %s: the baseline has it, and there is no such case now\n", name)
		}
	}
	fmt.Fprintf(v.out, "%d changed, %d unsteady, %d new\n", changed, len(unsteady), added)
	if changed > 0 || len(unsteady) > 0 {
		fmt.Fprintln(v.out, "If the new answers are right, write them with: go run ./scripts/verifywatch verdicts -update")
		return errChanged
	}
	return nil
}

// cutOff reports whether the run ended without an answer: it was still running,
// or z3 was ended before it had decided (-timeout, or a short memory).
func cutOff(verdict []string) bool {
	return strings.HasPrefix(verdict[0], stillRunning) ||
		slices.ContainsFunc(verdict, func(l string) bool {
			return strings.HasPrefix(l, "undecided:") || strings.Contains(l, "nothing was decided")
		})
}

// difference writes the lines of before and after that the other lacks.
func difference(before, after []string) string {
	var b strings.Builder
	for _, l := range before {
		if !slices.Contains(after, l) {
			fmt.Fprintf(&b, "  - %s\n", l)
		}
	}
	for _, l := range after {
		if !slices.Contains(before, l) {
			fmt.Fprintf(&b, "  + %s\n", l)
		}
	}
	if b.Len() == 0 {
		fmt.Fprintf(&b, "  the same lines in another order or number:\n  - %s\n  + %s\n", strings.Join(before, "; "), strings.Join(after, "; "))
	}
	return b.String()
}

const resultsHeader = `# What whisker answers about each watched file, written by
# go run ./scripts/verifywatch verdicts -update (see docs/verification-watch.md).
`

// formatResults writes each case's name, then its verdict indented.
func formatResults(results map[string][]string) string {
	var b strings.Builder
	b.WriteString(resultsHeader)
	for _, name := range slices.Sorted(maps.Keys(results)) {
		fmt.Fprintf(&b, "%s\n", name)
		for _, line := range results[name] {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}
	return b.String()
}

// parseResults reads what formatResults writes.
func parseResults(text string) map[string][]string {
	out := map[string][]string{}
	name := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if verdict, ok := strings.CutPrefix(line, "  "); ok && name != "" {
			out[name] = append(out[name], verdict)
		} else if line != "" && !strings.HasPrefix(line, "#") {
			name = line
			out[name] = nil
		}
	}
	return out
}

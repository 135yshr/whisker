package leanprove

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Lean checks a Lean file and answers what Lean did with it. An error in the
// file is something Lean printed, not an error of the call: the call fails
// only when Lean could not be run or did not finish.
type Lean func(ctx context.Context, source string) (Run, error)

// Run is what Lean did with a file: what it printed, and the status it ended
// with.
type Run struct {
	Output string
	Status int
}

// standardAxioms are the axioms of Lean's own logic. A proof that rests on
// another, sorryAx (sorry) or Lean.ofReduceBool (native_decide) among them,
// is not taken.
var standardAxioms = []string{"propext", "Classical.choice", "Quot.sound"}

var (
	dependsOn = regexp.MustCompile(`^'([^']+)' depends on axioms: \[(.*)\]`)
	dependsNo = regexp.MustCompile(`^'([^']+)' does not depend on any axioms`)
	errorLine = regexp.MustCompile(`:\d+:\d+: error`)
	wrapped   = regexp.MustCompile(`,\n\s+`)
)

// Verdict is what Lean made of a file.
type Verdict struct {
	// Proved says that Lean took every theorem and definition, with no sorry and
	// no axiom outside its own.
	Proved bool
	// Problems says why not, one line each.
	Problems []string
	// Output is what Lean printed.
	Output string
}

// Check asks Lean whether src, the file with proofs in place, proves every
// theorem. The axioms each declaration rests on are asked for too, and only
// Lean's own are taken.
func (f *File) Check(ctx context.Context, src string, lean Lean) (Verdict, error) {
	names := f.declarations()
	var b strings.Builder
	b.WriteString(src)
	if !strings.HasSuffix(src, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("\n")
	for _, n := range names {
		fmt.Fprintf(&b, "#print axioms %s\n", n)
	}
	run, err := lean(ctx, b.String())
	if err != nil {
		return Verdict{}, err
	}
	out := run.Output
	v := Verdict{Output: out}
	// Lean ends with 0 only when it took the file; another status is a check
	// that did not pass, whatever was printed.
	if run.Status != 0 {
		v.Problems = append(v.Problems, fmt.Sprintf("Lean ended with status %d", run.Status))
	}
	seen := map[string]bool{}
	// Lean breaks a long list of axioms over several lines.
	for _, line := range strings.Split(wrapped.ReplaceAllString(out, ", "), "\n") {
		if errorLine.MatchString(line) {
			v.Problems = append(v.Problems, strings.TrimSpace(line))
		}
		if strings.Contains(line, "declaration uses 'sorry'") {
			v.Problems = append(v.Problems, strings.TrimSpace(line))
		}
		if m := dependsNo.FindStringSubmatch(line); m != nil {
			seen[unquote(m[1])] = true
		}
		if m := dependsOn.FindStringSubmatch(line); m != nil {
			seen[unquote(m[1])] = true
			for ax := range strings.SplitSeq(m[2], ",") {
				ax = strings.TrimSpace(ax)
				if ax != "" && !slices.Contains(standardAxioms, ax) {
					v.Problems = append(v.Problems, fmt.Sprintf("%s rests on the axiom %s", m[1], ax))
				}
			}
		}
	}
	for _, n := range names {
		if !seen[unquote(n)] {
			v.Problems = append(v.Problems, fmt.Sprintf("Lean did not say which axioms %s rests on", n))
		}
	}
	v.Proved = len(v.Problems) == 0
	return v, nil
}

// declarations are the full names of the theorems and definitions, which must
// all rest on Lean's own axioms alone: a definition's termination proof is as
// much a proof as a theorem's.
func (f *File) declarations() []string {
	var names []string
	for _, d := range f.Defs {
		names = append(names, f.Namespace+"."+d)
	}
	for _, t := range f.Theorems {
		names = append(names, f.Namespace+"."+t)
	}
	return names
}

// unquote takes the «» off the parts of a name that the export had to quote,
// so that a name compares the same whichever way Lean prints it.
func unquote(n string) string {
	return strings.NewReplacer("«", "", "»", "").Replace(n)
}

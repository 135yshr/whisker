package leanprove

import (
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Lean checks a Lean file, source, and answers what Lean did with it.
// exported is the same file with no proof in it, as whisker wrote it: a source
// that differs from it in more than the proofs is not checked, which is an
// error in the file. An error in the
// file is something Lean printed, not an error of the call: the call fails
// only when Lean could not be run or did not finish.
type Lean func(ctx context.Context, source, exported string) (Run, error)

// Run is what Lean did with a file: what it printed, and the status it ended
// with.
type Run struct {
	// Output is what it printed ahead of Axioms. A proof can print any line
	// of it.
	Output string
	// Axioms is what the #print axioms lines at the end of the file printed.
	Axioms string
	Status int
	// Unfinished says that Lean stopped before the end of the file, as when
	// it runs out of memory, or did not check it.
	Unfinished bool
}

// standardAxioms are the axioms of Lean's own logic. A proof that rests on
// another, sorryAx (sorry) or Lean.ofReduceBool (native_decide) among them,
// is not taken.
var standardAxioms = []string{"propext", "Classical.choice", "Quot.sound"}

var (
	dependsOn = regexp.MustCompile(`^'([^']+)' depends on axioms: \[(.*)\]`)
	dependsNo = regexp.MustCompile(`^'([^']+)' does not depend on any axioms`)
	errorLine = regexp.MustCompile(`:\d+:\d+: error`)
	ownSorry  = regexp.MustCompile("declaration uses ['`]sorry['`]")
	panicLine = regexp.MustCompile(`INTERNAL PANIC.*`)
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
	// Unfinished says that Lean did not check the file to its end: no proof
	// was taken, and none was refused but those with a problem.
	Unfinished bool
}

// Check asks Lean whether src, the file with proofs in place, proves every
// theorem as the export states it (see stated). The axioms each declaration
// rests on are asked for too, and only Lean's own are taken. Lean is given the
// file with no proofs beside src, to compare the definitions and every other
// command of the two (see parse.lean).
func (f *File) Check(ctx context.Context, src string, lean Lean) (Verdict, error) {
	names := f.declarations()
	var ask strings.Builder
	for _, n := range names {
		fmt.Fprintf(&ask, "#print axioms %s\n", n)
	}
	nonce := rand.Text()
	st := f.stated(src, nonce)
	run, err := lean(ctx, st.source+ask.String(), f.stated(f.Source, nonce).source+ask.String())
	if err != nil {
		return Verdict{}, err
	}
	out, axioms := st.lines(run.Output), st.lines(run.Axioms)
	// What is said is the same in every run, so without the nonce. The axioms
	// are compared below with it.
	said := func(text string) string { return strings.ReplaceAll(text, nonce+"_", "") }
	v := Verdict{Output: once(said(out + axioms)), Unfinished: run.Unfinished}
	// Lean ends with 0 only when it took the file; another status is a check
	// that did not pass, whatever was printed.
	if run.Status != 0 {
		v.Problems = append(v.Problems, fmt.Sprintf("Lean ended with status %d", run.Status))
	}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(v.Output, "\n") {
		// A sorry Lean warns of is the declaration's own, whatever tactic put
		// it there; one it inherits is among its axioms alone.
		if errorLine.MatchString(line) || ownSorry.MatchString(line) {
			// Lean says what is wrong in a statement twice (see stated).
			if p := strings.TrimSpace(line); !slices.Contains(v.Problems, p) {
				v.Problems = append(v.Problems, p)
			}
		}
	}
	// Lean breaks a long list of axioms over several lines.
	for line := range strings.SplitSeq(wrapped.ReplaceAllString(axioms, ", "), "\n") {
		if m := dependsNo.FindStringSubmatch(line); m != nil {
			seen[unquote(m[1])] = true
		}
		if m := dependsOn.FindStringSubmatch(line); m != nil {
			seen[unquote(m[1])] = true
			for ax := range strings.SplitSeq(m[2], ",") {
				ax = strings.TrimSpace(ax)
				if ax != "" && !slices.Contains(standardAxioms, ax) {
					v.Problems = append(v.Problems, fmt.Sprintf("%s rests on the axiom %s", m[1], said(ax)))
				}
			}
		}
	}
	if run.Unfinished {
		problem := "Lean did not check the file to its end"
		if panicked := panicLine.FindString(out); panicked != "" {
			problem += ": " + strings.TrimSpace(panicked)
		}
		v.Problems = append(v.Problems, problem)
	}
	for _, n := range names {
		if !seen[unquote(n)] && !run.Unfinished {
			v.Problems = append(v.Problems, fmt.Sprintf("Lean did not say which axioms %s rests on", n))
		}
	}
	v.Proved = len(v.Problems) == 0
	return v, nil
}

// stated is a file as Lean is given it to check, with the statements of its
// theorems written a second time, ahead of every lemma and proof of a theorem:
//
//	axiom _whisker_stated_<nonce>_1 (x : Int) ... : clamp x <= 100
//	(the lemmas and the theorems with their proofs)
//	theorem _whisker_checked_<nonce>_1 : type_of% @_whisker_stated_<nonce>_1 := @clamp_ensures_1
//
// No proof can reach what stands ahead of it (the termination proofs do, and
// parse.lean finds one that is more than a clause of its definition), so Lean itself says whether the
// theorem of each name still states what the export wrote, whatever the
// proofs between declare, shadow or hide. A proof that used the axiom would
// rest on it, and is not taken. The nonce keeps a proof from
// naming either, and the _ keeps a search of Lean's (exact?) from finding them.
type stated struct {
	source string
	// at is the line of the file, from 1, that the added lines go ahead of,
	// and added how many they are.
	at, added int
	// from says, of each added line, the line of the file it was written from,
	// or 0, and how much further right than there its text is.
	from []addedLine
}

type addedLine struct{ line, right int }

func (f *File) stated(src, nonce string) stated {
	lines := strings.Split(src, "\n")
	termination := false // in a termination proof, whose comments may start with any word
	at := slices.IndexFunc(lines, func(l string) bool {
		if strings.HasPrefix(l, markTermination) || l == markEnd {
			termination = l != markEnd
		}
		return !termination && (l == markLemmas || theoremStart.MatchString(l))
	})
	if at < 0 {
		return stated{source: src + "\n", at: len(lines) + 1}
	}
	// theorems are where the theorems are: the line, from 0, that each starts
	// on, and how much of that line its header takes.
	type place struct{ line, width int }
	theorems := map[string]place{}
	starts := lineStarts(lines)
	for i := 0; i < len(lines); i++ {
		if !theoremStart.MatchString(lines[i]) {
			continue
		}
		if h, ok := readHead(src[starts[i]:]); ok {
			first, _, _ := strings.Cut(h.statement, "\n")
			ahead, _, _ := strings.Cut(lines[i], "theorem")
			theorems[h.name] = place{i, utf8.RuneCountInString(ahead + first)}
			i += h.lastLine // a comment in the header may show a theorem
		}
	}
	var before []string
	var from []addedLine
	var after strings.Builder
	for i, t := range f.Theorems {
		header := strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(f.Statements[t], "theorem")), t)
		name := fmt.Sprintf("axiom _whisker_stated_%s_%d", nonce, i+1)
		first, found := theorems[t]
		for k, l := range strings.Split(name+header, "\n") {
			before = append(before, l)
			a := addedLine{}
			if found && first.line+k < len(lines) {
				a.line = first.line + k + 1
				if k == 0 {
					// The rest of the line is the same in both.
					a.right = utf8.RuneCountInString(l) - first.width
				}
			}
			from = append(from, a)
		}
		fmt.Fprintf(&after, "theorem _whisker_checked_%s_%d : type_of%% @_root_.%s._whisker_stated_%[1]s_%[2]d := @_root_.%[3]s.%[4]s\n", nonce, i+1, f.Namespace, t)
	}
	before, from = append(before, ""), append(from, addedLine{})
	return stated{
		source: strings.Join(slices.Concat(lines[:at], before, lines[at:]), "\n") + "\n" + after.String(),
		at:     at + 1, added: len(before), from: from,
	}
}

// messageAt is the line and the column at the start of a message of Lean's.
var messageAt = regexp.MustCompile(`(?m)^([^:\n]*:)(\d+):(\d+)(: (?:error|warning|info))`)

// lines is what Lean printed of the source, with the lines of the file. What
// it says of an added statement is of the theorem the statement is of.
func (s stated) lines(output string) string {
	return messageAt.ReplaceAllStringFunc(output, func(m string) string {
		p := messageAt.FindStringSubmatch(m)
		n, err := strconv.Atoi(p[2])
		col, cerr := strconv.Atoi(p[3])
		if err != nil || cerr != nil || n < s.at {
			return m
		}
		if i := n - s.at; i < len(s.from) && s.from[i].line > 0 {
			n, col = s.from[i].line, max(col-s.from[i].right, 0)
		} else {
			n = max(n-s.added, s.at)
		}
		return fmt.Sprintf("%s%d:%d%s", p[1], n, col, p[4])
	})
}

// once is what Lean printed with each message in it once: it says what is wrong
// in a statement twice (see stated).
func once(output string) string {
	var b strings.Builder
	seen := map[string]bool{}
	at := 0
	add := func(end int) {
		// The last message may lack the end of its line.
		if key := strings.TrimSuffix(output[at:end], "\n"); !seen[key] {
			seen[key] = true
			b.WriteString(output[at:end])
		}
		at = end
	}
	for _, m := range messageAt.FindAllStringIndex(output, -1) {
		add(m[0])
	}
	add(len(output))
	return b.String()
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

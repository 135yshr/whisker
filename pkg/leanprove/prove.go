package leanprove

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	leanlib "github.com/135yshr/whisker/lean"
)

// AI answers a prompt with text.
type AI func(ctx context.Context, prompt string) (reply string, err error)

// Options are how Prove goes about its work.
type Options struct {
	// Tries is how many times the AI is asked. Each try after the first shows
	// it what Lean said of the one before.
	Tries int
	// LeanVersion, when known, is told to the AI, so that it writes for the
	// Lean it will be checked by.
	LeanVersion string
	// Log, when set, is told how each try went.
	Log io.Writer
	// Kept, when set, are proofs from a file written before (see
	// File.Reuse). Those Lean still takes stay as they are, the lemmas and
	// termination proofs too when no proof of a theorem is kept, and the AI
	// is asked only for the theorems with none; when Lean takes them all, the
	// AI is not asked.
	Kept *Proofs
	// Refused, when set, are theorems the AI is not asked for, since a
	// counterexample shows each false. Each is left as sorry, a proof of one
	// in Kept or in an answer of the AI's is not taken, and each is reported
	// refused.
	Refused []string
}

// Outcome is how Prove ended.
type Outcome struct {
	// Proved says that Lean took every proof.
	Proved bool
	// Source is the file with the proofs in place, when Proved. When not, and
	// Lean took the proofs of some theorems, it is the file with those in
	// place, a sorry for each other, and a line at its top that says it is
	// incomplete (see Incomplete); when Lean took none, it is "".
	Source string
	// Tries is how many times the AI was asked.
	Tries int
	// Kept are the theorems whose proofs are the ones of Options.Kept.
	Kept []string
	// Last is what was wrong with the last try, when not Proved.
	Last []string
	// Theorems is how each theorem of the file ended, in its order.
	Theorems []TheoremOutcome
	// Other are the problems of the last try, when not Proved, that are in
	// no theorem's proof: why the answer was turned away before Lean saw it,
	// or what Lean found in the lemmas, a definition or its termination
	// proof, each with where it is.
	Other []string
}

// TheoremOutcome is how one theorem ended.
type TheoremOutcome struct {
	Name string
	// Proved says that Lean took its proof.
	Proved bool
	// Kept says that the proof is the one of Options.Kept.
	Kept bool
	// Inherits says that the proof rests on another theorem, which has no
	// proof: Lean took it, and the theorem is not proved until the other is.
	Inherits bool
	// Refused says that the theorem is one of Options.Refused, which the AI
	// was not asked for.
	Refused bool
	// Said is what Lean said of its proof in the last try, when not Proved.
	Said []string
}

// Incomplete is the first line of the file Prove writes when Lean did not
// take the proofs of the theorems in left: a comment, which Lean passes over,
// and no marker of a proof file.
func Incomplete(left []string) string {
	return "-- Incomplete: Lean did not take a proof of " + strings.Join(left, ", ") +
		", left as sorry; whisker prove -o with this file asks the AI for those alone."
}

// maxOutput and maxSource bound, each on its own, how much of what Lean said
// and of the file it checked go back to the AI, so that a long file does not
// crowd out the errors.
const (
	maxOutput = 12000
	maxSource = 24000
)

// attempt is an answer of the AI's that was not taken, and why.
type attempt struct {
	reply    string
	problems []string
	// source and output are the file Lean checked and what it said, when the
	// answer got as far as Lean.
	source, output string
	// said are the problems in the proof of each theorem, and other those in
	// none, or why the answer was turned away before Lean saw it.
	said  map[string][]string
	other []string
}

// cut shortens s to at most n bytes, saying so.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (cut)"
}

// Prove asks the AI for the proofs of an exported file, has Lean check each
// answer, and shows the AI what Lean said until Lean takes every proof or the
// tries run out. The proofs Lean takes in a try that does not prove every
// theorem are kept, and the tries after it ask only for the others; when the
// tries run out, the outcome holds those kept, and how each theorem ended.
func Prove(ctx context.Context, f *File, ai AI, lean Lean, opts Options) (Outcome, error) {
	if len(f.Theorems) == 0 {
		return Outcome{}, fmt.Errorf("the file has no theorem to prove: give a function an ensures clause")
	}
	tries := max(opts.Tries, 1)
	logf := func(format string, args ...any) {
		if opts.Log != nil {
			fmt.Fprintf(opts.Log, format+"\n", args...)
		}
	}
	refused := opts.Refused
	kept, ask := Proofs{}, without(f.Theorems, refused)
	var inherits map[string]bool // the theorems Lean said last rest on a sorry
	if opts.Kept != nil {
		var err error
		kept, ask, inherits, err = f.tryKept(ctx, opts.Kept.only(without(sortedKeys(opts.Kept.Theorems), refused)), refused, lean, logf)
		if err != nil {
			return Outcome{}, fmt.Errorf("lean could not be run: %w", err)
		}
		ask = without(ask, refused)
	}
	// fromFile are the proofs of Options.Kept that Lean took. kept grows
	// with the proofs Lean takes in a try that does not prove every theorem,
	// and the tries after it ask only for the others.
	fromFile := kept
	if len(ask) == 0 {
		return f.outcome(kept, fromFile, refused, inherits, 0, nil), nil
	}
	var prev *attempt
	for try := 1; try <= tries; try++ {
		keptNames := f.proved(kept, Proofs{})
		if len(ask) < len(f.Theorems) {
			logf("try %d of %d: asking the AI for the proofs of %s", try, tries, strings.Join(ask, ", "))
		} else {
			logf("try %d of %d: asking the AI", try, tries)
		}
		reply, err := ai(ctx, f.prompt(f.Assemble(kept), ask, keptNames, refused, len(kept.helpers()) > 0, opts.LeanVersion, prev))
		if err != nil {
			return Outcome{Tries: try}, fmt.Errorf("the AI could not be asked: %w", err)
		}
		proofs, err := f.ParseReply(reply)
		if err == nil {
			err = proofs.Check()
		}
		// A proof of a theorem refused is not taken, whatever Lean makes of
		// it: the theorem is false of the program.
		for _, t := range refused {
			delete(proofs.Theorems, t)
		}
		if err != nil {
			logf("try %d of %d: not taken: %v", try, tries, err)
			prev = &attempt{reply: reply, problems: []string{err.Error()}, other: []string{err.Error()}}
			continue
		}
		proofs, unused := proofs.without(kept, ask)
		for _, u := range unused {
			logf("try %d of %d: %s in the answer is not used: the one from before, which Lean took, stays", try, tries, u)
		}
		all := kept.with(proofs)
		src := f.Assemble(all)
		v, err := f.Check(ctx, src, lean)
		if err != nil {
			return Outcome{Tries: try}, fmt.Errorf("lean could not be run: %w", err)
		}
		if v.Proved {
			logf("try %d of %d: Lean took every proof", try, tries)
			return f.outcome(all, fromFile, refused, nil, try, nil), nil
		}
		logf("try %d of %d: Lean did not take it (%d problems)", try, tries, len(v.Problems))
		if !v.Unfinished {
			inherits = f.onSorry(src, v.Problems)
		}
		said, other := f.sortProblems(src, v.Problems)
		prev = &attempt{reply: reply, problems: v.Problems, source: src, output: v.Output, said: said}
		for _, b := range other {
			prev.other = append(prev.other, b.where())
		}
		// A proof kept from before that Lean refuses with the answer's
		// proofs in place, as a lemma of the answer's changed what it
		// reads, is asked for from the next try on.
		// Where Lean did not check the file, it is the answer's fault.
		if broken := f.refusedKept(src, v.Problems, kept, refused); len(broken) > 0 && !v.Unfinished {
			gone := map[string]bool{}
			for _, b := range broken {
				logf("not kept: Lean did not take the proof of %s from before with the answer's proofs: %s", b.Theorem, b.Problem)
				gone[b.Theorem] = true
			}
			var stay []string
			ask = nil
			for _, t := range f.Theorems {
				_, ok := kept.Theorems[t]
				switch {
				case ok && !gone[t]:
					stay = append(stay, t)
				case !slices.Contains(refused, t):
					ask = append(ask, t)
				}
			}
			kept = kept.only(stay)
			keptNames = f.proved(kept, Proofs{})
		}
		taken := f.taken(all, kept, refused, said, other)
		if len(taken) == len(f.Theorems) {
			// Each sorry was taken for one of a theorem with no proof, and
			// there is none: Lean did not take the file, so none is kept.
			logf("not kept: Lean did not take the proofs from before with the answer's: %s", strings.Join(v.Problems, "; "))
			kept, ask, taken = Proofs{}, f.Theorems, nil
			keptNames = nil
		}
		if len(taken) > len(keptNames) && containsAll(taken, keptNames) {
			// Each proof was checked in the file as this try had it: a
			// theorem that reads one Lean refused rests on sorryAx, and is
			// not among those taken unless its proof is kept, so the file
			// with a sorry in place of each proof refused proves the
			// theorems taken as this one did.
			kept, ask = all.only(taken), nil
			for _, t := range f.Theorems {
				if !slices.Contains(taken, t) && !slices.Contains(refused, t) {
					ask = append(ask, t)
				}
			}
			logf("try %d of %d: Lean took the proofs of %s, which are kept", try, tries, strings.Join(taken, ", "))
			// With theorems refused, Lean never takes every proof: the
			// tries end once it took a proof of each other.
			if len(ask) == 0 {
				return f.outcome(kept, fromFile, refused, inherits, try, nil), nil
			}
		}
	}
	return f.outcome(kept, fromFile, refused, inherits, tries, prev), nil
}

// without are the names of names that are not in leave, in their order.
func without(names, leave []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(leave, n) {
			out = append(out, n)
		}
	}
	return out
}

// outcome is how Prove ended, with the proofs of p in place: every theorem
// proved, when p proves each, or the tries, the last of which is prev, run
// out. fromFile are the proofs of Options.Kept that Lean took, and refused
// the theorems of Options.Refused. inherits are the theorems that rest on a
// sorry.
func (f *File) outcome(p, fromFile Proofs, refused []string, inherits map[string]bool, tries int, prev *attempt) Outcome {
	o := Outcome{Tries: tries}
	var left []string
	for _, t := range f.Theorems {
		r := TheoremOutcome{Name: t, Proved: strings.TrimSpace(p.Theorems[t]) != "", Refused: slices.Contains(refused, t)}
		r.Inherits = r.Proved && inherits[t]
		r.Kept = r.Proved && fromFile.Theorems[t] == p.Theorems[t]
		if r.Kept {
			o.Kept = append(o.Kept, t)
		}
		if !r.Proved {
			left = append(left, t)
			if prev != nil && !r.Refused {
				r.Said = prev.said[t]
			}
		}
		o.Theorems = append(o.Theorems, r)
	}
	switch {
	case len(left) == 0:
		o.Proved, o.Source = true, f.Assemble(p)
	case len(left) < len(f.Theorems):
		o.Source = Incomplete(left) + "\n" + f.Assemble(p)
	}
	if prev != nil {
		o.Last, o.Other = prev.problems, prev.other
	}
	return o
}

// sortProblems puts each of problems, which Lean found in src, a file Assemble
// wrote, on the theorem whose statement or proof it is in. other are the
// problems in no theorem's: in the lemmas, a definition or its termination
// proof, or where Lean named no line of the file. The status Lean ended with
// is among them only when Lean found nothing else: otherwise the problems
// that made it so stand for it.
func (f *File) sortProblems(src string, problems []string) (said map[string][]string, other []Blame) {
	said = map[string][]string{}
	var status []Blame
	for _, b := range f.Blame(src, problems) {
		switch {
		case b.Theorem != "":
			said[b.Theorem] = append(said[b.Theorem], b.Problem)
		case strings.HasPrefix(b.Problem, "Lean ended with status "):
			status = append(status, b)
		default:
			other = append(other, b)
		}
	}
	if len(said) == 0 && len(other) == 0 {
		other = status
	}
	return said, other
}

// taken are the theorems of f, in its order, whose proofs in p Lean took in
// the file Assemble wrote of p: those with a proof that no problem is put on,
// but the sorry that a proof of kept inherits (see inheritsSorry, which
// refused are for). A problem in no theorem's proof may be in what each rests
// on, so with one, none is taken.
func (f *File) taken(p, kept Proofs, refused []string, said map[string][]string, other []Blame) []string {
	if len(other) > 0 {
		return nil
	}
	var names []string
	for _, t := range f.Theorems {
		if strings.TrimSpace(p.Theorems[t]) != "" && len(own(t, said[t], kept, refused)) == 0 {
			names = append(names, t)
		}
	}
	return names
}

// own are the problems of said, those Lean found in the proof of t, that are
// its own: the sorry a proof of kept inherits is none (see inheritsSorry).
func own(t string, said []string, kept Proofs, refused []string) []string {
	var out []string
	for _, p := range said {
		if !inheritsSorry(Blame{Theorem: t, Problem: p}, kept, refused) {
			out = append(out, p)
		}
	}
	return out
}

// containsAll says whether every name of sub is in names.
func containsAll(names, sub []string) bool {
	for _, n := range sub {
		if !slices.Contains(names, n) {
			return false
		}
	}
	return true
}

// tryKept has Lean check the file with the proofs of kept in place, and
// answers those it takes, and the theorems left to ask the AI for: those with
// no proof in kept, and those whose proof Lean refuses, since a definition
// they read changed. The lemmas and termination proofs of kept are checked
// and kept the same way when no proof of a theorem is: a definition that did
// not change still needs its termination proof. A problem Lean finds outside
// the proofs of theorems, in the lemmas or a definition or its termination
// proof, cannot be put on one theorem: then nothing is kept, and every
// theorem is asked for. refused are the theorems of Options.Refused, which
// kept has no proof of. on are the theorems that rest on a sorry.
func (f *File) tryKept(ctx context.Context, kept Proofs, refused []string, lean Lean, logf func(string, ...any)) (_ Proofs, ask []string, on map[string]bool, err error) {
	kept, why := kept.Sound()
	for _, w := range why {
		logf("not kept: %s", w)
	}
	if len(f.proved(kept, Proofs{})) == 0 && len(kept.helpers()) == 0 {
		return Proofs{}, f.Theorems, nil, nil
	}
	src := f.Assemble(kept)
	v, err := f.Check(ctx, src, lean)
	if err != nil {
		return Proofs{}, nil, nil, err
	}
	said, other := f.sortProblems(src, v.Problems)
	if len(other) > 0 {
		logf("not kept: no proof from before, since Lean found a problem in %s", other[0].where())
		return Proofs{}, f.Theorems, nil, nil
	}
	for _, t := range f.Theorems {
		_, ok := kept.Theorems[t]
		bad := own(t, said[t], kept, refused)
		if ok && len(bad) > 0 {
			logf("not kept: Lean did not take the proof of %s: %s", t, bad[0])
		}
		if !ok || len(bad) > 0 {
			delete(kept.Theorems, t)
			ask = append(ask, t)
		}
	}
	if len(ask) == 0 && !v.Proved {
		// Lean did not take the file, and said nothing of where.
		logf("not kept: Lean did not take the proofs from before: %s", strings.Join(v.Problems, "; "))
		return Proofs{}, f.Theorems, nil, nil
	}
	if names := f.proved(kept, Proofs{}); len(names) > 0 {
		logf("kept: Lean took the proofs from before of %s", strings.Join(names, ", "))
	}
	if parts := kept.helpers(); len(parts) > 0 {
		logf("kept: Lean took %s from before", strings.Join(parts, " and "))
	}
	return kept, ask, f.onSorry(src, v.Problems), nil
}

const restsOnSorry = " rests on the axiom sorryAx"

// inheritsSorry says that b is the sorry axiom a theorem with a proof in kept
// rests on. Such a proof has no sorry of its own, as Sound turns away one
// that has: the sorry is that of a theorem it uses, one with no proof yet.
// With theorems refused, it may be the sorry of one of them, which a proof
// must not rest on, as a counterexample shows it false: then no sorry is
// taken for inherited.
func inheritsSorry(b Blame, kept Proofs, refused []string) bool {
	_, ok := kept.Theorems[b.Theorem]
	return ok && len(refused) == 0 && strings.HasSuffix(b.Problem, restsOnSorry)
}

// onSorry are the theorems of src that problems say rest on a sorry.
func (f *File) onSorry(src string, problems []string) map[string]bool {
	on := map[string]bool{}
	for _, b := range f.Blame(src, problems) {
		if b.Theorem != "" && strings.HasSuffix(b.Problem, restsOnSorry) {
			on[b.Theorem] = true
		}
	}
	return on
}

// refusedKept are the problems Lean found in src, a file with the proofs of
// kept in place, that are in the proof of a theorem kept, one for each such
// theorem, in the order Lean found them; the sorry a kept proof inherits is
// none (see inheritsSorry, which refused are for).
func (f *File) refusedKept(src string, problems []string, kept Proofs, refused []string) []Blame {
	var out []Blame
	seen := map[string]bool{}
	for _, b := range f.Blame(src, problems) {
		if _, ok := kept.Theorems[b.Theorem]; !ok || seen[b.Theorem] || inheritsSorry(b, kept, refused) {
			continue
		}
		seen[b.Theorem] = true
		out = append(out, b)
	}
	return out
}

// without is p, an answer of the AI's, with no proof of a theorem that is
// not in ask and no termination proof of a definition that kept has one of:
// Lean took those of kept, which stay. unused names what was left out.
func (p Proofs) without(kept Proofs, ask []string) (out Proofs, unused []string) {
	out = Proofs{Lemmas: p.Lemmas, Termination: map[string]string{}, Theorems: map[string]string{}}
	for _, name := range sortedKeys(p.Termination) {
		if strings.TrimSpace(kept.Termination[name]) != "" {
			unused = append(unused, "the termination proof of "+name)
			continue
		}
		out.Termination[name] = p.Termination[name]
	}
	for _, name := range sortedKeys(p.Theorems) {
		if !slices.Contains(ask, name) {
			unused = append(unused, "the proof of "+name)
			continue
		}
		out.Theorems[name] = p.Theorems[name]
	}
	return out, unused
}

// helpers names the parts of p that are not the proof of a theorem: the
// lemmas and each termination proof.
func (p Proofs) helpers() []string {
	var parts []string
	if strings.TrimSpace(p.Lemmas) != "" {
		parts = append(parts, "the lemmas")
	}
	for _, name := range sortedKeys(p.Termination) {
		if strings.TrimSpace(p.Termination[name]) != "" {
			parts = append(parts, "the termination proof of "+name)
		}
	}
	return parts
}

// proved are the theorems of f, in its order, that have a proof in kept that
// replies does not replace.
func (f *File) proved(kept, replies Proofs) []string {
	var names []string
	for _, t := range f.Theorems {
		if strings.TrimSpace(kept.Theorems[t]) != "" && strings.TrimSpace(replies.Theorems[t]) == "" {
			names = append(names, t)
		}
	}
	return names
}

// prompt is what the AI is asked: base, the file with the proofs kept from
// before in place, the theorems in ask to prove, those refused to leave as
// they are, what it may write and where, and what went wrong with its last
// answer. kept are the theorems whose proofs are kept, and helpers says that
// lemmas or termination proofs are.
func (f *File) prompt(base string, ask, kept, refused []string, helpers bool, leanVersion string, prev *attempt) string {
	var b strings.Builder
	if len(kept) > 0 {
		b.WriteString(`You are proving theorems in Lean 4. Below is a Lean file in which some theorems are proved already and the proof of each other is ` + "`sorry`" + `.
Write the proofs that are missing. The definitions and the theorem statements are fixed: you cannot change them, only supply proofs.

`)
	} else {
		b.WriteString(`You are proving theorems in Lean 4. Below is a Lean file in which each theorem's proof is ` + "`sorry`" + `.
Write the proofs. The definitions and the theorem statements are fixed: you cannot change them, only supply proofs.

`)
	}
	if leanVersion != "" {
		fmt.Fprintf(&b, "The proofs are checked by %s, with no Mathlib: use only what Lean's core provides (omega, simp, decide, grind, induction, cases, and so on).\n\n", strings.TrimSpace(leanVersion))
	} else {
		b.WriteString("The proofs are checked by Lean 4 with no Mathlib: use only what Lean's core provides (omega, simp, decide, induction, cases, and so on).\n\n")
	}
	if slices.Contains(f.Imports, leanlib.Module) {
		b.WriteString(libraryPrompt)
	}
	if slices.Contains(f.Imports, leanlib.StdModule) {
		b.WriteString(stdPrompt)
	}
	if slices.Contains(f.Imports, leanlib.RunModule) {
		b.WriteString(runPrompt)
	}
	if f.loops() {
		b.WriteString(f.loopGuide())
	}
	b.WriteString("The file:\n\n```lean\n")
	b.WriteString(base)
	b.WriteString("```\n\n")
	b.WriteString(`Answer with sections, each starting with a heading line of its own:

### lemmas
Theorems of your own that the proofs use, written in full (theorem name ... := by ...).
They go ahead of the theorems to prove, inside the file's namespace. Leave the section out if you need none.

### termination <definition>
For a recursive definition that Lean cannot show terminates by itself: the termination_by and/or
decreasing_by clause, which goes on the lines under the definition's body.

### proof <theorem>
The tactics that prove the theorem: what follows ` + "`:= by`" + `, without those words.

Write one proof section for each of these theorems:
`)
	for _, t := range ask {
		fmt.Fprintf(&b, "- %s\n", t)
	}
	if len(refused) > 0 {
		b.WriteString("\nLeave the proofs of " + strings.Join(refused, ", ") + ` as they are, sorry: a counterexample shows
each false. Write no section for them, and do not use them: a proof that rests on one is not taken.
`)
	}
	switch {
	case len(kept) > 0:
		b.WriteString("\nThe proofs of " + strings.Join(kept, ", ") + `, and the lemmas and termination proofs between
` + "`" + markPrefix + "`" + ` markers, are from a file Lean took before, and stay as they are: a proof or termination
section of yours for one of them is not used. A lemmas section of yours goes after the lemmas there:
write in it only lemmas that are not there.
`)
	case helpers:
		b.WriteString(`
The lemmas and termination proofs between ` + "`" + markPrefix + "`" + ` markers are from a file Lean took before, and stay
as they are: the proofs may use those lemmas, and a termination section of yours for a definition that has
one there is not used. A lemmas section of yours goes after the lemmas there: write in it only lemmas that
are not there.
`)
	}
	if defs := f.unmeasured(); len(defs) > 0 {
		b.WriteString("\nThe definitions, which may need a termination section: " + strings.Join(defs, ", ") + "\n")
	}
	b.WriteString(`
Rules: no sorry, admit, stop, impossible, axiom or native_decide. No commands other than theorem in the lemmas section,
and none at all in the other sections: no def, instance, notation, macro, open, set_option, attribute
(except @[simp] on a lemma), namespace or # commands, and no line that starts with ` + "`" + markPrefix + "`" + `.
No definitions either: no where and no let rec. Nothing that has Lean run code or read a file: no +native,
include_str, by_elab, run_tac, bv_decide, IO. or Lean. names. Give a tactic's options as +decide or
(maxSteps := 1000). End every comment and string in the section it starts in, and write strings as "..."
only, with no s!"..." or r"...".
An answer that breaks a rule is turned away before Lean sees it. Write nothing but the sections.
`)
	if prev != nil {
		b.WriteString("\nYour last answer was not taken.\n")
		if strings.TrimSpace(prev.reply) != "" {
			b.WriteString("\nIt was:\n\n")
			b.WriteString(prev.reply)
			b.WriteString("\n")
		} else {
			b.WriteString("It was empty.\n")
		}
		b.WriteString("\nWhat was wrong with it:\n")
		for _, p := range prev.problems {
			b.WriteString("- " + p + "\n")
		}
		if prev.output != "" {
			b.WriteString("\nWhat Lean said:\n\n")
			b.WriteString(cut(prev.output, maxOutput))
			b.WriteString("\n\nThe file as it was checked, with line numbers:\n\n")
			b.WriteString(excerpt(prev.source, prev.output, maxSource))
			b.WriteString("\n")
		}
		b.WriteString("\nAnswer again with every section asked for, corrected.\n")
	}
	return b.String()
}

// libraryPrompt tells the AI what Whisker's Lean library, which the file
// imports, holds for its proofs.
const libraryPrompt = `The file imports Whisker's Lean library (import Whisker), whose tactic and lemmas the proofs may use as
they are, with no open, set_option or attribute:
- whisker closes a goal about the definitions of the file: the range checks of Int and UInt, Go's
  fixed-width integers (Int8 to Int64 and UInt8 to UInt64, which wrap around), if, match and the Except a
  definition gives. whisker [defs, lemmas] unfolds the definitions given and rewrites with the lemmas
  given first, then decides what is left with omega and grind. whisker_norm [defs, lemmas] only rewrites:
  Go's integers become the Int or Nat they stand for, && || ! and == become ∧ ∨ ¬ and =, and a
  filter(...) == [] becomes what it says of each element. Recursion still needs an induction of your own.
- Whisker.check_eq_false_iff: (decide (x < lo) || decide (x ≥ hi)) = false ↔ lo ≤ x ∧ x < hi, a range
  check of the file that is false; Whisker.nat_check_eq_false_iff the same of a UInt's.
- Whisker.int8_toInt_ofInt, int16_, int32_ and int64_toInt_ofInt: a Whisker Int in the range of a Go
  integer, handed to it, is itself; Whisker.int64_toInt_ofNat: a length below 2 ^ 63 handed to Go's int is
  itself; Whisker.uint64_toNat_ofNat: a UInt below 2 ^ 64 handed to Go's uint64 is itself.
- Whisker.filter_eq_nil_iff_forall, Whisker.filter_beq_nil_iff_forall and
  Whisker.filter_map_eq_nil_iff_forall: filter(...) == [] holds exactly when the test is false of every
  element; Whisker.filter_beq_nil_eq_false_iff_exists: it is false exactly when the test is true of some
  element.
- Whisker.getElem!_eq_getElem: l[i]! = l[i] for an index inside the list; Whisker.getElem!_toNat_mem: an
  Int index k with 0 ≤ k < l.length reads an element of l.
- Whisker.Dict α, a Dict of the program: Whisker.Dict.get, put, remove and empty, keyed by a string's bytes,
  with what get answers afterwards: Whisker.Dict.get_empty, Whisker.Dict.get_put_self, Whisker.Dict.get_put,
  Whisker.Dict.get_remove_self, Whisker.Dict.get_remove, and get_put_of_ne and get_remove_of_ne of another key;
  Whisker.Dict.mem_of_get: a value get answers is in the dict
  (v ∈ d), which a theorem bounds; mem_put and mem_of_mem_remove.
- A variable of the file called stop, mstop or impossible, which bare are tactics that are refused, is
  written «stop» in a proof: the same name to Lean.

`

// stdPrompt tells the AI what the library's models of Go's standard library,
// which the file imports, hold.
const stdPrompt = `The file also imports Whisker.Std (import Whisker.Std): the models of the functions of Go's strings,
unicode and unicode/utf8 and of the string builtins, written over a string's bytes and named as the file
calls them (Whisker.strings.Index, Whisker.utf8.RuneLen), which simp and unfold can open. Among their
lemmas: Whisker.strings.Join_Split : strings.Join (strings.Split s sep) sep = s; strings.Join_SplitN s sep n
(n ≠ 0), the same of SplitN; strings.Split_length and strings.SplitN_length (at most s.length + 1 parts),
strings.SplitN_length_le (0 ≤ n.toInt: at most n parts) and strings.TrimSpace_length; strconv.Atoi_ok and
strconv.ParseInt_ok (no error: the text is a sign and digits, their value is v.toInt, inside the range).

`

// runPrompt tells the AI what a definition of the type Run is, and what the
// library's lemmas on it are, for a file that imports them.
const runPrompt = `The file also imports Whisker.Run (import Whisker.Run). A definition of the type Whisker.Run T is
ExceptT Whisker.Defect Option T: none is a run that does not end, some (.error d) one that stops with a
defect, and some (.ok v) one that gives v. Its recursion is a partial_fixpoint: it has no termination proof,
so write no termination section for it. Unfold one step of it with its equation (rw [f.eq_def], or simp
only [f.eq_def]), and prove what it gives by induction on a measure of your own that says it ends.
Whisker.Run.Ends x P says that x ends, gives a value and P holds of it. Its rules: Whisker.Run.Ends.pure,
Whisker.Run.Ends.bind (Ends x P, and Ends (f a) Q of each a with P a, give Ends (x >>= f) Q),
Whisker.Run.Ends.mono, Whisker.Run.Ends.check (c = false, as a check
stops the run when c is true, and Ends (k ()) Q give Ends (Whisker.Run.check c d >>= k) Q),
Whisker.Run.Ends.ite, and Whisker.Run.Ends.lift (of an Except that gives a value).

`

// numbered puts a line number ahead of each line, so that the AI can find the
// line an error of Lean's names.
func numbered(src string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		lines[i] = fmt.Sprintf("%4d  %s", i+1, l)
	}
	return strings.Join(lines, "\n")
}

// arounds are how many lines on each side of a line Lean found an error on
// are shown when the whole file is too long to show: the most that fit.
var arounds = []int{10, 3, 0}

// maxLine is how much of one line an excerpt shows, so that no long line
// crowds out the line of an error.
const maxLine = 200

// errorAt is the line number in an error of Lean's.
var errorAt = regexp.MustCompile(`:(\d+):\d+: error`)

// excerpt is the file, numbered, in at most n bytes. A file too long to show
// whole is shown around the lines Lean found errors on, so that an error past
// the first n bytes still has its lines beside it. The lines of the errors
// come first: the lines around them are fewer, or none, where all of them
// would not fit.
func excerpt(src, output string, n int) string {
	whole := numbered(src)
	if len(whole) <= n {
		return whole
	}
	lines := strings.Split(src, "\n")
	var errs []int
	for _, m := range errorAt.FindAllStringSubmatch(output, -1) {
		at, err := strconv.Atoi(m[1])
		if err == nil && at >= 1 && at <= len(lines) {
			errs = append(errs, at-1)
		}
	}
	if len(errs) == 0 {
		return cut(whole, n)
	}
	var text string
	for _, around := range arounds {
		text = window(lines, errs, around)
		if len(text) <= n {
			return text
		}
	}
	return cut(text, n)
}

// window numbers the lines within around of each of errs, the rest left out.
func window(lines []string, errs []int, around int) string {
	show := make([]bool, len(lines))
	for _, at := range errs {
		for i := max(at-around, 0); i <= min(at+around, len(lines)-1); i++ {
			show[i] = true
		}
	}
	var b strings.Builder
	skipped := false
	for i, l := range lines {
		if !show[i] {
			skipped = true
			continue
		}
		if skipped {
			b.WriteString("   ...\n")
			skipped = false
		}
		if len(l) > maxLine {
			l = strings.ToValidUTF8(l[:maxLine], "") + " ... (cut)"
		}
		fmt.Fprintf(&b, "%4d  %s\n", i+1, l)
	}
	if skipped {
		b.WriteString("   ...\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

package leanprove

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
}

// Outcome is how Prove ended.
type Outcome struct {
	// Proved says that Lean took every proof.
	Proved bool
	// Source is the file with the proofs in place, when Proved.
	Source string
	// Tries is how many times the AI was asked.
	Tries int
	// Kept are the theorems whose proofs are the ones of Options.Kept, when
	// Proved.
	Kept []string
	// Last is what was wrong with the last try, when not Proved.
	Last []string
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
// tries run out.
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
	kept, ask := Proofs{}, f.Theorems
	if opts.Kept != nil {
		var err error
		kept, ask, err = f.tryKept(ctx, *opts.Kept, lean, logf)
		if err != nil {
			return Outcome{}, fmt.Errorf("lean could not be run: %w", err)
		}
		if len(ask) == 0 {
			return Outcome{Proved: true, Source: f.Assemble(kept), Kept: f.proved(kept, Proofs{})}, nil
		}
	}
	keptNames := f.proved(kept, Proofs{})
	helpers := len(kept.helpers()) > 0
	base := f.Assemble(kept)
	var prev *attempt
	for try := 1; try <= tries; try++ {
		if len(keptNames) > 0 {
			logf("try %d of %d: asking the AI for the proofs of %s", try, tries, strings.Join(ask, ", "))
		} else {
			logf("try %d of %d: asking the AI", try, tries)
		}
		reply, err := ai(ctx, f.prompt(base, ask, keptNames, helpers, opts.LeanVersion, prev))
		if err != nil {
			return Outcome{Tries: try}, fmt.Errorf("the AI could not be asked: %w", err)
		}
		proofs, err := f.ParseReply(reply)
		if err == nil {
			err = proofs.Check()
		}
		if err != nil {
			logf("try %d of %d: not taken: %v", try, tries, err)
			prev = &attempt{reply: reply, problems: []string{err.Error()}}
			continue
		}
		proofs, unused := proofs.without(kept, ask)
		for _, u := range unused {
			logf("try %d of %d: %s in the answer is not used: the one from before, which Lean took, stays", try, tries, u)
		}
		src := f.Assemble(kept.with(proofs))
		v, err := f.Check(ctx, src, lean)
		if err != nil {
			return Outcome{Tries: try}, fmt.Errorf("lean could not be run: %w", err)
		}
		if v.Proved {
			logf("try %d of %d: Lean took every proof", try, tries)
			return Outcome{Proved: true, Source: src, Tries: try, Kept: f.proved(kept, proofs)}, nil
		}
		logf("try %d of %d: Lean did not take it (%d problems)", try, tries, len(v.Problems))
		prev = &attempt{reply: reply, problems: v.Problems, source: src, output: v.Output}
		// A proof kept from before that Lean refuses with the answer's
		// proofs in place, as a lemma of the answer's changed what it
		// reads, is asked for from the next try on.
		if refused := f.refusedKept(src, v.Problems, kept); len(refused) > 0 {
			for _, b := range refused {
				logf("not kept: Lean did not take the proof of %s from before with the answer's proofs: %s", b.Theorem, b.Problem)
				delete(kept.Theorems, b.Theorem)
			}
			ask = nil
			for _, t := range f.Theorems {
				if _, ok := kept.Theorems[t]; !ok {
					ask = append(ask, t)
				}
			}
			keptNames = f.proved(kept, Proofs{})
			base = f.Assemble(kept)
		}
	}
	return Outcome{Tries: tries, Last: prev.problems}, nil
}

// tryKept has Lean check the file with the proofs of kept in place, and
// answers those it takes, and the theorems left to ask the AI for: those with
// no proof in kept, and those whose proof Lean refuses, since a definition
// they read changed. The lemmas and termination proofs of kept are checked
// and kept the same way when no proof of a theorem is: a definition that did
// not change still needs its termination proof. A problem Lean finds outside
// the proofs of theorems, in the lemmas or a definition or its termination
// proof, cannot be put on one theorem: then nothing is kept, and every
// theorem is asked for.
func (f *File) tryKept(ctx context.Context, kept Proofs, lean Lean, logf func(string, ...any)) (Proofs, []string, error) {
	kept, why := kept.Sound()
	for _, w := range why {
		logf("not kept: %s", w)
	}
	if len(f.proved(kept, Proofs{})) == 0 && len(kept.helpers()) == 0 {
		return Proofs{}, f.Theorems, nil
	}
	src := f.Assemble(kept)
	v, err := f.Check(ctx, src, lean)
	if err != nil {
		return Proofs{}, nil, err
	}
	refused := map[string]bool{}
	for _, b := range f.Blame(src, v.Problems) {
		switch {
		case b.Theorem != "" && inheritsSorry(b, kept):
			// The sorry is that of a theorem it uses, which is asked for.
		case b.Theorem != "":
			if _, ok := kept.Theorems[b.Theorem]; ok && !refused[b.Theorem] {
				logf("not kept: Lean did not take the proof of %s: %s", b.Theorem, b.Problem)
			}
			refused[b.Theorem] = true
		case strings.HasPrefix(b.Problem, "Lean ended with status "):
			// The errors that made it so are named on their own.
		default:
			where := b.Part
			if where == "" {
				where = "the file"
			}
			logf("not kept: no proof from before, since Lean found a problem in %s: %s", where, b.Problem)
			return Proofs{}, f.Theorems, nil
		}
	}
	var ask []string
	for _, t := range f.Theorems {
		if _, ok := kept.Theorems[t]; !ok || refused[t] {
			delete(kept.Theorems, t)
			ask = append(ask, t)
		}
	}
	if len(ask) == 0 && !v.Proved {
		// Lean did not take the file, and said nothing of where.
		logf("not kept: Lean did not take the proofs from before: %s", strings.Join(v.Problems, "; "))
		return Proofs{}, f.Theorems, nil
	}
	if names := f.proved(kept, Proofs{}); len(names) > 0 {
		logf("kept: Lean took the proofs from before of %s", strings.Join(names, ", "))
	}
	if parts := kept.helpers(); len(parts) > 0 {
		logf("kept: Lean took %s from before", strings.Join(parts, " and "))
	}
	return kept, ask, nil
}

// inheritsSorry says that b is the sorry axiom a theorem with a proof in kept
// rests on. Such a proof has no sorry of its own, as Sound turns away one
// that has: the sorry is that of a theorem it uses, one with no proof yet.
func inheritsSorry(b Blame, kept Proofs) bool {
	_, ok := kept.Theorems[b.Theorem]
	return ok && strings.HasSuffix(b.Problem, " rests on the axiom sorryAx")
}

// refusedKept are the problems Lean found in src, a file with the proofs of
// kept in place, that are in the proof of a theorem kept, one for each such
// theorem, in the order Lean found them; the sorry a kept proof inherits is
// none.
func (f *File) refusedKept(src string, problems []string, kept Proofs) []Blame {
	var out []Blame
	seen := map[string]bool{}
	for _, b := range f.Blame(src, problems) {
		if _, ok := kept.Theorems[b.Theorem]; !ok || seen[b.Theorem] || inheritsSorry(b, kept) {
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
// before in place, the theorems in ask to prove, what it may write and where,
// and what went wrong with its last answer. kept are the theorems whose
// proofs are kept, and helpers says that lemmas or termination proofs are.
func (f *File) prompt(base string, ask, kept []string, helpers bool, leanVersion string, prev *attempt) string {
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
	switch {
	case len(kept) > 0:
		b.WriteString("\nThe proofs of " + strings.Join(kept, ", ") + `, and the lemmas and termination proofs between
` + "`" + markPrefix + "`" + ` markers, are from a file Lean took before, and stay as they are: a proof or termination
section of yours for one of them is not used. A lemmas section of yours goes after the lemmas there.
`)
	case helpers:
		b.WriteString(`
The lemmas and termination proofs between ` + "`" + markPrefix + "`" + ` markers are from a file Lean took before, and stay
as they are: the proofs may use those lemmas, and a termination section of yours for a definition that has
one there is not used. A lemmas section of yours goes after the lemmas there.
`)
	}
	if defs := f.unmeasured(); len(defs) > 0 {
		b.WriteString("\nThe definitions, which may need a termination section: " + strings.Join(defs, ", ") + "\n")
	}
	b.WriteString(`
Rules: no sorry, admit, axiom or native_decide. No commands other than theorem in the lemmas section,
and none at all in the other sections: no def, instance, notation, macro, open, set_option, attribute
(except @[simp] on a lemma), namespace or # commands, and no line that starts with ` + "`" + markPrefix + "`" + `.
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
		b.WriteString("\nAnswer again with every section, corrected.\n")
	}
	return b.String()
}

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

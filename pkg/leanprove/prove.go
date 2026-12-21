package leanprove

import (
	"context"
	"fmt"
	"io"
	"regexp"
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
}

// Outcome is how Prove ended.
type Outcome struct {
	// Proved says that Lean took every proof.
	Proved bool
	// Source is the file with the proofs in place, when Proved.
	Source string
	// Tries is how many times the AI was asked.
	Tries int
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
	var prev *attempt
	for try := 1; try <= tries; try++ {
		logf("try %d of %d: asking the AI", try, tries)
		reply, err := ai(ctx, f.prompt(opts.LeanVersion, prev))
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
		src := f.Assemble(proofs)
		v, err := f.Check(ctx, src, lean)
		if err != nil {
			return Outcome{Tries: try}, fmt.Errorf("lean could not be run: %w", err)
		}
		if v.Proved {
			logf("try %d of %d: Lean took every proof", try, tries)
			return Outcome{Proved: true, Source: src, Tries: try}, nil
		}
		logf("try %d of %d: Lean did not take it (%d problems)", try, tries, len(v.Problems))
		prev = &attempt{reply: reply, problems: v.Problems, source: src, output: v.Output}
	}
	return Outcome{Tries: tries, Last: prev.problems}, nil
}

// prompt is what the AI is asked: the file, what it may write and where, and
// what went wrong with its last answer.
func (f *File) prompt(leanVersion string, prev *attempt) string {
	var b strings.Builder
	b.WriteString(`You are proving theorems in Lean 4. Below is a Lean file in which each theorem's proof is ` + "`sorry`" + `.
Write the proofs. The definitions and the theorem statements are fixed: you cannot change them, only supply proofs.

`)
	if leanVersion != "" {
		fmt.Fprintf(&b, "The proofs are checked by %s, with no Mathlib: use only what Lean's core provides (omega, simp, decide, grind, induction, cases, and so on).\n\n", strings.TrimSpace(leanVersion))
	} else {
		b.WriteString("The proofs are checked by Lean 4 with no Mathlib: use only what Lean's core provides (omega, simp, decide, induction, cases, and so on).\n\n")
	}
	b.WriteString("The file:\n\n```lean\n")
	b.WriteString(f.Source)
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
	for _, t := range f.Theorems {
		fmt.Fprintf(&b, "- %s\n", t)
	}
	if defs := f.unmeasured(); len(defs) > 0 {
		b.WriteString("\nThe definitions, which may need a termination section: " + strings.Join(defs, ", ") + "\n")
	}
	b.WriteString(`
Rules: no sorry, admit, axiom or native_decide. No commands other than theorem in the lemmas section,
and none at all in the other sections: no def, instance, notation, macro, open, set_option, attribute
(except @[simp] on a lemma), namespace or # commands. An answer that breaks a rule is turned away
before Lean sees it. Write nothing but the sections.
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

package leanprove

import (
	"context"
	"fmt"
	"io"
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

// maxFeedback bounds how much of Lean's output goes back to the AI.
const maxFeedback = 12000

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
	var prevReply string
	var prevProblems []string
	var prevOutput string
	for try := 1; try <= tries; try++ {
		logf("try %d of %d: asking the AI", try, tries)
		reply, err := ai(ctx, f.prompt(opts.LeanVersion, prevReply, prevProblems, prevOutput))
		if err != nil {
			return Outcome{Tries: try}, fmt.Errorf("the AI could not be asked: %w", err)
		}
		prevReply = reply
		proofs, err := f.ParseReply(reply)
		if err == nil {
			err = proofs.Check()
		}
		if err != nil {
			logf("try %d of %d: not taken: %v", try, tries, err)
			prevProblems, prevOutput = []string{err.Error()}, ""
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
		prevProblems, prevOutput = v.Problems, numbered(src)+"\n\nLean said:\n"+v.Output
	}
	return Outcome{Tries: tries, Last: prevProblems}, nil
}

// prompt is what the AI is asked: the file, what it may write and where, and
// what went wrong with its last answer.
func (f *File) prompt(leanVersion, prevReply string, prevProblems []string, prevOutput string) string {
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
	if len(f.Defs) > 0 {
		b.WriteString("\nThe definitions, which may need a termination section: " + strings.Join(f.Defs, ", ") + "\n")
	}
	b.WriteString(`
Rules: no sorry, admit, axiom or native_decide. No commands other than theorem in the lemmas section,
and none at all in the other sections: no def, instance, notation, macro, open, set_option, attribute
(except @[simp] on a lemma), namespace or # commands. An answer that breaks a rule is turned away
before Lean sees it. Write nothing but the sections.
`)
	if prevReply != "" {
		b.WriteString("\nYour last answer was:\n\n")
		b.WriteString(prevReply)
		b.WriteString("\n\nIt was not taken:\n")
		for _, p := range prevProblems {
			b.WriteString("- " + p + "\n")
		}
		if prevOutput != "" {
			out := prevOutput
			if len(out) > maxFeedback {
				out = out[:maxFeedback] + "\n... (cut)"
			}
			b.WriteString("\nThe file as it was checked, with line numbers, and what Lean said:\n\n")
			b.WriteString(out)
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

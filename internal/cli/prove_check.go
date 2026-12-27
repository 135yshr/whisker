package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// proofsToCheck reads the proofs of the proof file at path for `prove -check`
// and sorts them by f, the file as the source exports it now (see
// leanprove.File.Reuse). It answers the parts to check, and the file as it
// is; ok is false, with stderr told why, when a theorem has no proof of its
// statement, or a part breaks the rules an AI's answer is held to.
func proofsToCheck(path string, f *leanprove.File, stderr io.Writer) (proofs leanprove.Proofs, text string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		cannotRead(stderr, path, err)
		return proofs, "", false
	}
	m, err := leanprove.ReadMarked(string(data))
	if err != nil {
		fmt.Fprintf(stderr, "error: %s: %v\n", path, err)
		return proofs, "", false
	}
	kept, changed, missing, gone := f.Reuse(m)
	for _, g := range gone {
		fmt.Fprintf(stderr, "note: %s has %s, which the source has no place for now; it is not checked\n", path, g)
	}
	ok = true
	for _, t := range changed {
		fmt.Fprintf(stderr, "error: %s has no proof of the current statement of %s: the statement changed since the file was written\n", path, t)
		ok = false
	}
	for _, t := range missing {
		fmt.Fprintf(stderr, "error: %s has no proof of %s\n", path, t)
		ok = false
	}
	if !ok {
		fmt.Fprintf(stderr, "  whisker prove -o %s asks the AI for those, and keeps the other proofs\n", path)
	}
	proofs, why := kept.Sound()
	for _, w := range why {
		fmt.Fprintf(stderr, "error: %s: %s\n", path, w)
		ok = false
	}
	return proofs, string(data), ok
}

// proofsToKeep reads the proofs of the file `prove -o` is to write, when it is
// there, for the AI not to be asked again for those Lean still takes. A file
// that is not there, or has no markers, has none to keep. One whose markers
// are out of place is not replaced: ok is false, with stderr told where.
func proofsToKeep(path string, f *leanprove.File, stderr io.Writer) (kept *leanprove.Proofs, ok bool) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true
	}
	if err != nil {
		cannotRead(stderr, path, err)
		return nil, false
	}
	m, err := leanprove.ReadMarked(string(data))
	if errors.Is(err, leanprove.ErrNoMarkers) {
		fmt.Fprintf(stderr, "note: %s has no -- whisker: markers, so none of its proofs is kept\n", path)
		return nil, true
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: Cannot keep the proofs of %s: %v\n  correct its markers, or remove it for every theorem to be proved again\n", path, err)
		return nil, false
	}
	proofs, changed, _, gone := f.Reuse(m)
	for _, t := range changed {
		fmt.Fprintf(stderr, "not kept: the statement of %s changed since %s was written\n", t, path)
	}
	for _, g := range gone {
		fmt.Fprintf(stderr, "not kept: %s, which the source has no place for now\n", g)
	}
	return &proofs, true
}

// axiomReport is the first line of what #print axioms says, which follows
// every message of Lean's about the file itself.
var axiomReport = regexp.MustCompile(`(?m)^'[^']+' (?:depends on axioms|does not depend on any axioms)`)

// maxLeanSaid bounds how much of what Lean said `prove -check` shows.
const maxLeanSaid = 12000

// checkProofs has Lean check the file with the proofs of the proof file at
// path in place, its statements and definitions as the source exports them
// now, and answers the exit status. Lean refusing a proof, as a definition it
// reads changed, is reported with the part of the file it is in and what Lean
// said. committed is the proof file as it is: when it is not what `prove -o`
// would write now, a note says so.
func checkProofs(path string, f *leanprove.File, proofs leanprove.Proofs, committed string, lean leanprove.Lean, stderr io.Writer) int {
	src := f.Assemble(proofs)
	v, err := f.Check(context.Background(), src, lean)
	if err != nil {
		fmt.Fprintf(stderr, "error: lean could not be run: %v\n", err)
		return 1
	}
	if !v.Proved {
		fmt.Fprintf(stderr, "error: Lean did not take the proofs of %s:\n", path)
		for _, b := range f.Blame(src, v.Problems) {
			if b.Part != "" {
				fmt.Fprintf(stderr, "  %s: %s\n", b.Part, b.Problem)
			} else {
				fmt.Fprintf(stderr, "  %s\n", b.Problem)
			}
		}
		said := v.Output
		if loc := axiomReport.FindStringIndex(said); loc != nil {
			said = said[:loc[0]]
		}
		if said = strings.TrimSpace(said); said != "" {
			if len(said) > maxLeanSaid {
				said = said[:maxLeanSaid] + "\n... (cut)"
			}
			fmt.Fprintf(stderr, "Lean said, of the lines of %s as prove -o would write it now:\n", path)
			for line := range strings.SplitSeq(said, "\n") {
				fmt.Fprintf(stderr, "  %s\n", line)
			}
		}
		return 1
	}
	// A file checked out with CRLF is the same file.
	if src != strings.ReplaceAll(committed, "\r\n", "\n") {
		fmt.Fprintf(stderr, "note: %s is not as prove -o would write it now: the statements and definitions are the source's, which Lean checked; whisker prove -o %s writes them in\n", path, path)
	}
	fmt.Fprintf(stderr, "proved by %s: %s\n", path, strings.Join(f.Theorems, ", "))
	return 0
}

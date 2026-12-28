package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// corpus is where the .wsk files that are watched are.
var corpus = []string{"examples/*.wsk", "testdata/whisker/*.wsk", "testdata/verifywatch/*.wsk", "testdata/verifywatch/files/*.wsk"}

// caseLimit bounds one run of whisker, so that one that hangs is reported.
const caseLimit = 10 * time.Minute

// stillRunning starts the verdict of a run that caseLimit cut off.
const stillRunning = "exit none (still running"

// testCase is one question put to whisker.
type testCase struct {
	name string // as results.txt has it: "verify FILE" or "prove FILE"
	args []string
}

// cases answers the questions of the corpus: verify of each file, and
// prove -check of each file that has its proofs in a .lean file beside it.
func cases(prove bool) ([]testCase, error) {
	var files []string
	for _, pattern := range corpus {
		found, err := filepath.Glob(pattern)
		if err != nil {
			return nil, err
		}
		files = append(files, found...)
	}
	if len(files) == 0 {
		return nil, errors.New("no .wsk files found: run it from the root of the repository")
	}
	var out []testCase
	for _, f := range files {
		f = filepath.ToSlash(f)
		out = append(out, testCase{"verify " + f, []string{"verify", "-seed", "1", f}})
		proofs := strings.TrimSuffix(f, ".wsk") + ".lean"
		if _, err := os.Stat(proofs); prove && err == nil {
			out = append(out, testCase{"prove " + f, []string{"prove", "-seed", "1", "-check", proofs, f}})
		}
	}
	return out, nil
}

// answer is what one run of whisker came to.
type answer struct {
	verdict []string // the exit status, then each line that says a verdict
	output  string   // all it wrote
	took    time.Duration
}

// ask runs whisker on c in dir, the current folder when it is "".
func ask(whisker, dir string, c testCase) (answer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), caseLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, whisker, c.args...)
	// The property tests of the corpus draw their inputs from the same seed.
	cmd.Env = append(os.Environ(), "WHISKER_PROP_SEED=1")
	cmd.WaitDelay = time.Second
	killTree(cmd)
	cmd.Dir = dir
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	start := time.Now()
	err := cmd.Run()
	a := answer{output: output.String(), took: time.Since(start)}
	status := "exit 0"
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		status = fmt.Sprintf("%s after %s)", stillRunning, caseLimit)
	case errors.As(err, &exit):
		status = "exit " + strconv.Itoa(exit.ExitCode())
	case err != nil:
		return a, fmt.Errorf("cannot run %s: %w", whisker, err)
	}
	a.verdict = append([]string{status}, verdictLines(a.output)...)
	return a, nil
}

// verdictPrefixes start the lines of whisker's output that say what became of
// a function, a property, a type or a theorem.
var verdictPrefixes = []string{
	"proved", "counterexample:", "breaks:", "unknown", "undecided:", "skipped", "refused", "unreachable", "not proved", "error:",
	// What a proof left out or rests on: it can grow while "proved" stays.
	"checked when it runs", "no pure function", "reads Go:", "uses lemmas:", "a lemma of", "differs from Go:", "rests on model:",
}

// foundInput is the input a line says the solver found.
var foundInput = regexp.MustCompile(`the solver found .*, but `)

// verdictLines keeps of output the lines that say a verdict. The input of a
// counterexample is left out: which of the inputs that break a contract the
// solver names is not part of the answer.
func verdictLines(output string) []string {
	var out []string
	for line := range strings.Lines(output) {
		line = strings.TrimSpace(line)
		// Of prove's notes, only what a proof rests on is part of the answer: the
		// others say where files are kept.
		rests := strings.HasPrefix(line, "note:") && strings.Contains(line, "rests on the ensures")
		if !rests && !slices.ContainsFunc(verdictPrefixes, func(p string) bool { return strings.HasPrefix(line, p) }) {
			continue
		}
		if strings.HasPrefix(line, "counterexample:") {
			line, _, _ = strings.Cut(line, " (")
		}
		out = append(out, foundInput.ReplaceAllString(line, "the solver found an input, but "))
	}
	return out
}

package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// ContractTrials is what TryContracts came to: the trial of each function
// tried, and why each of the others asked for could not be.
type ContractTrials struct {
	Trials   map[string]rttesting.ContractTrial
	NotTried map[string]string
	// Stopped says, of each function whose inputs z3 was interrupted at
	// finding, why: its trial ran fewer of them than it would have.
	Stopped map[string]string
	// Interrupted says, of each function whose trial was, why: nothing is
	// known of it, and another run may tell.
	Interrupted map[string]*verify.Interrupted
	// Skipped are the functions TrySuggestions was told not to run.
	Skipped map[string]bool
}

// TryContracts builds source, the program of the file at srcPath as it was
// read, as one that does nothing but try the contracts of fns, pure functions
// of it, on generated inputs (see rttesting.TrialContract), count inputs each
// from seed, and runs it: verify asks it about a function it did not prove.
// The bytes are given, as RunCall is given them.
//
// The program is built and run as RunCall builds and runs it: its
// declarations alone (see declarationsOf), never a program that links a
// package with initialization code, in an empty directory of its own with
// nothing of the environment but what a program needs, once for each function.
// A function that cannot be tried, or whose run ended before it was tried, is
// answered in NotTried, and when none can be, nothing is built.
func (c *Compiler) TryContracts(srcPath string, source []byte, fns []string, seed uint64, count int) (*ContractTrials, error) {
	name := filepath.Base(srcPath)
	prog, err := c.program(fileAt(srcPath, source))
	if err != nil {
		return nil, err
	}
	prog.Stmts = declarationsOf(prog)
	var mentions map[string]checker.Mentions

	site, err := newBuildSite("whisker-trial-*", srcPath)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(site.dir)
	out := &ContractTrials{Trials: map[string]rttesting.ContractTrial{}, Interrupted: map[string]*verify.Interrupted{}}
	goCode, err := c.compileProgWith(prog, name, site, func(g *codegen.Generator, p *ast.Program) (string, error) {
		g.SetInputSolver(c.inputSolver(p))
		code, notTried, genErr := g.GenerateTrial(p, fns)
		out.NotTried = notTried
		mentions = g.Mentions(p)
		return code, genErr
	})
	if err != nil {
		return nil, err
	}
	out.Stopped = c.solveStopped
	var tried []string
	for _, stmt := range prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok && slices.Contains(fns, fn.Name) && out.NotTried[fn.Name] == "" {
			tried = append(tried, fn.Name)
		}
	}
	if len(tried) == 0 {
		return out, nil
	}

	bin, err := c.buildDeclarations(site, goCode, "trial")
	if err != nil {
		return nil, err
	}
	runTrials(bin, tried, func(fn string) trialRun { return c.trialRun(site, mentions[fn], seed, count) }, out)
	return out, nil
}

// SetGoRunCases sets how many inputs a trial of a function that calls Go that
// is not read (see checker.TypeInfo.GoRun) is given, when it is more than the
// count of the others: running it is all that tells anything of what it does.
func (c *Compiler) SetGoRunCases(n int) { c.goRunCases = n }

// SetTrialMemory has each run of a trial end once it holds more than mib MiB
// (see rttesting.EnvTrialMemory).
func (c *Compiler) SetTrialMemory(mib int) { c.trialMemory = mib }

// trialRun is what the run of one trial is given.
type trialRun struct {
	seed  uint64
	count int
	// values are what the inputs are made of, "" for none in particular.
	values string
	// counting, when it is not 0, has the trial count the inputs that break
	// the contract (see rttesting.EnvTrialCount).
	counting int
	// memory, when it is not 0, is how many MiB the run may hold.
	memory int
}

// maxTrialValues is how many bytes the text of the values of a trial may be:
// a system bounds the environment of a process.
const maxTrialValues = 16 << 10

// trialRun is what the trial of a function that names what m says is given.
func (c *Compiler) trialRun(site *buildSite, m checker.Mentions, seed uint64, count int) trialRun {
	run := trialRun{seed: seed, count: count, memory: c.trialMemory}
	if len(m.GoRun) == 0 {
		return run
	}
	run.count = max(count, c.goRunCases)
	v := rttesting.TrialValues{Strings: m.Strings, Runes: m.Runes, Ints: m.Ints}
	for _, gf := range m.GoRun {
		if j, effect := site.effects.Func(gf.Path, gf.Name); effect == nil {
			v.Strings = append(v.Strings, j.Strings...)
			v.Runes = append(v.Runes, j.Runes...)
			v.Ints = append(v.Ints, j.Ints...)
		}
	}
	v.Strings = slices.DeleteFunc(v.Strings, func(s string) bool { return len(s) > maxTrialString })
	slices.Sort(v.Strings)
	slices.Sort(v.Runes)
	slices.Sort(v.Ints)
	v.Strings, v.Runes, v.Ints = slices.Compact(v.Strings), slices.Compact(v.Runes), slices.Compact(v.Ints)
	run.values = trialValuesText(v)
	return run
}

// trialValuesText writes v as the environment of a trial holds it, leaving
// values out until it fits, and "" when it cannot be written.
func trialValuesText(v rttesting.TrialValues) string {
	for {
		text, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		if len(text) <= maxTrialValues {
			return string(text)
		}
		// Every other one is left out, so that what is kept is from all of them.
		v.Strings, v.Runes, v.Ints, v.Heads = half(v.Strings), half(v.Runes), half(v.Ints), half(v.Heads)
	}
}

// maxTrialString is how long a string that inputs are made of may be, in bytes.
const maxTrialString = 32

func half[T any](xs []T) []T {
	var out []T
	for i := 0; i < len(xs); i += 2 {
		out = append(out, xs[i])
	}
	return out
}

// runTrials runs bin for each function of tried and puts what became of it in
// out. Each is tried in a run of its own, so that one whose run ends the
// process, as a stack that overflows does, leaves the others alone.
func runTrials(bin string, tried []string, given func(fn string) trialRun, out *ContractTrials) {
	for i, fn := range tried {
		trial, why, err := runTrial(bin, fn, given(fn))
		if stopped, ok := errors.AsType[*verify.Interrupted](err); ok {
			out.Interrupted[fn] = stopped
			continue
		}
		switch {
		case err != nil:
			// The trials made so far stand; the rest are not tried.
			for _, rest := range tried[i:] {
				out.NotTried[rest] = "the run could not be made: " + firstLineOf(err.Error())
			}
			return
		case why != "":
			out.NotTried[fn] = why
		default:
			out.Trials[fn] = *trial
		}
	}
}

// runTrial runs bin, a program of TryContracts or TryProperties, to try fn
// alone, and answers the trial, or why the run did not give one. The error is
// a run that could not be made at all, or a *verify.Interrupted.
func runTrial(bin, fn string, given trialRun) (trial *rttesting.ContractTrial, why string, err error) {
	var stdout, stderr bytes.Buffer
	env := []string{
		rttesting.EnvPropSeed + "=" + strconv.FormatUint(given.seed, 10),
		rttesting.EnvPropCount + "=" + strconv.Itoa(given.count),
		rttesting.EnvTrialFunc + "=" + fn,
		rttesting.EnvTrialValues + "=" + given.values,
	}
	if given.counting > 0 {
		env = append(env, rttesting.EnvTrialCount+"="+strconv.Itoa(given.counting))
	}
	if given.memory > 0 {
		env = append(env, rttesting.EnvTrialMemory+"="+strconv.Itoa(given.memory))
	}
	err = runAlone(bin, env, &stdout, &stderr)
	if stopped, ok := errors.AsType[*verify.Interrupted](err); ok {
		return nil, "", stopped
	}
	if none, ok := errors.AsType[*noRunDir](err); ok {
		return nil, "", none.error
	}
	if _, ok := errors.AsType[*exec.ExitError](err); !ok && err != nil {
		return nil, "", fmt.Errorf("error: the trial could not start: %w", err)
	}
	for line := range strings.Lines(stdout.String()) {
		text, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), rttesting.TrialMark)
		if !ok {
			continue
		}
		var t rttesting.ContractTrial
		if err := json.Unmarshal([]byte(text), &t); err != nil {
			return nil, "", fmt.Errorf("error: Cannot read a trial: %w", err)
		}
		if t.Func == fn {
			return &t, "", nil
		}
	}
	said := strings.TrimSpace(stderr.String())
	if said == "" {
		said = "it said nothing"
	}
	return nil, "the run ended before it was tried: " + firstLineOf(said), nil
}

// firstLineOf is the first line of s.
func firstLineOf(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

package cli

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// tryContracts tries the contracts of fns, functions of source, the program
// of the file at path as it was read, on generated inputs (see
// compiler.TryContracts), with the inputs z3 finds to satisfy their requires
// run first (see useSolver). A test stands in a trial.
var tryContracts = func(path string, source readAs, fns []string, seed uint64, count, goRunCases int, limit verify.Limit) (*compiler.ContractTrials, error) {
	c := source.compiler()
	_ = useSolver(c)
	c.SetSolveLimit(limit)
	c.SetGoRunCases(goRunCases)
	return c.TryContracts(path, source.text, fns, seed, count)
}

// runCandidates runs each function of source, the file at path as it was
// read, that is unknown with an input
// the solver found and could not confirm (see verify.Report.Args) on that
// input, built as confirmInGo builds it. A run that breaks is a counterexample,
// confirmed by the run; one that returns, stops on the function's own requires
// or on the ensures of a function it calls, which it takes on trust as the
// proof does, or could not be made leaves the function unknown. The requires
// of a callee is the function's to satisfy, so a run that breaks one is a
// counterexample. What breaks is what the run broke, which is not always the
// clause the solver named.
func runCandidates(path string, source readAs, order []*ast.FuncStmt, outcomes map[string]*outcome) {
	for _, fn := range order {
		o := outcomes[fn.Name]
		if o == nil || o.err != nil || o.skipped != "" || o.rep.Status != verify.Unknown || len(o.rep.Args) != len(fn.Params) || o.rep.NoInput {
			continue
		}
		said, err := runCall(path, source, fn.Name, o.rep.Args, o.rep.Raw, o.rep.Runes)
		if o.interruptedBy(err) || err != nil || said == "" {
			continue
		}
		broken, clause := violatedIn(said)
		own := broken == fn.Name
		if own && strings.HasPrefix(clause, "requires ") || !own && broken != "" && strings.HasPrefix(clause, "ensures ") {
			continue
		}
		// An input that cannot be made, as one that breaks a clause of its
		// type, is one the function is never given.
		if cannotMake(path, source, fn.Name, o) != "" {
			continue
		}
		// What breaks is what the run broke, whatever the solver named: the
		// function's own clause, the requires of a callee it did not satisfy,
		// or a defect.
		violates := clause
		if !own {
			violates = withoutPosition(firstLine(said))
		}
		shown := shownArgs(o.rep.Args, o.rep.Raw, o.rep.Runes)
		detail := make([]string, len(shown))
		for i, p := range fn.Params {
			detail[i] = p.Name + " = " + shown[i]
		}
		o.rep = verify.Report{Func: fn.Name, Status: verify.Counterexample, Detail: strings.Join(detail, ", "),
			Violates: violates, Args: o.rep.Args, Raw: o.rep.Raw, Runes: o.rep.Runes}
		o.run = firstLine(said)
	}
}

// violatedIn reads, from what a run said, the function whose contract it
// broke and the clause, "requires …" or "ensures …"; both are empty when the
// run stopped on something else.
func violatedIn(said string) (fn, clause string) {
	_, rest, ok := strings.Cut(firstLine(said), "contract violated: ")
	if !ok {
		return "", ""
	}
	fn, clause, _ = strings.Cut(rest, " ")
	return fn, clause
}

// withoutPosition drops the "file:line:col: " a run's message starts with.
func withoutPosition(line string) string {
	at, msg, ok := strings.Cut(line, ": ")
	if ok && strings.Count(at, ":") >= 2 {
		return msg
	}
	return line
}

// tryUnproved tries, on generated inputs, the contract of each function of
// source, the file at path as it was read, that verify did not prove, skipped
// or unknown, and that has an ensures for a run to check. A run that breaks it is a counterexample, found by a
// run. One no input broke keeps its status, since a trial is not a proof,
// and says what was tried, as does one that could not be tried. The inputs
// are drawn as settings say, and limit is what z3 is given to find some; the
// error is a setting that is not valid, which stops the whole run.
func tryUnproved(path string, source readAs, order []*ast.FuncStmt, outcomes map[string]*outcome, settings *propSettings, limit verify.Limit) error {
	var fns []string
	alone := map[string]bool{}
	for _, fn := range order {
		alone[fn.Name] = len(fn.Params) == 0
		o := outcomes[fn.Name]
		// Where there is no input, a trial has none to try.
		if o == nil || o.err != nil || o.goRun && o.effect || len(fn.Ensures) == 0 && (!o.goRun || !hasContract(fn)) || (o.skipped == "" && (o.rep.Status != verify.Unknown || o.rep.NoInput)) {
			continue
		}
		if o.early != nil {
			o.triedAs(fn.Name, o.early, len(fn.Params) == 0)
			continue
		}
		fns = append(fns, fn.Name)
	}
	if len(fns) == 0 {
		return nil
	}
	seed, count, err := settings.get()
	if err != nil {
		return err
	}
	trials, err := tryContracts(path, source, fns, seed, count, goRunCases, limit)
	if err != nil {
		for _, name := range fns {
			outcomes[name].trial = "not tried: " + firstLine(err.Error())
		}
		return nil
	}
	for _, name := range fns {
		outcomes[name].triedAs(name, trials, alone[name])
	}
	return nil
}

// tryProperties tries, on generated inputs, each property of order that is
// unknown, as tryUnproved tries a contract: one an input falsifies is a
// counterexample. A skipped one is not run, since it may be skipped for what it
// does when run, such as printing, unless it is skipped for the Go it calls and
// nothing it does has side effects.
func tryProperties(p program, order []*ast.FuncStmt, outcomes map[string]*outcome, settings *propSettings) error {
	var fns []string
	alone := map[string]bool{}
	for _, fn := range order {
		alone[fn.Name] = len(fn.Params) == 0
		o := outcomes[fn.Name]
		if o == nil || o.err != nil || !verify.IsProperty(fn) {
			continue
		}
		if o.skipped != "" && (!o.goRun || o.effect) || o.skipped == "" && (o.rep.Status != verify.Unknown || o.rep.NoInput) {
			continue
		}
		fns = append(fns, fn.Name)
	}
	if len(fns) == 0 {
		return nil
	}
	seed, count, err := settings.get()
	if err != nil {
		return err
	}
	trials, err := tryPropertyTrials(p, fns, seed, count, goRunCases)
	if err != nil {
		for _, name := range fns {
			outcomes[name].trial = "not tried: " + firstLine(err.Error())
		}
		return nil
	}
	for _, name := range fns {
		outcomes[name].triedAs(name, trials, alone[name])
	}
	return nil
}

// tryPropertyTrials tries the properties fns of p (see
// compiler.TryProperties). A test stands in a trial.
var tryPropertyTrials = func(p program, fns []string, seed uint64, count, least int) (*compiler.ContractTrials, error) {
	path := p.path
	if p.test != nil {
		path = inferSourceFile(path)
	}
	c := compiler.New(nil)
	c.SetGoRunCases(least)
	return c.TryProperties(path, p.source, p.test, fns, seed, count)
}

// triedAs says in o, the outcome of the function name, what became of its
// trial among trials. alone says that it has no parameters.
func (o *outcome) triedAs(name string, trials *compiler.ContractTrials, alone bool) {
	if stopped := trials.Interrupted[name]; stopped != nil {
		o.rep.Func = name
		o.interruptedBy(stopped)
		return
	}
	if why := trials.NotTried[name]; why != "" {
		o.trial = "not tried: " + why
		return
	}
	t, ok := trials.Trials[name]
	if !ok {
		return
	}
	switch t.Outcome {
	case rttesting.TrialFailed:
		o.brokeOn(t)
	case rttesting.TrialPassed:
		// Where few inputs were run, or more did not end than did, what the
		// function does is not known on most of those its requires takes.
		// One with no parameters has a single input.
		few := t.Cases < rttesting.DefaultPropCount && !alone
		// A model that differs from Go is a mistake to see, and not a proof
		// that is only not found.
		o.held = o.goRun && !few && t.Cases > t.Slow && len(o.differs) == 0
		o.trial = fmt.Sprintf("tried: %d generated inputs did not break it, seed %d", t.Cases, t.Seed)
		if t.Solved > 0 {
			o.trial = fmt.Sprintf("tried: %d inputs did not break it, %d of them from z3, seed %d", t.Cases, t.Solved, t.Seed)
		}
		if t.Slow > 0 {
			o.trial += fmt.Sprintf("; %d more did not end within the steps a run has", t.Slow)
		}
		if o.goRun && few {
			o.trial += fmt.Sprintf("; fewer than the %d that a contract over Go that is not read passes on", rttesting.DefaultPropCount)
		}
		if why := trials.Stopped[name]; why != "" {
			o.trial += "; fewer inputs than z3 can find (" + why + ")"
		}
	default:
		o.trial = "not tried: " + t.Message
	}
}

// brokeOn makes o the counterexample the trial t found.
func (o *outcome) brokeOn(t rttesting.ContractTrial) {
	raw := map[string]string{}
	for placeholder, value := range t.Raw {
		raw[placeholder] = string(value)
	}
	o.skipped = ""
	o.rep = verify.Report{Func: t.Func, Status: verify.Counterexample, Detail: t.Args, Violates: t.Breaks,
		Args: t.Argv, Raw: raw}
	o.trial = fmt.Sprintf("found by a run on generated inputs, seed %d", t.Seed)
	o.found = true
}

// tryBeforeProving tries the contract of fn as tryUnproved does, and makes o
// the counterexample when an input breaks it. Whatever else the trial comes to
// says nothing yet, and is kept for tryUnproved, which says it of what is not
// proved in the end. One that was cut short, or not made, is made again then.
func tryBeforeProving(path string, source readAs, fn *ast.FuncStmt, o *outcome, settings *propSettings, limit verify.Limit) {
	seed, count, err := settings.get()
	if err != nil {
		return
	}
	trials, err := tryContracts(path, source, []string{fn.Name}, seed, count, goRunCases, limit)
	if err != nil {
		return
	}
	if t, ok := trials.Trials[fn.Name]; ok && t.Outcome == rttesting.TrialFailed {
		o.brokeOn(t)
		return
	}
	if trials.Interrupted[fn.Name] == nil && trials.NotTried[fn.Name] == "" && trials.Stopped[fn.Name] == "" {
		o.early = trials
	}
}

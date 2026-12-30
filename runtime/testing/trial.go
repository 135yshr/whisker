package rttesting

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
)

// EnvTrialFunc names the one function whose contract a program of
// TryContract calls tries, when it is set: verify runs the program once for
// each, so that one that ends the process (a stack that overflows, say) does
// not end the trials of the others.
const EnvTrialFunc = "WHISKER_TRIAL_FUNC"

// EnvTrialCount is the variable that, when it holds a number from 1 to 100,
// has a trial go on after an input breaks the contract and count every one
// that does, in Broken and Stops: `whisker suggest` runs its candidates so, to
// say how often each breaks. The number is how many inputs in a hundred may
// break it for the broken ones to be made small and grouped, as Examples.
const EnvTrialCount = "WHISKER_TRIAL_COUNT"

// TrialMark starts the line TryContract prints, which `whisker verify` reads
// back from the program it built to try contracts.
const TrialMark = "whisker-contract-trial: "

// The outcomes of a trial.
const (
	// TrialPassed is a contract no generated input broke.
	TrialPassed = "passed"
	// TrialFailed is a contract an input broke: Args is the smallest found.
	TrialFailed = "failed"
	// TrialSkipped is a contract that was not tried, because nearly every
	// input broke the function's own requires.
	TrialSkipped = "skipped"
	// TrialError is a trial that could not be made: Message says why.
	TrialError = "error"
)

// ContractTrial is what trying a function's contract on generated inputs came
// to.
type ContractTrial struct {
	Func    string `json:"func"`
	Outcome string `json:"outcome"`
	// Cases is how many inputs satisfied the requires and were run, and
	// Attempts how many were tried, those the solver found included.
	Cases    int `json:"cases"`
	Attempts int `json:"attempts"`
	// Solved is how many of the Cases were inputs the solver found (see
	// Solved), run before the generated ones.
	Solved int `json:"solved,omitempty"`
	// Slow is how many of the inputs made all the steps an input has (see
	// TrialInputSteps), or those of making it, so that what the function does on
	// them is not known.
	Slow int `json:"slow,omitempty"`
	// Args is, for a failure, the smallest input found that breaks the
	// contract, as `x = 1, y = 2`, and Original the input first found, when
	// shrinking changed it.
	Args     string `json:"args,omitempty"`
	Original string `json:"original,omitempty"`
	// Argv is the input of Args as Whisker expressions, one for each
	// parameter, for the call to be made again, and Raw the bytes each
	// placeholder string literal among them stands for. It is nil when a value
	// of the input cannot be written.
	Argv []string          `json:"argv,omitempty"`
	Raw  map[string][]byte `json:"raw,omitempty"`
	// Breaks is, for a failure, what broke: `ensures <clause>` for an ensures
	// of the function tried, the message of anything else.
	Breaks string `json:"breaks,omitempty"`
	// Message is, for a failure, the whole report of what broke; for a skip
	// and an error, why.
	Message string `json:"message,omitempty"`
	Seed    uint64 `json:"seed"`
	// Broken is, for a trial that counts (see EnvTrialCount), how many of the
	// Cases broke an ensures of the function tried, and Stops how many stopped
	// on something else, as a panic of Go does. Args, Argv and Message are
	// those of the first that broke an ensures, and Stop of the first that
	// stopped.
	Broken int        `json:"broken,omitempty"`
	Stops  int        `json:"stops,omitempty"`
	Stop   *TrialStop `json:"stop,omitempty"`
	// Examples are, for a trial that counts, the smallest input of each of a
	// few shapes of those that broke the claim; Grouped is how many of the
	// broken inputs were grouped, and Shapes how many shapes they have.
	Examples []TrialExample `json:"examples,omitempty"`
	Grouped  int            `json:"grouped,omitempty"`
	Shapes   int            `json:"shapes,omitempty"`
}

// TrialStop is the first input a trial that counts stopped on, made as small as
// was found, and what it stopped with.
type TrialStop struct {
	Args    string   `json:"args"`
	Argv    []string `json:"argv,omitempty"`
	Message string   `json:"message"`
}

// TryContract tries the contract of a function on generated inputs, the seed
// and the number of cases read as a prop_ reads them, and prints the trial as
// one line: TrialMark, then the trial as JSON. It is what the program `whisker
// verify` builds to try contracts runs, and it takes what the functions fnName
// calls promise on trust, as verify's proof does: an input on which one of them
// breaks its ensures is dropped, as one fnName refuses is, and that function
// answers for it. With EnvTrialFunc set to another function, it does nothing.
func TryContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, hints ...Hint) rt.Value {
	return tryAndPrint(fnName, names, typeNames, fn, true, hints)
}

// TryProperty is TryContract of a property. It takes nothing on trust: a
// callee that breaks its ensures fails the property, as under `whisker test`.
func TryProperty(name string, names, typeNames []string, fn func(args ...rt.Value) rt.Value) rt.Value {
	return tryAndPrint(name, names, typeNames, fn, false, nil)
}

func tryAndPrint(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, trustCallees bool, hints []Hint) rt.Value {
	if only := os.Getenv(EnvTrialFunc); only != "" && only != fnName {
		return rt.NewUnit()
	}
	rt.LeaveStackToGo()
	watchMemory()
	trial := ContractTrial{Func: fnName, Outcome: TrialError}
	seed, count, err := PropConfig()
	if err != nil {
		trial.Message = err.Error()
	} else {
		counting, _ := strconv.Atoi(os.Getenv(EnvTrialCount))
		trial = trialContract(fnName, names, typeNames, fn, seed, count, trialMode{trustCallees: trustCallees, counting: min(max(counting, 0), 100)}, &budget{left: TrialSteps}, hints)
	}
	line, err := json.Marshal(trial)
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(output, "%s%s\n", TrialMark, line)
	return rt.NewUnit()
}

// TrialContract runs a function on generated inputs until count of them
// satisfy its requires clauses. An input that does not is dropped without
// being counted: one the function refuses is no counterexample. A result that
// breaks an ensures clause, or any other failure, falsifies the contract, and
// the input is shrunk. When nearly every input is dropped the contract was not
// really tried, and the trial is skipped: as many as a trial has by default are
// enough, however many more were asked for. hints, what the requires says of
// the inputs, narrow the generators and give inputs to run first (see Hint).
func TrialContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, seed uint64, count int, hints ...Hint) ContractTrial {
	return trialContract(fnName, names, typeNames, fn, seed, count, trialMode{}, nil, hints)
}

// trialMode is how a trial reads what an input does: trustCallees drops an
// input on which another function breaks its ensures, and counting goes on
// after a break, when it is not 0 (see EnvTrialCount).
type trialMode struct {
	trustCallees bool
	counting     int
}

// trialContract is TrialContract in the given mode, ending with the steps of b,
// when it is not nil.
func trialContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, seed uint64, count int, mode trialMode, b *budget, hints []Hint) ContractTrial {
	trustCallees := mode.trustCallees
	trial := ContractTrial{Func: fnName, Seed: seed}
	dropped := func(args []rt.Value, f *Failure) bool {
		return isRefusal(fnName, names, args, f) || trustCallees && isCalleePromise(fnName, f)
	}
	if len(typeNames) == 0 {
		count = 1 // there is one input
	}
	plan, why := planInputs(typeNames, hints)
	if why != "" {
		trial.Outcome, trial.Message = TrialError, why
		return trial
	}
	gens := plan.gens
	prop := func(args []rt.Value) *Failure {
		f, _ := b.call(fn, args)
		if dropped(args, f) {
			// Treated as a pass, shrinking is not led onto an input that is
			// dropped.
			return nil
		}
		return f
	}
	// refusedBy counts the inputs each requires clause refused, for a skip to
	// name the one that refused the most.
	refusedBy := map[string]int{}
	again := &repeater{fn: fn}
	if named != nil {
		// Only a run tells anything of what is tried, so that it tells the
		// same each time is seen to as well.
		fn = again.call
	}
	r := NewRand(seed)
	// The inputs the solver found are run first, then generated ones. Those
	// the solver found are tried on top of the attempts the generated ones are
	// given, so that refused ones do not leave the generated none.
	solved, generated := 0, 0
	var counted []brokenInput
	for trial.Cases < count && generated < count*attemptsPerCase && !b.spent() {
		fromSolver := solved < len(plan.solved)
		args, unmet, broken, slow := b.make(func() []rt.Value {
			if !fromSolver {
				return plan.generate(r, generated)
			}
			// What the solver found is values too, which have to be ones a
			// program can make.
			for i, v := range plan.solved[solved] {
				checkDecoded(typeNames[i], v)
			}
			return plan.solved[solved]
		})
		if fromSolver {
			solved++
		} else {
			generated++
		}
		trial.Attempts++
		if slow {
			trial.Slow++
			continue
		}
		if broken != nil {
			trial.Outcome, trial.Message = TrialError, "an input could not be made: "+broken.Msg
			return trial
		}
		if unmet != "" {
			refusedBy[unmet]++
			continue
		}
		f, slow := b.call(fn, args)
		if slow {
			trial.Slow++
			continue
		}
		if dropped(args, f) {
			if isPrecondition(fnName, f) {
				refusedBy[f.Violation.Clause]++
			}
			continue
		}
		trial.Cases++
		if fromSolver {
			trial.Solved++
		}
		if f != nil && mode.counting > 0 {
			if broke(fnName, f) {
				trial.Broken++
				if len(counted) < maxGrouped {
					counted = append(counted, brokenInput{args, f})
				}
			} else {
				trial.stopped(fnName, names, gens, args, f, prop)
			}
			continue
		}
		if f != nil {
			small, sf, _ := Shrink(prop, gens, args, f)
			if sf == nil {
				sf = f
			}
			trial.Outcome = TrialFailed
			trial.failedOn(fnName, names, args, small, sf)
			return trial
		}
		again.keep(args)
	}
	if why := again.differs(names, b != nil); why != "" {
		trial.Outcome, trial.Message = TrialSkipped, why
		return trial
	}
	if trial.Cases == 0 && trial.Slow > 0 {
		trial.Outcome = TrialSkipped
		trial.Message = "no input that satisfied requires was done within the steps a run has, so the contract was not tried"
		return trial
	}
	if refused := trial.Attempts - trial.Cases - trial.Slow; trial.Cases < min(count, DefaultPropCount) && refused*discardDen >= trial.Attempts*discardNum {
		trial.Outcome = TrialSkipped
		kept := "satisfied requires"
		if trustCallees {
			kept = "satisfied requires and kept the ensures of the functions it calls"
		}
		made := "generated"
		if trial.Solved > 0 {
			made = fmt.Sprintf("inputs, %d of them from z3,", trial.Solved)
		}
		trial.Message = fmt.Sprintf("too few valid inputs: only %d of %d %s %s, so the contract was not tried", trial.Cases, trial.Attempts, made, kept)
		if clause := mostRefusing(refusedBy); clause != "" {
			trial.Message += "; most were refused by requires " + clause
		}
		return trial
	}
	if trial.Broken > 0 && trial.Broken*100 <= trial.Cases*mode.counting {
		// Made small once the inputs are run, with steps of their own, so
		// that doing so costs the trial none of its cases.
		var own *budget
		if b != nil {
			b.left, b.given = b.unmade(), 0
			own = &budget{left: TrialSteps}
		}
		trial.Grouped, trial.Shapes, trial.Examples = group(fnName, names, gens, counted, func(args []rt.Value) *Failure {
			f, _ := own.call(fn, args)
			if dropped(args, f) || f == nil || !broke(fnName, f) {
				return nil
			}
			return f
		}, own)
	}
	trial.Outcome = TrialPassed
	if trial.Broken > 0 || trial.Stops > 0 {
		trial.Outcome = TrialFailed
	}
	return trial
}

// failedOn puts in t the input args, made small, that broke the contract as f
// says.
func (t *ContractTrial) failedOn(fnName string, names []string, args, small []rt.Value, f *Failure) {
	t.Args = formatArgs(names, small)
	t.Argv, t.Raw, _ = sourceArgs(small)
	if original := formatArgs(names, args); original != t.Args {
		t.Original = original
	}
	t.Breaks, t.Message = breaksOf(fnName, f), f.Msg
}

// brokenInput is an input a trial that counts found to break the claim.
type brokenInput struct {
	args    []rt.Value
	failure *Failure
}

// broke says that f is an ensures of fnName breaking, and not something else
// that stopped the call.
func broke(fnName string, f *Failure) bool {
	return f.Violation != nil && f.Violation.Kind == rt.KindEnsures && f.Violation.Function == fnName
}

// stopped counts the failure f, of the input args, that is no break of the
// claim, and keeps the first, made small without becoming one.
func (t *ContractTrial) stopped(fnName string, names []string, gens []Gen, args []rt.Value, f *Failure, prop func([]rt.Value) *Failure) {
	t.Stops++
	if t.Stops > 1 {
		return
	}
	small, sf, _ := Shrink(func(args []rt.Value) *Failure {
		if g := prop(args); g != nil && !broke(fnName, g) {
			return g
		}
		return nil
	}, gens, args, f)
	if sf == nil {
		small, sf = args, f
	}
	line, _, _ := strings.Cut(sf.Msg, "\n")
	t.Stop = &TrialStop{Args: formatArgs(names, small), Message: line}
	t.Stop.Argv, _, _ = sourceArgs(small)
}

// mostRefusing is the clause that refused the most inputs, the first in the
// order of their text among those that refused as many; "" when none did.
func mostRefusing(refusedBy map[string]int) string {
	most := ""
	for clause, n := range refusedBy {
		if most == "" || n > refusedBy[most] || n == refusedBy[most] && clause < most {
			most = clause
		}
	}
	return most
}

// isRefusal reports whether a failure is fnName refusing args, the input it
// was given, at a requires clause: its own precondition, with the values the
// clause names those of args. The same requires broken by a call fnName makes
// on itself, on other values, is a defect of fnName, not a refusal.
func isRefusal(fnName string, names []string, args []rt.Value, f *Failure) bool {
	if !isPrecondition(fnName, f) {
		return false
	}
	v := f.Violation
	for i, name := range v.Names {
		j := slices.Index(names, name)
		if j < 0 || i >= len(v.Values) || j >= len(args) || !sameValue(v.Values[i], args[j]) {
			return false
		}
	}
	return true
}

// sameValue reports whether a and b, values of the types an input is
// generated for, are one value: lists, tuples, records, variants and Dicts
// part by part, and the rest as a counterexample shows them, so a string is
// quoted ([] and [""] differ) and a float that is not a number is the same as
// itself.
func sameValue(a, b rt.Value) bool {
	if a.Type() != b.Type() {
		return false
	}
	switch x := a.(type) {
	case *rt.List:
		y, ok := b.(*rt.List)
		return ok && sameValues(x.Items, y.Items)
	case *rt.Tuple:
		y, ok := b.(*rt.Tuple)
		return ok && sameValues(x.Elems, y.Elems)
	case *rt.Struct:
		y, ok := b.(*rt.Struct)
		if !ok || x.TypeName != y.TypeName || x.Sum != y.Sum || !slices.Equal(x.FieldNames, y.FieldNames) {
			return false
		}
		for _, name := range x.FieldNames {
			xv, xok := x.Fields[name]
			yv, yok := y.Fields[name]
			if !xok || !yok || !sameValue(xv, yv) {
				return false
			}
		}
		return true
	case *rt.Map:
		y, ok := b.(*rt.Map)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for k, xv := range x.All() {
			yv, has := y.Get(k)
			if !has || !sameValue(xv, yv) {
				return false
			}
		}
		return true
	}
	return formatValue(a) == formatValue(b) && heldIn(a) == heldIn(b)
}

// sameValues reports whether xs and ys hold one value each, in order.
func sameValues(xs, ys []rt.Value) bool {
	if len(xs) != len(ys) {
		return false
	}
	for i := range xs {
		if !sameValue(xs[i], ys[i]) {
			return false
		}
	}
	return true
}

// isCalleePromise reports whether a failure is the ensures of a function other
// than fnName breaking: what that function promised, which it answers for.
func isCalleePromise(fnName string, f *Failure) bool {
	return f != nil && f.Violation != nil && f.Violation.Kind == rt.KindEnsures && f.Violation.Function != fnName
}

// breaksOf says what a failure broke: an ensures of the function tried by its
// clause, as verify names it, and anything else by its message.
func breaksOf(fnName string, f *Failure) string {
	if v := f.Violation; v != nil && v.Kind == rt.KindEnsures && v.Function == fnName {
		return "ensures " + v.Clause
	}
	if v := f.Violation; v != nil {
		return v.Msg()
	}
	line, _, _ := strings.Cut(f.Msg, "\n")
	return line
}

// cases is how many inputs a trial that passed was run on, and how many of
// them the solver found, as `whisker test` prints it: "(100 cases, 12 from z3)".
func (t ContractTrial) cases() string {
	if t.Solved > 0 {
		return fmt.Sprintf("(%d cases, %d from z3)", t.Cases, t.Solved)
	}
	return fmt.Sprintf("(%d cases)", t.Cases)
}

// report is a failed trial as `whisker test` prints it.
func (t ContractTrial) report() string {
	var b strings.Builder
	fmt.Fprintf(&b, "falsified after %d cases", t.Cases)
	fmt.Fprintf(&b, "\n    %s", t.Args)
	if t.Message != "" {
		fmt.Fprintf(&b, "\n    %s", indentLines(t.Message, "    "))
	}
	if t.Original != "" {
		fmt.Fprintf(&b, "\n    original: %s", t.Original)
	}
	fmt.Fprintf(&b, "\n    seed: %d", t.Seed)
	return b.String()
}

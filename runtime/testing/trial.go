package rttesting

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
)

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
	// Attempts how many were generated.
	Cases    int `json:"cases"`
	Attempts int `json:"attempts"`
	// Args is, for a failure, the smallest input found that breaks the
	// contract, as `x = 1, y = 2`, and Original the input first found, when
	// shrinking changed it.
	Args     string `json:"args,omitempty"`
	Original string `json:"original,omitempty"`
	// Breaks is, for a failure, what broke: `ensures <clause>` for an ensures
	// of the function tried, the message of anything else.
	Breaks string `json:"breaks,omitempty"`
	// Message is, for a failure, the whole report of what broke; for a skip
	// and an error, why.
	Message string `json:"message,omitempty"`
	Seed    uint64 `json:"seed"`
}

// TryContract tries the contract of a function on generated inputs, the seed
// and the number of cases read as a prop_ reads them, and prints the trial as
// one line: TrialMark, then the trial as JSON. It is what the program `whisker
// verify` builds to try contracts runs.
func TryContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value) rt.Value {
	trial := ContractTrial{Func: fnName, Outcome: TrialError}
	seed, count, err := PropConfig()
	if err != nil {
		trial.Message = err.Error()
	} else {
		trial = TrialContract(fnName, names, typeNames, fn, seed, count)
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
// really tried, and the trial is skipped.
func TrialContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, seed uint64, count int) ContractTrial {
	trial := ContractTrial{Func: fnName, Seed: seed}
	gens := make([]Gen, len(typeNames))
	for i, tn := range typeNames {
		g, ok := GenFor(tn)
		if !ok {
			trial.Outcome, trial.Message = TrialError, fmt.Sprintf("error: cannot generate a value of type %s", tn)
			return trial
		}
		gens[i] = g
	}
	prop := func(args []rt.Value) *Failure {
		f := callProp(fn, args)
		if isPrecondition(fnName, f) {
			// Treated as a pass, shrinking is not led onto an input the
			// function refuses.
			return nil
		}
		return f
	}
	r := NewRand(seed)
	for trial.Cases < count && trial.Attempts < count*attemptsPerCase {
		args := make([]rt.Value, len(gens))
		for j, g := range gens {
			args[j] = g.Generate(r, trial.Attempts+j)
		}
		trial.Attempts++
		f := callProp(fn, args)
		if isPrecondition(fnName, f) {
			continue
		}
		trial.Cases++
		if f != nil {
			small, sf, _ := Shrink(prop, gens, args, f)
			if sf == nil {
				sf = f
			}
			trial.Outcome = TrialFailed
			trial.Args = formatArgs(names, small)
			if original := formatArgs(names, args); original != trial.Args {
				trial.Original = original
			}
			trial.Breaks, trial.Message = breaksOf(fnName, sf), sf.Msg
			return trial
		}
	}
	if trial.Cases < count && (trial.Attempts-trial.Cases)*discardDen >= trial.Attempts*discardNum {
		trial.Outcome = TrialSkipped
		trial.Message = fmt.Sprintf("too few valid inputs: only %d of %d generated satisfied requires, so the contract was not tried", trial.Cases, trial.Attempts)
		return trial
	}
	trial.Outcome = TrialPassed
	return trial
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

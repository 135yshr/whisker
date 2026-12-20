package rttesting

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/135yshr/whisker/runtime/rt"
)

// EnvTrialFunc names the one function whose contract a program of
// TryContract calls tries, when it is set: verify runs the program once for
// each, so that one that ends the process (a stack that overflows, say) does
// not end the trials of the others.
const EnvTrialFunc = "WHISKER_TRIAL_FUNC"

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
// verify` builds to try contracts runs, and it takes what the functions fnName
// calls promise on trust, as verify's proof does: an input on which one of them
// breaks its ensures is dropped, as one fnName refuses is, and that function
// answers for it. With EnvTrialFunc set to another function, it does nothing.
func TryContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value) rt.Value {
	if only := os.Getenv(EnvTrialFunc); only != "" && only != fnName {
		return rt.NewUnit()
	}
	trial := ContractTrial{Func: fnName, Outcome: TrialError}
	seed, count, err := PropConfig()
	if err != nil {
		trial.Message = err.Error()
	} else {
		trial = trialContract(fnName, names, typeNames, fn, seed, count, true)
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
	return trialContract(fnName, names, typeNames, fn, seed, count, false)
}

// trialContract is TrialContract, dropping as well, when trustCallees is set,
// an input on which another function breaks its ensures.
func trialContract(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, seed uint64, count int, trustCallees bool) ContractTrial {
	trial := ContractTrial{Func: fnName, Seed: seed}
	dropped := func(args []rt.Value, f *Failure) bool {
		return isRefusal(fnName, names, args, f) || trustCallees && isCalleePromise(fnName, f)
	}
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
		if dropped(args, f) {
			// Treated as a pass, shrinking is not led onto an input that is
			// dropped.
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
		if dropped(args, f) {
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
		kept := "satisfied requires"
		if trustCallees {
			kept = "satisfied requires and kept the ensures of the functions it calls"
		}
		trial.Message = fmt.Sprintf("too few valid inputs: only %d of %d generated %s, so the contract was not tried", trial.Cases, trial.Attempts, kept)
		return trial
	}
	trial.Outcome = TrialPassed
	return trial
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
		if !ok || len(x.Items) != len(y.Items) {
			return false
		}
		for k, xv := range x.Items {
			yv, has := y.Items[k]
			if !has || !sameValue(xv, yv) {
				return false
			}
		}
		return true
	}
	return formatValue(a) == formatValue(b)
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

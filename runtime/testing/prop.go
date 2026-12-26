package rttesting

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/135yshr/whisker/runtime/rt"
)

// The environment variables `whisker test -seed` and `-prop-count` hand to the
// test binary.
const (
	EnvPropSeed  = "WHISKER_PROP_SEED"
	EnvPropCount = "WHISKER_PROP_COUNT"
)

// DefaultPropCount is how many generated inputs a prop_ function is run on
// when -prop-count is not given.
const DefaultPropCount = 100

// PropConfig reads the seed and the case count from the environment. With no
// seed given, one is drawn from the clock, so that a failure can still be
// reproduced from the seed it reports.
func PropConfig() (seed uint64, count int, err error) {
	return propConfig(os.Getenv)
}

// propConfig is PropConfig reading the environment through getenv, so that a
// test can hand it the variables rather than set them for the whole process.
func propConfig(getenv func(string) string) (seed uint64, count int, err error) {
	count, err = propCount(getenv)
	if err != nil {
		return 0, 0, err
	}
	if s := getenv(EnvPropSeed); s != "" {
		n, perr := strconv.ParseUint(s, 10, 64)
		if perr != nil {
			return 0, 0, fmt.Errorf("error: the seed must be a non-negative whole number, got %q", s)
		}
		return n, count, nil
	}
	return uint64(time.Now().UnixNano()), count, nil
}

// FixedSeed is the seed verify and prove draw inputs from when none is given:
// the same each time, so that the same code gets the same answer.
const FixedSeed = 1

// PropCount reads the case count from the environment, DefaultPropCount when
// it is not set: for a run whose seed is given some other way.
func PropCount() (int, error) {
	return propCount(os.Getenv)
}

// propCount is PropCount reading the environment through getenv.
func propCount(getenv func(string) string) (int, error) {
	s := getenv(EnvPropCount)
	if s == "" {
		return DefaultPropCount, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("error: the number of cases must be 1 or more, got %q", s)
	}
	return n, nil
}

// Prop runs a prop_ function: first on the examples its body listed with
// seed(...), which are not counted, then on count generated inputs. A failing
// input is shrunk, and the report names the smallest one, the one first found,
// and the seed.
//
// names and typeNames describe the parameters, one each; fn takes them boxed.
func Prop(name string, names, typeNames []string, examples [][]rt.Value, fn func(args ...rt.Value) rt.Value) rt.Value {
	seed, count, err := PropConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		exitFn(2)
		return rt.NewUnit()
	}
	return runProp(name, names, typeNames, examples, fn, seed, count)
}

// ContractProp tries the contract of a function the test file did not write a
// property for. It runs the function on generated inputs; an input that does
// not satisfy a requires clause is thrown away and not counted, and a result
// that breaks an ensures clause, or any other failure, falsifies the contract.
// When nearly every input is thrown away the contract was not really tried, and
// the function is skipped rather than passed or failed.
//
// fnName is the function's own name; the check reports as "contract of fnName".
// hints are what its requires says of the inputs (see Hint).
func ContractProp(fnName string, names, typeNames []string, fn func(args ...rt.Value) rt.Value, hints ...Hint) rt.Value {
	seed, count, err := PropConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		exitFn(2)
		return rt.NewUnit()
	}
	name := "contract of " + fnName
	switch trial := TrialContract(fnName, names, typeNames, fn, seed, count, hints...); trial.Outcome {
	case TrialPassed:
		return recordProp(name, true, trial.cases())
	case TrialSkipped:
		return recordSkip(name, trial.Message)
	case TrialFailed:
		return recordProp(name, false, trial.report())
	default:
		return recordProp(name, false, trial.Message)
	}
}

// A contract run is skipped when discardNum/discardDen of the inputs tried did
// not satisfy a requires clause; it tries at most attemptsPerCase inputs for
// each case it wants.
const (
	discardNum, discardDen = 9, 10
	attemptsPerCase        = 10
)

// isPrecondition reports whether a failure is the named function refusing its
// input at a requires clause, as opposed to anything breaking inside it.
// A contract is a defect, and a defect is not an error to look for in a
// message: the function's refusal is recognized by what it is, a violation of
// that function's own precondition.
func isPrecondition(fnName string, f *Failure) bool {
	return f != nil && f.Violation != nil && f.Violation.Kind == rt.KindRequires && f.Violation.Function == fnName
}

func runProp(name string, names, typeNames []string, examples [][]rt.Value, fn func(args ...rt.Value) rt.Value, seed uint64, count int) rt.Value {
	gens := make([]Gen, len(typeNames))
	for i, tn := range typeNames {
		g, ok := GenFor(tn)
		if !ok {
			return recordProp(name, false, fmt.Sprintf("error: cannot generate a value of type %s", tn))
		}
		gens[i] = g
	}
	prop := func(args []rt.Value) *Failure { return callProp(fn, args) }

	fail := func(args []rt.Value, f *Failure, cases int, example bool) rt.Value {
		small, sf, _ := Shrink(prop, gens, args, f)
		var b strings.Builder
		if example {
			fmt.Fprintf(&b, "falsified by an example")
		} else {
			fmt.Fprintf(&b, "falsified after %d cases", cases)
		}
		fmt.Fprintf(&b, "\n    %s", formatArgs(names, small))
		if sf != nil && sf.Msg != "" {
			fmt.Fprintf(&b, "\n    %s", indentLines(sf.Msg, "    "))
		}
		if formatArgs(names, small) != formatArgs(names, args) {
			fmt.Fprintf(&b, "\n    original: %s", formatArgs(names, args))
		}
		fmt.Fprintf(&b, "\n    seed: %d", seed)
		return recordProp(name, false, b.String())
	}

	for _, ex := range examples {
		if f := prop(ex); f != nil {
			return fail(ex, f, 0, true)
		}
	}
	r := NewRand(seed)
	// An input is dropped only when a type's clauses could not be met in it, so
	// with no such type every attempt is a case.
	cases, attempts := 0, 0
	refusedBy := map[string]int{}
	for cases < count && attempts < count*attemptsPerCase {
		i := attempts
		attempts++
		args, unmet, broken := drawInput(func() []rt.Value {
			args := make([]rt.Value, len(gens))
			for j, g := range gens {
				// Each argument starts at its own edge, so the edge phase pairs
				// different edge values rather than the same one with itself.
				args[j] = g.Generate(r, i+j)
			}
			return args
		})
		if broken != nil {
			return recordProp(name, false, fmt.Sprintf("an input could not be made\n    %s\n    seed: %d", indentLines(broken.Msg, "    "), seed))
		}
		if unmet != "" {
			refusedBy[unmet]++
			continue
		}
		cases++
		if f := prop(args); f != nil {
			return fail(args, f, cases, false)
		}
	}
	if cases < count && (attempts-cases)*discardDen >= attempts*discardNum {
		return recordSkip(name, fmt.Sprintf("too few valid inputs: only %d of %d generated satisfied requires, so the property was not tried; most were refused by requires %s",
			cases, attempts, mostRefusing(refusedBy)))
	}
	return recordProp(name, true, fmt.Sprintf("(%d cases)", cases))
}

// indentLines puts indent at the start of every line of s but the first, which
// the caller has already placed: a report that spans lines, a broken contract's
// values, stays under the line it belongs to.
func indentLines(s, indent string) string {
	return strings.ReplaceAll(s, "\n", "\n"+indent)
}

// callProp runs the property once. A Failure it returns, unless it handled
// it, and a panic are both failures — told apart, so that shrinking does not
// wander from one into the other.
func callProp(fn func(args ...rt.Value) rt.Value, args []rt.Value) (fail *Failure) {
	defer func() {
		if r := recover(); r != nil {
			if v, ok := rt.AsViolation(r); ok {
				fail = &Failure{Kind: FailViolation, Msg: v.Report(), Violation: v}
				return
			}
			if af, ok := r.(rt.AssertionFailure); ok {
				fail = &Failure{Kind: FailAssert, Msg: af.Message}
				return
			}
			_, isRuntime := r.(runtime.Error)
			fail = &Failure{Kind: FailPanic, Msg: "panic: " + rt.PanicReport(r), Runtime: isRuntime}
		}
	}()
	if f, ok := rt.AsFailure(fn(args...)); ok {
		return &Failure{Kind: FailAssert, Msg: f.Msg()}
	}
	return nil
}

func formatArgs(names []string, args []rt.Value) string {
	parts := make([]string, len(args))
	for i, a := range args {
		name := fmt.Sprintf("arg%d", i+1)
		if i < len(names) {
			name = names[i]
		}
		parts[i] = name + " = " + formatValue(a)
	}
	return strings.Join(parts, ", ")
}

func formatValue(v rt.Value) string {
	switch x := v.(type) {
	case *rt.String:
		return strconv.Quote(x.Val)
	case *rt.Rune:
		// One that cannot be seen, NUL or a space among them, is written as
		// its literal is; the rest as they print.
		if !unicode.IsPrint(x.Val) || x.Val == ' ' {
			return rt.QuoteRune(x.Val)
		}
	case *rt.List:
		return "[" + formatValues(x.Items) + "]"
	case *rt.Tuple:
		return "(" + formatValues(x.Elems) + ")"
	case *rt.Struct:
		return formatStruct(x)
	case *rt.Map:
		return formatDict(x)
	}
	return v.String()
}

// formatValues writes values one after another, each as formatValue does, so
// a value in a list, a tuple, a field or a Dict is written as it is on its own:
// a string quoted, a Rune that cannot be seen escaped.
func formatValues(vs []rt.Value) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = formatValue(v)
	}
	return strings.Join(parts, ", ")
}

// formatStruct writes a record or a variant as a program writes one, its
// constructor called with its values: Order(0, []), Some(3), and a variant
// with no values by its name alone, None.
func formatStruct(k *rt.Struct) string {
	if k.Sum != "" && len(k.FieldNames) == 0 {
		return k.Type()
	}
	vals := make([]rt.Value, len(k.FieldNames))
	for i, name := range k.FieldNames {
		vals[i] = k.Fields[name]
	}
	return k.Type() + "(" + formatValues(vals) + ")"
}

// formatDict writes a Dict as a program writes one, its keys quoted and in
// order: {"a": 1, "b": 2}.
func formatDict(m *rt.Map) string {
	keys := slices.Sorted(maps.Keys(m.Items))
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = strconv.Quote(k) + ": " + formatValue(m.Items[k])
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// recordSkip prints the line for a check that could not be run, and records it
// as neither passed nor failed.
func recordSkip(name, detail string) rt.Value {
	fmt.Fprintf(output, "  %s: %s - %s\n", paint(ansiYellow, "SKIP"), name, detail)
	results = append(results, testResult{name: name, skipped: true, msg: detail})
	return rt.NewUnit()
}

// recordProp prints the line for a prop_ function and records its result for
// the summary, the way Run does for a test_ function. detail is printed as it
// is: it quotes the inputs that failed, which are printed as they were
// generated.
func recordProp(name string, passed bool, detail string) rt.Value {
	status := statusLabel(passed)
	if passed {
		fmt.Fprintf(output, "  %s: %s %s\n", status, name, detail)
		results = append(results, testResult{name: name, passed: true})
	} else {
		fmt.Fprintf(output, "  %s: %s - %s\n", status, name, detail)
		results = append(results, testResult{name: name, passed: false, msg: detail})
	}
	return rt.NewBool(passed)
}

// SkipContract reports the contract of a function that cannot be tried on
// generated inputs, a parameter of a type no value can be generated for, as
// skipped, with why: the check is not left out without a word.
func SkipContract(fnName, why string) rt.Value {
	return recordSkip("contract of "+fnName, why)
}

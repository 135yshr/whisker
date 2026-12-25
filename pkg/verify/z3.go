package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Status is what became of verifying one function.
type Status string

const (
	// Proved: no input breaks the contract.
	Proved Status = "proved"
	// Counterexample: the solver found an input that does.
	Counterexample Status = "counterexample"
	// Unknown: the solver gave no answer, or not in time.
	Unknown Status = "unknown"
	// Skipped: the function is outside what is translated.
	Skipped Status = "skipped"
)

// Report is the outcome for one function.
type Report struct {
	Func   string
	Status Status
	// Detail is, for a counterexample, the input that breaks the contract
	// (`x = -9223372036854775808`); for unknown and skipped, the reason.
	Detail string
	// Violates says which obligation the counterexample breaks.
	Violates string
	// InGo says, for a counterexample, where the Go functions the proof
	// expanded returned on it: `calc.Add returned at calc/calc.go:4`.
	InGo []string
	// ReadsGo names the Go functions the proof expanded, as
	// Verification.ReadsGo does, and Lemmas, Induction and Measure the
	// lemmas it rests on and what it is a lemma of, as Verification does.
	ReadsGo   []string
	Lemmas    []string
	Induction string
	Measure   string
	// Args is, for a counterexample, its input as the arguments of a call of
	// the function, one Whisker expression per parameter, for a run to try;
	// for an unknown, the input the solver found and could not confirm, when
	// it found one. Raw and Runes go with it either way.
	Args []string
	// Raw is, for a counterexample, the strings of Args that are not valid
	// UTF-8, which Whisker cannot write: each is a placeholder literal in
	// Args, mapped to the bytes it stands for. A run replaces them.
	Raw map[string]string
	// Runes is, for a counterexample, the Runes of Args that are no code
	// point, which no rune literal writes: each is a placeholder rune literal
	// in Args, mapped to the Rune it stands for. A run replaces them.
	Runes map[rune]rune
	// NoInput says, of an unknown, that no input meets the requires and the
	// clauses of the parameters' types, so nothing was there to prove. What
	// Detail says of that rests on what the requires read alone.
	NoInput bool
	// ClauseArgs says that a parameter is, or holds, a value of a type with
	// requires clauses, which the arguments of Args may not be able to make.
	ClauseArgs bool
}

// DefaultTimeout is how long the solver is given for each obligation.
const DefaultTimeout = 10 * time.Second

// SolverVersions is the z3 releases the proofs are checked with, in words:
// see supportedSolver. On another one a proof can end unknown, run out of
// memory or rest on a model that differs from Go, so it is not used.
const SolverVersions = "4.13.3 or a later 4.13"

// installSolver says how to get a z3 of SolverVersions. A package manager's own
// is often of another series.
const installSolver = "    with pip:      pip install z3-solver==4.13.3.0\n" +
	"    or download:   https://github.com/Z3Prover/z3/releases/tag/z3-4.13.3"

// ErrNoSolver is returned when z3 cannot be found.
var ErrNoSolver = errors.New("error: z3 was not found on your PATH\n" +
	"  verify needs the z3 solver, version " + SolverVersions + ". Install it, then try again:\n" +
	installSolver)

// UnsupportedSolver is returned when the z3 on the PATH is not one of
// SolverVersions.
type UnsupportedSolver struct {
	// Path is the z3 found, and Version what it says it is, "" when it does
	// not say.
	Path, Version string
	// Err is why the z3 could not be asked its version, or nil.
	Err error
}

func (e *UnsupportedSolver) Error() string {
	found := "z3 " + e.Version
	switch {
	case e.Err != nil:
		found = "a z3 that could not be asked its version (" + e.Err.Error() + ")"
	case e.Version == "":
		found = "a z3 that does not say its version"
	}
	return "error: " + found + " is not supported (" + e.Path + ")\n" +
		"  whisker's proofs are checked with z3 " + SolverVersions + " only. Install it, put it\n" +
		"  first on your PATH, then try again:\n" +
		installSolver
}

// FindSolver looks z3 up on the PATH and holds it to SolverVersions.
func FindSolver() (string, error) {
	path, err := exec.LookPath("z3")
	if err != nil {
		return "", ErrNoSolver
	}
	v, err := solverVersion(path)
	if !supportedSolver(v) {
		return "", &UnsupportedSolver{Path: path, Version: v, Err: err}
	}
	return path, nil
}

// supportedSolver says whether the z3 release v, as in "4.13.3", is one of
// SolverVersions. 4.13.0 fails proofs the later 4.13 releases take.
func supportedSolver(v string) bool {
	patch, ok := strings.CutPrefix(v, "4.13.")
	if !ok {
		return false
	}
	// A release may have a fourth part, as in "4.13.4.0".
	patch, _, _ = strings.Cut(patch, ".")
	n, err := strconv.Atoi(patch)
	return err == nil && n >= 3
}

// solverVersion is the version the z3 at path says it is, as in "4.13.3" of
// "Z3 version 4.13.3 - 64 bit", or "" when it says none. The error is why it
// could not be asked.
func solverVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultTimeout)
	defer cancel()
	var out bytes.Buffer
	if err := runSolver(ctx, path, &out, "", "--version"); err != nil {
		return "", err
	}
	if f := strings.Fields(out.String()); len(f) > 2 && f[0] == "Z3" && f[1] == "version" {
		return f[2], nil
	}
	return "", nil
}

// Run puts every obligation of v to the solver at z3, each given at most
// timeout. The function is proved when every obligation is unsatisfiable; a
// satisfiable one is a counterexample, and the model is read back as the
// parameters' values.
func Run(v *Verification, z3 string, timeout time.Duration) (Report, error) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	rep, err := run(v, z3, timeout)
	if err == nil && rep.Status == Proved {
		var x *Verification
		var detail string
		if x, detail, err = v.noInput(z3, timeout); x != nil && err == nil {
			rep = Report{Func: v.Func, Status: Unknown, Detail: detail, NoInput: true}
			// What the body reads says nothing of whether there is an input,
			// so v rests only on what its requires do.
			v.Calls, v.Group, v.Types, v.Lemmas = x.Calls, x.Group, x.Types, x.Lemmas
			v.ReadsGo, v.GoFuncs, v.Unicode = x.ReadsGo, x.GoFuncs, x.Unicode
			v.Models = x.Models
		}
	}
	rep.ReadsGo, rep.Lemmas, rep.Induction, rep.Measure = v.ReadsGo, v.Lemmas, v.Induction, v.Measure
	rep.ClauseArgs = v.takesClauses()
	return rep, err
}

func run(v *Verification, z3 string, timeout time.Duration) (Report, error) {
	rep := Report{Func: v.Func, Status: Proved}
	if len(v.Obligations) == 0 && !v.property {
		return rep, nil
	}
	failed, err := v.jsonFailed(context.Background(), z3, timeout)
	if err != nil {
		return Report{}, err
	}
	for _, o := range v.Obligations {
		o.Script, o.head = dropJSONLemmas(o.Script, failed), dropJSONLemmas(o.head, failed)
		byteWise := readsBytes(o.Script)
		var (
			verdict string
			model   map[string]sexp
			agree   bool
			err     error
		)
		if byteWise {
			// Go reads bytes of a string (see bytemodel.go).
			verdict, model, agree, err = v.byteVerdict(z3, o, timeout)
		} else {
			verdict, model, agree, err = solve(z3, o.Script, withTraces(v.Params, o.traces), v.bytesArgs, timeout)
			if err == nil && verdict != "unsat" && (verdict != "sat" || !agree) && len(v.regexpSamples) > 0 {
				// A string a pattern matches is one the solver seldom
				// builds, or builds with bytes that are not its own: the
				// strings made from the patterns are tried. One that fails
				// leaves the verdict as it was.
				if cv, cm, ca, cerr := v.tryCandidates(z3, o, timeout); cerr == nil && cv == "sat" {
					verdict, model, agree = cv, cm, ca
				}
			}
		}
		if err != nil {
			return Report{}, err
		}
		if byteWise && verdict == "sat" && model == nil {
			return Report{Func: v.Func, Status: Unknown, Violates: o.Description,
				Detail: "the solver found a violation, but not for strings whose bytes are what Go reads of them, so this may not be a real counterexample"}, nil
		}
		if o.Kind == endsKind && verdict != "unsat" {
			// That a loop ends is not shown: it may not end, which is no
			// counterexample, and what rests on it is not proved. Another
			// obligation may still be broken by a real input, one on which
			// the loop ends.
			if rep.Status == Proved {
				detail := fmt.Sprintf("it may not end: no measure tried falls at every iteration (the difference of the sides of a comparison in its condition, an integer it carries, the length of a slice or string it carries), so what rests on %s is not proved", o.Description[len("the "):])
				if verdict != "sat" {
					detail = fmt.Sprintf("the solver did not show it ends within %s, so what rests on it is not proved", timeout)
				}
				rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description, Detail: detail}
			}
			continue
		}
		if o.Kind == keptKind && verdict != "unsat" {
			// That an iteration keeps the invariant is not shown: the state
			// it starts from may be one no run reaches, so it is no
			// counterexample, and what rests on the invariant is not proved.
			if rep.Status == Proved {
				detail := "it is not kept: an iteration from a state it holds of, that runs on to another, may leave a state it does not hold of; a stronger invariant may be kept"
				if verdict != "sat" {
					detail = fmt.Sprintf("the solver did not show it is kept within %s", timeout)
				}
				rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description, Detail: detail}
			}
			continue
		}
		switch verdict {
		case "unsat":
		case "sat":
			for _, p := range v.Params {
				if _, ok := model[p.Sym]; !ok {
					return Report{Func: v.Func, Status: Unknown, Violates: o.Description,
						Detail: "the solver found a violation but did not give a complete input for it"}, nil
				}
			}
			if isFinite, ok := finite(v.Params, model); !ok || !isFinite {
				// The solver gave a dict a value under every key it does not
				// name, which no dict has. Asked again for dicts of finitely
				// many keys, it either finds one that breaks the contract too
				// or the answer is not known.
				var again map[string]sexp
				if ok {
					again, agree = v.finiteModel(z3, o, timeout)
				}
				if again == nil {
					return Report{Func: v.Func, Status: Unknown, Violates: o.Description,
						Detail: "the solver found a violation only for a dict that holds a value under every key, which no dict does"}, nil
				}
				model = again
			}
			if v.bytesLoose {
				return Report{Func: v.Func, Status: Unknown, Violates: o.Description,
					Detail: fmt.Sprintf("the solver found %s, but it takes the bytes of a string in a function given to map, filter or fold, which are not checked against the string, so this may not be a real counterexample",
						formatModel(v.Params, model))}, nil
			}
			if !agree {
				return Report{Func: v.Func, Status: Unknown, Violates: o.Description,
					Detail: fmt.Sprintf("the solver found %s, but its bytes of a string did not match the string, so this may not be a real counterexample",
						formatModel(v.Params, model))}, nil
			}
			// A limit of the model is not a panic of Go (see goModelLimit):
			// Go may make the slice, or slice it within its capacity. Another
			// obligation may still be broken by a real input.
			if goModelLimit[o.Kind] {
				if rep.Status == Proved {
					rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
						Detail: fmt.Sprintf("the solver found %s, which passes a limit of the model where Go may not panic, so this may not be a real counterexample",
							formatModel(v.Params, model))}
				}
				continue
			}
			inGo := traced(o.traces, model)
			// Parameters that hold values of types with clauses take only
			// what a program can make.
			checked := v.takesClauses()
			if checked {
				answer, found, at := v.checkInput(z3, o, model, timeout)
				switch answer {
				case inputProved:
					continue
				case inputReal:
					model, inGo = found, at
				default:
					if rep.Status == Proved {
						// The input is kept for a run of the function to decide.
						args, raw, runes := modelArgs(v.Params, model)
						rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
							Detail: fmt.Sprintf("the solver found %s, but it could not be shown that a program can make this input and breaks on it, so this may not be a real counterexample",
								formatModel(v.Params, model)),
							Args: args, Raw: raw, Runes: runes}
					}
					continue
				}
			}
			// A lemma's ensures stands in for what a Go function that calls
			// itself returns: a model that does not read it is a real input,
			// whatever the lemmas say.
			var reliesOn []string
			for _, c := range v.Calls {
				if o.rests || contains(v.direct, c) {
					reliesOn = append(reliesOn, c)
				}
			}
			reliesOn = append(reliesOn, v.Group...)
			if v.treeInduction {
				reliesOn = append(reliesOn, v.Func)
			}
			if o.rests && v.Induction != "" {
				reliesOn = append(reliesOn, v.Func)
			}
			if len(reliesOn) > 0 && !checked {
				confirmed, ok := v.confirm(z3, o, model, timeout, nil)
				if !ok {
					// The solver was given what the callees promise, not what
					// they do, so the input it found may make a callee do
					// something it never does. Running the function on it did
					// not show otherwise.
					// Another obligation may still be broken by a real input.
					// The input is kept for a run of the function to decide.
					if rep.Status == Proved {
						args, raw, runes := modelArgs(v.Params, model)
						rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
							Detail: fmt.Sprintf("the solver found %s, but it relies on the contract of %s and not on what it does, so this may not be a real counterexample",
								formatModel(v.Params, model), strings.Join(reliesOn, ", ")),
							Args: args, Raw: raw, Runes: runes}
					}
					continue
				}
				// What a callee promises may lead Go down another path than
				// the one the run takes: the run's is the one named.
				inGo = confirmed
			}
			args, raw, runes := modelArgs(v.Params, model)
			return Report{Func: v.Func, Status: Counterexample, Detail: formatModel(v.Params, model), Violates: o.Description, InGo: inGo,
				Args: args, Raw: raw, Runes: runes}, nil
		default:
			if rep.Status == Proved {
				rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
					Detail: fmt.Sprintf("the solver did not answer within %s", timeout)}
				if verdict != "timeout" {
					rep.Detail = "the solver answered unknown"
				}
			}
		}
	}
	if rep.Status == Proved && v.property {
		return v.vacuous(z3, failed, rep, timeout)
	}
	return rep, nil
}

// vacuous takes the proof of a property back when no input is shown to reach
// an assertion of it: nothing it asserts was proved of anything. A property
// with none, or whose every assertion the solver shows no input gets to, is
// unknown.
func (v *Verification) vacuous(z3 string, failed map[string]bool, rep Report, timeout time.Duration) (Report, error) {
	if v.assertions == 0 {
		return Report{Func: v.Func, Status: Unknown, Detail: "it makes no assertion, so there is nothing to prove of it"}, nil
	}
	for _, script := range v.reach {
		if script == "" {
			return rep, nil
		}
		verdict, _, _, err := solve(z3, dropJSONLemmas(script, failed), nil, v.bytesArgs, timeout)
		if err != nil {
			return Report{}, err
		}
		if verdict != "unsat" {
			return rep, nil
		}
	}
	return Report{Func: v.Func, Status: Unknown, Detail: "no input reaches an assertion of it, so there is nothing to prove of it"}, nil
}

// solve puts script to the solver and answers its verdict and the model's
// values of params. bytesArgs are the strings toBytes is taken of, as terms:
// those the script uses are asked of the same model with their bytes, and
// agree says whether each one's bytes are its own (see bytesAgree).
func solve(z3, script string, params []Param, bytesArgs []string, timeout time.Duration) (verdict string, model map[string]sexp, agree bool, err error) {
	return solveIn(context.Background(), z3, script, params, bytesArgs, timeout)
}

// solveIn is solve, stopped when ctx is done too: it is then `timeout`.
func solveIn(ctx context.Context, z3, script string, params []Param, bytesArgs []string, timeout time.Duration) (verdict string, model map[string]sexp, agree bool, err error) {
	var sb strings.Builder
	sb.WriteString(script)
	if len(params) > 0 {
		syms := make([]string, len(params))
		for i, p := range params {
			syms[i] = p.Sym
		}
		fmt.Fprintf(&sb, "(get-value (%s))\n", strings.Join(syms, " "))
	}
	asked := bytesAsked(script, bytesArgs)
	if len(asked) > 0 {
		fmt.Fprintf(&sb, "(get-value (%s))\n", strings.Join(asked, " "))
	}
	verdict, rest, err := askIn(ctx, z3, sb.String(), timeout)
	if err != nil || verdict == "timeout" || verdict == "" {
		return verdict, nil, false, err
	}
	agree = true
	if len(asked) > 0 {
		tops := readSexps(rest)
		agree = len(tops) > 0 && bytesAgree(tops[len(tops)-1], len(asked))
	}
	return verdict, parseModel(rest), agree, nil
}

// askIn puts a script to the solver and answers its verdict, `sat`, `unsat`,
// `unknown` or `timeout`, and what it wrote after it. It is stopped when ctx
// is done too: it is then `timeout`.
func askIn(parent context.Context, z3, script string, timeout time.Duration) (verdict, rest string, err error) {
	if strings.Contains(script, exactDecl+"\n") {
		// A loop with an invariant is said twice (see goWhile): from the
		// invariant alone, which the solver decides where it cannot run the
		// loop through, and as the run is, which is asked only where the
		// first is not unsat, so that a counterexample is a run.
		if v, r, e := askScript(parent, z3, assumeLast(script, not(exactSym)), timeout); e == nil && v == "unsat" {
			return v, r, nil
		}
		script = assumeLast(script, exactSym)
	}
	return askScript(parent, z3, script, timeout)
}

// assumeLast puts the assertion of term before the last check-sat of script.
func assumeLast(script, term string) string {
	i := strings.LastIndex(script, "(check-sat)\n")
	if i < 0 {
		return script
	}
	return script[:i] + "(assert " + term + ")\n" + script[i:]
}

// askScript is askIn of a script whose loops are said one way.
func askScript(parent context.Context, z3, script string, timeout time.Duration) (verdict, rest string, err error) {
	if !intImageWanted(script) {
		return askLemmas(parent, z3, script, timeout)
	}
	// The script and its integer image (intimage.go) are put to the solver
	// at once. The script's answer is taken; the image's only when it is
	// unsat, which is the script's too, and is then taken first. The image
	// is made while the script is asked, and is asked only in what is left
	// of the script's time.
	deadline := time.Now().Add(timeout)
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type answer struct {
		verdict, rest string
		err           error
		image         bool
	}
	answers := make(chan answer, 2)
	go func() {
		v, r, e := askLemmas(ctx, z3, script, timeout)
		answers <- answer{v, r, e, false}
	}()
	// The image is made by what prepareImage is now: a test that holds it
	// puts it back while this goroutine may still be making one.
	prepare := prepareImage
	go func() {
		image := prepare(script)
		left := time.Until(deadline)
		if image == "" || ctx.Err() != nil || left <= 0 {
			answers <- answer{image: true}
			return
		}
		v, r, e := askLemmas(ctx, z3, image, left)
		answers <- answer{v, r, e, true}
	}()
	// The answers are waited for until the deadline: past it, the script's
	// answer is taken as soon as there is one, and an image still being
	// made or asked is not waited for.
	var kept *answer
	expired := time.After(time.Until(deadline))
	late := false
	for pending := 2; pending > 0; {
		select {
		case a := <-answers:
			pending--
			if a.image {
				if a.err == nil && a.verdict == "unsat" {
					return "unsat", "", nil
				}
				continue
			}
			if a.err != nil || a.verdict == "sat" || a.verdict == "unsat" {
				return a.verdict, a.rest, a.err
			}
			kept = &a
		case <-expired:
			expired, late = nil, true
		case <-parent.Done():
			late = true
		}
		if late && kept != nil {
			return kept.verdict, kept.rest, kept.err
		}
	}
	return kept.verdict, kept.rest, kept.err
}

// prepareImage is the integer image of a script (intimage.go), folded
// (intfold.go) where it can be, or "" where there is none. A variable, so
// that a test can hold it up.
var prepareImage = func(script string) string {
	image := intImageOf(script)
	if image == "" {
		return ""
	}
	if folded := foldImage(image); folded != "" {
		return folded
	}
	return image
}

// askLemmas is askIn for a script and not its integer image.
func askLemmas(parent context.Context, z3, script string, timeout time.Duration) (verdict, rest string, err error) {
	if !strings.Contains(script, lemmaMark+"\n") {
		return askOnce(parent, z3, script, timeout)
	}
	// With lemmas, which are quantified, the solver proves what it could
	// not without them, but seldom finds a model: it answers unknown, as it
	// cannot tell that one satisfies them. The script is put to it with them
	// and without them at once, and the first that answers sat or unsat is
	// taken. Either answer holds: the lemmas are true of every list. With
	// them, a function whose definition only slows the solver down is left
	// undefined, said only by the lemmas and their instances, which are true
	// of it: unsat is then still a proof, but sat is no model, and only the
	// script without them is taken at its sat. That script leaves out their
	// instances too: true as they are, one about a list made of a length the
	// solver picks would have it work the list out to that length.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type answer struct {
		verdict, rest string
		err           error
		lemmas        bool
	}
	answers := make(chan answer, 2)
	with := stripMarked(script, definitionMark)
	opaque := with != script
	for _, s := range []string{with, stripMarked(script, lemmaMark, opaqueMark, instanceMark)} {
		go func() {
			v, r, e := askOnce(ctx, z3, s, timeout)
			answers <- answer{v, r, e, s == with}
		}()
	}
	var kept answer
	for range 2 {
		a := <-answers
		if a.err == nil && (a.verdict == "unsat" || a.verdict == "sat" && (!a.lemmas || !opaque)) {
			return a.verdict, a.rest, nil
		}
		if a.lemmas {
			kept = a
			if kept.verdict == "sat" {
				kept.verdict, kept.rest = "unknown", ""
			}
		}
	}
	return kept.verdict, kept.rest, kept.err
}

// lemmaMark ends a line of a script that states a lemma (see translator.lemmas),
// and boundMark one that bounds the length of a list (see lengthOf).
// instanceMark ends one that states an instance of a lemma (see
// translator.instances), which is kept when the lemmas are taken out: it has
// no quantifier. definitionMark ends the definition of a function that is
// left undefined with the lemmas, and opaqueMark its declaration then.
const (
	lemmaMark      = " ; lemma"
	boundMark      = " ; length"
	instanceMark   = " ; instance"
	definitionMark = " ; definition"
	opaqueMark     = " ; opaque"
	// loopMark ends an assumption that says what a search loop over a slice of
	// strings is, with a quantifier over its index: the solver answers unknown
	// on it when an element of the slice is in it, so the model of a function
	// is evaluated without it, at every index the input has instead (see
	// goModelOf.evalOne and goLoop.strs).
	loopMark = " ; loop"
)

// stripMarked is script without the lines that end with one of the marks.
func stripMarked(script string, marks ...string) string {
	lines := strings.SplitAfter(script, "\n")
	kept := lines[:0]
	for _, l := range lines {
		drop := false
		for _, m := range marks {
			drop = drop || strings.HasSuffix(l, m+"\n")
		}
		if !drop {
			kept = append(kept, l)
		}
	}
	return strings.Join(kept, "")
}

// askOnce is askIn for one solver.
func askOnce(parent context.Context, z3, script string, timeout time.Duration) (verdict, rest string, err error) {
	// z3 stops itself at -t, in milliseconds; the context is the backstop for a
	// solver that does not.
	ctx, cancel := context.WithTimeout(parent, timeout+2*time.Second)
	defer cancel()
	var out bytes.Buffer
	runErr := runSolver(ctx, z3, &out, script, fmt.Sprintf("-t:%d", timeout.Milliseconds()), "-in")
	text := out.String()
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	first = strings.TrimSpace(first)
	switch first {
	case "sat", "unsat", "unknown", "timeout":
		return first, rest, nil
	}
	if ctx.Err() != nil {
		return "timeout", "", nil
	}
	if strings.TrimSpace(text) == "" && runErr != nil {
		// Nothing was written, so the run error is the only word on why the
		// solver gave no answer: its exit, or why it could not be started.
		if exit := (*exec.ExitError)(nil); errors.As(runErr, &exit) {
			return "", "", fmt.Errorf("error: z3 ended without an answer: %v", runErr)
		}
		return "", "", fmt.Errorf("error: z3 could not run: %v", runErr)
	}
	if runErr != nil || strings.Contains(text, "error") {
		return "", "", fmt.Errorf("error: z3 could not read the script: %s", strings.TrimSpace(text))
	}
	return "unknown", "", nil
}

// busyRetries is how many times the solver is started while its file is busy.
const busyRetries = 10

// runSolver runs z3 with args on script, writing what it prints to out. A
// solver file that is busy (ETXTBSY) is started again after a short wait: it
// is busy while a command forked by a parallel test or goroutine still holds
// the descriptor the file was written through. exec has not started the
// solver then, so the retry is harmless.
func runSolver(ctx context.Context, z3 string, out *bytes.Buffer, script string, args ...string) error {
	for attempt := 1; ; attempt++ {
		out.Reset()
		cmd := exec.CommandContext(ctx, z3, args...)
		cmd.Stdin = strings.NewReader(script)
		cmd.Stdout, cmd.Stderr = out, out
		err := cmd.Run()
		if !errors.Is(err, syscall.ETXTBSY) || attempt >= busyRetries || ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(attempt) * 10 * time.Millisecond):
		}
	}
}

// finiteModel asks again for an input that breaks the obligation with every
// dict of finitely many keys, and answers its model, or nil when there is none
// or it is not read, and whether its bytes of strings agree (see bytesAgree).
func (v *Verification) finiteModel(z3 string, o Obligation, timeout time.Duration) (map[string]sexp, bool) {
	verdict, model, agree, err := solve(z3, o.head+finiteTemplate(v.Params, v.dictKeys)+finish("", o.goal), withTraces(v.Params, o.traces), v.bytesArgs, timeout)
	if err != nil || verdict != "sat" {
		return nil, false
	}
	for _, p := range v.Params {
		if _, ok := model[p.Sym]; !ok {
			return nil, false
		}
	}
	if isFinite, ok := finite(v.Params, model); !ok || !isFinite {
		return nil, false
	}
	return model, agree
}

// fixParams asserts that each parameter is the value the model gives it.
func fixParams(params []Param, model map[string]sexp) string {
	var fixed strings.Builder
	for _, p := range params {
		fmt.Fprintf(&fixed, "(assert (= %s %s))\n", p.Sym, render(valueOf(model, p)))
	}
	return fixed.String()
}

// withTraces is params and the symbol of each Go return in traces, all the
// values a counterexample is read from.
func withTraces(params []Param, traces []goTrace) []Param {
	asked := params[:len(params):len(params)]
	for _, tr := range traces {
		asked = append(asked, Param{Sym: tr.sym, Sort: "Bool"})
	}
	return asked
}

// traced lists the Go returns the model goes through.
func traced(traces []goTrace, model map[string]sexp) []string {
	var out []string
	for _, tr := range traces {
		if v, ok := model[tr.sym]; ok && v.isAtom() && v.atom == "true" && !contains(out, tr.text) {
			out = append(out, tr.text)
		}
	}
	return out
}

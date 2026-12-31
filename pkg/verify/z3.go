package verify

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"
)

// Status is what became of verifying one function.
type Status string

const (
	// Proved: no input breaks the contract.
	Proved Status = "proved"
	// Counterexample: the solver found an input that does.
	Counterexample Status = "counterexample"
	// Unknown: the solver gave no answer, or not in the steps it is given.
	Unknown Status = "unknown"
	// Undecided: z3 was stopped before it answered or made its steps (see
	// Interrupted), so nothing is known of the function. It is no failure of
	// the proof, as Unknown is, and no proof.
	Undecided Status = "undecided"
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
	// NotSmall says, of a counterexample, that z3 was stopped while it was
	// asked for smaller integers, so the input is as it was first found.
	NotSmall bool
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
	// OutOfSteps says that z3 made all the steps it was given on a question and
	// did not decide it: with more, what is not proved may be. Without it, more
	// steps change nothing.
	OutOfSteps bool
	// ClauseArgs says that a parameter is, or holds, a value of a type with
	// requires clauses, which the arguments of Args may not be able to make.
	ClauseArgs bool
	// ByInput says that a counterexample is of an input tried beside the solver
	// (see besideInputs): one a run does not break on says nothing of the rest
	// of the function (see Verification.WithoutInputs).
	ByInput bool
	// shrink makes the input of a counterexample small (see madeSmall).
	shrink func(*Report)
}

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

// versionTimeout is how long z3 may take to say its version.
const versionTimeout = time.Minute

// solverVersion is the version the z3 at path says it is, as in "4.13.3" of
// "Z3 version 4.13.3 - 64 bit", or "" when it says none. The error is why it
// could not be asked.
func solverVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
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

// madeSmall is rep with the integers of its counterexample made small (see
// shrink.go). It is asked for of the report that stands, and not of one a
// measure is tried by, which may be many.
func (r Report) madeSmall() Report {
	if r.shrink != nil && r.Status == Counterexample {
		r.shrink(&r)
	}
	r.shrink = nil
	return r
}

// Run puts every obligation of v to the solver at z3, each given limit at
// most. The function is proved when every
// obligation is unsatisfiable; a satisfiable one is a counterexample, and the
// model is read back as the parameters' values. A question z3 was interrupted
// at makes the report Undecided, unless what was asked beside it settles it.
func Run(v *Verification, z3 string, limit Limit) (Report, error) {
	rep, err := runWhole(v, z3, limit)
	return rep.madeSmall(), err
}

// runWhole is Run with a counterexample as z3 first found it.
func runWhole(v *Verification, z3 string, limit Limit) (Report, error) {
	var short atomic.Bool
	limit.short = &short
	rep, err := runOrdered(v, z3, limit.of(v))
	if err == nil && rep.Status == Proved {
		var x *Verification
		var detail string
		if x, detail, err = v.noInput(z3, limit.whole()); x != nil && err == nil {
			rep = Report{Func: v.Func, Status: Unknown, Detail: detail, NoInput: true}
			// What the body reads says nothing of whether there is an input,
			// so v rests only on what its requires do.
			v.Calls, v.Group, v.Types, v.Lemmas = x.Calls, x.Group, x.Types, x.Lemmas
			v.ReadsGo, v.GoFuncs, v.Unicode = x.ReadsGo, x.GoFuncs, x.Unicode
			v.Models = x.Models
		}
	}
	if c, ok := errors.AsType[*crashed](err); ok && rep.Status == Proved {
		// z3 crashes on the question each time, so that no input may meet the
		// requires would never be said.
		rep, err = Report{Func: v.Func, Status: Unknown, Detail: "whether any input meets what it requires is not known: " + c.detail()}, nil
	}
	if i, ok := errors.AsType[*Interrupted](err); ok {
		rep, err = Report{Func: v.Func, Status: Undecided, Detail: i.Detail()}, nil
	}
	rep.ReadsGo, rep.Lemmas, rep.Induction, rep.Measure = v.ReadsGo, v.Lemmas, v.Induction, v.Measure
	rep.ClauseArgs, rep.OutOfSteps = v.takesClauses(), short.Load()
	if rep.Status == Skipped && rep.OutOfSteps {
		rep.Detail += "; the solver made all its steps before it had tried every measure"
	}
	return rep, err
}

func run(v *Verification, z3 string, limit Limit) (out Report, err error) {
	rep := Report{Func: v.Func, Status: Proved}
	v.falls, v.byInput = 0, false
	defer func() { v.triedFirst = v.triedFirst || limit.early > 1 }()
	if len(v.Obligations) == 0 && !v.property {
		return rep, nil
	}
	failed, err := v.jsonFailed(z3, limit)
	if err != nil {
		return Report{}, err
	}
	// Where z3 was interrupted at an obligation, another may still be broken by
	// a real input, and a counterexample is one whatever the rest are. Without
	// one, nothing is known of the function.
	var stopped error
	stop := func(err error) bool {
		stopped = cmp.Or(stopped, interrupted(err))
		return interrupted(err) != nil
	}
	defer func() {
		if err == nil && stopped != nil && out.Status != Counterexample {
			out, err = Report{}, stopped
		}
	}()
	for _, o := range v.Obligations {
		limit := limit
		limit.brief = o.brief
		o.Script, o.head = dropJSONLemmas(o.Script, failed), dropJSONLemmas(o.head, failed)
		byteWise := readsBytes(o.Script)
		var (
			verdict string
			model   map[string]sexp
			agree   bool
			err     error
		)
		shown, indErr := v.byInduction(z3, o, limit)
		// An error leaves the question to be asked as ever: it is the solver's
		// on a case, and one of the question's own is met again below.
		switch {
		case shown:
			verdict = "unsat"
		case byteWise:
			// Go reads bytes of a string (see bytemodel.go).
			verdict, model, agree, err = v.byteVerdict(z3, o, limit)
		default:
			a, _ := v.besideInputs(z3, o, limit, func(ctx context.Context, limit Limit) solution {
				got, m, same, askErr := solveIn(ctx, z3, o.Script, withTraces(v.Params, o.traces), v.bytesArgs, limit)
				return solution{got, m, same, askErr}
			})
			verdict, model, agree, err = a.verdict, a.model, a.agree, a.err
			if err == nil && !a.settled() && v.takesCandidates(o) && (len(v.regexpSamples) == 0 || !limit.askedAgain()) {
				// A string a pattern matches is one the solver seldom
				// builds, or builds with bytes that are not its own, and so
				// is the text of a value in JSON: the inputs made from them
				// are tried. One that fails leaves the verdict as it was.
				cv, cm, ca, cerr := v.tryCandidatesOnce(context.Background(), z3, o, limit)
				if cerr == nil && cv == "sat" {
					verdict, model, agree = cv, cm, ca
					v.byInput = v.byInput || v.triesValues(o)
				}
				err = interrupted(cerr)
			}
		}
		if err == nil && verdict != "unsat" && verdict != "sat" {
			// The case interrupted might have shown what this did not decide.
			err = interrupted(indErr)
		}
		if limit.early > 1 && (err != nil || verdict != "unsat") {
			if v.undecided == nil {
				v.undecided = map[string]bool{}
			}
			v.undecided[o.key()] = true
		}
		if err != nil {
			if stop(err) || undecidedBy(&rep, v, o, err) {
				continue
			}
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
					detail = fmt.Sprintf("the solver did not show it ends in %d steps, so what rests on it is not proved", limit.steps(o.head))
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
					detail = fmt.Sprintf("the solver did not show it is kept in %d steps", limit.steps(o.head))
				}
				rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description, Detail: detail}
			}
			continue
		}
		switch verdict {
		case "unsat":
			if o.Kind == decreaseKind {
				v.falls++
			}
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
					again, agree, err = v.finiteModel(z3, o, limit)
				}
				if err != nil {
					if stop(err) || undecidedBy(&rep, v, o, err) {
						continue
					}
					return Report{}, err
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
						Found(formatModel(v.Params, model)))}, nil
			}
			if !agree {
				return Report{Func: v.Func, Status: Unknown, Violates: o.Description,
					Detail: fmt.Sprintf("the solver found %s, but its bytes of a string did not match the string, so this may not be a real counterexample",
						Found(formatModel(v.Params, model)))}, nil
			}
			// A limit of the model is not a panic of Go (see goModelLimit):
			// Go may make the slice, or slice it within its capacity. Another
			// obligation may still be broken by a real input.
			if goModelLimit[o.Kind] {
				if rep.Status == Proved {
					rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
						Detail: fmt.Sprintf("the solver found %s, which passes a limit of the model where Go may not panic, so this may not be a real counterexample",
							Found(formatModel(v.Params, model)))}
				}
				continue
			}
			// An integer that does not fall at a call of itself is no breach of
			// the contract: the function may still end, by another measure, and
			// return what it promises. Another obligation may be broken by a
			// real input, and the input is kept for a run to decide.
			if o.Kind == decreaseKind && v.Induction == "" {
				if rep.Status == Proved {
					args, raw, runes := modelArgs(v.Params, model)
					rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
						Detail: fmt.Sprintf("the proof is by induction on an integer that falls at each call, and on %s it does not; that alone breaks no contract",
							formatModel(v.Params, model)),
						Args: args, Raw: raw, Runes: runes}
				}
				continue
			}
			inGo := traced(o.traces, model)
			// Parameters that hold values of types with clauses take only
			// what a program can make.
			checked := v.takesClauses()
			if checked {
				answer, found, at, checkErr := v.checkInput(z3, o, model, limit)
				if checkErr != nil {
					if stop(checkErr) || undecidedBy(&rep, v, o, checkErr) {
						continue
					}
					return Report{}, checkErr
				}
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
								Found(formatModel(v.Params, model))),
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
			if v.selfCalls || v.treeInduction {
				reliesOn = append(reliesOn, v.Func)
			}
			if o.rests && v.Induction != "" {
				reliesOn = append(reliesOn, v.Func)
			}
			// broken is what a smaller input is looked for on.
			broken := o
			if len(reliesOn) > 0 && !checked {
				confirmed, opened, ok, confirmErr := v.confirmAsked(z3, o, model, limit, nil)
				if confirmErr != nil {
					if stop(confirmErr) || undecidedBy(&rep, v, o, confirmErr) {
						continue
					}
					return Report{}, confirmErr
				}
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
								Found(formatModel(v.Params, model)), strings.Join(reliesOn, ", ")),
							Args: args, Raw: raw, Runes: runes}
					}
					continue
				}
				// What a callee promises may lead Go down another path than
				// the one the run takes: the run's is the one named.
				inGo, broken = confirmed, opened
			}
			args, raw, runes := modelArgs(v.Params, model)
			out := Report{Func: v.Func, Status: Counterexample, Detail: formatModel(v.Params, model), Violates: o.Description, InGo: inGo,
				Args: args, Raw: raw, Runes: runes, ByInput: v.byInput}
			// That an integer does not fall at a call is broken on inputs a run
			// returns from too, so the input a run is to decide stays as it is.
			if o.Kind != decreaseKind {
				opened := len(reliesOn) > 0
				out.shrink = func(rep *Report) {
					small, returns, stopped := v.smallInput(z3, o, broken, model, inGo, limit, checked, opened)
					rep.Detail, rep.InGo, rep.NotSmall = formatModel(v.Params, small), returns, stopped
					rep.Args, rep.Raw, rep.Runes = modelArgs(v.Params, small)
				}
			}
			return out, nil
		default:
			if rep.Status == Proved {
				rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description,
					Detail: fmt.Sprintf("the solver did not decide it in %d steps", limit.steps(o.head))}
				if verdict != "limit" {
					rep.Detail = "the solver answered unknown"
				}
			}
		}
	}
	if rep.Status == Proved && v.property {
		return v.vacuous(z3, failed, rep, limit)
	}
	return rep, nil
}

// undecidedBy takes err, where it is that z3 crashed on o, as an unknown answer
// to o: rep is no proof, and the other obligations are still put to the solver.
// It reports whether err is that.
func undecidedBy(rep *Report, v *Verification, o Obligation, err error) bool {
	c, ok := errors.AsType[*crashed](err)
	if ok && rep.Status == Proved {
		*rep = Report{Func: v.Func, Status: Unknown, Violates: o.Description, Detail: c.detail()}
	}
	return ok
}

// vacuous takes the proof of a property back when no input is shown to reach
// an assertion of it: nothing it asserts was proved of anything. A property
// with none, or whose every assertion the solver shows no input gets to, is
// unknown.
func (v *Verification) vacuous(z3 string, failed map[string]bool, rep Report, limit Limit) (Report, error) {
	if v.assertions == 0 {
		return Report{Func: v.Func, Status: Unknown, Detail: "it makes no assertion, so there is nothing to prove of it"}, nil
	}
	var lost *crashed
	for _, script := range v.reach {
		if script == "" {
			return rep, nil
		}
		verdict, _, _, err := solve(z3, dropJSONLemmas(script, failed), nil, v.bytesArgs, limit)
		if c, ok := errors.AsType[*crashed](err); ok {
			// Another assertion may still be shown to be reached.
			lost = cmp.Or(lost, c)
			continue
		}
		if err != nil {
			return Report{}, err
		}
		if verdict != "unsat" {
			return rep, nil
		}
	}
	if lost != nil {
		return Report{Func: v.Func, Status: Unknown, Detail: "whether any input reaches an assertion of it is not known: " + lost.detail()}, nil
	}
	return Report{Func: v.Func, Status: Unknown, Detail: "no input reaches an assertion of it, so there is nothing to prove of it"}, nil
}

// solve puts script to the solver and answers its verdict and the model's
// values of params. bytesArgs are the strings toBytes is taken of, as terms:
// those the script uses are asked of the same model with their bytes, and
// agree says whether each one's bytes are its own (see bytesAgree).
func solve(z3, script string, params []Param, bytesArgs []string, limit Limit) (verdict string, model map[string]sexp, agree bool, err error) {
	return solveIn(context.Background(), z3, script, params, bytesArgs, limit)
}

// solveIn is solve, stopped when ctx is done too: the error is then ctx's.
func solveIn(ctx context.Context, z3, script string, params []Param, bytesArgs []string, limit Limit) (verdict string, model map[string]sexp, agree bool, err error) {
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
	verdict, rest, err := askIn(ctx, z3, sb.String(), limit)
	if err != nil || verdict == "limit" || verdict == "" {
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
// `unknown` or `limit` (it made the steps of limit and had no answer),
// and what it wrote after it. It is stopped when ctx is done too: the error is
// then ctx's. The answer is the same whatever the machine is doing: where
// several solvers are asked at once, which of them ends first does not change
// it. The error is an *Interrupted when the answer rests on a solver that was.
func askIn(parent context.Context, z3, script string, limit Limit) (verdict, rest string, err error) {
	if strings.Contains(script, exactDecl+"\n") {
		// A loop with an invariant is said twice (see goWhile): from the
		// invariant alone, which the solver decides where it cannot run the
		// loop through, and as the run is, which is asked only where the
		// first is not unsat, so that a counterexample is a run.
		v, r, e := askScript(parent, z3, assumeLast(script, not(exactSym)), limit)
		if e == nil && v == "unsat" {
			return v, r, nil
		}
		script = assumeLast(script, exactSym)
		if stopped := interrupted(e); stopped != nil {
			v, r, e = askScript(parent, z3, script, limit)
			if e == nil && v != "sat" && v != "unsat" {
				return "", "", stopped
			}
			return v, r, e
		}
	}
	return askScript(parent, z3, script, limit)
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
func askScript(parent context.Context, z3, script string, limit Limit) (verdict, rest string, err error) {
	if !intImageWanted(script) {
		return askLemmas(parent, z3, script, limit)
	}
	// The script and its integer image (intimage.go) are put to the solver
	// at once. The script's sat or unsat is taken; the image's only when it is
	// unsat, which is the script's too, and is then taken whatever became of
	// the script. The image
	// is made while the script is asked, and is given the script's time, and
	// its steps or a part of them (imageLimit).
	// Each solver has the time of limit from when it starts. Making the image
	// has none, so late bounds that once the script is not decided, and only
	// that: an image made waits for its turn and then has its own time.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var late <-chan time.Time
	made := make(chan struct{})
	type answer struct {
		verdict, rest string
		err           error
		image         bool
	}
	answers := make(chan answer, 2)
	limit, undecided := limit.apart()
	go func() {
		v, r, e := askLemmas(ctx, z3, script, limit)
		answers <- answer{v, r, e, false}
	}()
	// The image is made by what prepareImage is now: a test that holds it
	// puts it back while this goroutine may still be making one.
	prepare := prepareImage
	go func() {
		image := prepare(script)
		close(made)
		if image == "" || ctx.Err() != nil {
			answers <- answer{image: true}
			return
		}
		v, r, e := askLemmas(ctx, z3, image, imageLimit(script, limit))
		answers <- answer{v, r, e, true}
	}()
	// Where the script is not decided, its answer is taken only once the
	// image's is known not to be unsat: taken sooner, it would depend on how
	// long the image took.
	var kept answer
	var stopped error
	for left := 2; left > 0; {
		select {
		case <-made:
			made, late = nil, nil
		case <-parent.Done():
			// Given up by the caller: what is being made is not waited for.
			return "", "", parent.Err()
		case a := <-answers:
			left--
			if errors.Is(a.err, context.DeadlineExceeded) || errors.Is(a.err, context.Canceled) {
				// It ended with ctx, whose end is seen here or there first.
				if err := parent.Err(); err != nil {
					return "", "", err
				}
				undecided()
				return "", "", limit.stillRunning()
			}
			switch {
			case a.image && a.err == nil && a.verdict == "unsat":
				return "unsat", "", nil
			case a.image:
				stopped = interrupted(a.err)
			case a.err == nil && (a.verdict == "sat" || a.verdict == "unsat"):
				return a.verdict, a.rest, nil
			default:
				kept = a
				if made != nil {
					late = time.After(limit.time())
				}
				answerKept()
			}
		case <-late:
			// One made as the time ran out is not one still being made: it
			// waits for its turn, and has its own time then.
			select {
			case <-made:
				made, late = nil, nil
				continue
			default:
			}
			// An image still being made is not waited for any longer.
			if err := parent.Err(); err != nil {
				return "", "", err
			}
			undecided()
			return "", "", limit.stillRunning()
		}
	}
	undecided()
	return kept.verdict, kept.rest, cmp.Or(kept.err, stopped)
}

// answerKept is called once the answer of a script is kept until its image's is
// known. A variable, so that a test can tell when that is.
var answerKept = func() {}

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

// lemmasEarly is the part of the steps a script with lemmas has in a first try:
// a proof through them that a fifth does not settle mostly needs under a third,
// and it makes its steps many times faster than the script without them does.
const lemmasEarly = 3

// askLemmas is askIn for a script and not its integer image.
func askLemmas(parent context.Context, z3, script string, limit Limit) (verdict, rest string, err error) {
	if !strings.Contains(script, lemmaMark+"\n") {
		return askOnce(parent, z3, script, limit)
	}
	// With lemmas, which are quantified, the solver proves what it could
	// not without them, but seldom finds a model: it answers unknown, as it
	// cannot tell that one satisfies them. The script is put to it with them
	// and without them at once. Either answer holds: the lemmas are true of
	// every list. With them, a function whose definition only slows the
	// solver down is left undefined, said only by the lemmas and their
	// instances, which are true of it: unsat is then still a proof, but sat is
	// no model, and only the script without them is taken at its sat. That
	// script leaves out their instances too: true as they are, one about a
	// list made of a length the solver picks would have it work the list out
	// to that length.
	//
	// The first unsat is taken, and the sat of the script without the lemmas.
	// The sat of the one with them is taken only when the other did not
	// decide, so that the model is the same on each run.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type answer struct {
		verdict, rest string
		err           error
		lemmas        bool
	}
	answers := make(chan answer, 2)
	limit, undecided := limit.apart()
	with := stripMarked(script, definitionMark)
	opaque := with != script
	for _, s := range []string{with, stripMarked(script, lemmaMark, opaqueMark, instanceMark)} {
		limit := limit
		if s == with {
			limit = limit.earlyAtMost(lemmasEarly)
		}
		go func() {
			v, r, e := askOnce(ctx, z3, s, limit)
			answers <- answer{v, r, e, s == with}
		}()
	}
	var kept answer
	var stopped error
	for range 2 {
		a := <-answers
		if a.err == nil && (a.verdict == "unsat" || a.verdict == "sat" && !a.lemmas) {
			return a.verdict, a.rest, nil
		}
		stopped = cmp.Or(stopped, interrupted(a.err))
		if a.lemmas {
			kept = a
			if kept.verdict == "sat" && opaque {
				kept.verdict, kept.rest = "unknown", ""
			}
		}
	}
	undecided()
	if stopped != nil {
		return "", "", stopped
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
func askOnce(parent context.Context, z3, script string, limit Limit) (verdict, rest string, err error) {
	var out bytes.Buffer
	var runErr error
	var timedOut bool
	args := limit.args(script)
	question := asked(z3, script, args)
	if wrote, ok := limit.known.of(question); ok {
		out.WriteString(wrote)
	} else {
		timedOut, runErr = runBounded(parent, z3, &out, script+"\n(get-info :rlimit)\n", limit, args)
		if parent.Err() == nil && !timedOut && endedEarly(runErr) == nil && crashOf(runErr, out.String()) == nil {
			limit.known.keep(question, out.String())
		}
	}
	if err := parent.Err(); err != nil {
		return "", "", err
	}
	text, used := stepsMade(out.String())
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	first = strings.TrimSpace(first)
	if timedOut {
		return "", "", limit.stillRunning()
	}
	// What it wrote may be cut short.
	if err := endedEarly(runErr); err != nil {
		return "", "", err
	}
	if err := crashOf(runErr, out.String()); err != nil {
		return "", "", err
	}
	switch first {
	case "sat", "unsat":
		return first, rest, nil
	case "timeout":
		// It ended itself (see Limit.args).
		return "", "", limit.stillRunning()
	case "unknown":
		if used >= uint64(limit.steps(script)) {
			limit.ranOut()
			return "limit", rest, nil
		}
		return first, rest, nil
	}
	if strings.TrimSpace(text) == "" && runErr != nil {
		// Nothing was written, so the run error is the only word on why the
		// solver gave no answer: why it could not be started.
		return "", "", fmt.Errorf("error: z3 could not run: %v", runErr)
	}
	if runErr != nil || strings.Contains(text, "error") {
		return "", "", fmt.Errorf("error: z3 could not read the script: %s", strings.TrimSpace(text))
	}
	return "unknown", "", nil
}

// runBounded is runSolver behind solvers, with the time of limit counted from
// when z3 starts and not while it waits to. timedOut says that the time was
// over. A z3 that may have been ended for what the others took (see starved)
// is run again, once, with no other beside it, and what that run comes to is
// the answer. Nothing the first wrote is kept.
func runBounded(parent context.Context, z3 string, out *bytes.Buffer, script string, limit Limit, args []string) (timedOut bool, runErr error) {
	for alone := false; ; alone = true {
		leave, err := solvers.enter(parent, alone)
		if err != nil {
			return false, err
		}
		ctx, cancel := limit.within(parent)
		runErr = runSolver(ctx, z3, out, script, args...)
		timedOut = ctx.Err() != nil
		cancel()
		beside := leave()
		if alone || timedOut || !starved(runErr, out.String(), beside) {
			return timedOut, runErr
		}
	}
}

// starved reports whether a run of z3 may have ended for want of the memory
// other solvers took: a signal from outside ended it, or, with another running
// beside it, it was refused memory or ended on itself, as one that does not
// check for that does.
func starved(runErr error, out string, beside bool) bool {
	if _, ok := errors.AsType[*Interrupted](endedEarly(runErr)); ok {
		return true
	}
	return beside && (isCrash(endedEarly(runErr)) || isCrash(crashOf(runErr, out)))
}

// stepsMade is what z3 wrote without the line askOnce asks for last, which
// says how many steps it made, and that many: 0 when z3 did not say.
func stepsMade(out string) (text string, used uint64) {
	text = strings.TrimRight(out, "\n")
	i := strings.LastIndex(text, "\n") + 1
	n, ok := strings.CutPrefix(text[i:], "(:rlimit ")
	if !ok {
		return out, 0
	}
	used, err := strconv.ParseUint(strings.TrimSuffix(n, ")"), 10, 64)
	if err != nil {
		return out, 0
	}
	return text[:i], used
}

// unixLines makes each CRLF in out a line feed. z3 writes CRLF on Windows,
// where a line read with its CR would not be the answer it is: the count of
// steps would not be read, and a question that ran out of them not asked again.
func unixLines(out *bytes.Buffer) {
	if b := out.Bytes(); bytes.Contains(b, []byte("\r\n")) {
		text := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
		out.Reset()
		out.Write(text)
	}
}

// asciiNames is script with each character that a name of a program can have,
// and a symbol of z3 cannot, as its number: 税 is !u7a0e. . No other symbol has
// a !u in it. A script holds such characters nowhere but in names.
func asciiNames(script string) string {
	if !strings.ContainsFunc(script, func(r rune) bool { return r >= utf8.RuneSelf }) {
		return script
	}
	var b strings.Builder
	for _, r := range script {
		if r < utf8.RuneSelf {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "!u%x.", r)
		}
	}
	return b.String()
}

var numbered = regexp.MustCompile(`"[^"]*"|!u[0-9a-f]+\.`)

// programNames undoes asciiNames in what z3 wrote.
func programNames(out *bytes.Buffer) {
	if b := out.Bytes(); bytes.Contains(b, []byte("!u")) {
		text := numbered.ReplaceAllStringFunc(string(b), func(m string) string {
			if m[0] == '"' {
				return m // a string of the program
			}
			r, err := strconv.ParseInt(m[2:len(m)-1], 16, 32)
			if err != nil {
				return m
			}
			return string(rune(r))
		})
		out.Reset()
		out.WriteString(text)
	}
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
		cmd.Stdin = strings.NewReader(asciiNames(script))
		cmd.Stdout, cmd.Stderr = out, out
		err := cmd.Run()
		unixLines(out)
		programNames(out)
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
// The error is that z3 was interrupted.
func (v *Verification) finiteModel(z3 string, o Obligation, limit Limit) (model map[string]sexp, agree bool, err error) {
	verdict, model, agree, err := solve(z3, o.head+finiteTemplate(v.Params, v.dictKeys)+finish("", o.goal), withTraces(v.Params, o.traces), v.bytesArgs, limit)
	if stopped := interrupted(err); stopped != nil {
		return nil, false, stopped
	}
	if err != nil || verdict != "sat" {
		return nil, false, nil
	}
	for _, p := range v.Params {
		if _, ok := model[p.Sym]; !ok {
			return nil, false, nil
		}
	}
	if isFinite, ok := finite(v.Params, model); !ok || !isFinite {
		return nil, false, nil
	}
	return model, agree, nil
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

// Found is how a message says which input the solver found: the input, or,
// where there is nothing to name, as with a function with no parameters, that
// it found a violation.
func Found(input string) string {
	if input == "" {
		return "a violation"
	}
	return input
}

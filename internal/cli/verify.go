package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
)

func runVerifyCommand(args []string) {
	os.Exit(runVerify(&runEnv{}, args, outOut, errOut))
}

// parseTimeout reads -timeout: a Go duration (10m, 90s) or a bare number of
// seconds.
func parseTimeout(s string) (time.Duration, error) {
	number := s
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		number = strconv.FormatFloat(n, 'f', -1, 64) + "s"
	}
	dur, err := time.ParseDuration(number)
	if err != nil || dur <= 0 {
		return 0, fmt.Errorf("error: -timeout must be a positive duration such as 10m, got %q", s)
	}
	return dur, nil
}

// parseSteps reads -steps: a number of steps of z3, or of millions of them
// with an M (50M).
func parseSteps(s string) (uint32, error) {
	digits, millions := strings.CutSuffix(s, "M")
	n, err := strconv.ParseUint(digits, 10, 32)
	if millions && err == nil {
		n *= 1_000_000
	}
	if err != nil || n == 0 || n > math.MaxUint32 {
		return 0, fmt.Errorf("error: -steps must be a number of steps from 1 to %d, such as 50M, got %q", uint32(math.MaxUint32), s)
	}
	return uint32(n), nil
}

// limitFlag reads args[i] when it is -steps or -timeout, with its value after
// it or after a =, into limit. It answers how many arguments it read, 0 when
// it is another one.
func limitFlag(limit *verify.Limit, args []string, i int) (read int, err error) {
	flag, value, given := strings.Cut(args[i], "=")
	if flag != "-steps" && flag != "-timeout" {
		return 0, nil
	}
	read = 1
	if !given {
		if i+1 >= len(args) {
			return 0, fmt.Errorf("error: %s needs a value", flag)
		}
		value, read = args[i+1], 2
	}
	if flag == "-steps" {
		limit.Steps, err = parseSteps(value)
	} else {
		limit.Time, err = parseTimeout(value)
	}
	return read, err
}

// runVerify proves, for each pure function that has a contract, that no input
// breaks it, by handing its SMT-LIB form to z3. It answers the exit status: 0
// unless a function has a counterexample or the solver could not decide. With
// -strict, every pure function is verified, not only those with a contract: one
// with none is proved for its divisions and for the requires of what it calls.
// A skipped (not translated, so not proved) function with a contract is a
// failure too under -strict; one without a contract is only reported.
//
// A struct with requires clauses is verified too: every pure function that
// makes a value of it, with a contract or without, and then the type, which is
// proved when its clauses stop on no value and every one of those functions
// is proved (see reportType).
//
// A property, a propXxx function, is proved for every value of its parameters:
// that none fails an assertion or stops the run (see verify.TranslateProperty).
// The properties of foo_test.wsk are read with foo.wsk (see pairTests).
//
// The contract of an `effect fn` is checked only when it runs, so each is named
// as not proved, which changes no exit status.
//
// Nor does that of a function that calls Go that is not read, where trying it on
// generated inputs broke nothing (see outcome.goRun).
func runVerify(e *runEnv, args []string, stdout, stderr io.Writer) int {
	status, _ := runVerifyCounting(e, args, stdout, stderr)
	return status
}

// notProved counts the contracts a run named as not proved and did not refuse.
type notProved struct {
	// atRun are those checked only when they run: of effect fns, and of types
	// whose values are made where nothing is proved.
	atRun int
	// tried are those of functions that call Go that is not read, which no
	// generated input broke.
	tried int
}

// runVerifyCounting is runVerify, and also answers how many contracts it named
// as not proved.
func runVerifyCounting(e *runEnv, args []string, stdout, stderr io.Writer) (status int, left notProved) {
	var limit verify.Limit
	strict, try := false, true
	var seed *uint64
	var patterns []string
	for i := 0; i < len(args); i++ {
		if n, err := limitFlag(&limit, args, i); err != nil {
			report(stderr, err)
			return 1, left
		} else if n > 0 {
			i += n - 1
			continue
		}
		switch {
		case args[i] == "-strict":
			strict = true
		case args[i] == "-no-try":
			try = false
		case args[i] == "-seed" || strings.HasPrefix(args[i], "-seed="):
			text, given := strings.CutPrefix(args[i], "-seed=")
			if !given {
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "error: -seed needs a value")
					return 1, left
				}
				i++
				text = args[i]
			}
			n, err := strconv.ParseUint(text, 10, 64)
			if err != nil {
				fmt.Fprintf(stderr, "error: -seed must be a non-negative whole number, got %q\n", text)
				return 1, left
			}
			seed = &n
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for verify: %s\n", args[i])
			return 1, left
		default:
			patterns = append(patterns, args[i])
		}
	}

	z3, err := verify.FindSolver()
	if err != nil {
		report(stderr, err)
		return 1, left
	}
	// The Go functions a proof reads are compared with their model on inputs
	// drawn from a seed, as a prop_ function's are (see propSettings).
	settings := e.propSettings(seed)

	// With no files, verify reads ./... : subdirectories are not left out of a gate.
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	files, err := resolveLintPaths(patterns)
	if err != nil {
		report(stderr, err)
		return 1, left
	}
	if len(files) == 0 {
		fmt.Fprintln(stderr, "error: No .wsk files found")
		return 1, left
	}

	v := &verification{modules: &e.modules, z3: z3, strict: strict, try: try, limit: limit, settings: settings, stdout: stdout, stderr: stderr}
	units := v.withImports(pairTests(files))
	v.units = len(units)
	for _, u := range units {
		if err := v.unit(u); err != nil {
			return 1, left
		}
	}
	v.sameGo()
	if v.imports {
		if path := v.files.changed(); path != "" {
			v.fail(fmt.Errorf("error: %s changed while it was verified: run verify again", path))
		}
	}
	// Where a file could not be read, that there is nothing to verify is not
	// known, and saying it would be a second error for the one.
	if v.verified == 0 && !v.unread {
		if strict {
			fmt.Fprintln(stdout, "No functions to verify: a function needs to be pure")
		} else {
			fmt.Fprintln(stdout, "No functions to verify: a function needs to be pure and to have a contract")
		}
	}
	if v.refused {
		fmt.Fprintln(stderr, "error: -strict refuses the skipped functions, they were not proved")
	}
	if v.refusedProperties {
		fmt.Fprintln(stderr, "error: -strict refuses the skipped properties, they were not proved")
	}
	if v.unreachable {
		fmt.Fprintln(stderr, "error: -strict refuses the branches no input reaches")
	}
	return v.status, notProved{atRun: v.atRun, tried: v.tried}
}

// counterexampleLines are what verify says of a function with a
// counterexample, a line each: the input, where the function is declared, what
// it breaks, where in Go, and what a run that broke on it said. prove says the same of a theorem the
// counterexample refuses.
func counterexampleLines(fn *ast.FuncStmt, order []*ast.FuncStmt, o *outcome) []string {
	lines := []string{
		fmt.Sprintf("counterexample: %s (%s)", label(fn), o.rep.Detail),
		fmt.Sprintf("at: %s:%d", fn.Token.Pos.File, fn.Token.Pos.Line),
		"breaks: " + withRequirementID(fn, order, o.rep.Violates),
	}
	for _, at := range o.rep.InGo {
		lines = append(lines, "in Go: "+at)
	}
	if o.run != "" {
		lines = append(lines, "confirmed by a run: "+o.run)
	}
	if o.rep.NotSmall {
		lines = append(lines, "not made small: z3 was stopped; run it again for a smaller input")
	}
	return lines
}

// withRequirementID writes what a counterexample breaks with the requirement
// ID of the clause in front, when the clause has one: "PASSWORD-2 (ensures
// result)". The clause is fn's own ("ensures …", "requires …"), or a requires
// of a function of order that a call does not satisfy, as the solver writes it
// ("the call pos(x) satisfies requires x > 0 of pos") and as a run reports it
// ("contract violated: pos requires x > 0"). Anything else is answered as it
// is.
func withRequirementID(fn *ast.FuncStmt, order []*ast.FuncStmt, breaks string) string {
	named := func(id string) string {
		if id == "" {
			return breaks
		}
		return ast.RequirementIDText(id) + " (" + breaks + ")"
	}
	byName := func(name string) *ast.FuncStmt {
		for _, f := range order {
			if f.Name == name {
				return f
			}
		}
		return nil
	}
	for _, kind := range []string{"ensures", "requires"} {
		if clause, ok := strings.CutPrefix(breaks, kind+" "); ok {
			return named(clauseID(fn, kind, clause))
		}
	}
	call, ok := strings.CutPrefix(breaks, "the call ")
	for _, making := range []string{"the update ", "the value "} {
		if !ok {
			call, ok = strings.CutPrefix(breaks, making)
		}
	}
	if ok {
		if _, rest, ok := strings.Cut(call, " satisfies requires "); ok {
			// A function's name has no space, so the last " of " is the one
			// before it, whatever the clause says.
			if i := strings.LastIndex(rest, " of "); i >= 0 {
				return named(clauseID(byName(rest[i+len(" of "):]), "requires", rest[:i]))
			}
		}
		return breaks
	}
	if violated, ok := strings.CutPrefix(breaks, "contract violated: "); ok {
		name, rest, _ := strings.Cut(violated, " ")
		kind, clause, _ := strings.Cut(rest, " ")
		if kind == "ensures" || kind == "requires" {
			return named(clauseID(byName(name), kind, clause))
		}
	}
	return breaks
}

// clauseID answers the requirement ID of fn's clause of kind that reads as
// text, "" when it has none or no clause does. When two clauses of the kind
// read as text, as two matches do (both are written …), it is "" too: which
// of them was broken is not known, and naming the other's ID would be wrong.
func clauseID(fn *ast.FuncStmt, kind, text string) string {
	if fn == nil {
		return ""
	}
	clauses, id := fn.Ensures, fn.EnsuresID
	if kind == "requires" {
		clauses, id = fn.Requires, fn.RequiresID
	}
	found := -1
	for i, e := range clauses {
		if text != ast.ExprString(e) && text != ast.ExprStringSpelled(e) {
			continue
		}
		if found >= 0 {
			return ""
		}
		found = i
	}
	if found < 0 {
		return ""
	}
	return id(found)
}

// hasContract reports whether fn states a requires or an ensures clause.
func hasContract(fn *ast.FuncStmt) bool {
	return len(fn.Requires) > 0 || len(fn.Ensures) > 0
}

// outcome is what became of one function.
type outcome struct {
	rep     verify.Report
	skipped string // the reason, when the function is out of scope
	err     error
	// reads names the Go functions the proof expanded (verify.ReadsGo), and
	// models names the models of Go interfaces the proof rests on, its own
	// and, after shareModels, those of what it rests on: calls are the
	// functions whose contracts or bodies it took, group the others of its
	// mutually recursive group that it calls, and types the types whose
	// requires clauses it takes (see restOn).
	models []string
	calls  []string
	group  []string
	types  []verify.ClauseType
	// lemmas, induction and measure what it rests on of a Go function that
	// calls itself (verify.Report), whatever becomes of the report.
	reads              []string
	lemmas             []string
	induction, measure string
	// differs says, for each Go function read whose model differs from Go
	// compiled, an input it differs on (see goComparer).
	differs []string
	// run is what a run of the function in Go said on a counterexample,
	// which it broke on too (see confirmInGo).
	run string
	// trial is what trying the contract on generated inputs came to, for a
	// function that was not proved (see tryUnproved): the input of a
	// counterexample found so, the inputs that did not break it, or why it
	// was not tried.
	trial string
	// goRun says that the function calls Go that is not read and is only run,
	// or that is read and that a proof is often not found through
	// (checker.Mentions.GoRun), itself or in a function it calls, so that its
	// contract can only be tried: what a proof finds of it rests on what those
	// functions promise and not on what they do. held says that the trial was
	// made and broke nothing.
	goRun, held bool
	// newly is verify.Verification.Newly.
	newly bool
	// effect says that running the function may have side effects.
	effect bool
	// early is that trial, when it was made before the proof and broke nothing
	// (see tryBeforeProving).
	early *compiler.ContractTrials
	// ran is what a run of the counterexample came to, where it was run before
	// the others were (see confirmByRun).
	ran *outcome
	// found says that the counterexample was found by that trial.
	found bool
	// v is the translation of the function, when there is one, whose
	// branches are asked about.
	v *verify.Verification
	// typ is set when the outcome is of the clauses of a type and not of a
	// function.
	typ *verify.ClauseType
}

// restOn keeps of v what the proof rests on. It is said again after
// verify.Run, which leaves on v only what the requires read where no input
// meets them.
func (o *outcome) restOn(v *verify.Verification) {
	o.reads, o.models = v.ReadsGo, v.Models
	o.calls, o.group, o.types = v.Calls, v.Group, v.Types
	o.newly = v.Newly
}

// notProved says what o, which is not proved, is to a proof that rests on it:
// one z3 was interrupted at was not found wanting.
func (o *outcome) notProved() string {
	if o.err == nil && o.skipped == "" && o.rep.Status == verify.Undecided {
		return "undecided"
	}
	return "not proved"
}

// typeKey is where verifyAll keeps the outcome of the clauses of a type: a
// name no function has.
func typeKey(ct verify.ClauseType) string { return "type " + ct.Key }

// firstShare is the part of its steps z3 is given for a question before the
// function is run on inputs.
const firstShare = 5

// verifyAll verifies each function of a file. A proof takes the `ensures` of the
// functions it calls on trust, so it only stands if theirs do: a function whose
// callee was skipped, disproved, undecided, or is part of a cycle of such
// assumptions is not reported as proved, but as unknown, saying which. A proof
// that makes or reads a value of a type with requires clauses rests on the
// clauses of the type in the same way, so each such type is verified too and
// kept under typeKey. The error is one that stops the whole run.
//
// A proof that reads Go rests on the model of each Go function it reads, so
// each is compared with Go compiled (cmp): a proof on a model that differs
// is not taken.
//
// confirm runs the counterexample of a function, as confirmByRun does: where the
// input was tried beside the solver and a run does not break on it, the function
// is verified again without such inputs.
//
// tryFirst, when it is not nil, runs a function on inputs (see
// tryBeforeProving). One z3 does not decide in the first steps of limit is run
// before z3 is given all of them: a wrong contract is mostly broken by a run at
// once, where z3 makes all its steps and finds nothing.
func verifyAll(prog *ast.Program, info *checker.TypeInfo, order []*ast.FuncStmt, z3 string, limit verify.Limit, cmp *goComparer, confirm, tryFirst func(*ast.FuncStmt, *outcome)) (map[string]*outcome, error) {
	// A callee is looked up among every pure function, not only those with a
	// contract: one with none is verified too, for what it divides by and the
	// contracts it calls, before a caller may rely on it.
	byName := map[string]*ast.FuncStmt{}
	for _, stmt := range prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok && !fn.Effect {
			byName[fn.Name] = fn
		}
	}
	done := map[string]*outcome{}
	visiting := map[string]bool{}
	mentions := info.MentionsOf(prog)
	goRun := func(name string) bool { return len(mentions[name].GoRun) > 0 }
	var fatal error
	groups := mutualGroups(prog, info, byName)
	var resolve func(fn *ast.FuncStmt) *outcome
	var resolveType func(ct verify.ClauseType) *outcome
	// restsOn looks at the types a proof that went through rests on: it
	// answers why it is not taken, or why it is skipped.
	restsOn := func(self string, types []verify.ClauseType) (reason, skip string) {
		for _, ct := range types {
			key := typeKey(ct)
			switch {
			case key == self:
				continue
			case visiting[key]:
				return fmt.Sprintf("it and the clauses of %s each rest on the other", ct.Name), ""
			}
			c := resolveType(ct)
			switch {
			case (c.skipped != "" || c.newlyUnknown()) && c.err == nil:
				if skip == "" {
					skip = fmt.Sprintf("it makes or reads a value of %s, whose requires clauses are skipped", ct.Name)
				}
			// A type no value of which can be made has clauses that stop on
			// none, which is all that is rested on.
			case c.err != nil || c.rep.Status != verify.Proved && !c.rep.NoInput:
				return fmt.Sprintf("it relies on the clauses of %s, which are %s", ct.Name, c.notProved()), ""
			}
		}
		return "", skip
	}
	var settle func(o *outcome, name, self string, v *verify.Verification)
	// resolveGroup proves a group of mutually recursive functions together,
	// each resting on the contracts of the others. A member is proved only if
	// every member is, and so is everything each of them rests on outside the
	// group: a member that held up on its own is reported unknown, naming the
	// one that did not.
	resolveGroup := func(g *group) {
		outs := make([]*outcome, len(g.vs))
		for i, v := range g.vs {
			outs[i] = &outcome{v: v, goRun: goRun(v.Func), effect: mentions[v.Func].Effect}
			outs[i].restOn(v)
			done[v.Func] = outs[i]
			visiting[v.Func] = true
		}
		defer func() {
			for _, v := range g.vs {
				visiting[v.Func] = false
			}
		}()
		unproved := ""
		reps, err := verify.RunGroup(g.vs, z3, limit)
		if err != nil {
			fatal = err
			return
		}
		for i, v := range g.vs {
			rep := reps[i]
			outs[i].rep = rep
			outs[i].restOn(v)
			outs[i].lemmas, outs[i].induction, outs[i].measure = rep.Lemmas, rep.Induction, rep.Measure
			if err = cmp.apply(outs[i], v.GoFuncs); err != nil {
				fatal = err
				return
			}
			cmp.unicodeOf(outs[i], v.Unicode)
			if outs[i].rep.Status != verify.Proved && unproved == "" {
				unproved = v.Func
			}
		}
		// What each member that held up rests on outside the group, asked of
		// every member before any of them is decided.
		reasons, skips := make([]string, len(g.vs)), make([]string, len(g.vs))
		for i, v := range g.vs {
			if outs[i].rep.NoInput {
				// As alone: what shows it rests on contracts too.
				settle(outs[i], v.Func, "", v)
				continue
			}
			if outs[i].rep.Status != verify.Proved || unproved != "" {
				continue
			}
			for _, callee := range v.Calls {
				if reasons[i] != "" {
					break
				}
				if cf, ok := byName[callee]; ok {
					c := resolve(cf)
					switch {
					case (c.skipped != "" || c.newlyUnknown()) && c.err == nil && (!promises(cf) || c.goRun):
						if skips[i] == "" {
							skips[i] = skippedCallee(callee, c)
						}
					case c.err != nil || c.skipped != "" || c.rep.Status != verify.Proved:
						reasons[i] = fmt.Sprintf("it relies on the contract of %s, which is %s", callee, c.notProved())
					}
				}
			}
			if reasons[i] == "" {
				typeReason, typeSkip := restsOn("", v.Types)
				reasons[i] = typeReason
				if skips[i] == "" {
					skips[i] = typeSkip
				}
			}
		}
		// doubt is the first member that is not proved: on its own, or else
		// for what it rests on.
		doubt := unproved
		for i, v := range g.vs {
			if doubt == "" && reasons[i] != "" {
				doubt = v.Func
			}
		}
		doubtSkipped := ""
		if d := done[doubt]; doubt != "" && d.goRun && d.newlyUnknown() {
			doubtSkipped = skippedCallee(doubt, d)
		}
		for i, v := range g.vs {
			if outs[i].rep.Status != verify.Proved {
				continue
			}
			reason, skip := reasons[i], skips[i]
			// A member in doubt for what was newly read was skipped before,
			// and so were those that rest on it.
			if reason == "" && doubtSkipped != "" {
				skip = orElse(skip, doubtSkipped)
			} else if reason == "" && doubt != "" {
				reason = fmt.Sprintf("it relies on the contract of %s, which is %s", doubt, done[doubt].notProved())
			}
			// A member skipped for what it calls leaves the others resting on
			// it, as it would a caller outside the group.
			for j, w := range g.vs {
				if reason != "" || skips[i] != "" || skips[j] == "" {
					continue
				}
				if promises(byName[w.Func]) && !goRun(w.Func) {
					reason = fmt.Sprintf("it relies on the contract of %s, which is not proved", w.Func)
				} else if skip == "" {
					skip = fmt.Sprintf("it relies on %s, which is skipped", w.Func)
				}
			}
			switch {
			case reason != "":
				outs[i].rep = verify.Report{Func: v.Func, Status: verify.Unknown, Detail: reason}
			case skip != "":
				outs[i].skipped = skip
			}
		}
	}
	resolve = func(fn *ast.FuncStmt) *outcome {
		if o, ok := done[fn.Name]; ok {
			return o
		}
		if g, ok := groups[fn.Name]; ok {
			resolveGroup(g)
			return done[fn.Name]
		}
		visiting[fn.Name] = true
		defer func() { visiting[fn.Name] = false }()
		o := &outcome{goRun: goRun(fn.Name), effect: mentions[fn.Name].Effect}
		done[fn.Name] = o
		translate := verify.Translate
		if verify.IsProperty(fn) {
			translate = verify.TranslateProperty
		}
		v, err := translate(prog, info, fn)
		var unsupported *verify.Unsupported
		switch {
		case errors.As(err, &unsupported):
			o.skipped = unsupported.Reason
			return o
		case err != nil:
			o.err = err
			return o
		}
		o.reads, o.v = v.ReadsGo, v
		if verify.IsProperty(fn) {
			// A run of a property is not one of confirm's.
			v.WithoutInputs()
		}
		// real reports whether a counterexample is to stand.
		real := func(rep verify.Report) bool {
			if rep.Status != verify.Counterexample || !rep.ByInput {
				return true
			}
			o.ran = &outcome{rep: rep, reads: v.ReadsGo, v: v}
			confirm(fn, o.ran)
			if o.ran.rep.Status == verify.Unknown {
				o.ran = nil
				v.WithoutInputs()
				return false
			}
			return true
		}
		var rep verify.Report
		again := true
		if tryFirst != nil && len(fn.Ensures) > 0 {
			rep, err = verify.Run(v, z3, limit.Early(firstShare))
			if err == nil && !real(rep) {
				rep, err = verify.Run(v, z3, limit.Early(firstShare))
			}
			switch {
			case err != nil || rep.Status == verify.Proved || rep.Status == verify.Counterexample:
				again = false
			case rep.Status == verify.Undecided:
				// Whether another question had run out of these steps before
				// this one was interrupted is chance.
			case !rep.OutOfSteps:
				again = false
			case rep.Status == verify.Skipped:
				// Whether it has a measure is asked with all the steps first.
			default:
				tryFirst(fn, o)
				if o.found {
					o.restOn(v)
					return o
				}
			}
		}
		if again {
			rep, err = verify.Run(v, z3, limit)
			if err == nil && !real(rep) {
				rep, err = verify.Run(v, z3, limit)
			}
		}
		if err != nil {
			fatal = err
			return o
		}
		if rep.Status == verify.Skipped {
			// No measure was found for its calls of itself.
			o.skipped = rep.Detail
			return o
		}
		o.rep = rep
		o.restOn(v)
		o.lemmas, o.induction, o.measure = rep.Lemmas, rep.Induction, rep.Measure
		if err = cmp.apply(o, v.GoFuncs); err != nil {
			fatal = err
			return o
		}
		cmp.unicodeOf(o, v.Unicode)
		// That there is no input rests on contracts too, so it is taken back
		// as a proof is.
		if o.rep.Status != verify.Proved && !o.rep.NoInput {
			return o
		}
		settle(o, fn.Name, "", v)
		return o
	}
	// settle takes back a proof of o, the outcome of name, that rests on what
	// is not proved. self is the type whose clauses these are, if they are.
	settle = func(o *outcome, name, self string, v *verify.Verification) {
		// A callee in doubt makes the function unknown, whatever else it calls;
		// only when none is, a skipped callee that promises nothing makes it
		// skipped (see skippedCallee).
		skip := ""
		for _, callee := range v.Calls {
			cf, ok := byName[callee]
			var reason string
			switch {
			case !ok:
				continue
			case visiting[callee]:
				reason = fmt.Sprintf("it and %s each rest on the other's contract", callee)
			default:
				c := resolve(cf)
				switch {
				case (c.skipped != "" || c.newlyUnknown()) && c.err == nil && (!promises(cf) || c.goRun):
					if skip == "" {
						skip = skippedCallee(callee, c)
					}
					if promises(cf) {
						o.rep.NoInput = false // it may rest on what the callee promises
					}
				case c.err != nil || c.skipped != "" || c.rep.Status != verify.Proved:
					reason = fmt.Sprintf("it relies on the contract of %s, which is %s", callee, c.notProved())
				}
			}
			if reason != "" {
				o.rep = verify.Report{Func: name, Status: verify.Unknown, Detail: reason}
				return
			}
		}
		reason, typeSkip := restsOn(self, v.Types)
		if reason != "" {
			o.rep = verify.Report{Func: name, Status: verify.Unknown, Detail: reason}
			return
		}
		if skip == "" {
			skip = typeSkip
		}
		// That there is no input rests on nothing a skipped callee or type
		// that promises nothing says, so it stands.
		if !o.rep.NoInput {
			o.skipped = skip
		}
	}
	resolveType = func(ct verify.ClauseType) *outcome {
		key := typeKey(ct)
		if o, ok := done[key]; ok {
			return o
		}
		visiting[key] = true
		defer func() { visiting[key] = false }()
		o := &outcome{typ: &ct}
		done[key] = o
		v, err := verify.TranslateClauses(prog, info, ct)
		var unsupported *verify.Unsupported
		switch {
		case errors.As(err, &unsupported):
			o.skipped = unsupported.Reason
			return o
		case err != nil:
			o.err = err
			return o
		}
		v.WithoutInputs()
		rep, err := verify.Run(v, z3, limit)
		if err != nil {
			fatal = err
			return o
		}
		o.rep = rep
		o.restOn(v)
		if err = cmp.apply(o, v.GoFuncs); err != nil {
			fatal = err
			return o
		}
		cmp.unicodeOf(o, v.Unicode)
		// The clauses of a type are not run on a counterexample, as a
		// function is (see confirmByRun): one that may rest on a value no
		// run gives is not said to be one.
		if o.rep.Status == verify.Counterexample && v.Unsaid {
			o.rep = verify.Report{Func: ct.Name, Status: verify.Unknown,
				Detail: fmt.Sprintf("the solver found %s, which breaks %s, but it may rest on a text or an error of which nothing is said, and it was not run, so it is not reported as a counterexample",
					verify.Found(o.rep.Detail), o.rep.Violates)}
		}
		if o.rep.Status == verify.Proved || o.rep.NoInput {
			settle(o, ct.Name, key, v)
		}
		return o
	}
	for _, fn := range order {
		resolve(fn)
	}
	// Every type with clauses that is not generic is verified, used or not.
	for _, stmt := range prog.Stmts {
		if ks, ok := stmt.(*ast.StructStmt); ok && len(ks.Requires) > 0 {
			if prog.Imported[stmt] {
				continue // it is with its own file, and here where it is rested on
			}
			if ct, why := verify.ClauseTypeNamed(info, ks.Name); why == "" {
				resolveType(ct)
			} else if len(ks.TypeParams) == 0 {
				done["type "+ks.Name] = &outcome{typ: &ct, skipped: why}
			}
		}
	}
	shareModels(done)
	return done, fatal
}

// shareModels gives each outcome the models that the outcomes it rests on do:
// a proof that takes a callee's contract, or the clauses of a type, rests on
// what those were proved on.
func shareModels(done map[string]*outcome) {
	for changed := true; changed; {
		changed = false
		for _, name := range slices.Sorted(maps.Keys(done)) {
			o := done[name]
			on := slices.Concat(o.calls, o.group)
			for _, ct := range o.types {
				on = append(on, typeKey(ct))
			}
			for _, key := range on {
				c, ok := done[key]
				if !ok {
					continue
				}
				for _, m := range c.models {
					if !slices.Contains(o.models, m) {
						o.models = append(slices.Clone(o.models), m)
						changed = true
					}
				}
			}
		}
	}
}

// printModels says which models a proof rests on, each on a line.
func printModels(stdout io.Writer, models []string) {
	for _, m := range models {
		fmt.Fprintf(stdout, "  rests on model: %s; no implementation is checked against it\n", m)
	}
}

// group is a set of mutually recursive functions translated to be proved
// together.
type group struct{ vs []*verify.Verification }

// mutualGroups finds the strongly connected components of the call graph with
// more than one function, among those that translate on their own, and
// translates each as a group (verify.TranslateGroup). A component that cannot
// be translated as a group is left out, and its members fall back to being
// reported as resting on each other. The result is by function name.
func mutualGroups(prog *ast.Program, info *checker.TypeInfo, byName map[string]*ast.FuncStmt) map[string]*group {
	var names []string
	for _, stmt := range prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok && byName[fn.Name] == fn {
			names = append(names, fn.Name)
		}
	}
	edges := map[string][]string{}
	for _, name := range names {
		v, err := verify.Translate(prog, info, byName[name])
		if err != nil {
			continue
		}
		edges[name] = v.Calls
	}
	// Tarjan's algorithm.
	index := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var comps [][]string
	n := 0
	var connect func(string)
	connect = func(v string) {
		index[v], low[v] = n, n
		n++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range edges[v] {
			if _, ok := edges[w]; !ok {
				continue
			}
			if _, seen := index[w]; !seen {
				connect(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] == index[v] {
			var comp []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp = append(comp, w)
				if w == v {
					break
				}
			}
			comps = append(comps, comp)
		}
	}
	for _, name := range names {
		if _, ok := edges[name]; !ok {
			continue
		}
		if _, seen := index[name]; !seen {
			connect(name)
		}
	}
	out := map[string]*group{}
	for _, comp := range comps {
		if len(comp) < 2 {
			continue
		}
		in := map[string]bool{}
		for _, c := range comp {
			in[c] = true
		}
		var fns []*ast.FuncStmt // in source order
		for _, name := range names {
			if in[name] {
				fns = append(fns, byName[name])
			}
		}
		vs, err := verify.TranslateGroup(prog, info, fns)
		if err != nil {
			continue
		}
		g := &group{vs: vs}
		for _, v := range vs {
			out[v.Func] = g
		}
	}
	return out
}

// promises reports whether a callee's contract says anything of what it
// returns, which a caller's proof then assumes.
func promises(fn *ast.FuncStmt) bool { return len(fn.Ensures) > 0 }

// skippedCallee is why a function is skipped whose proof went through but
// calls a function that is skipped and promises nothing: what that callee does
// is outside what verify reads, as it would be written in the caller's own
// body, so the caller is skipped as well rather than left in doubt. A callee
// that promises something is relied on instead, and the caller is unknown,
// unless that callee calls Go that is only run: its contract cannot be proved,
// and neither can the caller's, which is tried as the callee's is.
func skippedCallee(callee string, o *outcome) string {
	if o.goRun {
		return fmt.Sprintf("it relies on %s, which is not proved: it calls Go that can only be tried", callee)
	}
	return fmt.Sprintf("it calls %s, which is skipped", callee)
}

package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

func runVerifyCommand(args []string) {
	os.Exit(runVerify(&runEnv{}, args, outOut, errOut))
}

// parseTimeout reads -timeout: a Go duration (10s, 500ms) or a bare number of
// seconds.
func parseTimeout(s string) (time.Duration, error) {
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		s = strconv.FormatFloat(n, 'f', -1, 64) + "s"
	}
	dur, err := time.ParseDuration(s)
	if err != nil || dur <= 0 {
		return 0, fmt.Errorf("error: -timeout must be a positive duration such as 10s, got %q", s)
	}
	return dur, nil
}

// runVerify proves, for each pure function that has a contract, that no input
// breaks it, by handing its SMT-LIB form to z3. It answers the exit status: 0
// unless a function has a counterexample or the solver could not decide. With
// -strict, every pure function is verified, not only those with a contract: one
// with none is proved for its divisions and for the requires of what it calls.
// A skipped (not translated, so not proved) function with a contract is a
// failure too under -strict; one without a contract is only reported.
func runVerify(e *runEnv, args []string, stdout, stderr io.Writer) int {
	timeout := verify.DefaultTimeout
	strict, try := false, true
	var seed *uint64
	var patterns []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-strict":
			strict = true
		case args[i] == "-no-try":
			try = false
		case args[i] == "-timeout":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "error: -timeout needs a value")
				return 1
			}
			i++
			t, err := parseTimeout(args[i])
			if err != nil {
				report(stderr, err)
				return 1
			}
			timeout = t
		case args[i] == "-seed" || strings.HasPrefix(args[i], "-seed="):
			text, given := strings.CutPrefix(args[i], "-seed=")
			if !given {
				if i+1 >= len(args) {
					fmt.Fprintln(stderr, "error: -seed needs a value")
					return 1
				}
				i++
				text = args[i]
			}
			n, err := strconv.ParseUint(text, 10, 64)
			if err != nil {
				fmt.Fprintf(stderr, "error: -seed must be a non-negative whole number, got %q\n", text)
				return 1
			}
			seed = &n
		case strings.HasPrefix(args[i], "-timeout="):
			t, err := parseTimeout(strings.TrimPrefix(args[i], "-timeout="))
			if err != nil {
				report(stderr, err)
				return 1
			}
			timeout = t
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for verify: %s\n", args[i])
			return 1
		default:
			patterns = append(patterns, args[i])
		}
	}

	z3, err := verify.FindSolver()
	if err != nil {
		report(stderr, err)
		return 1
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
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintln(stderr, "error: No .wsk files found")
		return 1
	}

	status := 0
	verified := 0
	refused := false
	for _, f := range files {
		source, err := os.ReadFile(f)
		if err != nil {
			cannotRead(stderr, f, err)
			return 1
		}
		prog, perrs := whisker.Parse(string(source), f)
		if len(perrs) > 0 {
			for _, e := range perrs {
				fmt.Fprintln(stderr, e)
			}
			status = 1
			continue
		}
		var opts []checker.Option
		if strict {
			opts = append(opts, checker.WithStrict())
		}
		// A program that imports Go has the packages read as a build reads
		// them, since what it calls cannot be checked without. When they
		// cannot be read the file fails, and says why.
		gp, release, gerr := compiler.New(nil).GoPackages(prog, f)
		if gerr != nil {
			report(stderr, gerr)
			status = 1
			continue
		}
		if gp != nil {
			opts = append(opts, checker.WithGoPackages(gp), checker.WithGoMemberErrors())
		}
		// The packages are kept until the proofs are done: the Go functions
		// they read are built where they were read, to be compared.
		info, terrs := checker.New(opts...).Check(prog)
		if len(terrs) > 0 {
			release()
			for _, e := range terrs {
				fmt.Fprintln(stderr, e)
			}
			status = 1
			continue
		}
		var order []*ast.FuncStmt
		for _, stmt := range prog.Stmts {
			fn, ok := stmt.(*ast.FuncStmt)
			if ok && !fn.Effect && (strict || hasContract(fn)) {
				order = append(order, fn)
			}
		}
		verified += len(order)
		cmp := &goComparer{gp: gp, z3: z3, settings: settings, timeout: timeout}
		outcomes, fatal := verifyAll(prog, info, order, z3, timeout, cmp)
		release()
		if fatal != nil {
			fmt.Fprintln(stderr, fatal)
			return 1
		}
		confirmInGo(f, source, order, outcomes)
		if try {
			runCandidates(f, source, order, outcomes)
			if err := tryUnproved(f, source, order, outcomes, settings); err != nil {
				report(stderr, err)
				return 1
			}
		}
		for _, fn := range order {
			o := outcomes[fn.Name]
			switch {
			case o.err != nil:
				fmt.Fprintln(stderr, o.err)
				status = 1
			case o.skipped != "":
				fmt.Fprintf(stdout, "skipped: %s (%s)\n", fn.Name, o.skipped)
				// A function with no contract has nothing that a skip would
				// leave unproved, so its skip is only reported.
				if strict && hasContract(fn) {
					status = 1
					refused = true
				}
			case o.rep.Status == verify.Proved:
				fmt.Fprintf(stdout, "proved: %s\n", fn.Name)
			case o.rep.Status == verify.Counterexample:
				for i, line := range counterexampleLines(fn, order, o) {
					if i > 0 {
						line = "  " + line
					}
					fmt.Fprintln(stdout, line)
				}
				status = 1
			default:
				fmt.Fprintf(stdout, "unknown: %s (%s)\n", fn.Name, o.rep.Detail)
				status = 1
			}
			// What a run on generated inputs found, or that none was made.
			if o.err == nil && o.trial != "" {
				fmt.Fprintf(stdout, "  %s\n", o.trial)
			}
			// What the proof rests on in Go is said whatever became of it.
			if o.skipped == "" && o.err == nil && len(o.reads) > 0 {
				fmt.Fprintf(stdout, "  reads Go: %s\n", strings.Join(o.reads, ", "))
			}
			// So is what it rests on of a Go function that calls itself.
			switch {
			case o.skipped != "" || o.err != nil || o.induction == "":
			case o.measure == "":
				fmt.Fprintf(stdout, "  a lemma of %s\n", o.induction)
			default:
				fmt.Fprintf(stdout, "  a lemma of %s, by induction on %s\n", o.induction, o.measure)
			}
			if o.skipped == "" && o.err == nil && len(o.lemmas) > 0 {
				fmt.Fprintf(stdout, "  uses lemmas: %s\n", strings.Join(o.lemmas, ", "))
			}
			for _, d := range o.differs {
				fmt.Fprintf(stdout, "  differs from Go: %s\n", d)
			}
		}
	}
	if verified == 0 {
		if strict {
			fmt.Fprintln(stdout, "No functions to verify: a function needs to be pure")
		} else {
			fmt.Fprintln(stdout, "No functions to verify: a function needs to be pure and to have a contract")
		}
	}
	if refused {
		fmt.Fprintln(stderr, "error: -strict refuses the skipped functions, they were not proved")
	}
	return status
}

// counterexampleLines are what verify says of a function with a
// counterexample, a line each: the input, what it breaks, where in Go, and
// what a run that broke on it said. prove says the same of a theorem the
// counterexample refuses.
func counterexampleLines(fn *ast.FuncStmt, order []*ast.FuncStmt, o *outcome) []string {
	lines := []string{
		fmt.Sprintf("counterexample: %s (%s)", fn.Name, o.rep.Detail),
		"breaks: " + withRequirementID(fn, order, o.rep.Violates),
	}
	for _, at := range o.rep.InGo {
		lines = append(lines, "in Go: "+at)
	}
	if o.run != "" {
		lines = append(lines, "confirmed by a run: "+o.run)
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
	if call, ok := strings.CutPrefix(breaks, "the call "); ok {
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
	// found says that the counterexample was found by that trial.
	found bool
}

// verifyAll verifies each function of a file. A proof takes the `ensures` of the
// functions it calls on trust, so it only stands if theirs do: a function whose
// callee was skipped, disproved, undecided, or is part of a cycle of such
// assumptions is not reported as proved, but as unknown, saying which. The error
// is one that stops the whole run.
//
// A proof that reads Go rests on the model of each Go function it reads, so
// each is compared with Go compiled (cmp): a proof on a model that differs
// is not taken.
func verifyAll(prog *ast.Program, info *checker.TypeInfo, order []*ast.FuncStmt, z3 string, timeout time.Duration, cmp *goComparer) (map[string]*outcome, error) {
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
	var fatal error
	groups := mutualGroups(prog, info, byName)
	var resolve func(fn *ast.FuncStmt) *outcome
	// resolveGroup proves a group of mutually recursive functions together,
	// each resting on the contracts of the others. It is proved only if every
	// member is, and what the members call outside the group is: a member that
	// held up on its own is reported unknown, naming the one that did not.
	resolveGroup := func(g *group) {
		outs := make([]*outcome, len(g.vs))
		for i, v := range g.vs {
			outs[i] = &outcome{reads: v.ReadsGo}
			done[v.Func] = outs[i]
			visiting[v.Func] = true
		}
		defer func() {
			for _, v := range g.vs {
				visiting[v.Func] = false
			}
		}()
		unproved := ""
		for i, v := range g.vs {
			rep, err := verify.Run(v, z3, timeout)
			if err != nil {
				fatal = err
				return
			}
			outs[i].rep = rep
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
		for i, v := range g.vs {
			if outs[i].rep.Status != verify.Proved {
				continue
			}
			reason := ""
			if unproved != "" {
				reason = fmt.Sprintf("it relies on the contract of %s, which is not proved", unproved)
			}
			skip := ""
			for _, callee := range v.Calls {
				if reason != "" {
					break
				}
				if cf, ok := byName[callee]; ok {
					c := resolve(cf)
					switch {
					case c.skipped != "" && c.err == nil && !promises(cf):
						if skip == "" {
							skip = skippedCallee(callee)
						}
					case c.err != nil || c.skipped != "" || c.rep.Status != verify.Proved:
						reason = fmt.Sprintf("it relies on the contract of %s, which is not proved", callee)
					}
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
		o := &outcome{}
		done[fn.Name] = o
		v, err := verify.Translate(prog, info, fn)
		var unsupported *verify.Unsupported
		switch {
		case errors.As(err, &unsupported):
			o.skipped = unsupported.Reason
			return o
		case err != nil:
			o.err = err
			return o
		}
		o.reads = v.ReadsGo
		rep, err := verify.Run(v, z3, timeout)
		if err != nil {
			fatal = err
			return o
		}
		o.rep = rep
		o.lemmas, o.induction, o.measure = rep.Lemmas, rep.Induction, rep.Measure
		if err = cmp.apply(o, v.GoFuncs); err != nil {
			fatal = err
			return o
		}
		cmp.unicodeOf(o, v.Unicode)
		if o.rep.Status != verify.Proved {
			return o
		}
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
				case c.skipped != "" && c.err == nil && !promises(cf):
					if skip == "" {
						skip = skippedCallee(callee)
					}
				case c.err != nil || c.skipped != "" || c.rep.Status != verify.Proved:
					reason = fmt.Sprintf("it relies on the contract of %s, which is not proved", callee)
				}
			}
			if reason != "" {
				o.rep = verify.Report{Func: fn.Name, Status: verify.Unknown, Detail: reason}
				return o
			}
		}
		o.skipped = skip
		return o
	}
	for _, fn := range order {
		resolve(fn)
	}
	return done, fatal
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
// that promises something is relied on instead, and the caller is unknown.
func skippedCallee(callee string) string {
	return fmt.Sprintf("it calls %s, which is skipped", callee)
}

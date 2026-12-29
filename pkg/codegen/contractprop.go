package codegen

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// contractProp is a function whose contract is tried on generated inputs
// without the test file writing a property for it.
type contractProp struct {
	fn        *ast.FuncStmt
	params    []string
	typeNames []string
	// skip is, for a function whose contract cannot be tried because a
	// parameter cannot be generated, what the run reports instead.
	skip string
}

// SetContractTargets names the functions of the source under test whose
// contracts `whisker test` should try on generated inputs. Of those, only a pure
// function with an ensures clause and parameters that can all be generated is
// tried, one whose parameters cannot all be generated is reported as skipped,
// and the rest are left alone, and that is not an error.
func (g *Generator) SetContractTargets(names []string) {
	g.contractTargets = make(map[string]bool, len(names))
	for _, n := range names {
		g.contractTargets[n] = true
	}
}

// addContractProp records fn when it is one of the targets and can be tried,
// and when what keeps it from being tried is a parameter that cannot be
// generated, so that the run says so.
func (g *Generator) addContractProp(fn *ast.FuncStmt) {
	if !g.contractTargets[fn.Name] || fn.Effect {
		return
	}
	if cp, why := g.trialOf(fn, false); why == "" {
		g.contractProps = append(g.contractProps, cp)
	} else if skip := g.cannotTry(fn); skip != "" {
		g.contractProps = append(g.contractProps, contractProp{fn: fn, skip: skip})
	}
}

// cannotTry says which type keeps fn's contract from being tried, when fn has
// one to try and a parameter of a type no value can be generated for.
func (g *Generator) cannotTry(fn *ast.FuncStmt) string {
	if len(fn.Ensures) == 0 {
		return ""
	}
	for _, p := range fn.Params {
		if p.TypeAnn == nil {
			continue
		}
		if _, culprit := g.genTypeName(p.TypeAnn, fn.TypeParams); culprit != "" {
			return "cannot generate a value of type " + cannotGenerate(p.TypeAnn, culprit)
		}
	}
	return ""
}

// trialOf is how fn's contract is tried on generated inputs, or why it cannot
// be: it needs an ensures to check, and parameters whose values can all be
// generated. With runs set, for a function that a run alone tells anything of,
// one with no ensures is tried for whether it stops, and one with no parameters
// is run once.
func (g *Generator) trialOf(fn *ast.FuncStmt, runs bool) (cp contractProp, whyNot string) {
	if len(fn.Ensures) == 0 && !runs {
		return contractProp{}, "it has no ensures, so a run has nothing to check"
	}
	if len(fn.Params) == 0 && !runs {
		return contractProp{}, "it takes no parameters, so there is nothing to generate"
	}
	cp = contractProp{fn: fn}
	for _, p := range fn.Params {
		tn, why := g.propTypeName(p, fn.TypeParams)
		if why != "" {
			return contractProp{}, "parameter " + p.Name + " " + why
		}
		cp.params = append(cp.params, p.Name)
		cp.typeNames = append(cp.typeNames, tn)
	}
	return cp, ""
}

// GenerateTrial produces the program that tries the contracts of targets, pure
// functions of prog, on generated inputs: each prints its trial as
// rttesting.TryContract does. Nothing else of the program runs but its
// top-level statements, which a caller keeps to plain bindings. notTried says,
// of each target that cannot be tried, why.
func (g *Generator) GenerateTrial(prog *ast.Program, targets []string) (code string, notTried map[string]string, err error) {
	want := map[string]bool{}
	for _, name := range targets {
		want[name] = true
	}
	g.CountSteps()
	if _, err = g.Generate(prog); err != nil {
		return "", nil, err
	}
	notTried = map[string]string{}
	mentions := g.Mentions(prog)
	var trials []string
	for _, stmt := range prog.Stmts {
		fn, ok := stmt.(*ast.FuncStmt)
		if !ok || !want[fn.Name] {
			continue
		}
		g.goStructs = len(mentions[fn.Name].GoRun) > 0
		cp, why := g.trialOf(fn, len(mentions[fn.Name].GoRun) > 0)
		if why != "" {
			notTried[fn.Name] = why
			continue
		}
		g.ensureImport("testing")
		trials = append(trials, g.trialCall(cp, "TryContract"))
	}
	if call := g.declareCall(); call != "" && len(trials) > 0 {
		g.topLevel = append(g.topLevel, call)
	}
	g.topLevel = append(g.topLevel, trials...)
	return g.emit(), notTried, nil
}

// emitContractCall writes the call that tries one function's contract, with
// the function reached through the boxed values the runner passes it.
func (g *Generator) emitContractCall(cp contractProp) string {
	if cp.skip != "" {
		return fmt.Sprintf("\trt_testing.SkipContract(%q, %q)\n", cp.fn.Name, cp.skip)
	}
	return "\t" + g.trialCall(cp, "ContractProp") + "\n"
}

// trialCall is the call of runner, a function of runtime/testing, that tries
// one function's contract.
func (g *Generator) trialCall(cp contractProp, runner string) string {
	fn := cp.fn
	var hints strings.Builder
	for _, h := range append(requiresHints(cp, g.takenByBinding), g.solvedHints(fn)...) {
		hints.WriteString(",\n\t" + h)
	}
	return fmt.Sprintf("rt_testing.%s(%q, %s, %s, func(args ...rt.Value) rt.Value {\n\t\treturn %s\n\t}%s)",
		runner, fn.Name, quoteStrings(cp.params), quoteStrings(cp.typeNames), g.boxedCall(fn), hints.String())
}

// boxedCall is the call of fn on the boxed values args[0], args[1], ...,
// giving a boxed value: a fully typed function's are unboxed for it, and what
// it gives is boxed.
func (g *Generator) boxedCall(fn *ast.FuncStmt) string {
	args := make([]string, len(fn.Params))
	for i := range args {
		args[i] = fmt.Sprintf("args[%d]", i)
	}
	if g.isFullyTypedFunc(fn) {
		ft := g.typeInfo.FuncTypes[fn.Name]
		for i := range args {
			args[i] = unboxToNative(args[i], ft.Params[i])
		}
		return g.boxNative(fmt.Sprintf("%s(%s)", goIdent(fn.Name), strings.Join(args, ", ")), ft.Return)
	}
	return fmt.Sprintf("%s(%s)", goIdent(fn.Name), strings.Join(args, ", "))
}

// quoteStrings writes xs as a Go []string.
func quoteStrings(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = fmt.Sprintf("%q", x)
	}
	return "[]string{" + strings.Join(q, ", ") + "}"
}

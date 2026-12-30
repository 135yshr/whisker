package compiler

import (
	gotypes "go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// GoFunctions lists the exported functions of the Go package importPath, as
// a program at srcPath that imports it reaches it: the name of the package,
// and each function with what suggest needs to call it. A function that may
// have side effects, judged as the checker judges a call of it (see
// types.GoPurity and types.GoEffects), or that takes a value that cannot be
// made, has LeftOut set, and is never run.
func (c *Compiler) GoFunctions(srcPath, importPath string) (string, []suggest.Func, error) {
	prog := &ast.Program{Stmts: []ast.Stmt{&ast.FetchStmt{Path: importPath, Go: true}}}
	env, release, err := c.readGoPackages(prog, srcPath)
	defer release()
	if err != nil {
		return "", nil, err
	}
	g, ok := env.pkgs.(*goPackages)
	if !ok {
		return "", nil, errNoGoPackages
	}
	pkg, err := g.types(importPath)
	if err != nil {
		return "", nil, err
	}
	var funcs []suggest.Func
	scope := pkg.Scope()
	// Scope.Names is sorted.
	for _, name := range scope.Names() {
		fn, ok := scope.Lookup(name).(*gotypes.Func)
		if !ok || !fn.Exported() {
			continue
		}
		f := describeGoFunc(fn)
		if f.LeftOut == "" {
			if pure, _ := g.Pure(importPath, name); !pure {
				if free, _ := g.NoEffect(importPath, name); !free {
					f.LeftOut = suggest.MayHaveEffects
				}
			}
		}
		funcs = append(funcs, f)
	}
	return pkg.Name(), funcs, nil
}

var errNoGoPackages = goPackagesError("error: the Go package could not be read")

type goPackagesError string

func (e goPackagesError) Error() string { return string(e) }

// describeGoFunc is what suggest needs to know of fn to call it.
func describeGoFunc(fn *gotypes.Func) suggest.Func {
	sig := fn.Type().(*gotypes.Signature)
	f := suggest.Func{Name: fn.Name()}
	if sig.TypeParams().Len() > 0 {
		f.LeftOut = suggest.Generic
		return f
	}
	params := sig.Params()
	for i := range params.Len() {
		pt := params.At(i).Type()
		if i == 0 && isContext(pt) {
			continue
		}
		// What is left of a variadic function's parameters is passed, and no
		// value for the one that repeats.
		if sig.Variadic() && i == params.Len()-1 {
			continue
		}
		p, ok := describeGoValue(pt)
		if !ok {
			f.LeftOut = suggest.CannotMake
			return f
		}
		f.Params = append(f.Params, p)
	}
	if len(f.Params) == 0 {
		f.LeftOut = suggest.TakesNothing
		return f
	}
	results := sig.Results()
	n := results.Len()
	if n > 0 && implementsError(results.At(n-1).Type()) {
		f.Fails = true
		n--
	}
	if n == 1 {
		if r, ok := describeGoValue(results.At(0).Type()); ok && !r.Named {
			f.Result = &r
		}
	}
	return f
}

// describeGoValue is the Whisker value a Go value of type t is made from, and
// false for a type none is made from here: a pointer, a struct, an interface,
// a function, a map, a channel.
func describeGoValue(t gotypes.Type) (suggest.Type, bool) {
	var out suggest.Type
	if n, ok := gotypes.Unalias(t).(*gotypes.Named); ok {
		obj := n.Obj()
		if obj.Pkg() == nil || !obj.Exported() || n.TypeArgs().Len() > 0 {
			return out, false
		}
		if _, basic := n.Underlying().(*gotypes.Basic); !basic {
			return out, false
		}
		if _, override := reprOverrides[obj.Pkg().Path()+"."+obj.Name()]; override {
			return out, false
		}
		out.Named = true
		t = n.Underlying()
	}
	switch t := gotypes.Unalias(t).(type) {
	case *gotypes.Basic:
		switch {
		case t.Name() == "rune":
			out.Kind = suggest.Rune
		case t.Info()&gotypes.IsString != 0:
			out.Kind = suggest.String
		case t.Info()&gotypes.IsBoolean != 0:
			out.Kind = suggest.Bool
		case t.Info()&gotypes.IsFloat != 0:
			out.Kind = suggest.Float
		case t.Kind() == gotypes.Uint || t.Kind() == gotypes.Uint64:
			out.Kind = suggest.UInt
		case t.Info()&gotypes.IsInteger != 0 && t.Kind() != gotypes.Uintptr:
			out.Kind = suggest.Int
			out.Bits, out.Unsigned = intWidth(t.Kind()), t.Info()&gotypes.IsUnsigned != 0
		default:
			return out, false
		}
		return out, true
	case *gotypes.Slice:
		b, ok := gotypes.Unalias(t.Elem()).(*gotypes.Basic)
		if !ok || out.Named {
			return out, false
		}
		switch {
		case b.Kind() == gotypes.Byte && b.Name() != "rune":
			out.Kind = suggest.String
		case b.Name() == "string":
			out.Kind, out.Elem = suggest.List, suggest.String
		case b.Name() == "rune":
			out.Kind, out.Elem = suggest.List, suggest.Rune
		case b.Name() == "int":
			out.Kind, out.Elem = suggest.List, suggest.Int
		default:
			return out, false
		}
		return out, true
	}
	return out, false
}

// intWidth is how many bits a signed or unsigned Go integer type narrower than
// an Int has, and 0 for one that is as wide.
func intWidth(k gotypes.BasicKind) int {
	switch k {
	case gotypes.Int8, gotypes.Uint8:
		return 8
	case gotypes.Int16, gotypes.Uint16:
		return 16
	case gotypes.Int32, gotypes.Uint32:
		return 32
	}
	return 0
}

// TrySuggestions tries the contracts of the functions of source, a program
// made by suggest to be written at srcPath, count inputs each from seed,
// counting every input that breaks one (see rttesting.EnvTrialCount). Each
// group holds the functions that call one Go function: when the run of one is
// stopped by the limit on time, the rest of its group are not run. No solver
// is asked, so that a run does not depend on one.
func (c *Compiler) TrySuggestions(srcPath string, source []byte, groups [][]string, seed uint64, count int) (*ContractTrials, error) {
	name := filepath.Base(srcPath)
	prog, err := c.program(fileAt(srcPath, source))
	if err != nil {
		return nil, err
	}
	prog.Stmts = declarationsOf(prog)
	var fns []string
	for _, g := range groups {
		fns = append(fns, g...)
	}
	site, err := newBuildSite("whisker-suggest-*", srcPath)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(site.dir)
	out := &ContractTrials{Trials: map[string]rttesting.ContractTrial{}, Interrupted: map[string]*verify.Interrupted{}}
	var mentions map[string]checker.Mentions
	goCode, err := c.compileProgWith(prog, name, site, func(g *codegen.Generator, p *ast.Program) (string, error) {
		code, notTried, genErr := g.GenerateTrial(p, fns)
		out.NotTried = notTried
		mentions = g.Mentions(p)
		return code, genErr
	})
	if err != nil {
		return nil, err
	}
	bin, err := c.buildDeclarations(site, goCode, "trial")
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		c.runGroup(bin, group, func(fn string) trialRun {
			run := c.trialRun(site, mentions[fn], seed, count)
			// The inputs are to hold the characters code that reads text
			// treats apart, for Go that is modeled too.
			if run.values == "" {
				run.values = suggestValues(mentions[fn])
			}
			run.count, run.counting = count, true
			return run
		}, out)
	}
	return out, nil
}

// runGroup runs the trials of group as runTrials does, and leaves the rest of
// it once one is stopped.
func (c *Compiler) runGroup(bin string, group []string, given func(fn string) trialRun, out *ContractTrials) {
	group = slices.DeleteFunc(slices.Clone(group), func(fn string) bool { return out.NotTried[fn] != "" })
	for i, fn := range group {
		runTrials(bin, []string{fn}, given, out)
		if stopped := out.Interrupted[fn]; stopped != nil {
			for _, rest := range group[i+1:] {
				out.Interrupted[rest] = stopped
			}
			return
		}
	}
}

// suggestValues is the text of the values of a trial of a function that names
// what m says and calls no Go that is only run.
func suggestValues(m checker.Mentions) string {
	strs := slices.DeleteFunc(slices.Clone(m.Strings), func(s string) bool { return len(s) > maxTrialString || strings.ContainsRune(s, 0) })
	return trialValuesText(rttesting.TrialValues{Strings: strs, Runes: m.Runes, Ints: m.Ints})
}

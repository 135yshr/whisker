package compiler

import (
	"cmp"
	"encoding/json"
	goast "go/ast"
	"go/parser"
	gotoken "go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// GoFunctions reads the Go package importPath, as a program at srcPath that
// imports it reaches it, for suggest: each exported function and method with
// what is needed to call it, the function that makes a value of each type, and
// the text its source names. A function that may have side effects, judged as
// the checker judges a call of it (see types.GoPurity and types.GoEffects), or
// that takes a value that cannot be made, has LeftOut set, and is never run.
func (c *Compiler) GoFunctions(srcPath, importPath string) (suggest.Package, error) {
	prog := &ast.Program{Stmts: []ast.Stmt{&ast.FetchStmt{Path: importPath, Go: true}}}
	env, release, err := c.readGoPackages(prog, srcPath)
	defer release()
	if err != nil {
		return suggest.Package{Path: importPath}, err
	}
	out, _, err := goFunctionsOf(env, importPath, false)
	return out, err
}

// goFunctionsOf is GoFunctions of a package that was read, with the package
// itself. With all, a function that takes nothing to generate is not left out:
// it can be called once all the same, and nor is one whose effects stay in the
// memory of the program (see goeffect.Analyzer.Reach).
func goFunctionsOf(env goEnv, importPath string, all bool) (read suggest.Package, types *gotypes.Package, err error) {
	out := suggest.Package{Path: importPath, Makers: map[string]suggest.Func{}}
	g, ok := env.pkgs.(*goPackages)
	if !ok {
		return out, nil, errNoGoPackages
	}
	pkg, err := g.types(importPath)
	if err != nil {
		return out, nil, err
	}
	out.Name = pkg.Name()
	effects := func(f *suggest.Func) {
		if f.LeftOut != "" {
			return
		}
		// A member is written camelCase, so no program calls this one.
		if strings.Contains(f.Name, "_") {
			f.LeftOut = suggest.Unwritable
			return
		}
		if all {
			// compare runs what stays in the memory of a program it throws
			// away; suggest does not.
			if within, _, _ := g.reach(importPath, f.Key()); !within {
				f.LeftOut = suggest.MayHaveEffects
			}
			return
		}
		if pure, _ := g.Pure(importPath, f.Key()); !pure {
			if free, _ := g.NoEffect(importPath, f.Key()); !free {
				f.LeftOut = suggest.MayHaveEffects
			}
		}
	}

	scope := pkg.Scope()
	var funcs []*gotypes.Func
	var named []*gotypes.TypeName
	// Scope.Names is sorted.
	for _, name := range scope.Names() {
		switch obj := scope.Lookup(name).(type) {
		case *gotypes.Func:
			if obj.Exported() {
				funcs = append(funcs, obj)
			}
		case *gotypes.TypeName:
			if n, ok := gotypes.Unalias(obj.Type()).(*gotypes.Named); ok && obj.Exported() && !obj.IsAlias() &&
				n.TypeParams().Len() == 0 && !gotypes.IsInterface(n) {
				named = append(named, obj)
			}
		}
	}

	// The types that some function takes a pointer to that no value of the type
	// can be given as.
	pointed := map[*gotypes.TypeName]bool{}
	note := func(fn *gotypes.Func, recv string) {
		f := suggest.Func{Name: fn.Name(), Recv: recv}
		if !takesWhatIsMade(pkg, fn) {
			return
		}
		effects(&f)
		if f.LeftOut != "" {
			return // never called, so it asks for nothing
		}
		for v := range fn.Signature().Params().Variables() {
			if tn := typeOf(v.Type()); tn != nil && isPointerType(v.Type()) && heldByValue(tn) {
				pointed[tn] = true
			}
		}
	}
	for _, fn := range funcs {
		note(fn, "")
	}
	for _, tn := range named {
		for m := range gotypes.NewMethodSet(gotypes.NewPointer(tn.Type())).Methods() {
			if fn, ok := m.Obj().(*gotypes.Func); ok && fn.Exported() {
				note(fn, tn.Name())
			}
		}
	}
	makers := map[string]*gotypes.Func{}
	for _, tn := range named {
		if maker, f := makerOf(tn, funcs, effects, pointed[tn] || !all && readAsItsValue(tn)); maker != nil {
			makers[tn.Name()] = maker
			out.Makers[tn.Name()] = f
		}
	}
	for _, fn := range funcs {
		f := describeGoFunc(pkg, fn, makers)
		if f.LeftOut == "" && !all && !takesSomething(f, out.Makers) {
			f.LeftOut = suggest.TakesNothing
		}
		if all && f.LeftOut == suggest.TakesNothing {
			f.LeftOut = ""
		}
		effects(&f)
		out.Funcs = append(out.Funcs, f)
	}
	for _, tn := range named {
		set := gotypes.NewMethodSet(gotypes.NewPointer(tn.Type()))
		for i := range set.Len() {
			fn, ok := set.At(i).Obj().(*gotypes.Func)
			if !ok || !fn.Exported() {
				continue
			}
			f := describeGoFunc(pkg, fn, makers)
			f.Recv = tn.Name()
			// A claim reaches the method through the bridge, which reads such a
			// value as the number or list it is: the method of a pointer is then
			// not there to call. compare calls it in Go, which has the value.
			maker, made := makers[f.Recv]
			lost := made && !all && readAsItsValue(tn) && !givesPointer(maker) &&
				gotypes.NewMethodSet(tn.Type()).Lookup(fn.Pkg(), fn.Name()) == nil
			if (!made || lost) && f.LeftOut == "" {
				f.LeftOut = suggest.NoMaker
			}
			if f.LeftOut == "" && !all && !takesSomething(f, out.Makers) {
				f.LeftOut = suggest.TakesNothing
			}
			effects(&f)
			out.Funcs = append(out.Funcs, f)
		}
	}
	slices.SortStableFunc(out.Funcs, func(a, b suggest.Func) int { return strings.Compare(a.Key(), b.Key()) })
	out.Literals = goLiterals(g, importPath)
	return out, pkg, nil
}

// makerOf is the function of funcs a value of the type tn is made by, and
// nil when there is none: one that gives the type or a pointer to it, alone or
// with an error, from values that can be made and with no side effects. One
// that panics rather than fails, as a Must function does, is not taken. Where
// pointer is set, one that gives a pointer goes before the others: what it
// gives can be given where the type is taken too.
func makerOf(tn *gotypes.TypeName, funcs []*gotypes.Func, effects func(*suggest.Func), pointer bool) (maker *gotypes.Func, made suggest.Func) {
	better := func(a, b suggest.Func) int {
		return cmp.Or(cmp.Compare(min(len(b.Params), 1), min(len(a.Params), 1)), cmp.Compare(makerRank(a.Name, tn.Name()), makerRank(b.Name, tn.Name())),
			cmp.Compare(len(a.Params), len(b.Params)), strings.Compare(a.Name, b.Name))
	}
	for _, fn := range funcs {
		results := fn.Type().(*gotypes.Signature).Results()
		n := results.Len()
		if n == 2 && implementsError(results.At(1).Type()) {
			n--
		}
		if n != 1 || strings.HasPrefix(fn.Name(), "Must") || typeOf(results.At(0).Type()) != tn {
			continue
		}
		// A maker takes no value of a type of the package: it is where one
		// comes from.
		f := describeGoFunc(tn.Pkg(), fn, nil)
		// One that takes nothing makes a value too, for methods that take
		// something.
		if f.LeftOut == suggest.TakesNothing {
			f.LeftOut = ""
		}
		effects(&f)
		if f.LeftOut != "" {
			continue
		}
		if maker != nil && pointer && givesPointer(fn) != givesPointer(maker) {
			if givesPointer(fn) {
				maker, made = fn, f
			}
			continue
		}
		if maker == nil || better(f, made) < 0 {
			maker, made = fn, f
		}
	}
	return maker, made
}

// takesWhatIsMade reports whether fn may be called with values that are made
// here, or that a function of pkg may make: it is not generic, and takes no
// other.
func takesWhatIsMade(pkg *gotypes.Package, fn *gotypes.Func) bool {
	sig := fn.Signature()
	if sig.TypeParams().Len() > 0 {
		return false
	}
	params := sig.Params()
	for i := range params.Len() {
		t := params.At(i).Type()
		if i == 0 && isContext(t) || sig.Variadic() && i == params.Len()-1 {
			continue
		}
		if _, ok := describeGoValue(t); ok {
			continue
		}
		if tn := typeOf(t); tn == nil || tn.Pkg() != pkg || !tn.Exported() {
			return false
		}
	}
	return true
}

func isPointerType(t gotypes.Type) bool {
	_, ok := gotypes.Unalias(t).(*gotypes.Pointer)
	return ok
}

// givesPointer reports whether the first result of fn is a pointer.
func givesPointer(fn *gotypes.Func) bool { return isPointerType(fn.Signature().Results().At(0).Type()) }

// heldByValue reports whether a value of the type tn is held as it is (see
// heldWhole in runtime/rt): a struct with methods and no exported field. The
// bridge gives no pointer to one for it.
func heldByValue(tn *gotypes.TypeName) bool {
	st, ok := tn.Type().Underlying().(*gotypes.Struct)
	if !ok || !slices.ContainsFunc(slices.Collect(gotypes.NewMethodSet(gotypes.NewPointer(tn.Type())).Methods()), func(m *gotypes.Selection) bool { return m.Obj().Exported() }) {
		return false
	}
	for f := range st.Fields() {
		if f.Exported() {
			return false
		}
	}
	return true
}

// readAsItsValue reports whether the bridge reads a value of the type tn as the
// number, text or list it holds and keeps nothing of the type: a type that is
// one of those and has no method of its own that a value may call (see
// worthKeeping in runtime/rt). A pointer to such a value is kept.
func readAsItsValue(tn *gotypes.TypeName) bool {
	switch tn.Type().Underlying().(type) {
	case *gotypes.Basic, *gotypes.Slice, *gotypes.Array:
	default:
		return false
	}
	for m := range gotypes.NewMethodSet(tn.Type()).Methods() {
		if m.Obj().Exported() {
			return false
		}
	}
	return true
}

// makerRank orders the names a maker of the type typ goes by.
func makerRank(name, typ string) int {
	for i, want := range []string{"New" + typ, "New", "Parse" + typ, "Parse"} {
		if name == want {
			return i
		}
	}
	if strings.HasPrefix(name, "New") || strings.HasPrefix(name, "Parse") {
		return 4
	}
	return 5
}

// typeOf is the name of the type t is, or points to, and nil for one that has
// none.
func typeOf(t gotypes.Type) *gotypes.TypeName {
	if p, ok := gotypes.Unalias(t).(*gotypes.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := gotypes.Unalias(t).(*gotypes.Named); ok {
		return n.Obj()
	}
	return nil
}

// takesSomething reports whether a call of f is given any generated value: by
// its own parameters, or by those of what makes the values it takes.
func takesSomething(f suggest.Func, makers map[string]suggest.Func) bool {
	takes := f.Params
	if f.Recv != "" {
		takes = append([]suggest.Type{{Kind: suggest.Object, Object: f.Recv}}, takes...)
	}
	return slices.ContainsFunc(takes, func(t suggest.Type) bool {
		return t.Kind != suggest.Object || len(makers[t.Object].Params) > 0
	})
}

// maxLiterals is how many of the texts a package's source names are kept.
const maxLiterals = 300

// goLiterals are the short texts the Go files of the package importPath name,
// its tests and examples included, in order: inputs are built on them.
func goLiterals(g *goPackages, importPath string) []string {
	dir, goCmd := g.BuildDir()
	if goCmd == nil {
		return nil
	}
	listed, err := goCmd(dir, "list", "-f", "{{.Dir}}", importPath).Output()
	if err != nil {
		return nil
	}
	// ReadDir is sorted, and the result is sorted again below.
	entries, err := os.ReadDir(strings.TrimSpace(string(listed)))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		file, err := parser.ParseFile(gotoken.NewFileSet(), filepath.Join(strings.TrimSpace(string(listed)), e.Name()), nil, 0)
		if err != nil {
			continue
		}
		goast.Inspect(file, func(n goast.Node) bool {
			switch n := n.(type) {
			case *goast.ImportSpec:
				return false
			case *goast.Field:
				// A struct's tags are not text the code reads.
				return n.Tag == nil
			case *goast.BasicLit:
				if n.Kind != gotoken.STRING {
					return true
				}
				s, err := strconv.Unquote(n.Value)
				if err == nil && s != "" && len(s) <= maxTrialString && utf8.ValidString(s) && !strings.ContainsRune(s, 0) {
					out = append(out, s)
				}
			}
			return true
		})
	}
	slices.Sort(out)
	out = slices.Compact(out)
	for len(out) > maxLiterals {
		out = half(out)
	}
	return out
}

var errNoGoPackages = goPackagesError("error: the Go package could not be read")

type goPackagesError string

func (e goPackagesError) Error() string { return string(e) }

// describeGoFunc is what suggest needs to know of fn, a function or method
// of pkg, to call it: a value of a type of pkg that makers has a function for
// can be given to it.
func describeGoFunc(pkg *gotypes.Package, fn *gotypes.Func, makers map[string]*gotypes.Func) suggest.Func {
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
			tn := typeOf(pt)
			if tn == nil || tn.Pkg() != pkg || !tn.Exported() {
				f.LeftOut = suggest.CannotMake
				return f
			}
			if maker, made := makers[tn.Name()]; !made || isPointerType(pt) && !givesPointer(maker) && heldByValue(tn) {
				f.LeftOut = suggest.NoMaker
				return f
			}
			p = suggest.Type{Kind: suggest.Object, Object: tn.Name()}
		}
		f.Params = append(f.Params, p)
	}
	if len(f.Params) == 0 && sig.Recv() == nil {
		// What it gives is told all the same: it may be a maker.
		f.LeftOut = suggest.TakesNothing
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

// Suggestions is what TrySuggestions is given to run.
type Suggestions struct {
	// Source is a program made by suggest, to be written at Path.
	Path   string
	Source []byte
	// Groups holds, for each Go function, the functions of Source that call it.
	Groups [][]string
	Seed   uint64
	Count  int
	// Literals are texts inputs are built on.
	Literals []string
	// Skip says that fn need not be run, given what so far has come to.
	Skip func(fn string, sofar *ContractTrials) bool
}

// TrySuggestions tries the contracts of the functions of s, s.Count inputs
// each from s.Seed, counting every input that breaks one (see
// rttesting.EnvTrialCount). When the run of one of a group is stopped by the
// limit on time, the rest of the group are not run. No solver is asked, so
// that a run does not depend on one.
func (c *Compiler) TrySuggestions(s Suggestions) (*ContractTrials, error) {
	name := filepath.Base(s.Path)
	prog, err := c.program(fileAt(s.Path, s.Source))
	if err != nil {
		return nil, err
	}
	prog.Stmts = declarationsOf(prog)
	var fns []string
	for _, g := range s.Groups {
		fns = append(fns, g...)
	}
	site, err := newBuildSite("whisker-suggest-*", s.Path)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(site.dir)
	out := &ContractTrials{Trials: map[string]rttesting.ContractTrial{}, Interrupted: map[string]*verify.Interrupted{}, Skipped: map[string]bool{}}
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
	given := func(fn string) trialRun {
		run := c.trialRun(site, mentions[fn], s.Seed, s.Count)
		run.values = suggestValues(run.values, mentions[fn], s.Literals)
		run.counting = suggest.MaxBroken
		return run
	}
	for _, group := range s.Groups {
		c.runGroup(bin, group, s.Skip, given, out)
	}
	return out, nil
}

// runGroup runs the trials of group as runTrials does, but for those skip
// says need not be run, and leaves the rest of it once one is stopped.
func (c *Compiler) runGroup(bin string, group []string, skip func(string, *ContractTrials) bool, given func(fn string) trialRun, out *ContractTrials) {
	group = slices.DeleteFunc(slices.Clone(group), func(fn string) bool { return out.NotTried[fn] != "" })
	for i, fn := range group {
		if skip != nil && skip(fn, out) {
			out.Skipped[fn] = true
			continue
		}
		runTrials(bin, []string{fn}, given, out)
		if stopped := out.Interrupted[fn]; stopped != nil {
			for _, rest := range group[i+1:] {
				out.Interrupted[rest] = stopped
			}
			return
		}
	}
}

// nearLimits are numbers at and beside the sizes things are often cut to.
var nearLimits = []int64{-1, 0, 1, 2, 7, 8, 15, 16, 31, 32, 63, 64, 100, 127, 128, 255, 256, 1000, 1023, 1024,
	32767, 65535, 1<<31 - 1, 1 << 31, 1<<32 - 1, 1<<53 - 1, 1 << 53, 1<<53 + 1, 1<<63 - 1, -1 << 63}

// suggestValues is the text of the values of a trial of a claim about a
// function: those given, "" for none, with what the program names where
// there are none, the numbers near limits, and texts to build on, from the
// package's literals. The inputs of `whisker check` are not made of these.
func suggestValues(given string, m checker.Mentions, literals []string) string {
	var v rttesting.TrialValues
	if given == "" || json.Unmarshal([]byte(given), &v) != nil {
		v = rttesting.TrialValues{Strings: m.Strings, Runes: m.Runes, Ints: m.Ints}
	}
	return trialValuesText(InputValues(v, literals))
}

// InputValues are what the inputs of suggest and compare are built on: the
// values named, of which the long strings are left out, the numbers near
// limits, and literals to start a string with.
func InputValues(named rttesting.TrialValues, literals []string) rttesting.TrialValues {
	v := named
	v.Strings = slices.DeleteFunc(slices.Clone(v.Strings), func(s string) bool { return len(s) > maxTrialString || strings.ContainsRune(s, 0) })
	v.Ints = append(slices.Clone(v.Ints), nearLimits...)
	slices.Sort(v.Ints)
	v.Ints = slices.Compact(v.Ints)
	v.Heads = literals
	return v
}

// Package leanexport writes the pure functions of a program as Lean 4.
//
// Only what has a plain meaning in Lean is translated: ints (as Int), uints (as Nat), bools,
// floats, strings (as their bytes), lists (as List) and tuples (as products), the
// structs, sum types and new types of the program and Option and Result (see
// datatype.go), arithmetic and comparison, `if`, `match` (a list, a tuple or a
// value of a declared type taken apart included), `let`, a tuple binding, field
// reads, record updates, calls of other pure functions and of constructors,
// and the list builtins len, map, parMap, filter, fold and toBytes, with the
// lambdas handed to them, a list's index (see listbuiltin.go), and dicts
// (see dict.go).
// The result is a definition per function, ordered so that each comes after
// those it calls, with mutually recursive ones in a `mutual` block. A function
// that uses anything else (len or keys of a dict, a type that contains
// itself, a parameter with no type) is left out, with the reason, and so is
// any function that calls one.
//
// A pure Go function of the user's module that a function calls, read whole
// by goreader, is written too, named as Go names it (lib.Clamp) and of Go's
// own types (see gofunc.go); one of several results gives their product, an
// error is nil or a sentinel error of the module, and a method takes its
// receiver first (see goerror.go).
//
// A function that can stop on a defect or a Go panic gives an Except, with
// .error where it stops, and a theorem about it states that it gives .ok (see
// except.go): a proof of it shows the function does not stop. A call of a
// function with requires clauses checks them, so it can stop (see
// requires.go).
//
// An int is Lean's Int, the integers, not Int64, which wraps around where an
// overflow of Whisker's int is a defect: each +, -, *, unary - and / and %
// whose result can leave the 64-bit range gives .error .overflow there, as
// verify asks, and a theorem assumes each int parameter is in that range. /
// and % are Int.tdiv and Int.tmod, which truncate toward zero as Go does. A
// uint is a Nat below 2^64 the same way: a sum or a product above it, and a
// difference below 0, give .error .overflow, and a theorem assumes each uint
// parameter is below 2^64. A Whisker int handed to a narrower Go integer gives
// .error .overflow where it does not fit (see gofunc.go).
//
// The file imports Whisker's Lean library (the module lean.Module), which
// declares the defects and the bytes and holds the lemmas and the tactic of the
// proofs about them; a file in another namespace, or one that declares a name
// the library declares (lean.Names), declares the defects and the bytes
// itself. A file that calls a model of Go's strings, unicode or unicode/utf8
// imports lean.StdModule too; one that cannot import the library calls none.
//
// A string is its bytes, Whisker.Bytes, an abbrev of List UInt8, not Lean's String, which holds only valid UTF-8 where a string of
// Whisker or Go holds any bytes: so a theorem about every string covers those
// that are not valid UTF-8 as well. A literal is the list of its UTF-8 bytes,
// len the length of the list, == and != its equality, + its ++, and Go's <,
// <=, > and >= its order, which compares the bytes in turn as Go does. A string
// is shorter than 2^63 bytes, and a list than 2^63 elements, its length a Go
// int: a theorem assumes each string and each list in a parameter is.
//
// The file is a starting point for a proof, not a proof: what Lean checks of it
// is that it is well-typed, and where Whisker and Lean differ the file says so.
package leanexport

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	leanlib "github.com/135yshr/whisker/lean"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// Skipped is a function that was left out, and why.
type Skipped struct {
	Func   string
	Reason string
}

// Reasons a definition is left out that do not depend on how it is written.
const (
	reasonNotPure = "has side effects"
	reasonGeneric = "is generic"
)

// Result is a Lean file and what became of each function.
type Result struct {
	// Source is the Lean file.
	Source string
	// Exported are the functions written out, in the order of the file.
	Exported []string
	// Skipped are what was left out, and why: the functions that are not pure
	// and the pure functions that cannot be
	// written, all in the order of the file; then, after those, the contracts
	// that cannot be stated.
	Skipped []Skipped
	// Defs describe the definitions written, in the order of the file.
	Defs []Def
	// Theorems are the theorems written, when Options.Theorems, in the order
	// of the file.
	Theorems []Theorem
	// Probe, set when a definition slices what []rune(s) made to a bound of
	// its own, is Source with that bound giving .error .shift past the length
	// where Source gives .error .index, and nothing else changed. The []rune
	// that []rune(s) makes may have room past its length, where Go's slice
	// does not stop: an input on which Source gives .error .index, Probe
	// .error .shift, and Go returns, is one the model leaves out on the safe
	// side (see leandiff).
	Probe string
}

// Theorem is a theorem the file states: its name as the file writes it
// (half_ensures_1, PASSWORD_1, «end_ensures_1»), and the function and the
// ensures clause, by its index in Func.Ensures, whose statement it is.
// `prove` reads it to know which function a theorem is about.
type Theorem struct {
	Name   string
	Func   *ast.FuncStmt
	Clause int
	// Stops says that the clause itself can stop, as a division by a
	// parameter can: the theorem states that it gives `.ok true`, whether or
	// not the function can stop.
	Stops bool
	// Property says that the theorem is that of a property, Func, which has
	// no definition and no clause: Clause and Stops say nothing of it.
	Property bool
	// Rests are the theorems of the file that this one rests on: those of the
	// ensures of the other functions a run of Func can reach, and of the other
	// ensures of Func where it can call itself. A run checks each of those
	// ensures and the model does not, so a proof of this theorem says nothing
	// of the program until they are proved.
	Rests []string
	// RestsOutside are the functions whose ensures it rests on in the same way
	// and whose theorems another file holds (see Options.Contract).
	RestsOutside []string
}

// theorem is a theorem and its text.
type theorem struct {
	Theorem
	text string
}

// Options choose what else is written beside the definitions.
type Options struct {
	// Theorems writes, for each exported function with a contract, a theorem
	// whose statement is the contract and whose proof is left as `sorry`.
	Theorems bool
	// Contract, when set, says of which functions the contracts are written
	// as theorems: a property's theorem is written whatever it says.
	Contract func(*ast.FuncStmt) bool
	// Language is what the language of the program is called in the file's
	// comments and in its namespace: "Whisker" when empty.
	Language string
	// Tool is the command that wrote the file, as the first line names it:
	// "whisker" when empty.
	Tool string
	// probe writes Result.Probe.
	probe bool
}

// Export writes the pure functions of a program the checker has accepted.
func Export(prog *ast.Program, info *checker.TypeInfo, opts Options) *Result {
	lang, tool := opts.Language, opts.Tool
	if lang == "" {
		lang = "Whisker"
	}
	if tool == "" {
		tool = "whisker"
	}
	e := &exporter{info: info, prog: prog, funcs: map[string]*ast.FuncStmt{}, opts: opts, lang: lang, resultName: "Result"}
	// Taken to be imported until every name is known, below.
	e.library = lang == leanlib.Namespace
	e.goPackages(prog)
	var order, properties []*ast.FuncStmt
	// declared is every definition in the file that is not exported as it
	// stands, in file order. A pure function has no reason yet: whether it can
	// be written is settled below.
	var declared []Skipped
	needed := scope.Reached(prog)
	for _, s := range prog.Stmts {
		if s, ok := s.(*ast.FuncStmt); ok {
			e.funcs[s.Name] = s
			switch {
			case !needed(s):
				// What only an imported file calls is in its own export.
			case isProperty(s):
				// A property is a theorem, not a definition (see property.go).
				properties = append(properties, s)
			case len(s.TypeParams) > 0:
				declared = append(declared, Skipped{s.Name, reasonGeneric})
			case !s.Effect && e.info.UsesModel(s) != nil:
				declared = append(declared, Skipped{s.Name, modelReason(e.info.UsesModel(s))})
			case !s.Effect:
				order = append(order, s)
				declared = append(declared, Skipped{Func: s.Name})
			default:
				reason := reasonNotPure
				if m := e.info.UsesModel(s); m != nil {
					reason = modelReason(m)
				}
				declared = append(declared, Skipped{s.Name, reason})
			}
		}
	}

	// Whether a definition can stop depends on whether those it calls can,
	// and how it is written on that: so every definition is written once to
	// find the places it can stop of its own, and once more knowing which of
	// those it calls can stop.
	e.bytes = lang + ".Bytes"
	e.goError = lang + ".GoError"
	first, _ := e.translateAll(order)
	e.parses = slices.ContainsFunc(e.goModels, func(g *goFunc) bool {
		return g.model.std.Pkg == "strconv" && slices.Contains(parseFuncs, g.model.std.Name)
	})
	e.run = needRun(first, e.goLoops)
	e.stops = canStop(first)
	for n := range e.run {
		e.stops[n] = true
	}

	// The file imports Whisker's Lean library, which declares the defects
	// and the bytes, when it is written in the library's namespace and
	// declares none of the names the library does: no definition, and no
	// theorem a requirement ID names, which is never renamed and would
	// otherwise be left out (see theorems). Otherwise the defects and
	// the bytes are the file's own, and they, Result and the Go errors take
	// names nothing else in the file has: a Go package called Defect or Bytes
	// would put its functions inside them, and a program may declare a type
	// of its own called Result.
	// Every package is known once every definition has been written, and a
	// string is written by its type's name: the first writing calls it Bytes,
	// and only the second, by the name chosen, is kept.
	e.idNames = map[string]bool{}
	if opts.Theorems {
		for _, f := range order {
			for i := range f.Ensures {
				if id := f.EnsuresID(i); id != "" {
					e.idNames[ast.TheoremName(id)] = true
				}
			}
		}
	}
	e.library = lang == leanlib.Namespace && !slices.ContainsFunc(leanlib.Names, func(n string) bool {
		return e.nameDeclared(n) || e.idNames[n]
	})
	if e.library {
		e.defectName, e.bytesName = "Defect", "Bytes"
	} else {
		e.defectName = e.freeName("Defect")
		e.bytesName = e.freeName("Bytes")
	}
	e.defect = lang + "." + e.defectName
	e.bytes = lang + "." + e.bytesName
	e.runWhy = e.noRun()
	e.resultName = e.freeName("Result")
	e.goErrorName = e.freeName("GoError")
	e.goError = lang + "." + e.goErrorName
	bodies, reasons := e.translateAll(order)

	// A function is exported when its own text translates and every pure
	// function it calls is exported: settled by repeating until nothing changes.
	for changed := true; changed; {
		changed = false
		// In the order of the names, so that the reason is the same in every run.
		for _, name := range slices.Sorted(maps.Keys(bodies)) {
			for _, callee := range slices.Sorted(maps.Keys(bodies[name].calls)) {
				if _, ok := bodies[callee]; ok || e.modelOK(callee) {
					continue
				}
				if g, ok := e.requiresOf[callee]; ok {
					if _, written := bodies[g]; !written {
						// The function itself is called too, and is named.
						continue
					}
					reasons[name] = fmt.Sprintf("it calls %s, whose requires cannot be written: %s", g, reasons[callee])
				} else {
					reasons[name] = fmt.Sprintf("it calls %s, which cannot be exported", e.modelName(callee))
				}
				if r := reasons[callee]; r != "" && slices.Contains(e.goLoops[name], callee) {
					// A loop's definition is the function's own text.
					reasons[name] = r
				}
				delete(bodies, name)
				changed = true
				break
			}
		}
	}

	// A loop's definition goes with the function it is in.
	for owner, loops := range e.goLoops {
		if _, ok := bodies[owner]; !ok {
			for _, l := range loops {
				delete(bodies, l)
			}
		}
	}

	res := &Result{}
	// Two Go packages of one name give two functions one name.
	said := map[string]bool{}
	for _, g := range e.goOrder {
		if why, ok := reasons[g.name]; ok && !said[g.name] {
			said[g.name] = true
			res.Skipped = append(res.Skipped, Skipped{g.name, why})
		}
	}
	// A model is named as Go names it, and said once for each reason.
	for _, g := range e.goModels {
		if why, ok := reasons[g.key]; ok && why != "" && !said[g.name+"\x00"+why] {
			said[g.name+"\x00"+why] = true
			res.Skipped = append(res.Skipped, Skipped{g.name, why})
		}
	}
	for _, sk := range declared {
		if sk.Reason == "" {
			sk.Reason = reasons[sk.Func]
		}
		if sk.Reason != "" {
			res.Skipped = append(res.Skipped, sk)
		}
	}

	// The Go functions come first, in the order they were met, then the
	// program's: a group keeps that order.
	var names []string
	for _, g := range e.goOrder {
		names = append(names, e.goLoops[g.name]...)
		names = append(names, g.name)
	}
	// The theorems come after every definition, so that a function a contract
	// calls is defined before the statement that uses it. They are worked out
	// first, because a clause that can stop needs the defects declared.
	var thms []string
	// The first contracts of thms state contracts, and the rest properties.
	contracts := 0
	usesExcept := false
	// used gathers the types of the program the definitions and the
	// theorems written use.
	used := map[string]bool{}
	// stated are the definitions the clauses of the theorems written call.
	stated := map[string]bool{}
	if opts.Theorems {
		taken := map[string]bool{e.defectName: true, e.bytesName: true, e.resultName: true, e.goErrorName: true}
		if e.library {
			for _, n := range leanlib.Names {
				taken[n] = true
			}
		}
		for n := range bodies {
			taken[n] = true
		}
		for _, n := range e.typeNames() {
			taken[n] = true
		}
		// The theorems of each function are written first, since whether one
		// is kept depends on those of the functions it reaches.
		type contract struct {
			fn       *ast.FuncStmt
			thms     []theorem
			stops    bool
			why      string
			selected bool
			used     map[string]bool
		}
		var all []contract
		clauses := map[string]map[string]bool{}
		// unwritten are the functions with an ensures of which no theorem can
		// be written, and names those of the theorems of each other.
		unwritten := map[string]bool{}
		for _, f := range order {
			if _, ok := bodies[f.Name]; !ok {
				continue
			}
			c := contract{fn: f, selected: opts.Contract == nil || opts.Contract(f), used: map[string]bool{}}
			names := taken
			if !c.selected {
				// Its theorems are written with another file: they are only
				// asked whether they can be.
				names = maps.Clone(taken)
			}
			c.thms, c.stops, clauses[f.Name], c.why = e.theorems(f, bodies, names, c.used)
			if c.why == "" && len(c.thms) > 0 && checker.MakesClauseValue(prog, info, f) {
				c.why = reasonRunsTypeClause
			}
			if c.why != "" {
				unwritten[f.Name] = true
			}
			all = append(all, c)
		}
		own := map[string][]string{}
		for _, c := range all {
			if c.selected {
				for _, t := range c.thms {
					own[c.fn.Name] = append(own[c.fn.Name], t.Name)
				}
			}
		}
		for _, c := range all {
			if !c.selected {
				continue
			}
			fnName := c.fn.Name
			var reached map[string]bool
			if c.why == "" && len(c.thms) > 0 {
				reached = reach(fnName, bodies, clauses)
			}
			var rests, outside []string
			for _, g := range order {
				if !reached[g.Name] {
					continue
				}
				if unwritten[g.Name] {
					c.why = fmt.Sprintf("it rests on the ensures of %s, of which no theorem is written", g.Name)
					break
				}
				rests = append(rests, own[g.Name]...)
				if len(g.Ensures) > 0 && opts.Contract != nil && !opts.Contract(g) {
					outside = append(outside, g.Name)
				}
			}
			if c.why != "" {
				res.Skipped = append(res.Skipped, Skipped{fnName + "'s contract", c.why})
				continue
			}
			for _, t := range c.thms {
				// The recursion of a proof is on the theorem itself.
				t.Rests = slices.DeleteFunc(slices.Clone(rests), func(r string) bool { return r == t.Name })
				t.RestsOutside = outside
				thms = append(thms, t.text)
				res.Theorems = append(res.Theorems, t.Theorem)
			}
			if len(c.thms) > 0 {
				maps.Copy(used, c.used)
				maps.Copy(stated, clauses[fnName])
			}
			usesExcept = usesExcept || c.stops
		}
		contracts = len(thms)
		for _, f := range properties {
			t, why := e.property(prog, f, bodies, taken, used)
			if why != "" {
				res.Skipped = append(res.Skipped, Skipped{f.Name, why})
				continue
			}
			thms = append(thms, t.text)
			res.Theorems = append(res.Theorems, t.Theorem)
			usesExcept = true
		}
	}

	// The requires of a function is written only where a definition or a
	// theorem written checks them.
	checked := map[string]bool{}
	var queue []string
	need := func(calls map[string]bool) {
		for c := range calls {
			if _, ok := e.requiresOf[c]; ok && !checked[c] && bodies[c] != nil {
				checked[c] = true
				queue = append(queue, c)
			}
		}
	}
	for _, b := range bodies {
		if b.requiresOf == nil {
			need(b.calls)
		}
	}
	need(stated)
	for len(queue) > 0 {
		b := bodies[queue[0]]
		queue = queue[1:]
		need(b.calls)
	}
	for _, f := range order {
		if key := e.requiresName(f.Name); checked[key] {
			names = append(names, key)
		}
		names = append(names, f.Name)
	}
	maps.DeleteFunc(bodies, func(n string, b *body) bool { return b.requiresOf != nil && !checked[n] })
	for _, b := range bodies {
		maps.Copy(used, b.types)
	}
	groups := e.groups(names, bodies)

	// What follows the declarations is written first, so that Bytes is
	// declared only where something in it is a string, and the defects where
	// a model written can stop.
	var defs strings.Builder
	// The structs of the Go functions written come first, each after those
	// it holds.
	// e.declared are the names declared so far, which hide Lean's of the
	// same name (see hiddenIn).
	e.declared = map[string]bool{}
	for _, s := range e.goStructOrder {
		if s.why == "" {
			defs.WriteString("\n" + e.structure(s))
		}
	}
	// Then the types of the program, each after those it holds.
	for _, d := range e.declarations(prog, used) {
		defs.WriteString("\n" + d)
	}
	// Then the tables of the Go packages.
	for _, g := range e.tablesOf(bodies, names...) {
		hidden := e.hiddenIn(g.name)
		defs.WriteString("\n" + e.rooted(g.text, hidden))
		e.declared[g.name] = true
	}
	for _, g := range groups {
		for _, n := range g {
			e.declared[n] = true
		}
		defs.WriteString("\n")
		if len(g) > 1 {
			defs.WriteString("mutual\n")
		}
		for i, n := range g {
			if i > 0 {
				defs.WriteString("\n")
			}
			bodies[n].fixpoint = bodies[n].run && (len(g) > 1 || bodies[n].recursive || bodies[n].calls[n])
			defs.WriteString(e.def(n, bodies[n]))
			if bodies[n].requiresOf != nil {
				continue
			}
			res.Exported = append(res.Exported, n)
			// A loop's definition is the file's own, and is held to the
			// program through the function it is in.
			if !e.isGoLoop(n) {
				d := e.defOf(n, bodies[n], !bodies[n].run && (bodies[n].recursive || len(g) > 1))
				if key := e.requiresName(n); d.Func != nil && checked[key] {
					d.Requires = key
				}
				for _, g := range e.tablesOf(bodies, append([]string{n}, d.Loops...)...) {
					d.Tables = append(d.Tables, g.name)
				}
				res.Defs = append(res.Defs, d)
			}
		}
		if len(g) > 1 {
			defs.WriteString("end\n")
		}
	}
	if contracts > 0 {
		defs.WriteString("\n-- Each theorem states a contract: the requires clauses are its hypotheses and the\n")
		defs.WriteString("-- ensures clause its conclusion. Replace each `sorry` with a proof.\n")
		defs.WriteString("-- The line above each theorem says it in English, read off the same clauses.\n")
		for _, th := range thms[:contracts] {
			defs.WriteString("\n" + th)
		}
	}
	if len(thms) > contracts {
		defs.WriteString("\n" + propertyNote)
		for _, th := range thms[contracts:] {
			defs.WriteString("\n" + th)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "-- Generated by `%s export lean`; written from a %s program, to be proved about in Lean.\n", tool, lang)
	var notes []string
	for _, g := range groups {
		for _, n := range g {
			bd := bodies[n]
			// Functions that call each other are recursive too, though neither
			// calls itself.
			if !bd.run && ((bd.recursive && bd.measure == "") || len(g) > 1) && !contains(notes, noteRecursion) {
				notes = append(notes, noteRecursion)
			}
			if bd.goDef && !contains(notes, noteGo) {
				notes = append(notes, noteGo)
			}
			usesExcept = usesExcept || bd.monadic
		}
	}
	if usesExcept {
		notes = append(notes, noteExcept)
	}
	if len(checked) > 0 {
		notes = append(notes, noteContract)
	}
	// Whether a definition or a theorem written is of Whisker.Run, which the
	// file then imports.
	usesRun := strings.Contains(defs.String(), " : "+lang+".Run ") || strings.Contains(defs.String(), " : _root_."+lang+".Run ") || strings.Contains(defs.String(), "Run.Ends (")
	if usesRun {
		notes = append(notes, noteRun)
	}
	for _, n := range notes {
		b.WriteString(strings.ReplaceAll(n, "Whisker", lang) + "\n")
	}
	if e.library {
		b.WriteString(noteLibrary + "\n\nimport " + leanlib.Module + "\n")
		// A function left out may have asked for a model the file does not
		// call.
		if namesAny(defs.String(), e.modelsUsed) {
			b.WriteString("import " + leanlib.StdModule + "\n")
		}
		if usesRun {
			b.WriteString("import " + leanlib.RunModule + "\n")
		}
	}
	b.WriteString("\nnamespace " + lang + "\n")
	if usesExcept && !e.library {
		b.WriteString("\n" + defectDecl(e.defectName, len(checked) > 0))
	}
	if strings.Contains(defs.String(), e.bytes) && !e.library {
		b.WriteString("\n" + bytesDecl(e.bytesName))
	}
	// Which errors a definition makes is read off the text written, so that
	// a function left out declares nothing.
	made := strings.Contains(defs.String(), e.goError+"."+madeCtor+" ")
	parsed := strings.Contains(defs.String(), e.goError+"."+parseCtor)
	for i := range res.Defs {
		e.errorShapes(&res.Defs[i].Result, e.errorCtors(made, parsed))
	}
	if strings.Contains(defs.String(), e.goError) {
		b.WriteString("\n" + e.goErrorDecl(made, parsed))
	}
	b.WriteString(defs.String())
	b.WriteString("\nend " + lang + "\n")
	res.Source = b.String()
	if e.spare && !opts.probe {
		probed := opts
		probed.probe = true
		res.Probe = Export(prog, info, probed).Source
	}
	return res
}

// canStop answers which definitions can stop: those with a place of their own,
// and those that call one that can, settled by repeating until nothing
// changes, so that functions that call each other stop together.
func canStop(bodies map[string]*body) map[string]bool {
	stops := map[string]bool{}
	for n, b := range bodies {
		stops[n] = b.own
	}
	for changed := true; changed; {
		changed = false
		for n, b := range bodies {
			if stops[n] {
				continue
			}
			for c := range b.calls {
				if stops[c] {
					stops[n] = true
					changed = true
					break
				}
			}
		}
	}
	return stops
}

// noteLibrary says what a file that imports Whisker's Lean library takes from
// it, and where Lean finds it.
const noteLibrary = "-- The file imports Whisker's Lean library: the defects, a string's bytes, and lemmas and the tactic `whisker`\n" +
	"-- for proofs about them. `whisker prove` builds it with your Lean and puts it on Lean's path."

const noteRecursion = "-- Some functions are recursive. Lean must be shown that they terminate: supply the termination proof on the Lean side."

func contains(xs []string, x string) bool {
	return slices.Contains(xs, x)
}

type exporter struct {
	info  *checker.TypeInfo
	prog  *ast.Program
	funcs map[string]*ast.FuncStmt
	opts  Options
	// The Go functions of the user's module the program calls, and those
	// they call: by the member a call names, by what was read, and in the
	// order they were met; goPkgNames holds the import path of each package
	// name, which names its functions in Lean, and goPkgClash why a name two
	// packages have cannot be written.
	goByMember map[*ast.MemberExpr]*goFunc
	goByFunc   map[*goreader.Func]*goFunc
	goOrder    []*goFunc
	// parses says that a call of a parse of strconv was met, so that a Go
	// error may be a parse error.
	parses bool
	// goModels are the calls of models met, one of each key, and
	// modelsUsed the names of the models the file may call (see
	// stdcall.go).
	goModels   []*goFunc
	modelsUsed map[string]bool
	// stricterModels are the keys of the calls of models that stop where Go
	// may not (see goreader.Std.Stricter).
	stricterModels map[string]bool
	// modelWhy holds, by its key, why a call of a model cannot be written,
	// and "" where it can.
	modelWhy   map[string]string
	goPkgNames map[string]string
	goPkgClash map[string]string
	// The Go structs those functions were read with, by their key (their type
	// with full import paths), and in the order each is first met after the
	// structs it holds.
	goStructs     map[string]*goStruct
	goStructOrder []*goStruct
	// stops holds, by its name in Lean, each definition that can stop, and
	// defect names the type of what stops it, in the file's namespace, where
	// it is declared as defectName; bytes names the type of a string there,
	// declared as bytesName. library says that the file imports Whisker's
	// Lean library, which declares both.
	library    bool
	stops      map[string]bool
	defect     string
	defectName string
	bytes      string
	bytesName  string
	// run holds, by its name in Lean, each definition written into
	// Whisker.Run (see run.go), and runWhy says why the file can write none.
	run    map[string]bool
	runWhy string
	// goLoops holds, by the Lean name of a Go function, the definitions of
	// its loops, in order.
	goLoops map[string][]string
	// openLoops are the definitions of Go loops that call themselves with no
	// termination proof under them, those with only a condition.
	openLoops map[string]bool
	// goError names the type of a Go error in the file's namespace, declared
	// as goErrorName, and sentinels its constructors other than nil, in the
	// order they were met (see goerror.go).
	goError     string
	goErrorName string
	sentinels   []sentinelCtor
	// goTables are the Go tables met, in order (see gotable.go).
	goTables []*goTable
	// wordBits is the width of a Go int in the module when a Go len in it
	// says it is below 64 (32 for GOARCH=386): a string of the program is
	// then shorter than 2^(wordBits-1) bytes. It is 0 when nothing says so.
	wordBits int
	// idNames holds the names the requirement IDs of the clauses give their
	// theorems: a theorem named by its position gives way to them.
	idNames map[string]bool
	// lang is what the language of the program is called in the file.
	lang string
	// data holds the types of the program by their key (see datatype.go),
	// each worked out once a writing; resultName is the name Result is
	// declared under. using, when set, gathers the types a definition or a
	// theorem being written uses, which the file then declares; typeParams
	// holds, while a generic type is declared, the names of its parameters.
	// requiresOf holds, by the name of the definition of a function's
	// requires (see requires.go), the function.
	requiresOf map[string]string
	data       map[string]*dataType
	resultName string
	using      map[string]bool
	typeParams map[int]string
	// spare is set where a slice that Result.Probe tells apart is written.
	spare bool
	// declared are the names of the declarations written so far.
	declared map[string]bool
}

// nameDeclared reports whether the file declares n, or a name inside n: a
// function or a type of the program, or a Go package whose functions and
// structs are named inside it.
func (e *exporter) nameDeclared(n string) bool {
	if _, ok := e.funcs[n]; ok {
		return true
	}
	if slices.Contains(e.typeNames(), n) {
		return true
	}
	for pkg := range e.goPkgNames {
		if goIdent(pkg) == n {
			return true
		}
	}
	return false
}

// typeNames lists the names of the types the program declares, in no order:
// its structs, sum types and new types, but not the variants of a sum, which
// Lean names inside it, nor Option and Result.
func (e *exporter) typeNames() []string {
	var out []string
	for n := range e.info.StructTypes {
		if _, isVariant := e.info.VariantSum[n]; !isVariant {
			out = append(out, n)
		}
	}
	for n := range e.info.SumTypes {
		out = append(out, n)
	}
	for n := range e.info.NewTypes {
		out = append(out, n)
	}
	return slices.DeleteFunc(out, prelude.IsInternal)
}

// freeName answers n, or n with as many _ after it as it takes for the file
// to declare nothing of that name.
func (e *exporter) freeName(n string) string {
	for e.nameDeclared(n) {
		n += "_"
	}
	return n
}

// translateAll writes every Go function registered and every pure function
// of the program, as far as each can be on its own, and says why of each that
// cannot be.
func (e *exporter) translateAll(order []*ast.FuncStmt) (bodies map[string]*body, reasons map[string]string) {
	bodies = map[string]*body{}
	reasons = map[string]string{}
	// A type is written by the names chosen, which the first writing does
	// not know yet.
	e.data = map[string]*dataType{}
	e.sentinels = nil
	e.goTables = nil
	e.goTranslate(bodies, reasons)
	e.requiresOf = map[string]string{}
	for _, f := range e.calledContracts(order) {
		key := e.requiresName(f.Name)
		e.requiresOf[key] = f.Name
		if b, why := e.translateRequires(f, key); why != "" {
			reasons[key] = why
		} else {
			bodies[key] = b
		}
	}
	for _, f := range order {
		b, why := e.translate(f)
		if why != "" {
			reasons[f.Name] = why
			continue
		}
		bodies[f.Name] = b
	}
	return bodies, reasons
}

// body is a translated function: its term, and what it calls.
type body struct {
	term      string // a Lean term, possibly over several lines
	params    []param
	ret       string
	calls     map[string]bool
	recursive bool
	// goDef is set for a Go function's, whose name and parameters are
	// written already.
	goDef bool
	// own is set where the body has a place of its own it can stop at, and
	// monadic where it is written into an Except: where it can stop at all.
	own, monadic bool
	// run is set where the definition is written into Whisker.Run (see
	// run.go), and fixpoint where it then calls itself, on its own or through
	// others, and ends in partial_fixpoint. needsRun is set on a Go function
	// with a loop that only a Run writes, and while on the definition of a
	// loop with only a condition.
	run, fixpoint, needsRun, while bool
	// requiresOf is set for the definition of a function's requires clauses
	// (see requires.go), whose name is written already.
	requiresOf *ast.FuncStmt
	// types holds the types of the program the body uses (see datatype.go).
	types map[string]bool
	// measure is the termination proof written under the body, for a Go
	// loop's definition (see goloop.go): "" where Lean is left to find one.
	measure string
	// tables holds the names of the Go tables the body uses (see
	// gotable.go).
	tables map[string]bool
	// stricter is set where the body has a place the model stops at and Go
	// may not. That is on the safe side of what a theorem states, and not of
	// what it assumes (see stricterReached).
	stricter bool
	// makes is set where the body makes a slice.
	makes bool
	// runIfStops are, of a Go function, the functions of which its loop is
	// written into Run if they can stop (see endsUnseen).
	runIfStops []string
}

// reasonStricter is said of a theorem left out as a hypothesis of it would
// leave out inputs the program accepts.
const reasonStricter = "its requires reach a slice of a slice, past whose length Go may have room, or a make or a strings.Repeat of a length Go may allocate, where the model stops and Go may not"

// stricterReached reports whether a run of what calls names can reach a place
// where only the model stops: one of a definition, or a call of one of the
// models, which have no definition here.
func stricterReached(calls map[string]bool, bodies map[string]*body, models map[string]bool) bool {
	model := func(calls map[string]bool) bool {
		return slices.ContainsFunc(slices.Collect(maps.Keys(calls)), func(c string) bool { return models[c] })
	}
	return model(calls) || reaches(calls, bodies, func(_ string, b *body) bool { return b.stricter || model(b.calls) })
}

// reaches reports whether a definition that a run of what calls names can
// reach, those included, is one is takes.
func reaches(calls map[string]bool, bodies map[string]*body, is func(string, *body) bool) bool {
	seen := map[string]bool{}
	queue := slices.Collect(maps.Keys(calls))
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		b, ok := bodies[n]
		if !ok || seen[n] {
			continue
		}
		seen[n] = true
		if is(n, b) {
			return true
		}
		queue = slices.AppendSeq(queue, maps.Keys(b.calls))
	}
	return false
}

type param struct {
	name string
	typ  string
	src  types.Type // the type as the checker has it, which says where a uint is
}

// leanType writes a type as Lean's: a list is a List, a tuple a product.
func (e *exporter) leanType(t types.Type) (lean, reason string) {
	switch tt := types.Unwrap(t).(type) {
	case types.IntType:
		// Not Lean's Int64, which wraps around where an overflow of Whisker's
		// int is a defect: an Int, with each operation that can leave the
		// 64-bit range checked, and each parameter in that range in a theorem.
		return "Int", ""
	case types.UIntType:
		// Not Lean's UInt64, which wraps around as well: a Nat, checked and
		// bounded by 2^64 the same way.
		return "Nat", ""
	case types.RuneType:
		// A Rune is any int32, as Go's rune is: not Lean's Char, which holds
		// code points only, so a theorem about Chars would leave out -1 and
		// 0xD800.
		return "Int32", ""
	case types.BoolType:
		return "Bool", ""
	case types.UnitType:
		// What has no value, as the Ok of what a Go function that gives
		// only an error is.
		return "Unit", ""
	case types.FloatType:
		return "Float", ""
	case types.StringType:
		// Not Lean's String, which holds only valid UTF-8, where a Whisker
		// string holds any bytes: its bytes (see bytesDecl).
		return e.bytes, ""
	case nil:
		return "", "a type is unknown"
	case types.ListType:
		el, why := e.leanType(tt.Elem)
		if why != "" {
			return "", "it uses a list whose elements Lean cannot say: " + why
		}
		if strings.ContainsAny(el, " ") {
			el = "(" + el + ")"
		}
		return "List " + el, ""
	case types.TupleType:
		parts := make([]string, len(tt.Elems))
		for i, et := range tt.Elems {
			el, why := e.leanType(et)
			if why != "" {
				return "", fmt.Sprintf("it uses a tuple %s whose elements Lean cannot say: %s", t, why)
			}
			// × groups to the right, so a tuple inside a tuple is parenthesised.
			if strings.Contains(el, "×") {
				el = "(" + el + ")"
			}
			parts[i] = el
		}
		return strings.Join(parts, " × "), ""
	case types.MapType:
		return e.dictLean(tt.Val)
	case types.StructType, types.SumType, types.NewType:
		// A type of the program, or Option or Result (see datatype.go).
		return e.dataLean(tt)
	case types.TypeVar:
		// A parameter of a generic type, inside its declaration.
		if n, ok := e.typeParams[tt.ID]; ok {
			return n, ""
		}
	case types.GoType:
		// A Go error held from Go is nil or a sentinel error (see goerror.go).
		if types.IsHeldError(tt) {
			return e.goError, ""
		}
		// A named string type of Go, as a field of a struct may be of, is
		// read as a string, unless it is a Go error.
		if _, text := tt.Repr.(types.StringType); text && tt.Pkg != "time" && tt.Pointee == nil && !types.IsGoError(tt) {
			return e.bytes, ""
		}
		// A struct of the module that a Go function written here was read
		// with: its structure. A pointer to one is held as the struct.
		if s, ok := e.goStructs[tt.Pkg+"."+tt.Name]; ok && s.why == "" && tt.Pointee == nil {
			return s.name, ""
		}
		return "", fmt.Sprintf("it uses the Go type %s, which is not a struct a Go function written here was read with", t)
	}
	return "", fmt.Sprintf("the type %s is not supported", t)
}

// unknownArgs reports whether t is a type of known kind with a type of no
// known type inside it: an Option a None alone is, a list [] alone is.
func unknownArgs(t types.Type) bool {
	var unknown func(t types.Type) bool
	unknown = func(t types.Type) bool {
		switch tt := types.Unwrap(t).(type) {
		case nil, types.AnyType:
			return true
		case types.ListType:
			return unknown(tt.Elem)
		case types.MapType:
			return unknown(tt.Val)
		case types.TupleType:
			return slices.ContainsFunc(tt.Elems, unknown)
		case types.StructType:
			return slices.ContainsFunc(tt.Args, unknown)
		case types.SumType:
			return slices.ContainsFunc(tt.Args, unknown)
		}
		return false
	}
	return t != nil && !types.IsAny(types.Unwrap(t)) && unknown(t)
}

// bytesDecl declares, named n inside the file's namespace, the type a string
// is written as: its bytes, a list, which Lean's core has the most lemmas for.
// Lean's String holds only valid UTF-8, and a string of Whisker or Go holds
// any bytes, so a theorem about every String would leave out the strings that
// are not valid UTF-8, those an attacker sends. A byte is a UInt8, whose type
// holds its range.
func bytesDecl(n string) string {
	return "abbrev " + n + " := List UInt8\n"
}

// bytesLit writes a string literal as the list of its bytes, its UTF-8's
// where it has characters: "é" is ([195, 169] : Whisker.Bytes).
func (e *exporter) bytesLit(s string) string {
	parts := make([]string, len(s))
	for i := range len(s) {
		parts[i] = strconv.Itoa(int(s[i]))
	}
	return "([" + strings.Join(parts, ", ") + "] : " + e.bytes + ")"
}

// leanReserved are the words a name is written in «guillemets» for: those
// Lean reserves (TestEveryWordOfLeanIsWrittenAsAName asks Lean).
var leanReserved = map[string]bool{}

func init() {
	for w := range strings.FieldsSeq(`def theorem lemma fun let if then else match with where do end in mutual namespace
		open import instance structure inductive class example at from have show by return for while break continue
		variable universe section abbrev axiom partial unsafe private protected noncomputable macro syntax deriving
		attribute local set_option suffices calc this Type Prop Sort fun λ forall exists termination_by decreasing_by
		extends sorry opaque elab notation infix infixl infixr prefix postfix rec nomatch nofun using
		StateRefT add_decl_doc assert_not_exists assert_not_imported bif binder_predicate builtin_cbv_simproc
		builtin_cbv_simproc_decl builtin_dsimproc builtin_dsimproc_decl builtin_grind_propagator builtin_initialize
		builtin_simproc builtin_simproc_decl by_elab catch cbv_eval cbv_simproc cbv_simproc_decl coinductive
		coinductive_fixpoint dbg_trace declare_bitwise_int_theorems declare_bitwise_uint_theorems
		declare_decidable_int_quantifiers declare_decidable_uint_quantifiers declare_int_theorems
		declare_simp_like_tactic declare_syntax_cat declare_uint_theorems deprecated_module deprecated_syntax
		docs_to_verso dsimproc dsimproc_decl elab_rules eval_prec eval_prio export finally generalizing
		grind_annotated grind_pattern grind_propagator haveI hiding idbg include include_str inductive_fixpoint
		inferInstanceAs init_grind_norm init_quot initialize leading_parser letI let_delayed let_expr let_fun let_tmp
		logNamedError logNamedErrorAt logNamedWarning logNamedWarningAt macro_rules match_expr matches max_prec meta
		mod_cast monotonicity_by mut nat_lit no_index nonrec norm_cast_add_elim omit partial_fixpoint public recall
		recommended_spelling register_error_explanation register_sym_dsimp register_sym_simp register_tactic_tag
		renaming repeat run_cmd run_elab run_meta scoped seal set_library_suggestions show_term show_term_elab simproc
		simproc_decl tactic_alt tactic_extension tactic_name tactic_tag throwNamedError throwNamedErrorAt
		trailing_parser try unif_hint unless unlock_limits unseal until with_weak_namespace without_expected_type`) {
		leanReserved[w] = true
	}
}

// name writes an identifier, in «guillemets» when Lean reserves it or does not
// read its letters as those of a name. What an imported file declares,
// money·addTax, is money'addTax: a program cannot write a ', so it is no other
// name of the file. It is not money.addTax, whose body Lean would read with the
// names of money before the others: a max of money.wsk would be read there
// where Lean's own is meant.
func name(n string) string {
	if strings.HasPrefix(n, "«") {
		return n // written so already
	}
	n = strings.ReplaceAll(n, dialect.LabelSep, "'")
	if leanReserved[n] || strings.ContainsFunc(n, func(r rune) bool { return !leanLetter(r) }) {
		return "«" + n + "»"
	}
	return n
}

// leanLetter reports whether Lean reads r in a name as it stands, wherever in
// it a program can write r (Init/Meta/Defs.lean, isIdFirst and isIdRest).
func leanLetter(r rune) bool {
	in := func(from, to rune) bool { return from <= r && r <= to }
	switch {
	case r < utf8.RuneSelf:
		return r == '_' || r == '\'' || in('a', 'z') || in('A', 'Z') || in('0', '9')
	case r == 'λ' || r == 'Π' || r == 'Σ' || r == '×' || r == '÷':
		return false
	}
	return in(0x3b1, 0x3fb) || in(0x391, 0x3a9) || in(0x1f00, 0x1ffe) || in(0x2100, 0x214f) ||
		in(0x1d49c, 0x1d59f) || in(0xc0, 0x17f)
}

// translator state for one function.
type fnTranslator struct {
	e    *exporter
	fn   *ast.FuncStmt
	ret  string
	b    *body
	vars map[string]string // a name in scope → its Lean type
	// result, when set, is what the name `result` stands for: the application
	// of the function to its parameters, inside an ensures clause.
	result string
	// locals are the names the function binds anywhere in its body.
	locals map[string]bool
	// st gathers what the expressions of a statement do before it (see
	// except.go), and monadic says the function is written into an Except.
	st      *steps
	monadic bool
	// property is set while the body of a property is written, where the
	// contract of a function called is written out around the call.
	property bool
	// heldError is set while a side of a comparison of a Go error with a
	// sentinel is written, the one place a Go error is (see goerror.go).
	heldError bool
	// dicts is set where the function uses a dict, which asks more of the
	// types of what meets (see dict.go).
	dicts bool
	// bound are the expressions written as a term of an Except, and misleads
	// those whose type Lean would not find on its own (see bindValue).
	bound, misleads map[ast.Expr]bool
}

// newTranslator starts the translation of a function, or of a clause of its
// contract when result is set.
func (e *exporter) newTranslator(fn *ast.FuncStmt, vars map[string]string, result string) *fnTranslator {
	t := &fnTranslator{e: e, fn: fn, vars: vars, b: &body{calls: map[string]bool{}, types: map[string]bool{}}, result: result, locals: map[string]bool{}, dicts: e.usesDict(fn)}
	t.st = &steps{taken: t.nameTaken}
	return t
}

// pure writes a term the function returns: as it is, or into an Except with
// what is done before it.
func (t *fnTranslator) pure(pre []step, term string) string {
	if !t.monadic {
		return term
	}
	return t.st.finish(pre, term)
}

// lines writes, in a function written into an Except, what is done before a
// statement.
func (t *fnTranslator) lines(pre []step) string {
	if !t.monadic {
		return ""
	}
	return t.st.lines(pre)
}

type unsupported struct{ reason string }

func (u *unsupported) Error() string { return u.reason }

func unsup(format string, args ...any) *unsupported {
	return &unsupported{fmt.Sprintf(format, args...)}
}

func (e *exporter) translate(fn *ast.FuncStmt) (b *body, why string) {
	ft, ok := e.info.FuncTypes[fn.Name]
	if !ok {
		return nil, "its type is unknown"
	}
	t := e.newTranslator(fn, map[string]string{}, "")
	e.using = t.b.types
	defer func() { e.using = nil }()
	t.monadic = e.stops[fn.Name]
	t.b.monadic = t.monadic
	t.st.inRun = e.run[fn.Name]
	t.b.run = t.st.inRun
	boundNames(fn.Body, t.locals)
	if t.b.run {
		if why = e.runHidden(t.locals["Run"] || slices.ContainsFunc(fn.Params, func(p ast.Param) bool { return p.Name == "Run" })); why != "" {
			return nil, why
		}
	}
	for i, p := range fn.Params {
		if p.TypeAnn == nil {
			return nil, fmt.Sprintf("parameter %s has no type", p.Name)
		}
		lt, reason := e.leanType(ft.Params[i])
		if reason != "" {
			return nil, fmt.Sprintf("parameter %s: %s", p.Name, reason)
		}
		t.b.params = append(t.b.params, param{p.Name, lt, ft.Params[i]})
		t.vars[p.Name] = lt
	}
	ret, why := e.leanType(ft.Return)
	if why != "" {
		return nil, "its result: " + why
	}
	t.ret = ret
	t.b.ret = ret
	term, err := t.block(fn.Body, "")
	if err != nil {
		return nil, err.reason
	}
	t.b.term = term
	t.b.own = t.st.checks > 0
	return t.b, ""
}

func indent(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = "  " + l
		}
	}
	return strings.Join(lines, "\n")
}

// block writes statements as one term: a `let` for a binding, an `if` for a
// condition. A run of statements that ends without returning falls through to
// tail, the term for whatever comes after it; with no tail that is an error.
//
// A path ends in its return, so an `if` that returns is the last statement of
// its block, and each of its branches is written whole.
func (t *fnTranslator) block(stmts []ast.Stmt, tail string) (string, *unsupported) {
	for i, stmt := range stmts {
		rest := stmts[i+1:]
		switch s := stmt.(type) {
		case *ast.ReturnStmt:
			if s.Value == nil {
				return "", unsup("a bare return")
			}
			term, got, err := t.expr(s.Value, 0)
			if err != nil {
				return "", err
			}
			if err := t.sink(s.Value, got, t.ret); err != nil {
				return "", err
			}
			return t.pure(t.st.take(), term), nil
		case *ast.VarStmt:
			v, vt, err := t.expr(s.Value, 0)
			if err != nil {
				return "", err
			}
			pre := t.lines(t.st.take())
			if s.Name == "_" {
				// A discarded value binds nothing and cannot change what a
				// pure function returns; it was read for what it must warn of,
				// and what in it can stop still stops the function, so that is
				// written ahead of what follows.
				after, aerr := t.block(rest, tail)
				if aerr != nil {
					return "", aerr
				}
				return pre + after, nil
			}
			vt, err = t.bindingType(s, vt)
			if err != nil {
				return "", err
			}
			prev, had := t.vars[s.Name]
			t.vars[s.Name] = vt
			after, err := t.block(rest, tail)
			if had {
				t.vars[s.Name] = prev
			} else {
				delete(t.vars, s.Name)
			}
			if err != nil {
				return "", err
			}
			decl := fmt.Sprintf("let %s := %s", varName(s.Name), v)
			if vt != "" {
				decl = fmt.Sprintf("let %s : %s := %s", varName(s.Name), vt, v)
			}
			return pre + decl + "\n" + afterLet(after), nil
		case *ast.IfStmt:
			cond, ct, err := t.expr(s.Condition, 0)
			if err != nil {
				return "", err
			}
			if serr := t.boolCond(s.Condition, ct); serr != nil {
				return "", serr
			}
			pre := t.lines(t.st.take())
			if !ast.ContainsReturn(s.Body) && !ast.ContainsReturn(s.ElseBody) {
				// Nothing in it can change what is returned, and it has no
				// effect; but what it does still has to be something Lean can
				// say, so it is read, and its text is thrown away unless
				// something in it can stop the function.
				before := t.st.n
				noop := "()"
				if t.monadic {
					noop = t.st.pureName() + " ()"
				}
				var branches [2]string
				for k, br := range [][]ast.Stmt{s.Body, s.ElseBody} {
					branches[k] = noop
					if len(br) == 0 {
						continue
					}
					text, berr := t.block(br, noop)
					if berr != nil {
						return "", berr
					}
					branches[k] = text
				}
				after, aerr := t.block(rest, tail)
				if aerr != nil {
					return "", aerr
				}
				if t.monadic && t.st.n > before {
					if t.st.inRun {
						// Bound, so that `do` makes no join point of it.
						m := fmt.Sprintf("if %s then\n%s\nelse\n%s", cond, indent(branches[0]), indent(branches[1]))
						return pre + t.st.lines([]step{{name: "_", typ: "Unit", m: m}}) + after, nil
					}
					return fmt.Sprintf("%sif %s then\n%s\nelse\n%s\n%s", pre, cond, indent(branches[0]), indent(branches[1]), after), nil
				}
				return pre + after, nil
			}
			// An `if` with a return in it ends its path: a return is the last
			// statement of whatever block it is in, so nothing follows the `if`
			// and each branch that runs out falls through to the tail.
			then, err := t.block(s.Body, tail)
			if err != nil {
				return "", err
			}
			other, err := t.block(s.ElseBody, tail)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%sif %s then\n%s\nelse\n%s", pre, cond, indent(then), indent(other)), nil
		case *ast.DestructStmt:
			v, _, err := t.expr(s.Value, 0)
			if err != nil {
				return "", err
			}
			v = t.withType(s.Value, v)
			pre := t.lines(t.st.take())
			pat, binds, err := t.leanPattern(s.Pattern, t.e.info.ExprTypes[s.Value], false)
			if err != nil {
				return "", err
			}
			restore := t.bind(binds)
			after, err := t.block(rest, tail)
			restore()
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%slet %s := %s\n%s", pre, pat, v, afterLet(after)), nil
		default:
			return "", unsup("it has a statement (%T) that is not supported", stmt)
		}
	}
	if tail != "" {
		return tail, nil
	}
	return "", unsup("a path through it ends without returning a value")
}

// bindingType answers the Lean type of the name s binds, whose value is
// written as a term of the type vt, "" when nothing says it.
func (t *fnTranslator) bindingType(s *ast.VarStmt, vt string) (string, *unsupported) {
	// The checker's type is the binding's, not whatever Lean would infer for
	// the expression: `1 - 2` is a Nat to Lean unless it is told. A type
	// written on the binding comes first, as it says what the value may not
	// (`o Option[Int] := None`).
	ty, written := t.e.info.BindingTypes[s]
	if !written {
		ty = t.e.info.ExprTypes[s.Value]
	}
	if ty == nil {
		return vt, nil
	}
	if lt, why := t.e.leanType(ty); why == "" {
		if err := t.sink(s.Value, vt, lt); err != nil {
			return "", err
		}
		return lt, nil
	}
	if vt == "" && !written && unknownArgs(ty) {
		// Lean cannot work out what nothing in the program says.
		return "", unsup("the type of the binding %s is not known in full, as %s does not say it: write the type on the binding", s.Name, shown(s.Value))
	}
	return vt, nil
}

// intKind says whether a type is a Whisker integer, and which.
type intKind int

const (
	notInt intKind = iota
	signedInt
	unsignedInt
)

// lean is the Lean type of the integer.
func (k intKind) lean() string {
	if k == signedInt {
		return "Int"
	}
	return "Nat"
}

func intKindOf(t types.Type) intKind {
	switch types.Unwrap(t).(type) {
	case types.IntType:
		return signedInt
	case types.UIntType:
		return unsignedInt
	}
	return notInt
}

// The bounds of an Int and a UInt, as the file writes them.
const (
	minInt  = "-2 ^ 63"
	maxInt  = "2 ^ 63" // one more than the largest
	maxUInt = "2 ^ 64" // one more than the largest
)

// arith adds the check that an operation of integers stays in the 64-bit
// range, as verify asks it does: a sum, a difference or a product of Ints
// that leaves it, the smallest Int divided by -1 (for % too, which the program
// stops on as it does on /), and a sum or a product of UInts above 2^64 or a
// difference below 0. l and r are the operands as written, and d the divisor
// as a check of its own writes it (see expr). A division or
// remainder of Ints is written as Int.tdiv or Int.tmod, which truncate toward
// zero as Go does, where Lean's / and % are Euclidean; that term comes back, and
// ok is false for any other operation, which is written as it is.
func (t *fnTranslator) arith(e *ast.BinaryExpr, kind intKind, l, r, d string) (term string, ok bool) {
	op := binOps[e.Op]
	res := l + " " + op + " " + r
	switch {
	case kind == signedInt && (e.Op == token.PLUS || e.Op == token.MINUS || e.Op == token.STAR):
		t.st.check(fmt.Sprintf("%s < %s || %s >= %s", res, minInt, res, maxInt), "overflow")
	case kind == signedInt && (e.Op == token.SLASH || e.Op == token.PERCENT):
		switch {
		case intLiteral(e.Left) || literalOtherThanMinusOne(e.Right):
			// A literal is never the smallest Int, which is written only as
			// an operation, and nothing overflows by a literal other than -1.
		case minusOneLiteral(e.Right):
			t.st.check(l+" == "+minInt, "overflow")
		default:
			t.st.check(fmt.Sprintf("%s == %s && %s == -1", l, minInt, d), "overflow")
		}
		fn := "Int.tdiv"
		if e.Op == token.PERCENT {
			fn = "Int.tmod"
		}
		return fn + " " + l + " " + r, true
	case kind == unsignedInt && (e.Op == token.PLUS || e.Op == token.STAR):
		t.st.check(fmt.Sprintf("%s >= %s", res, maxUInt), "overflow")
	case kind == unsignedInt && e.Op == token.MINUS:
		t.st.check(fmt.Sprintf("%s > %s", r, l), "overflow")
	}
	return "", false
}

// intLiteral reports whether an expression is an integer literal, negated or
// not: a constant, which asks nothing.
func intLiteral(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.IntLit, *ast.UIntLit:
		return true
	case *ast.UnaryExpr:
		_, ok := e.Right.(*ast.IntLit)
		return ok && e.Op == token.MINUS
	}
	return false
}

// literalOtherThanMinusOne reports whether a divisor is a literal other than
// -1, by which nothing overflows.
func literalOtherThanMinusOne(e ast.Expr) bool {
	return intLiteral(e) && !minusOneLiteral(e)
}

// minusOneLiteral reports whether a divisor is the literal -1, by which only
// the smallest Int overflows.
func minusOneLiteral(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.IntLit:
		return e.Value == -1
	case *ast.UnaryExpr:
		lit, ok := e.Right.(*ast.IntLit)
		return ok && e.Op == token.MINUS && lit.Value == 1
	}
	return false
}

// nonZeroLiteral reports whether a divisor is a literal other than 0, which
// asks nothing, as verify asks nothing of it.
func nonZeroLiteral(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.IntLit:
		return e.Value != 0
	case *ast.UIntLit:
		return e.Value != 0
	case *ast.FloatLit:
		return e.Value != 0
	case *ast.UnaryExpr:
		return e.Op == token.MINUS && nonZeroLiteral(e.Right)
	}
	return false
}

var binOps = map[token.TokenType]string{
	token.PLUS: "+", token.MINUS: "-", token.STAR: "*", token.SLASH: "/", token.PERCENT: "%",
	token.EQ: "==", token.NEQ: "!=", token.LT: "<", token.GT: ">", token.LTE: "<=", token.GTE: ">=",
	token.AND: "&&", token.OR: "||",
}

func binPrec(t token.TokenType) int {
	switch t {
	case token.OR:
		return 30
	case token.AND:
		return 35
	case token.EQ, token.NEQ, token.LT, token.GT, token.LTE, token.GTE:
		return precCompare
	case token.PLUS, token.MINUS:
		return 65
	}
	return 70
}

const precApp, precAtom = 1024, 1025

// precCompare is Lean's precedence of a comparison.
const precCompare = 50

// operandPrecs are the precedences of where the operands of an operator of the
// precedence prec stand. An operator groups to the left, so that a - b - c is
// written as it is, but for a comparison: Lean reads no a < b == c, and a
// comparison that is an operand of another is in parentheses on either side.
func operandPrecs(prec int) (left, right int) {
	if prec == precCompare {
		return prec + 1, prec + 1
	}
	return prec, prec + 1
}

// expr writes an expression and answers its Lean type when that is known.
// parent is the precedence of the context, for parentheses.
func (t *fnTranslator) expr(e ast.Expr, parent int) (term, typ string, err *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	switch e := e.(type) {
	case *ast.IntLit:
		return strconv.FormatInt(e.Value, 10), "", nil
	case *ast.UIntLit:
		return strconv.FormatUint(e.Value, 10), "", nil
	case *ast.RuneLit:
		// Its code point, said to be an Int32: a numeral alone would be of
		// whatever type it meets, or a Nat.
		return fmt.Sprintf("(%d : Int32)", e.Value), "Int32", nil
	case *ast.FloatLit:
		s := strconv.FormatFloat(e.Value, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s, "Float", nil
	case *ast.StringLit:
		return t.e.bytesLit(e.Value), t.e.bytes, nil
	case *ast.BoolLit:
		return strconv.FormatBool(e.Value), "Bool", nil
	case *ast.ResultExpr:
		if t.result == "" {
			return "", "", unsup("the returned value is used where there is none")
		}
		rt, _ := t.e.leanType(t.e.info.FuncTypes[t.fn.Name].Return)
		if parent > precApp && strings.Contains(t.result, " ") {
			return "(" + t.result + ")", rt, nil
		}
		return t.result, rt, nil
	case *ast.Ident:
		if t.e.info.VariantRefs[e] {
			return t.variantValue(e)
		}
		if vt, ok := t.vars[e.Name]; ok {
			if types.IsHeldError(t.e.info.ExprTypes[e]) && !t.heldError {
				return "", "", heldErrorUse(e.Name)
			}
			return varRef(varName(e.Name)), vt, nil
		}
		return "", "", unsup("the name %s is not a parameter or a local", e.Name)
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			r, rt, err := t.expr(e.Right, 1000)
			if err == nil && rt != "Bool" {
				// Whisker reads `!x` of an int as whether x is zero; Lean's `!`
				// takes a Bool only.
				return "", "", unsup("the operand of ! in %s is not a bool", shown(e))
			}
			// Lean reads !p == q as !(p == q), which is the same Bool, so it is
			// left as it is: a proof file records the text of a statement.
			return wrap("!"+r, 1000), "Bool", err
		}
		if lit, ok := e.Right.(*ast.IntLit); ok {
			return "(-" + strconv.FormatInt(lit.Value, 10) + ")", "", nil
		}
		r, rt, err := t.expr(e.Right, 1000)
		if err != nil {
			return "", "", err
		}
		kind := intKindOf(t.e.info.ExprTypes[e])
		if t.untyped(e.Right) {
			switch rt {
			case "Int":
				kind = signedInt
			case "Float":
			default:
				return "", "", unsup("the operand of %s is not known to be a number the operator takes", shown(e))
			}
		}
		if _, ok := valueOf(e.Right).(*ast.MatchExpr); ok && rt == "" && kind == signedInt {
			// Lean would read numerals under `-` alone as Nats, which have none.
			r, rt = "("+r+" : Int)", "Int"
		}
		if strings.HasPrefix(r, "-") {
			// `--x` is a comment to Lean.
			r = "(" + r + ")"
		}
		if kind == signedInt {
			// -x of the smallest Int does not fit.
			t.st.check(r+" == "+minInt, "overflow")
		}
		return wrap("-"+r, 1000), rt, nil
	case *ast.BinaryExpr:
		if t.e.info.GoErrorIs[e] {
			return t.errorIs(e, parent)
		}
		op, ok := binOps[e.Op]
		if !ok {
			return "", "", unsup("the operator in %s is not supported", shown(e))
		}
		p := binPrec(e.Op)
		kind := intKindOf(t.e.info.ExprTypes[e])
		divides := e.Op == token.SLASH || e.Op == token.PERCENT
		lp, rp := operandPrecs(p)
		unknown := t.untyped(e.Left) || t.untyped(e.Right)
		if (kind == signedInt || unknown) && divides {
			// Int.tdiv and Int.tmod take their operands as arguments.
			lp, rp = precAtom, precAtom
		}
		l, lt, err := t.expr(e.Left, lp)
		if err != nil {
			return "", "", err
		}
		// The right side of && and || runs only when the left does not
		// settle the answer, so what can stop in it stops only then.
		var r, rt string
		rpre := t.st.aside(func() { r, rt, err = t.expr(e.Right, rp) })
		if err != nil {
			return "", "", err
		}
		if (e.Op == token.EQ || e.Op == token.NEQ) && (t.comparesDict(e.Left, lt) || t.comparesDict(e.Right, rt)) {
			return "", "", unsup("%s compares a Dict, or a value that holds one, which stops the program", shown(e))
		}
		if e.Op == token.EQ || e.Op == token.NEQ {
			if err := t.errorsCompared(e, e.Left, lt, e.Right, rt); err != nil {
				return "", "", err
			}
		}
		if unknown {
			of, err := t.settle(e, lt, rt)
			if err != nil {
				return "", "", err
			}
			lt, rt = of, of
			switch of {
			case "Int":
				kind = signedInt
			case "Nat":
				kind = unsignedInt
			default:
				kind = notInt
			}
		} else if err := t.agree(e, lt, rt); err != nil {
			return "", "", err
		}
		if len(rpre) > 0 && (e.Op == token.AND || e.Op == token.OR) {
			sub := t.st.monadic(rpre, r)
			m, first := t.st.branch(l, sub, t.st.pureName()+" false"), e.Right
			if e.Op == token.OR {
				first = e
				m = t.st.branch(l, t.st.pureName()+" true", sub)
			}
			n := t.bindValue(m, "Bool", first)
			if first != e && t.misleads[first] {
				t.misleads[e] = true
			}
			return n, "Bool", nil
		}
		t.st.pre = append(t.st.pre, rpre...)
		// A divisor with no type Lean can see in a check of its own (a
		// literal) would be read as a Nat there; it is given the checker's
		// type.
		d := r
		if divides && kind != notInt && rt == "" {
			if dt := t.typeOf(e.Right); dt != "" {
				d = fmt.Sprintf("(%s : %s)", r, dt)
			}
		}
		if divides && kind != notInt && !nonZeroLiteral(e.Right) {
			t.st.check(d+" == 0", "divByZero")
		}
		if divides && kind == notInt {
			// A run stops on a Float divided by zero too, where Lean's Float
			// gives an infinity or a NaN as IEEE 754 does. Lean's == takes
			// -0.0 for a zero, as a run does.
			if lt != "Float" && rt != "Float" {
				return "", "", unsup("the type of the numbers in %s is not known", shown(e))
			}
			if !nonZeroLiteral(e.Right) {
				t.st.check(d+" == 0.0", "divByZero")
			}
		}
		if kind != notInt && lt == "" && rt == "" {
			// Literals alone would be Nat's to Lean, where `1 - 2` is 0.
			lt = kind.lean()
			l = fmt.Sprintf("(%s : %s)", l, lt)
		}
		if kind != notInt {
			if term, ok := t.arith(e, kind, l, r, d); ok {
				return wrap(term, precApp), kind.lean(), nil
			}
		}
		if lt == t.e.bytes || rt == t.e.bytes {
			switch e.Op {
			case token.PLUS:
				op = "++"
			case token.EQ, token.NEQ:
			default:
				return "", "", unsup("the operator in %s is not supported on strings", shown(e))
			}
		}
		if e.Op == token.EQ || e.Op == token.NEQ {
			l, r = t.comparedTuple(e.Left, l), t.comparedTuple(e.Right, r)
		}
		if of := t.typeOf(e.Left); of != "" && lt == "" && rt == "" && (negativeMeets(e.Left, r) || negativeMeets(e.Right, l)) {
			l = fmt.Sprintf("(%s : %s)", l, of)
		}
		typ := lt
		if typ == "" {
			typ = rt
		}
		switch e.Op {
		case token.EQ, token.NEQ, token.LT, token.GT, token.LTE, token.GTE, token.AND, token.OR:
			typ = "Bool"
		default:
			if kind != notInt {
				typ = kind.lean()
			}
		}
		return wrap(l+" "+op+" "+r, p), typ, nil
	case *ast.MemberExpr:
		if _, ok := t.e.info.GoSentinels[e]; ok {
			return "", "", heldErrorUse(shown(e))
		}
		if field, fieldType, why, ok := t.goField(e, parent); ok {
			return field, fieldType, why
		}
		if field, fieldType, why, ok := t.field(e); ok {
			return field, fieldType, why
		}
	case *ast.UpdateExpr:
		return t.update(e)
	case *ast.CallExpr:
		if m, method, ok := t.goMember(e); ok {
			return t.goCall(e, m, method, parent)
		}
		id, ok := e.Fn.(*ast.Ident)
		if !ok {
			if m, isMember := e.Fn.(*ast.MemberExpr); isMember {
				if member, runs := t.e.info.GoRun[m]; runs {
					return "", "", unsup("it calls %s, %s", shown(e.Fn), t.e.info.NotRead(member))
				}
			}
			return "", "", unsup("a call of %s is not supported", shown(e.Fn))
		}
		if term, typ, err, isBuiltin := t.builtin(e, id, parent); isBuiltin {
			return term, typ, err
		}
		if term, typ, err, isCtor := t.construct(e, id, parent); isCtor {
			return term, typ, err
		}
		callee, ok := t.e.funcs[id.Name]
		if !ok || !t.e.info.FuncRefs[id] {
			return "", "", unsup("it calls %s, which is not a function it can see", id.Name)
		}
		if callee.Effect {
			return "", "", unsup("it calls %s, which has side effects", id.Name)
		}
		if len(e.Args) != len(callee.Params) {
			return "", "", unsup("the call %s is not fully applied", shown(e))
		}
		t.b.calls[id.Name] = true
		if id.Name == t.fn.Name {
			t.b.recursive = true
		}
		parts := []string{name(id.Name)}
		ft := t.e.info.FuncTypes[id.Name]
		for i, a := range e.Args {
			s, got, err := t.expr(a, precAtom)
			if err != nil {
				return "", "", err
			}
			if t.dicts && i < len(ft.Params) {
				want, _ := t.e.leanType(ft.Params[i])
				if err := t.sink(a, got, want); err != nil {
					return "", "", err
				}
			}
			parts = append(parts, s)
		}
		rt, _ := t.e.leanType(ft.Return)
		if t.property && len(callee.Requires)+len(callee.Ensures) > 0 {
			return t.contractedCall(callee, parts[1:], rt)
		}
		t.checkRequires(callee, parts[1:])
		if t.e.stops[id.Name] {
			return t.st.bind(t.st.lift(strings.Join(parts, " "), t.e.run[id.Name]), rt), rt, nil
		}
		return wrap(strings.Join(parts, " "), precApp), rt, nil
	case *ast.MatchExpr:
		return t.match(e, parent)
	case *ast.IfStmt:
		return t.ifValue(e, parent)
	case *ast.BlockExpr:
		return t.blockValue(e, parent)
	case *ast.IndexExpr:
		return t.index(e)
	case *ast.MapLit:
		return t.mapLit(e, parent)
	case *ast.TupleLit:
		parts := make([]string, len(e.Elems))
		lits := make([]string, len(e.Elems))
		unknown := false
		for i, el := range e.Elems {
			s, got, err := t.expr(el, 0)
			if err != nil {
				return "", "", err
			}
			parts[i] = s
			lits[i] = atom(litType(el, got))
			unknown = unknown || t.untyped(el)
		}
		typ := t.typeOf(e)
		if unknown {
			// The checker's tuple says nothing of that element; the terms do.
			if slices.Contains(lits, "") {
				return "", "", unsup("the types of the elements of %s are not known", shown(e))
			}
			typ = strings.Join(lits, " × ")
		} else if tt, ok := types.Unwrap(t.e.info.ExprTypes[e]).(types.TupleType); ok && t.dicts {
			for i, el := range e.Elems {
				if i < len(tt.Elems) {
					want, _ := t.e.leanType(tt.Elems[i])
					if err := t.sink(el, lits[i], atom(want)); err != nil {
						return "", "", err
					}
				}
			}
		}
		return "(" + strings.Join(parts, ", ") + ")", typ, nil
	case *ast.ListLit:
		parts := make([]string, len(e.Items))
		var elem string
		if lt, ok := types.Unwrap(t.e.info.ExprTypes[e]).(types.ListType); ok && t.dicts {
			elem, _ = t.e.leanType(lt.Elem)
		}
		for i, it := range e.Items {
			s, got, err := t.expr(it, 0)
			if err != nil {
				return "", "", err
			}
			if t.untyped(it) && elem == "" {
				return "", "", unsup("the type of the list %s is unknown", shown(e))
			}
			if err := t.sink(it, got, elem); err != nil {
				return "", "", err
			}
			parts[i] = s
		}
		lit := "[" + strings.Join(parts, ", ") + "]"
		// Lean would read a list of numerals as a list of Nat; the checker's
		// type says which list it is. The checker leaves the elements of an
		// empty list unknown, and Lean takes them from where it stands: the
		// result of the function, or the other side of ==.
		lt := t.typeOf(e)
		if lt == "" {
			if len(parts) > 0 {
				return "", "", unsup("the type of the list %s is unknown", shown(e))
			}
			return lit, "", nil
		}
		return fmt.Sprintf("(%s : %s)", lit, lt), lt, nil
	}
	return "", "", unsup("the expression %s is not supported", shown(e))
}

// match writes a match as a Lean `match` when its arms are literals and `_`,
// and as a chain of `if`s when they are ranges or have guards, which a Lean
// pattern cannot say.
func (t *fnTranslator) match(e *ast.MatchExpr, parent int) (term, typ string, bad *unsupported) {
	if t.takesApart(e) {
		return t.structuredMatch(e, parent)
	}
	subj, st, err := t.expr(e.Subject, 0)
	if err != nil {
		return "", "", err
	}
	if st == "" {
		// Built from literals alone, the subject has no type Lean can see and
		// would be a Nat, where `1 - 2` is 0; it is given the checker's type.
		if ty, ok := t.e.info.ExprTypes[e.Subject]; ok {
			if lt, why := t.e.leanType(ty); why == "" {
				subj = fmt.Sprintf("(%s : %s)", subj, lt)
				st = lt
			}
		}
	}
	if t.comparesDict(e.Subject, st) && slices.ContainsFunc(e.Arms, func(a ast.MatchArm) bool {
		_, all := a.Pattern.(*ast.WildcardPattern)
		return !all
	}) {
		return "", "", unsup("its match compares a Dict, or a value that holds one, which stops the program")
	}
	if err := t.patternsAgree(e, st); err != nil {
		return "", "", err
	}
	simple := true
	for _, a := range e.Arms {
		switch p := a.Pattern.(type) {
		case *ast.LiteralPattern:
			// A name or an expression in a pattern is compared with the subject
			// in Whisker, where Lean would bind it; only a literal is a pattern.
			if !isLeanLiteral(p.Value) {
				simple = false
			}
			if st != "" && neverMatches(p.Value, st) {
				return "", "", otherInt(p.Value, st)
			}
			if st != "" && !fitsLean(p.Value, st) {
				return "", "", unsup("a match pattern %s does not fit the type %s of what is matched", shown(p.Value), st)
			}
		case *ast.WildcardPattern:
		case *ast.RangePattern:
			simple = false
			for _, bound := range []ast.Expr{p.Low, p.High} {
				if st != "" && neverMatches(bound, st) {
					return "", "", otherInt(bound, st)
				}
			}
			if st != "" && (!fitsLean(p.Low, st) || !fitsLean(p.High, st)) {
				return "", "", unsup("a match range %s..%s has a bound that does not fit the type %s of what is matched", shown(p.Low), shown(p.High), st)
			}
		default:
			if _, ok := a.Pattern.(*ast.TuplePattern); ok {
				return "", "", unsup("a tuple pattern is not supported: tuples are not something Lean export can say")
			}
			return "", "", unsup("a match pattern (%T) that is not a literal, a range or _ is not supported", a.Pattern)
		}
		if a.Guard != nil {
			simple = false
		}
	}
	if simple {
		subj = t.withType(e.Subject, subj)
		var pats []string
		var arms armBodies
		for _, a := range e.Arms {
			pat := "_"
			if lp, ok := a.Pattern.(*ast.LiteralPattern); ok {
				p, _, err := t.expr(lp.Value, 0)
				if err != nil {
					return "", "", err
				}
				pat = p
			}
			bt, err := arms.add(t, a.Body)
			if err != nil {
				return "", "", err
			}
			if typ == "" {
				typ = bt
			}
			pats = append(pats, pat)
		}
		if err := t.armsAgree(e, &arms); err != nil {
			return "", "", err
		}
		bodies := arms.written(t)
		if t.st.oneLine {
			for i, body := range bodies[:len(bodies)-1] {
				// The arms of a match in it are no further in than these are.
				if strings.Contains(body, "\n") && endsInMatch(body) {
					bodies[i] = "(" + body + ")"
				}
			}
			closeArms(bodies)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "match %s with", subj)
		for i, pat := range pats {
			fmt.Fprintf(&b, "\n| %s => %s", pat, bodies[i])
		}
		return arms.result(t, e, b.String(), typ, parent)
	}

	// The subject is named once, so that it is worked out once, under a name
	// that nothing the function binds already has.
	binder := "__s"
	for t.nameTaken(binder) {
		binder += "_"
	}
	var conds []string
	var arms armBodies
	for _, a := range e.Arms {
		// A pattern is worked out only when its arm is tried, after the arms
		// before it failed: what in it can stop is done there and nowhere else.
		var cond string
		var err *unsupported
		// A name or an expression as a pattern is compared with the subject
		// as == compares them.
		if p, ok := a.Pattern.(*ast.LiteralPattern); ok {
			if cerr := t.errorsCompared(p.Value, e.Subject, st, p.Value, ""); cerr != nil {
				return "", "", cerr
			}
		}
		arms.tests = append(arms.tests, t.st.aside(func() { cond, err = t.patternTest(a.Pattern, binder) }))
		if err != nil {
			return "", "", err
		}
		if a.Guard != nil {
			var g string
			g, err = t.guard(a.Guard, 36)
			if err != nil {
				return "", "", err
			}
			if cond == "true" {
				cond = g
			} else {
				cond = fmt.Sprintf("(%s) && %s", cond, g)
			}
		}
		bt, err := arms.add(t, a.Body)
		if err != nil {
			return "", "", err
		}
		if typ == "" {
			typ = bt
		}
		conds = append(conds, cond)
	}
	if len(conds) == 0 || conds[len(conds)-1] != "true" {
		return "", "", unsup("its match must end with an arm that matches everything (_)")
	}
	if err := t.armsAgree(e, &arms); err != nil {
		return "", "", err
	}
	bodies := arms.written(t)
	out := bodies[len(bodies)-1]
	for i := len(conds) - 2; i >= 0; i-- {
		if arms.stops() {
			out = t.st.branch(conds[i], bodies[i], out)
			if len(arms.tests[i]) > 0 {
				out = t.st.then(arms.tests[i], out)
			}
			continue
		}
		out = fmt.Sprintf("if %s then %s else %s", conds[i], bodies[i], out)
	}
	return arms.result(t, e, t.st.letIn(binder, subj)+out, typ, parent)
}

// comparedTuple is term, which the operand e of == is written as: Lean does not
// tell one operand the type of the other, so a tuple with a proposition in it
// is said to be of Bools, unless it is a name bound with its type.
func (t *fnTranslator) comparedTuple(e ast.Expr, term string) string {
	if _, ok := types.Unwrap(t.e.info.ExprTypes[e]).(types.TupleType); ok && holdsOrder(e) && strings.Contains(term, " ") {
		return t.withType(e, term)
	}
	return term
}

// negativeMeets reports whether e is a match on numerals alone, which Lean
// takes for Nats, and other, which it is compared with, has a negative one.
func negativeMeets(e ast.Expr, other string) bool {
	_, ok := valueOf(e).(*ast.MatchExpr)
	return ok && strings.Contains(other, "(-")
}

// patternTest writes the test of a literal or a range pattern on the
// subject's name: "true" for _, which matches everything.
func (t *fnTranslator) patternTest(p ast.Pattern, binder string) (string, *unsupported) {
	switch p := p.(type) {
	case *ast.LiteralPattern:
		lit, _, err := t.expr(p.Value, 51)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s == %s", binder, lit), nil
	case *ast.RangePattern:
		lo, _, err := t.expr(p.Low, 51)
		if err != nil {
			return "", err
		}
		hi, _, err := t.expr(p.High, 51)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%s <= %s && %s <= %s", lo, binder, binder, hi), nil
	}
	return "true", nil
}

// guard writes the guard of a match arm, which cannot stop: what it does
// would come between the arms, where nothing can be done.
func (t *fnTranslator) guard(g ast.Expr, parent int) (string, *unsupported) {
	var s string
	var err *unsupported
	pre := t.st.aside(func() { s, _, err = t.expr(g, parent) })
	if err == nil && len(pre) > 0 {
		err = unsup("the guard %s can stop, which is not written", shown(g))
	}
	return s, err
}

// armBodies are the bodies of a match's arms, each with what it does before
// its value, which only the arm taken does. tests holds, where the arms are a
// chain of tests, what each arm's pattern does before it is tested, which
// only an arm tried does.
type armBodies struct {
	// lits are the Lean types of the arms' values, "" where unknown.
	lits  []string
	terms []string
	pres  [][]step
	tests [][]step
}

// add writes the body of an arm and answers its type.
func (a *armBodies) add(t *fnTranslator, body ast.Expr) (string, *unsupported) {
	var term, typ string
	var err *unsupported
	pre := t.st.aside(func() { term, typ, err = t.expr(body, 1) })
	a.terms = append(a.terms, term)
	a.lits = append(a.lits, litType(valueOf(body), typ))
	a.pres = append(a.pres, pre)
	return typ, err
}

// stops reports whether an arm can stop, which makes the whole match a term
// of an Except.
func (a *armBodies) stops() bool {
	for _, p := range slices.Concat(a.pres, a.tests) {
		if len(p) > 0 {
			return true
		}
	}
	return false
}

// written answers the arms' bodies: their values, or, when an arm can stop,
// each a term of an Except.
func (a *armBodies) written(t *fnTranslator) []string {
	if !a.stops() {
		return a.terms
	}
	out := make([]string, len(a.terms))
	for i, term := range a.terms {
		out[i] = t.st.monadic(a.pres[i], term)
	}
	return out
}

// result answers a match written as m: the term itself, or, when an arm can
// stop, the name what it gives is bound to.
func (a *armBodies) result(t *fnTranslator, e ast.Expr, m, typ string, parent int) (term, ty string, u *unsupported) {
	if a.stops() {
		return t.bindValue(m, typ, e), typ, nil
	}
	if parent > 0 {
		m = "(" + m + ")"
	}
	return m, typ, nil
}

// nameTaken reports whether a name is one the function binds or calls, which a
// name made up for the translation must not hide.
func (t *fnTranslator) nameTaken(n string) bool {
	if _, bound := t.vars[n]; bound {
		return true
	}
	if t.locals[n] {
		return true
	}
	_, fn := t.e.funcs[n]
	return fn
}

// boundNames lists every name a run of statements binds, at any depth, a name
// a pattern or a lambda binds included, so a name made up outside a branch is
// not hidden by one bound inside it.
func boundNames(stmts []ast.Stmt, into map[string]bool) {
	for _, stmt := range stmts {
		for n := range ast.Preorder(stmt) {
			switch s := n.(type) {
			case *ast.VarStmt:
				into[s.Name] = true
			case *ast.BindPattern:
				into[s.Name] = true
			case *ast.LambdaExpr:
				for _, p := range s.Params {
					into[p.Name] = true
				}
			}
		}
	}
}

// clauseBinds answers the names a clause of a contract binds, in a pattern or
// as a lambda's parameters, as boundNames does for a body.
func clauseBinds(x ast.Expr) map[string]bool {
	into := map[string]bool{}
	boundNames([]ast.Stmt{&ast.ExprStmt{Expr: x}}, into)
	return into
}

// hidesCall reports whether a name bound inside an ensures clause is fn's or
// one of its parameters': a name that the application of fn to its
// parameters, written for `result` where it is bound, would take for the
// bound one.
func hidesCall(fn *ast.FuncStmt, bound map[string]bool) bool {
	if bound[fn.Name] {
		return true
	}
	for _, p := range fn.Params {
		if bound[p.Name] {
			return true
		}
	}
	return false
}

// rangeBound is the statement that every integer, string and list inside the
// value v of type t is in the range a Whisker one holds: an Int between -2^63
// and 2^63, a UInt below 2^64, a String shorter than maxStr bytes, a List
// shorter than maxStr elements; or "" when t holds none. signed says whether an Int is among them. A tuple is bounded part by part (a tuple of Lean is a pair nested to
// the right, so the parts are v.1, v.2.1 and so on), and a List by `∀ e ∈ v`,
// where fresh names the bound variable. depth keeps the variables of lists
// inside lists apart. A struct of Go is bounded field by field (see goBound),
// and so is a type of the program, a sum type variant by variant (see
// dataBound).
func (e *exporter) rangeBound(t types.Type, v, maxStr string, fresh func() string, depth int) (bound string, signed bool) {
	switch tt := types.Unwrap(t).(type) {
	case types.IntType:
		return fmt.Sprintf("%s ≤ %s ∧ %s < %s", minInt, v, v, maxInt), true
	case types.UIntType:
		return v + " < " + maxUInt, false
	case types.StringType:
		// A string of the program is shorter than the largest Go int; a list
		// of Lean can be any length.
		return v + ".length < " + maxStr, false
	case types.TupleType:
		var parts []string
		for i, el := range tt.Elems {
			// The last part is the whole rest of the pair, and the others its first.
			path := v + strings.Repeat(".2", i)
			if i < len(tt.Elems)-1 {
				path += ".1"
			}
			b, s := e.rangeBound(el, path, maxStr, fresh, depth)
			if b == "" {
				continue
			}
			if strings.Contains(b, "∀") && len(tt.Elems) > 1 {
				b = "(" + b + ")"
			}
			signed = signed || s
			parts = append(parts, b)
		}
		if len(parts) > 1 {
			// An Int's bound is itself a conjunction.
			for i, b := range parts {
				if strings.Contains(b, "∧") && !strings.HasPrefix(b, "(") {
					parts[i] = "(" + b + ")"
				}
			}
		}
		return strings.Join(parts, " ∧ "), signed
	case types.MapType:
		// What a program can see of a dict is what is under its keys, which
		// Membership in Whisker.Dict says: each such value is bounded. A
		// Lean value of the type holds more than that, entries another one
		// hides, of which nothing is asked.
		x := fresh() + strings.Repeat("'", depth)
		if b, s := e.rangeBound(tt.Val, x, maxStr, fresh, depth+1); b != "" {
			return fmt.Sprintf("∀ %s ∈ %s, %s", x, v, b), s
		}
	case types.ListType:
		// A list of the program is a Go slice, so shorter than the largest
		// Go int too.
		// Each element of a Whisker list takes memory.
		length := v + ".length < " + maxStr
		x := fresh() + strings.Repeat("'", depth)
		if b, s := e.rangeBound(tt.Elem, x, maxStr, fresh, depth+1); b != "" {
			return fmt.Sprintf("%s ∧ ∀ %s ∈ %s, %s", length, x, v, b), s
		}
		return length, false
	case types.GoType:
		if s, ok := e.goStructs[tt.Pkg+"."+tt.Name]; ok && s.why == "" && tt.Pointee == nil {
			return e.goBound(s.t, v, maxStr, fresh, depth, map[string]bool{}), false
		}
	case types.StructType, types.SumType, types.NewType:
		return e.dataBound(tt, v, maxStr, fresh, depth)
	}
	return "", false
}

// goBound is rangeBound of a value of a Go type the file writes: each string
// in it, in a field of a struct, nested ones too, behind a pointer (an
// Option, by `∀ e ∈ v`), or in a slice, an array or a map (by `∀ e ∈ v`, and
// the key and the value of each entry of a map), is shorter than maxStr
// bytes, and so is each slice and each map, whose len is a Go int; an array
// is of the length of its type, and the entries of a map are sorted by key
// with no key twice, as a map is written (see goslice.go). Its integers keep
// their Go width, which bounds them. A struct met again inside itself is not
// gone into, as its bound would have no end; seen holds the structs around v.
func (e *exporter) goBound(t goreader.Type, v, maxStr string, fresh func() string, depth int, seen map[string]bool) string {
	switch t.Kind {
	case goreader.String:
		if !t.Bytes {
			return v + ".length < " + maxStr
		}
	case goreader.Struct:
		if seen[t.Key] {
			return ""
		}
		seen[t.Key] = true
		defer delete(seen, t.Key)
		var parts []string
		for _, f := range t.Fields {
			if b := e.goBound(f.Type, v+"."+goIdent(f.Name), maxStr, fresh, depth, seen); b != "" {
				parts = append(parts, b)
			}
		}
		if len(parts) > 1 {
			for i, b := range parts {
				if strings.Contains(b, "∀") {
					parts[i] = "(" + b + ")"
				}
			}
		}
		return strings.Join(parts, " ∧ ")
	case goreader.PointerKind:
		x := fresh() + strings.Repeat("'", depth)
		if b := e.goBound(*t.Elem, x, maxStr, fresh, depth+1, seen); b != "" {
			return fmt.Sprintf("∀ %s ∈ %s, %s", x, v, b)
		}
	case goreader.SliceKind, goreader.ArrayKind:
		parts := []string{v + ".length < " + maxStr}
		if t.Kind == goreader.SliceKind && noSize(*t.Elem) {
			// A slice of elements of no size may be as long as a len says.
			parts[0] = v + ".length < " + e.fullBound()
		}
		if t.Kind == goreader.ArrayKind {
			parts[0] = fmt.Sprintf("%s.length = %d", v, t.Len)
		}
		x := fresh() + strings.Repeat("'", depth)
		if b := e.goBound(*t.Elem, x, maxStr, fresh, depth+1, seen); b != "" {
			parts = append(parts, fmt.Sprintf("∀ %s ∈ %s, %s", x, v, b))
		}
		return strings.Join(parts, " ∧ ")
	case goreader.MapKind:
		l := fresh() + strings.Repeat("'", depth)
		x := fresh() + strings.Repeat("'", depth+1)
		parts := []string{l + ".length < " + maxStr, fmt.Sprintf("%s.Pairwise (fun a b => a.1 < b.1)", l), x + ".1.length < " + maxStr}
		if b := e.goBound(*t.Elem, x+".2", maxStr, fresh, depth+2, seen); b != "" {
			parts = append(parts, b)
		}
		return fmt.Sprintf("∀ %s ∈ %s, %s ∧ %s ∧ ∀ %s ∈ %s, %s", l, v, parts[0], parts[1], x, l, strings.Join(parts[2:], " ∧ "))
	}
	return ""
}

// noSize reports whether a value of the Go type t takes no memory: a struct
// of no fields but such ones, or an array of none or of such elements.
func noSize(t goreader.Type) bool {
	switch t.Kind {
	case goreader.Struct:
		return !slices.ContainsFunc(t.Fields, func(f goreader.Field) bool { return !noSize(f.Type) })
	case goreader.ArrayKind:
		return t.Len == 0 || noSize(*t.Elem)
	}
	return false
}

// isLeanLiteral reports whether a pattern's value is a literal Lean can match.
func isLeanLiteral(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.IntLit, *ast.UIntLit, *ast.BoolLit, *ast.StringLit, *ast.RuneLit:
		return true
	case *ast.UnaryExpr:
		_, ok := e.Right.(*ast.IntLit)
		return ok && e.Op == token.MINUS
	}
	return false
}

// fitsLean reports whether an integer literal in a pattern is a value the Lean
// type of what is matched can hold. Whisker compares it with the subject exactly,
// and Lean would wrap it into the type's width, so one that does not fit is
// refused.
func fitsLean(e ast.Expr, typ string) bool {
	var bits int
	signed := false
	switch typ {
	case "Int8":
		bits, signed = 8, true
	case "Int16":
		bits, signed = 16, true
	case "Int32":
		bits, signed = 32, true
	case "Int64":
		bits, signed = 64, true
	case "UInt8":
		bits = 8
	case "UInt16":
		bits = 16
	case "UInt32":
		bits = 32
	case "UInt64":
		bits = 64
	default:
		return true
	}
	var v int64
	neg := false
	switch e := e.(type) {
	case *ast.IntLit:
		v = e.Value
	case *ast.UnaryExpr:
		lit, ok := e.Right.(*ast.IntLit)
		if !ok || e.Op != token.MINUS {
			return true
		}
		v, neg = lit.Value, true
	default:
		return true
	}
	switch {
	case neg && !signed:
		return v == 0
	case neg:
		return bits == 64 || v <= int64(1)<<(bits-1)
	case bits == 64:
		return !signed || v >= 0
	case signed:
		return v < int64(1)<<(bits-1)
	}
	return v < int64(1)<<bits
}

// def writes one function.
func (e *exporter) def(n string, b *body) string {
	var head strings.Builder
	if !b.goDef && b.requiresOf == nil {
		n = name(n)
	}
	fmt.Fprintf(&head, "def %s", n)
	// A parameter hides Lean's name from the types after it.
	hidden := e.hiddenIn(n)
	bound := map[string]bool{}
	for _, p := range b.params {
		fmt.Fprintf(&head, " (%s : %s)", varName(p.name), e.rooted(e.typeAfter(p.typ, bound), hidden))
		bound[varName(p.name)] = true
		if v := varName(p.name); e.fromRoot(v) != "" {
			hidden[v] = true
		}
	}
	term := e.qualified(n, b)
	ret := e.typeAfter(b.ret, bound)
	measure := ""
	if b.measure != "" {
		measure = b.measure + "\n"
	}
	if b.run {
		head.WriteString(e.rooted(fmt.Sprintf(" : %s.Run %s", e.lang, atom(ret)), hidden) + " := do")
		if b.fixpoint {
			measure = "partial_fixpoint\n"
		}
		return head.String() + "\n" + indent(term) + "\n" + measure
	}
	if b.monadic {
		head.WriteString(e.rooted(fmt.Sprintf(" : Except %s %s", e.defect, atom(ret)), hidden) + " := do")
		held, failed := "__h", "__e"
		for e.funcs[held] != nil || mentionsAny(term, []string{held, failed}) {
			held, failed = held+"_", failed+"_"
		}
		return head.String() + "\n" + indent(nest(term, held, failed)) + "\n" + measure
	}
	head.WriteString(e.rooted(" : "+ret, hidden) + " :=")
	if !strings.Contains(term, "\n") {
		return head.String() + " " + term + "\n" + measure
	}
	return head.String() + "\n" + indent(term) + "\n" + measure
}

// theorems writes the contract of fn as theorems: one per ensures clause, with
// every requires clause a hypothesis and the clause's `result` the application
// of the function to its parameters. The reason comes back instead when a
// clause cannot be written, or calls a function that was not exported. stops
// says whether the theorems speak of a defect, which the file then declares.
//
// A function that can stop is stated to give `.ok`, with the clause holding of
// what it gives, and anything else is False: so a proof of the theorem shows
// that the function does not stop on its requires. A clause that can stop is
// worked out in Except too, and holds where it gives `.ok true`.
//
// taken holds the names a theorem or a hypothesis must not have: the
// definitions, the types, and the theorems written so far; used gathers the
// types of the program the theorems written use, which the file declares.
func (e *exporter) theorems(fn *ast.FuncStmt, bodies map[string]*body, taken, used map[string]bool) (thms []theorem, stops bool, calls map[string]bool, reason string) {
	calls = map[string]bool{}
	if len(fn.Ensures) == 0 {
		return nil, false, calls, ""
	}
	// The types the clauses use are declared only when the theorems are
	// written.
	mine := map[string]bool{}
	e.using = mine
	defer func() { e.using = nil }()
	b := bodies[fn.Name]
	var binders strings.Builder
	args := []string{name(fn.Name)}
	vars := map[string]string{}
	local := map[string]bool{}
	for _, p := range b.params {
		fmt.Fprintf(&binders, " (%s : %s)", varName(p.name), e.typeAfter(p.typ, local))
		args = append(args, varRef(varName(p.name)))
		vars[p.name] = p.typ
		local[p.name] = true
	}
	call := strings.Join(args, " ")
	stops = e.stops[fn.Name]
	// The names each ensures clause binds, in a pattern or as a lambda's
	// parameters: where `result` is written inside one of them, it must not
	// be taken for the name bound there.
	inner := make([]map[string]bool, len(fn.Ensures))
	innerAll := map[string]bool{}
	for i, en := range fn.Ensures {
		inner[i] = clauseBinds(en)
		maps.Copy(innerAll, inner[i])
	}
	// What the function gives, when it can stop, is named in a match of
	// its own, so that it hides neither a parameter nor a function, nor is
	// hidden by a name a clause binds.
	resultName := "result"
	for local[resultName] || taken[resultName] || innerAll[resultName] {
		resultName += "_"
	}

	// clauseStops says that the last clause written can stop, and clauseCalls
	// holds what it calls.
	clauseStops := false
	var clauseCalls map[string]bool
	clause := func(x ast.Expr, result string) (string, string) {
		clauseStops = false
		var t *fnTranslator
		var s, typ string
		var err *unsupported
		write := func(inRun bool) {
			t = e.newTranslator(fn, maps.Clone(vars), result)
			t.st.oneLine = true
			t.st.inRun = inRun
			// The names the clause binds are its locals, as a body's are: an arm
			// is written after its names are out of scope again, and what it
			// writes must not be hidden by them.
			maps.Copy(t.locals, clauseBinds(x))
			s, typ, err = t.expr(x, 0)
			if err == nil {
				err = t.boolCond(x, typ)
			}
		}
		write(false)
		// A clause that calls a definition of Run is worked out in Run too.
		inRun := err == nil && slices.ContainsFunc(slices.Collect(maps.Keys(t.b.calls)), func(c string) bool { return e.run[c] })
		if inRun {
			if why := e.runHidden(local["Run"] || clauseBinds(x)["Run"]); why != "" {
				return "", "its contract: " + why
			}
			write(true)
		}
		if err != nil {
			return "", "its contract: " + err.reason
		}
		clauseCalls = t.b.calls
		for _, c := range slices.Sorted(maps.Keys(t.b.calls)) {
			calls[c] = true
			if _, ok := bodies[c]; !ok && !e.modelOK(c) {
				if g, ok := e.requiresOf[c]; ok {
					if _, written := bodies[g]; written {
						return "", fmt.Sprintf("its contract calls %s, whose requires cannot be written", g)
					}
					continue
				}
				return "", fmt.Sprintf("its contract calls %s, which cannot be exported", e.modelName(c))
			}
		}
		if pre := t.st.take(); len(pre) > 0 {
			stops, clauseStops = true, true
			if inRun {
				// It ends, and gives true.
				s = fmt.Sprintf("Run.Ends (%s) (· = true)", t.st.finish(pre, s))
			} else {
				s = fmt.Sprintf("((%s) : Except %s Bool) = .ok true", t.st.finish(pre, s), e.defect)
			}
		}
		return e.fromNamespace(s, b.params, "", t.b.calls), ""
	}

	// A hypothesis is named so that it hides neither a parameter nor a function.
	hyp := func(i int) string {
		n := fmt.Sprintf("h%d", i)
		for local[n] || taken[n] {
			n += "_"
		}
		return n
	}
	var hyps strings.Builder
	ranges, why := e.bounds(b.params, local, taken)
	if why != "" {
		return nil, false, calls, why
	}
	hyps.WriteString(ranges)
	for i, r := range fn.Requires {
		s, why := clause(r, "")
		if why != "" {
			return nil, false, calls, why
		}
		fmt.Fprintf(&hyps, " (%s : %s)", hyp(i+1), unmarked.Replace(s))
	}
	// calls holds what the requires clauses name, and nothing else yet.
	if stricterReached(calls, bodies, e.stricterModels) {
		return nil, false, calls, reasonStricter
	}
	// A theorem that reaches Go code with a loop or a make assumes shorter
	// lengths (see lengthBound): through the function, its requires, or the
	// clause it states.
	long := func(n string, b *body) bool { return b.makes || e.isGoLoop(n) }
	roots := maps.Clone(calls)
	roots[fn.Name] = true
	allLong := reaches(roots, bodies, long)
	var out []theorem
	for i, en := range fn.Ensures {
		clauseCalls = nil
		var s, why string
		switch {
		case e.run[fn.Name]:
			// The function ends, without stopping, with what the clause holds
			// of: one that does not end has no such theorem.
			if why = e.runHidden(local["Run"] || innerAll["Run"]); why != "" {
				break
			}
			s, why = clause(en, resultName)
			s = fmt.Sprintf("Run.Ends (%s) (fun %s => %s)", call, resultName, flat(s))
		case e.stops[fn.Name]:
			s, why = clause(en, resultName)
			// The clause is one arm of a match, so it is put in parentheses
			// on the arm's line: an arm of a match in it would otherwise take
			// the .error arm as its own.
			s = fmt.Sprintf("match %s with | .ok %s => %s | .error _ => False", call, resultName, paren(flat(s)))
		case hidesCall(fn, inner[i]):
			// The clause binds the function's name or a parameter's, as a
			// lambda's parameter or in a pattern, where `result` may be
			// written: the application written there would take that name
			// for the one bound, so the value is named outside, first.
			s, why = clause(en, resultName)
			s = fmt.Sprintf("let %s := %s; %s", resultName, call, unmarked.Replace(s))
		default:
			s, why = clause(en, call)
			s = unmarked.Replace(s)
		}
		if why != "" {
			return nil, false, calls, why
		}
		// The theorem is said in English in a comment above it, read off the
		// same clauses (see english): a plain line comment, which Lean and
		// prove's reading of the file pass over.
		//
		// A clause with a requirement ID is named after it, and the comment
		// starts with the ID as it was written, after "requirement ID:", so
		// that no ID makes the comment a marker of a proof file (-- whisker:
		// end); the checker has seen to it that no two IDs give one name. It
		// is never renamed: when a definition has its name, the contract is
		// left out instead. Its theorem is protected: an ID may be a name of
		// Lean's that the statements use (Int, Bool, List), and a theorem of
		// that name in the namespace would be what a later (n : Int) names,
		// where a protected one is reached only by its full name. A clause
		// with none is named by its position, and gives way to any name taken.
		head := "-- " + e.prog.Shown(fn.Pos().File, english(fn, i)) + "\n"
		tn := fmt.Sprintf("%s_ensures_%d", fn.Name, i+1)
		if id := fn.EnsuresID(i); id != "" {
			tn = ast.TheoremName(id)
			if taken[tn] {
				return nil, false, calls, fmt.Sprintf("its requirement ID %q gives the theorem the name %s, which a definition has", id, name(tn))
			}
			head += "protected "
		} else {
			for taken[tn] || e.idNames[tn] {
				tn += "_"
			}
		}
		taken[tn] = true
		bound := e.lengthBound(allLong || reaches(clauseCalls, bodies, long))
		out = append(out, theorem{Theorem{Name: name(tn), Func: fn, Clause: i, Stops: clauseStops},
			fmt.Sprintf("%stheorem %s%s%s : %s := by sorry\n", head, name(tn), binders.String(), strings.ReplaceAll(hyps.String(), lengthMark, bound), strings.ReplaceAll(s, varMark, ""))})
	}
	maps.Copy(used, mine)
	return out, stops, calls, ""
}

// groups orders the exported functions so that each comes after those it
// calls, and gathers mutually recursive ones into one group: the strongly
// connected components of the call graph, callees first.
func (e *exporter) groups(order []string, bodies map[string]*body) [][]string {
	var names []string
	for _, n := range order {
		if _, ok := bodies[n]; ok {
			names = append(names, n)
		}
	}
	index := map[string]int{}
	low := map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var out [][]string
	counter := 0
	var visit func(n string)
	visit = func(n string) {
		counter++
		index[n], low[n] = counter, counter
		stack = append(stack, n)
		onStack[n] = true
		callees := make([]string, 0, len(bodies[n].calls))
		for c := range bodies[n].calls {
			// A model is the library's, not a definition of the file.
			if _, ok := bodies[c]; ok {
				callees = append(callees, c)
			}
		}
		sort.Strings(callees)
		for _, c := range callees {
			if _, seen := index[c]; !seen {
				visit(c)
				low[n] = min(low[n], low[c])
			} else if onStack[c] {
				low[n] = min(low[n], index[c])
			}
		}
		if low[n] == index[n] {
			var comp []string
			for {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[top] = false
				comp = append(comp, top)
				if top == n {
					break
				}
			}
			// Source order inside a group.
			sort.Slice(comp, func(i, j int) bool { return pos(names, comp[i]) < pos(names, comp[j]) })
			out = append(out, comp)
		}
	}
	for _, n := range names {
		if _, seen := index[n]; !seen {
			visit(n)
		}
	}
	return out
}

func pos(names []string, n string) int {
	for i, x := range names {
		if x == n {
			return i
		}
	}
	return -1
}

// modelReason says why a definition that calls Go with a model is left out.
func modelReason(m *checker.GoModel) string {
	return "it uses the model of " + m.Stmt.Target() + ", and export lean reads models in a later version"
}

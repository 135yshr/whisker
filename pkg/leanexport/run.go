package leanexport

import (
	"fmt"
	"slices"
	"strings"

	leanlib "github.com/135yshr/whisker/lean"
	"github.com/135yshr/whisker/pkg/ast"
)

// Whisker.Run (lean.RunModule) is an Except that may not end:
// `ExceptT Defect Option`, whose none is a run that does not end. A definition
// written into it ends in partial_fixpoint where it calls itself, on its own or
// through others: Lean takes it with no proof that it ends, and a theorem
// about it states that it ends (Run.Ends), without stopping, with what the
// ensures holds of. So one of a definition that does not end on an input the
// requires clauses allow cannot be proved.
//
// Only what neither a plain definition nor an Except can say is written so: a
// Go loop with only a condition that holds a loop, a loop inside one, or such
// a loop inside any loop; a call, in a loop, of the function the loop is in,
// directly or through others, which makes the loop and the function call each
// other (mutual, in the file); and what calls a definition of Run, as a Run is
// no value an Except or a plain definition can use. An Except is lifted into
// it (Run.lift), and a check is Run.check, where an `if` in a `do` would leave
// a join point in a proof's goals.

// noteRun says, in a file with a definition or a theorem of Run, what it is.
const noteRun = "-- A definition that gives a Run may not end: none is a run that does not end, `some (.error d)` one that\n" +
	"-- stops and `some (.ok v)` one that returns. A theorem about one states Run.Ends, that it returns: none of\n" +
	"-- them needs a termination proof."

// needRun answers which definitions are written into Run, by what the first
// writing found: the Go functions with a loop only a Run writes, what calls
// one that is, and the loops with only a condition of a Go function that is,
// whose termination would else be asked for on every input. loops holds the
// loops of each Go function.
func needRun(bodies map[string]*body, loops map[string][]string) map[string]bool {
	run := map[string]bool{}
	stops := canStop(bodies)
	for n, b := range bodies {
		if b.needsRun || slices.ContainsFunc(b.runIfStops, func(c string) bool { return stops[c] }) {
			run[n] = true
		}
	}
	for changed := true; changed; {
		changed = false
		add := func(n string) {
			if !run[n] {
				run[n], changed = true, true
			}
		}
		for n, b := range bodies {
			for c := range b.calls {
				if run[c] {
					add(n)
				}
			}
		}
		for owner, own := range loops {
			if !run[owner] {
				continue
			}
			for _, l := range own {
				if b, ok := bodies[l]; ok && b.while {
					add(l)
				}
			}
		}
	}
	return run
}

// noRun says why the file can write no definition of Run, or "": Run is of
// Whisker's Lean library, and the file must declare nothing that would be read
// for it.
func (e *exporter) noRun() string {
	const what = "it needs Run, of Whisker's Lean library, "
	if !e.library {
		return what + "which the file cannot import, since it declares a name the library declares"
	}
	for _, n := range leanlib.RunNames {
		if e.nameDeclared(n) || e.idNames[n] || slices.ContainsFunc(e.goStructOrder, func(s *goStruct) bool {
			return strings.HasSuffix(s.name, "."+n)
		}) {
			return what + "and the file declares " + n + " itself"
		}
	}
	return ""
}

// runHidden says why a definition or a theorem of Run cannot be written where
// it is: the file can write none, or, as bound says, it binds the name Run.
func (e *exporter) runHidden(bound bool) string {
	if e.runWhy == "" && bound {
		return hides("Run")
	}
	return e.runWhy
}

// hides says why what binds n is not written.
func hides(n string) string {
	return fmt.Sprintf("it binds the name %s, which would hide Whisker's %s in Lean: rename it", n, n)
}

// lift writes m, a term of an Except or, when run is set, of Run, as a term of
// what is being written.
func (s *steps) lift(m string, run bool) string {
	if !s.inRun || run {
		return m
	}
	return "Run.lift " + atom(m)
}

// modelHead is the first part of the name of the model n: utf8 of utf8.runes.
func modelHead(n string) string {
	head, _, _ := strings.Cut(n, ".")
	return head
}

// useModel records that the file calls the model n, and says why it cannot be
// called here (see useModels): a name in scope would be read for the package
// of the model too.
func (t *fnTranslator) useModel(n string) string {
	if _, bound := t.vars[modelHead(n)]; bound {
		return hides(modelHead(n))
	}
	return t.e.useModels(n)
}

// useModel is that of a Go function.
func (t *goTranslator) useModel(n string) string {
	if why := t.shadows(n); why != "" {
		return why
	}
	return t.e.useModels(n)
}

// shadows says why a call of the model n cannot be written here, or "". In a
// loop's body, whose definition takes only some of what is in scope, it is
// noted, and said once what the definition binds is known (see hiddenBy).
func (t *goTranslator) shadows(n string) string {
	head := modelHead(n)
	if !slices.ContainsFunc(t.scope, func(p param) bool { return p.name == head }) {
		return ""
	}
	if t.loop == nil {
		return hides(head)
	}
	t.hidden = append(t.hidden, head)
	return ""
}

// hiddenBy says why a loop's definition d, whose body binds bound, cannot be
// written, or "": it binds a name that a model it calls has.
func (t *goTranslator) hiddenBy(d *goLoopDef, bound map[string]bool) string {
	for _, n := range t.hidden {
		is := func(p param) bool { return p.name == n }
		if bound[n] || slices.ContainsFunc(d.fixed, is) || slices.ContainsFunc(d.accs, is) {
			return hides(n)
		}
	}
	return ""
}

// liftedValue writes a function of the program that can stop, handed over as
// a value in a Run: a fun that lifts what it gives.
func (t *fnTranslator) liftedValue(callee *ast.FuncStmt) (term string, bad *unsupported) {
	ft := t.e.info.FuncTypes[callee.Name]
	binders := make([]string, len(callee.Params))
	args := []string{name(callee.Name)}
	for i := range callee.Params {
		lt, why := t.e.leanType(ft.Params[i])
		if why != "" {
			return "", unsup("parameter %s of %s: %s", callee.Params[i].Name, callee.Name, why)
		}
		n := fmt.Sprintf("__a%d", i+1)
		for t.nameTaken(n) {
			n += "_"
		}
		args = append(args, n)
		binders[i] = fmt.Sprintf("(%s : %s)", n, lt)
	}
	return "(fun " + strings.Join(binders, " ") + " => " + t.st.lift(strings.Join(args, " "), false) + ")", nil
}

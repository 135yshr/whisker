package leanexport

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	leanlib "github.com/135yshr/whisker/lean"
	"github.com/135yshr/whisker/pkg/goreader"
)

// A call of a function of the standard library that verify models is a call
// of its Lean model in Whisker's Lean library (see stdmodels.go): the Func goreader made for the call (see goreader.Model)
// is not written as a Go function of its own. Two calls of a model with two
// functions or tables are one model, called with each; what can make one of
// them impossible to write, a function given that can panic, is said of
// that call, which is kept apart from the other by its key.

// leftToIssues are the packages whose models are written in Lean by issues
// of their own: a call of one of their functions skips the function.
var leftToIssues = map[string]bool{"regexp": true, "encoding/json": true, "time": true}

// textPkgs are the packages whose functions that make an error or a string
// are written by stdtext.go (see goreader/text.go).
var textPkgs = map[string]bool{"errors": true, "fmt": true, "strconv": true}

// stdModelFunc is the model a goFunc made for a call of a function of the
// standard library is: the call goreader read, and the model in Lean.
type stdModelFunc struct {
	std   *goreader.Std
	model stdModel
	// static is why the model cannot be written, whatever the functions it
	// is given do: "" where it can.
	static string
}

// goRegisterModel registers the goFunc of f, the Func goreader made for a
// call of a function of the standard library, which returns std.
func (e *exporter) goRegisterModel(f *goreader.Func, std *goreader.Std) *goFunc {
	pkg := stdPkgName(std.Pkg)
	g := &goFunc{f: f, name: pkg + "." + std.Name, key: pkg + "." + f.Name}
	m := &stdModelFunc{std: std}
	if std.Stricter {
		e.stricterModels[g.key] = true
	}
	g.model = m
	model, ok := stdModels[g.name]
	m.model = model
	switch {
	case textPkgs[std.Pkg]:
		m.static = e.textFits(g.name, std)
	case leftToIssues[std.Pkg]:
		m.static = fmt.Sprintf("%s is not written in Lean yet: its model is left to an issue of its own", g.name)
	case !ok:
		m.static = fmt.Sprintf("%s has no model in Lean", g.name)
	default:
		m.static = e.modelFits(g.name, model, std)
	}
	// errors.New and fmt.Sprintf name what they call of the library where
	// they are written, if anything.
	if m.static == "" && std.Pkg != "errors" && std.Pkg != "fmt" {
		m.static = e.useModels(g.name)
	}
	e.goByFunc[f] = g
	if !slices.ContainsFunc(e.goModels, func(o *goFunc) bool { return o.key == g.key }) {
		e.goModels = append(e.goModels, g)
	}
	return g
}

// modelFits says why the model of n does not take what Go hands it, as std
// reads it: "" where it does. Go's int is the model's int of 64 bits, and
// a target whose int is narrower is refused, as verify refuses it.
func (e *exporter) modelFits(n string, model stdModel, std *goreader.Std) string {
	for _, ty := range slices.Concat(argTypes(std), std.T) {
		if ty.Kind == goreader.Int && ty.Go == "int" && ty.Bits != 64 {
			return fmt.Sprintf("%s is modeled for an int of 64 bits, and this target's int is of %d", n, ty.Bits)
		}
	}
	var values []string
	nf, nt := 0, 0
	for _, p := range model.params {
		switch p {
		case pred, runeMap:
			nf++
		case table:
			nt++
		case tables:
			nt = len(std.Tables)
		default:
			values = append(values, e.modelType(p))
		}
	}
	if nf != len(std.Funcs) || nt != len(std.Tables) || len(values) != len(std.Args) {
		return fmt.Sprintf("%s is called with what its model does not take", n)
	}
	for i, a := range std.Args {
		if lt, err := e.goType(a.Type()); err != nil || lt != values[i] {
			return fmt.Sprintf("%s is given a %s where its model takes a %s", n, a.Type().Go, values[i])
		}
	}
	rt, err := e.goResults(std.T)
	if err != nil || rt != e.modelType(model.result) {
		return fmt.Sprintf("%s gives what its model does not", n)
	}
	return ""
}

func argTypes(std *goreader.Std) []goreader.Type {
	out := make([]goreader.Type, len(std.Args))
	for i, a := range std.Args {
		out[i] = a.Type()
	}
	return out
}

var bytesWord = regexp.MustCompile(`\bB\b`)

// modelType writes a type of stdModels, a string as the file's bytes.
func (e *exporter) modelType(t string) string {
	return bytesWord.ReplaceAllLiteralString(t, e.bytes)
}

// noLibrary says why the model n cannot be called in a file that does not
// import the library.
func noLibrary(n string) string {
	return fmt.Sprintf("%s is modeled in Whisker's Lean library, which the file cannot import, since it declares a name the library declares", n)
}

// useModels records that the file calls the model n of Whisker's Lean
// library, and says why it cannot: where the file cannot import the library,
// or where a Go package of the module has the name of a package the models
// are named under, which Lean would not tell apart.
func (e *exporter) useModels(n string) string {
	if !e.library {
		return noLibrary(n)
	}
	for _, pkg := range leanlib.StdNames {
		if _, why := e.goName(pkg, modelPkgPaths[pkg], ""); why != "" {
			return why
		}
	}
	e.modelsUsed[n] = true
	if n == "strings.Repeat" {
		// How a call of it is written for a target with a limit of its own
		// (see written).
		e.modelsUsed["strings.RepeatWithin"] = true
	}
	return ""
}

// modelReasons says, of each model called, why it cannot be written, once
// what can stop is known: a function of the module given to it that can
// stop is refused, as verify refuses it, since what it does wrong would be
// done at some rune of the string, which the model does not say.
func (e *exporter) modelReasons(reasons map[string]string) {
	e.modelWhy = map[string]string{}
	for _, g := range e.goModels {
		e.modelWhy[g.key] = ""
		// Whether the file imports the library is known only once the names
		// it declares are, after the models are registered.
		if !e.library {
			reasons[g.key] = noLibrary(g.name)
			e.modelWhy[g.key] = reasons[g.key]
			continue
		}
		if g.model.static != "" {
			reasons[g.key] = g.model.static
			e.modelWhy[g.key] = g.model.static
			continue
		}
		for _, f := range g.model.std.Funcs {
			if f.Func == nil {
				continue
			}
			given := e.goRegister(f.Func)
			if e.stops[given.name] {
				does := "panic"
				if e.run[given.name] {
					does = "panic or not end"
				}
				reasons[g.key] = fmt.Sprintf("the function %s given to %s may %s, which is not supported", given.name, g.name, does)
				e.modelWhy[g.key] = reasons[g.key]
			}
		}
	}
}

// modelOK reports whether key is the key of a call of a model that can be
// written.
func (e *exporter) modelOK(key string) bool {
	why, ok := e.modelWhy[key]
	return ok && why == ""
}

// repeatMost is the longest string the model strings.Repeat makes: maxAlloc
// of a 64-bit target, but for iOS and WebAssembly.
const repeatMost = 1 << 48

// written is the model g is as a call of it is written: its name, but where
// the target's limit on what strings.Repeat makes is not the model's own.
func (g *goFunc) written() string {
	if g.model != nil && g.name == "strings.Repeat" && g.model.std.Most != repeatMost {
		return fmt.Sprintf("strings.RepeatWithin %d", g.model.std.Most)
	}
	return g.name
}

// modelName answers the name of the model a call of which has the key key,
// or key where it is none.
func (e *exporter) modelName(key string) string {
	for _, g := range e.goModels {
		if g.key == key {
			return g.name
		}
	}
	return key
}

// modelCall writes a call, in a Go function, of the model g is: the values
// of the call, x.Args, written by arg, and what it is handed that is not a
// value where the model takes it, as Go does. It answers the term and
// whether it can stop.
func (t *goTranslator) modelCall(g *goFunc, x *goreader.Call) (term string, stops bool, bad *unsupported) {
	t.b.calls[g.key] = true
	std := g.model.std
	if textPkgs[std.Pkg] {
		term, bad = t.textCall(g, x)
		return term, false, bad
	}
	parts := []string{g.written()}
	// The functions and tables of the unicode package handed to it are
	// models too.
	if why := t.shadows(g.name); why != "" {
		return "", false, unsup("%s: %s", x.At, why)
	}
	uses := func(n string) *unsupported {
		if why := t.useModel(n); why != "" {
			return unsup("%s: %s", x.At, why)
		}
		return nil
	}
	args, funcs, tabs := 0, 0, 0
	for _, p := range g.model.model.params {
		switch p {
		case pred, runeMap:
			f := std.Funcs[funcs]
			funcs++
			if f.Func == nil {
				if err := uses("unicode." + f.Unicode); err != nil {
					return "", false, err
				}
				parts = append(parts, "unicode."+f.Unicode)
				continue
			}
			given := t.e.goRegister(f.Func)
			t.b.calls[given.name] = true
			parts = append(parts, given.name)
		case table:
			if err := uses("unicode." + std.Tables[tabs]); err != nil {
				return "", false, err
			}
			parts = append(parts, "unicode."+std.Tables[tabs])
			tabs++
		case tables:
			names := make([]string, len(std.Tables))
			for i, tb := range std.Tables {
				if err := uses("unicode." + tb); err != nil {
					return "", false, err
				}
				names[i] = "unicode." + tb
			}
			parts = append(parts, "["+strings.Join(names, ", ")+"]")
		default:
			if args >= len(x.Args) {
				return "", false, unsup("%s: %s is called with what its model does not take", x.At, g.name)
			}
			s, _, err := t.expr(x.Args[args], precAtom)
			if err != nil {
				return "", false, err
			}
			args++
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " "), g.model.model.stops, nil
}

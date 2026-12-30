package leanexport

import (
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// The string builtins are written as the models of the functions the runtime
// calls (see runtime/rt/strings.go and textops.go), those of Whisker's Lean
// library (lean.StdModule; see stdmodels.go): upper is
// strings.ToUpper, lower strings.ToLower, trim strings.TrimSpace, contains
// strings.Contains, split strings.Split, join strings.Join and replace
// strings.ReplaceAll; indexOf, slice and pad count runes, as the runtime
// does, and are the models of its own functions, rt.IndexOf, rt.Slice and
// rt.Pad. Where the runtime stops the program, the builtin gives .error
// .panic: replace with nothing to search for, and pad to a width past 2^20
// either way.

// strBuiltin is a string builtin: the model it is written as, and the check
// that comes ahead of it, over the arguments written as $1, $2, ..., where
// the runtime stops.
type strBuiltin struct {
	model string
	arity int
	check string
}

var strBuiltins = map[string]strBuiltin{
	"upper":    {"strings.ToUpper", 1, ""},
	"lower":    {"strings.ToLower", 1, ""},
	"trim":     {"strings.TrimSpace", 1, ""},
	"contains": {"strings.Contains", 2, ""},
	"split":    {"strings.Split", 2, ""},
	"join":     {"strings.Join", 2, ""},
	"indexOf":  {"rt.IndexOf", 2, ""},
	"replace":  {"strings.ReplaceAll", 3, "$2 = []"},
	"slice":    {"rt.Slice", 3, ""},
	"pad":      {"rt.Pad", 2, "$2 < -2 ^ 20 || $2 > 2 ^ 20"},
}

// strBuiltin writes a call of a string builtin.
func (t *fnTranslator) strBuiltin(e *ast.CallExpr, sb strBuiltin, parent int) (term, typ string, bad *unsupported) {
	if len(e.Args) != sb.arity {
		return "", "", unsup("the call %s is not fully applied", shown(e))
	}
	if why := t.useModel(sb.model); why != "" {
		return "", "", unsup("%s", why)
	}
	parts := []string{sb.model}
	check := sb.check
	for i, a := range e.Args {
		s, _, err := t.expr(a, precAtom)
		if err != nil {
			return "", "", err
		}
		parts = append(parts, s)
		check = strings.ReplaceAll(check, "$"+string(rune('1'+i)), s)
	}
	if check != "" {
		t.st.check(check, "panic")
	}
	return wrapAt(strings.Join(parts, " "), parent), t.typeOf(e), nil
}

// The builtins that convert a value are written as the runtime runs them (see
// runtime/rt): toString of an Int, a UInt, a Bool, a String or a Rune is its
// text, parseInt is strconv.ParseInt of the text without the spaces around it,
// in base 10 and 64 bits, toUInt is None of a negative Int and toInt of a UInt
// past the greatest Int. Each is a model of Whisker's Lean library.

// convModels are the models of the builtins that convert a number.
var convModels = map[string]string{"parseInt": "rt.ParseInt", "toUInt": "rt.ToUInt", "toInt": "rt.UIntToInt"}

// convBuiltin writes a call of parseInt, toUInt or toInt.
func (t *fnTranslator) convBuiltin(e *ast.CallExpr, builtin string, parent int) (term, typ string, bad *unsupported) {
	model := convModels[builtin]
	if why := t.useModel(model); why != "" {
		return "", "", unsup("%s", why)
	}
	s, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	return wrapAt(model+" "+s, parent), t.typeOf(e), nil
}

// toString writes a call of toString, by the type of what it is given.
func (t *fnTranslator) toString(e *ast.CallExpr, parent int) (term, typ string, bad *unsupported) {
	var model string
	switch types.Unwrap(t.e.info.ExprTypes[e.Args[0]]).(type) {
	case types.StringType:
	case types.IntType:
		model = "strconv.itoa"
	case types.UIntType:
		model = "strconv.utoa"
	case types.BoolType:
		model = "strconv.FormatBool"
	case types.RuneType:
		model = "utf8.encode"
	default:
		return "", "", unsup("toString of %s, which is not an Int, a UInt, a Bool, a String or a Rune, is not written", shown(e.Args[0]))
	}
	if model != "" {
		if why := t.useModel(model); why != "" {
			return "", "", unsup("%s", why)
		}
	}
	s, _, err := t.expr(e.Args[0], precAtom)
	if err != nil {
		return "", "", err
	}
	if model == "" {
		return wrapAt(s, parent), t.e.bytes, nil
	}
	return wrapAt(model+" "+s, parent), t.e.bytes, nil
}

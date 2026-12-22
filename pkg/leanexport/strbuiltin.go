package leanexport

import (
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// The string builtins are written as the models of the functions the runtime
// calls (see runtime/rt/strings.go and textops.go), from the library the
// file writes ahead of its definitions (see stdmodels.go): upper is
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
		return "", "", unsup("the call %s is not fully applied", ast.ExprString(e))
	}
	if why := t.e.useModels(sb.model); why != "" {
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

package rttesting

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/runtime/rt"
)

// The arguments of a failing input are written as Whisker expressions, so that
// the call can be made again: unlike what a failure shows, each is source, a
// UInt with its suffix, a Float with a point or an exponent.

// argWriter writes values as source.
type argWriter struct {
	// raw holds, for a placeholder written where a string is not valid UTF-8,
	// which Whisker cannot write, the bytes it stands for (see
	// compiler.RunCall).
	raw map[string][]byte
}

// sourceArgs writes args as Whisker expressions, one each. ok is false when
// one of them cannot be written: a Float that is not finite, a rune that is no
// code point, or a value of a kind no expression here gives.
func sourceArgs(args []rt.Value) (argv []string, raw map[string][]byte, ok bool) {
	w := &argWriter{}
	argv = make([]string, len(args))
	for i, a := range args {
		if argv[i], ok = w.value(a); !ok {
			return nil, nil, false
		}
	}
	return argv, w.raw, true
}

func (w *argWriter) value(v rt.Value) (string, bool) {
	switch x := v.(type) {
	case *rt.Int:
		if x.Val == math.MinInt64 {
			// No literal writes it: the number without its sign is past the
			// largest Int.
			return "(-9223372036854775807 - 1)", true
		}
		return strconv.FormatInt(x.Val, 10), true
	case *rt.UInt:
		return strconv.FormatUint(x.Val, 10) + "u", true
	case *rt.Bool:
		return strconv.FormatBool(x.Val), true
	case *rt.Float:
		if math.IsNaN(x.Val) || math.IsInf(x.Val, 0) || x.Val == 0 && math.Signbit(x.Val) {
			return "", false
		}
		s := strconv.FormatFloat(x.Val, 'g', -1, 64)
		if !strings.ContainsAny(s, ".e") {
			s += ".0"
		}
		return s, true
	case *rt.Rune:
		if !utf8.ValidRune(x.Val) {
			return "", false
		}
		return rt.QuoteRune(x.Val), true
	case *rt.String:
		return w.str(x.Val), true
	case *rt.List:
		s, ok := w.values(x.Items)
		return "[" + s + "]", ok
	case *rt.Tuple:
		s, ok := w.values(x.Elems)
		return "(" + s + ")", ok
	case *rt.Struct:
		if x.Sum != "" && len(x.FieldNames) == 0 {
			return x.Type(), true
		}
		vals := make([]rt.Value, len(x.FieldNames))
		for i, name := range x.FieldNames {
			vals[i] = x.Fields[name]
		}
		s, ok := w.values(vals)
		return x.Type() + "(" + s + ")", ok
	case *rt.Map:
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(x.Items)) {
			val, ok := w.value(x.Items[k])
			if !ok {
				return "", false
			}
			parts = append(parts, w.str(k)+": "+val)
		}
		return "{" + strings.Join(parts, ", ") + "}", true
	}
	return "", false
}

func (w *argWriter) values(vs []rt.Value) (string, bool) {
	parts := make([]string, len(vs))
	for i, v := range vs {
		s, ok := w.value(v)
		if !ok {
			return "", false
		}
		parts[i] = s
	}
	return strings.Join(parts, ", "), true
}

// sourceEscapes are the escapes a Whisker string literal takes; every other
// character stands for itself.
var sourceEscapes = strings.NewReplacer(`"`, `\"`, `\`, `\\`, "\n", `\n`, "\t", `\t`, "\r", `\r`)

func (w *argWriter) str(s string) string {
	if !utf8.ValidString(s) {
		if w.raw == nil {
			w.raw = map[string][]byte{}
		}
		name := fmt.Sprintf("whisker-raw-bytes-trial-%d", len(w.raw))
		w.raw[name] = []byte(s)
		return `"` + name + `"`
	}
	return `"` + sourceEscapes.Replace(s) + `"`
}

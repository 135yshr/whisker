package leanexport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The functions of errors, fmt and strconv that goreader reads (see
// goreader/text.go) are written here. A function of strconv is its model in
// Whisker's Lean library (lean/Whisker/Std.lean), which is given the two
// constructors of GoError it answers with: nil, and parseError, which stands
// for strconv's *NumError. errors.New, and fmt.Errorf which goreader reads
// as errors.New of what fmt.Sprintf gives, is GoError.made of the message.
// fmt.Sprintf is the parts of its format put together.

const (
	madeCtor  = "made"
	parseCtor = "parseError"
)

// parseFuncs are the functions of strconv that can give a *NumError.
var parseFuncs = []string{"Atoi", "ParseInt", "ParseUint", "ParseBool"}

// textFits says why the call std reads is not written, or "".
func (e *exporter) textFits(n string, std *goreader.Std) string {
	for _, ty := range slices.Concat(argTypes(std), std.T) {
		if ty.Kind == goreader.Int && ty.Go == "int" && ty.Bits != 64 {
			return fmt.Sprintf("%s is modeled for an int of 64 bits, and this target's int is of %d", n, ty.Bits)
		}
	}
	switch n {
	case "errors.New", "strconv.Itoa", "strconv.FormatInt", "strconv.FormatUint", "strconv.FormatBool",
		"strconv.Atoi", "strconv.ParseInt", "strconv.ParseUint", "strconv.ParseBool":
		return ""
	case "fmt.Sprintf":
		for _, a := range std.Args {
			if a.Type().Kind == goreader.Error {
				return "fmt.Sprintf of an error is not written in Lean: the message of a Go error is not"
			}
		}
		return ""
	}
	return n + " is not written in Lean"
}

// textCall writes the call x, in a Go function, of the function g stands for.
func (t *goTranslator) textCall(g *goFunc, x *goreader.Call) (string, *unsupported) {
	std := g.model.std
	args := make([]string, len(x.Args))
	for i, a := range x.Args {
		s, _, err := t.expr(a, precAtom)
		if err != nil {
			return "", err
		}
		args[i] = s
	}
	uses := func(n string) *unsupported {
		if why := t.useModel(n); why != "" {
			return unsup("%s: %s", x.At, why)
		}
		return nil
	}
	switch g.name {
	case "errors.New":
		return t.e.goError + "." + madeCtor + " " + args[0], nil
	case "fmt.Sprintf":
		return t.sprintf(x, std, args, uses)
	}
	if err := uses(g.name); err != nil {
		return "", err
	}
	parts := []string{g.name}
	if slices.Contains(parseFuncs, std.Name) {
		parts = append(parts, t.e.goError+".nil", t.e.goError+"."+parseCtor)
		if std.Name == "ParseInt" || std.Name == "ParseUint" {
			parts = append(parts, fmt.Sprint(std.Bits))
		}
	}
	return strings.Join(append(parts, args...), " "), nil
}

// sprintf writes what fmt.Sprintf gives of the format in its parts, with the
// operands args.
func (t *goTranslator) sprintf(x *goreader.Call, std *goreader.Std, args []string, uses func(string) *unsupported) (string, *unsupported) {
	var out []string
	at := 0
	for _, p := range std.Format {
		if p.Verb == 0 {
			out = append(out, t.e.bytesLit(p.Text))
			continue
		}
		if at >= len(args) {
			return "", unsup("%s: fmt.Sprintf is given too few operands", x.At)
		}
		a, ty := args[at], std.Args[at].Type()
		at++
		var model, operand string
		switch {
		case ty.Kind == goreader.String && p.Verb == 'q':
			model, operand = "strconv.Quote", a
		case ty.Kind == goreader.String:
			out = append(out, atom(a))
			continue
		case ty.Kind == goreader.Int && ty.Signed:
			model, operand = "strconv.itoa", atom(a)+".toInt"
		case ty.Kind == goreader.Int || ty.Kind == goreader.UInt:
			model, operand = "strconv.utoa", atom(a)+".toNat"
		case ty.Kind == goreader.Bool:
			model, operand = "strconv.FormatBool", a
		default:
			return "", unsup("%s: fmt.Sprintf is given an operand of the type %s, which is not written", x.At, ty.Go)
		}
		if err := uses(model); err != nil {
			return "", err
		}
		out = append(out, "("+model+" "+operand+")")
	}
	switch len(out) {
	case 0:
		return t.e.bytesLit(""), nil
	case 1:
		return out[0], nil
	}
	return strings.Join(out, " ++ "), nil
}

// parseSentinels are the sentinel errors a *NumError wraps, by key, and
// whether it wraps each where its parse was out of range.
var parseSentinels = map[string]bool{"strconv.ErrRange": true, "strconv.ErrSyntax": false}

// wrappedBy answers, of term, a side of a comparison of the program's, whether
// it is a sentinel error that a parse error wraps: the program's == follows
// the wrapping, as errors.Is does, where Go's own == does not. ranged says
// which parse errors wrap it.
func (e *exporter) wrappedBy(term string) (ranged, ok bool) {
	if !e.parses {
		return false, false
	}
	for _, s := range e.sentinels {
		if r, wrapped := parseSentinels[s.key]; wrapped && term == e.goError+"."+s.name {
			return r, true
		}
	}
	return false, false
}

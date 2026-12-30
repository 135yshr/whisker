package rttesting

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/runtime/rt"
)

// TrialExample is one of the inputs that broke a claim a trial counts, the
// smallest of its shape.
type TrialExample struct {
	Args string   `json:"args"`
	Argv []string `json:"argv,omitempty"`
	// Gives is what the function gave, when the clause names it.
	Gives string `json:"gives,omitempty"`
	// Shape is what sort of input it is (see shapeOf), and Of how many of the
	// grouped inputs have that shape once made small.
	Shape string `json:"shape"`
	Of    int    `json:"of"`
}

const (
	// maxGrouped is how many of the inputs that broke a claim are made small
	// and grouped by shape, and maxExamples how many shapes are shown.
	maxGrouped  = 200
	maxExamples = 5
)

// group makes each of the broken inputs small, within the steps of b, and
// gathers them by the shape they then have. It answers how many it grouped,
// how many shapes there are, and the smallest input of up to maxExamples of
// them: the simplest shapes first, then the commonest.
func group(fnName string, names []string, gens []Gen, broken []brokenInput, prop func([]rt.Value) *Failure, b *budget) (grouped, shapes int, examples []TrialExample) {
	at := map[string]int{}
	var all []TrialExample
	for _, in := range broken {
		if grouped > 0 && b.spent() {
			break
		}
		small, sf, _ := Shrink(prop, gens, in.args, in.failure)
		if sf == nil {
			small, sf = in.args, in.failure
		}
		grouped++
		e := TrialExample{Args: formatArgs(names, small), Shape: shapeOf(small), Of: 1, Gives: givenBy(sf)}
		e.Argv, _, _ = sourceArgs(small)
		i, ok := at[e.Shape]
		if !ok {
			at[e.Shape] = len(all)
			all = append(all, e)
			continue
		}
		e.Of = all[i].Of + 1
		if cmp.Or(cmp.Compare(len(e.Args), len(all[i].Args)), strings.Compare(e.Args, all[i].Args)) < 0 {
			all[i] = e
		} else {
			all[i].Of = e.Of
		}
	}
	slices.SortFunc(all, func(x, y TrialExample) int {
		return cmp.Or(cmp.Compare(len(x.Shape), len(y.Shape)), cmp.Compare(y.Of, x.Of), strings.Compare(x.Shape, y.Shape))
	})
	return grouped, len(all), all[:min(len(all), maxExamples)]
}

// givenBy is the result a broken clause named, or "".
func givenBy(f *Failure) string {
	if f.Violation == nil {
		return ""
	}
	for i, name := range f.Violation.Names {
		if name == "result" && i < len(f.Violation.Values) {
			return formatValue(f.Violation.Values[i])
		}
	}
	return ""
}

// shapeOf is what sort of input args is: of text, the classes of its
// characters in order, each run of one class written once; of a number, its
// sign and size.
func shapeOf(args []rt.Value) string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = shapeOfValue(a)
	}
	return strings.Join(out, ",")
}

func shapeOfValue(v rt.Value) string {
	switch v := v.(type) {
	case *rt.String:
		var b []rune
		for _, c := range v.Val {
			if k := classOf(c); len(b) == 0 || b[len(b)-1] != k {
				b = append(b, k)
			}
		}
		return string(b)
	case *rt.Rune:
		return string(classOf(v.Val))
	case *rt.Int:
		switch {
		case v.Val < -64:
			return "-big"
		case v.Val < 0:
			return "-"
		}
		return sizeOf(uint64(v.Val))
	case *rt.UInt:
		return sizeOf(v.Val)
	case *rt.List:
		var parts []string
		for _, item := range v.Items {
			if s := shapeOfValue(item); len(parts) == 0 || parts[len(parts)-1] != s {
				parts = append(parts, s)
			}
		}
		return "[" + strings.Join(parts, " ") + "]"
	}
	return formatValue(v)
}

func sizeOf(n uint64) string {
	switch {
	case n == 0:
		return "0"
	case n == 1:
		return "1"
	case n <= 64:
		return "small"
	case n < 1<<31:
		return "medium"
	}
	return "big"
}

// classOf is the class of a character: an ASCII lowercase (a) or capital (A)
// letter, a letter beyond ASCII (L), a digit (9), a mark (M), a character of no
// width (Z), ASCII space (S), another space, as a no-break one (W),
// punctuation or a symbol (P), a control (C) or another (O).
func classOf(c rune) rune {
	switch {
	case c >= 'a' && c <= 'z':
		return 'a'
	case c >= 'A' && c <= 'Z':
		return 'A'
	case c == ' ' || c >= '\t' && c <= '\r':
		return 'S'
	case unicode.IsSpace(c) || unicode.Is(unicode.Zs, c):
		return 'W'
	case unicode.IsControl(c):
		return 'C'
	case unicode.IsDigit(c):
		return '9'
	case unicode.IsLetter(c):
		return 'L'
	case unicode.IsMark(c):
		return 'M'
	case unicode.Is(unicode.Cf, c):
		return 'Z'
	case unicode.IsPunct(c) || unicode.IsSymbol(c):
		return 'P'
	}
	return 'O'
}

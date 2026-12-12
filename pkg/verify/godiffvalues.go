package verify

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// The comparison program and the model write a value the same way, a token
// with no space in it: a number, true or false, a string quoted as Go quotes
// it in ASCII with a space written \x20, a struct as {its fields, by commas},
// and an error as nil or error(its message). A struct handed to the program
// is an *rt.List of its fields.

// quoteToken quotes s as a token.
func quoteToken(s string) string {
	return strings.ReplaceAll(strconv.QuoteToASCII(s), " ", `\x20`)
}

// goToken writes v, a value of the Go type ty, as a token.
func goToken(v rt.Value, ty goreader.Type) string {
	switch ty.Kind {
	case goreader.String:
		if s, ok := v.(*rt.String); ok {
			return quoteToken(s.Val)
		}
	case goreader.Struct:
		if l, ok := v.(*rt.List); ok && len(l.Items) == len(ty.Fields) {
			parts := make([]string, len(l.Items))
			for i, it := range l.Items {
				parts[i] = goToken(it, ty.Fields[i].Type)
			}
			return "{" + strings.Join(parts, ",") + "}"
		}
	}
	return goValue(v)
}

// genFor is the generator of the values of a Go parameter's type.
func genFor(ty goreader.Type) rttesting.Gen {
	switch ty.Kind {
	case goreader.Bool:
		return rttesting.BoolGen()
	case goreader.String:
		return goStringGen()
	case goreader.Struct:
		return goStructGen(ty)
	}
	return rttesting.WidthGen(ty.Bits, ty.Signed)
}

// goStringLen is the longest string goStringGen draws.
const goStringLen = 80

// goStringGen generates Go strings: runs of bytes, most of them printable
// ASCII, of up to goStringLen bytes. Its edges are the empty string, single
// bytes at the ends of ASCII and of a byte, and printable runs of lengths
// around the ones a check of a length is likely to name.
func goStringGen() rttesting.Gen {
	edges := []string{"", "a", " ", "~", "\x00", "\x7f", "\x80", "\xff", "é"}
	for _, n := range []int{8, 11, 12, 13, 16, 32, 63, 64, 65} {
		edges = append(edges, strings.Repeat("a", n))
	}
	return rttesting.Gen{
		Name: "string",
		Generate: func(r *rand.Rand, i int) rt.Value {
			if i >= 0 && i < len(edges) {
				return rt.NewString(edges[i])
			}
			b := make([]byte, r.IntN(goStringLen+1))
			odd := r.IntN(3) == 0
			for j := range b {
				if odd && r.IntN(8) == 0 {
					b[j] = byte(r.IntN(256))
				} else {
					b[j] = byte(0x21 + r.IntN(0x5e))
				}
			}
			return rt.NewString(string(b))
		},
		Shrink: func(v rt.Value) []rt.Value {
			s, ok := v.(*rt.String)
			if !ok || s.Val == "" {
				return nil
			}
			b := s.Val
			out := []rt.Value{rt.NewString(""), rt.NewString(b[:len(b)/2]), rt.NewString(b[len(b)/2:])}
			for i := 0; i < len(b) && i < 16; i++ {
				out = append(out, rt.NewString(b[:i]+b[i+1:]))
			}
			for i := 0; i < len(b) && i < 16; i++ {
				if b[i] != 'a' {
					out = append(out, rt.NewString(b[:i]+"a"+b[i+1:]))
				}
			}
			return out
		},
	}
}

// goStructGen generates structs of ty, field by field.
func goStructGen(ty goreader.Type) rttesting.Gen {
	gens := make([]rttesting.Gen, len(ty.Fields))
	for i, f := range ty.Fields {
		gens[i] = genFor(f.Type)
	}
	return rttesting.Gen{
		Name: ty.Go,
		Generate: func(r *rand.Rand, i int) rt.Value {
			items := make([]rt.Value, len(gens))
			for j, g := range gens {
				items[j] = g.Generate(r, i+j)
			}
			return rt.NewList(items...)
		},
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok {
				return nil
			}
			var out []rt.Value
			for j, g := range gens {
				for _, s := range g.Shrink(l.Items[j]) {
					items := append([]rt.Value(nil), l.Items...)
					items[j] = s
					out = append(out, rt.NewList(items...))
				}
			}
			return out
		},
	}
}

// smtGoValue writes an input value of the Go type ty as a term of sort s.
func smtGoValue(v rt.Value, ty goreader.Type, s sort) string {
	switch ty.Kind {
	case goreader.String:
		if str, ok := v.(*rt.String); ok {
			return stringLit(str.Val)
		}
	case goreader.Struct:
		if l, ok := v.(*rt.List); ok && s.data != nil && len(l.Items) == len(ty.Fields) {
			fields := s.data.variants[0].fields
			parts := make([]string, len(l.Items))
			for i, it := range l.Items {
				parts[i] = smtGoValue(it, ty.Fields[i].Type, fields[i].sort)
			}
			return s.data.variants[0].build(parts)
		}
	}
	return smtValue(v, s)
}

// longestString is the length of the longest string in an input value: the
// value itself, or a field of a struct, however deep.
func longestString(v rt.Value) int {
	switch v := v.(type) {
	case *rt.String:
		return len(v.Val)
	case *rt.List:
		n := 0
		for _, it := range v.Items {
			n = max(n, longestString(it))
		}
		return n
	}
	return 0
}

// groundBytes says what each byte of the string value v of the symbol x is,
// for a script that reads bytes with byte_at.
func groundBytes(x string, v rt.Value) string {
	str, ok := v.(*rt.String)
	if !ok {
		return ""
	}
	var b strings.Builder
	for k := 0; k < len(str.Val); k++ {
		fmt.Fprintf(&b, "(assert (= (byte_at %s (_ bv%d 64)) (_ bv%d 8)))\n", x, k, str.Val[k])
	}
	return b.String()
}

// modelToken writes a value the solver gave, of the Go type ty and sort s, as
// a token; named are the sentinel errors an error may be. A value the solver
// shares with let is read through it.
func modelToken(v sexp, ty goreader.Type, s sort, named []*goreader.Sentinel) string {
	v = unwrapAs(expandLets(v))
	switch ty.Kind {
	case goreader.Bool:
		return v.atom
	case goreader.String:
		if str, ok := stringValue(v); ok {
			return quoteToken(str)
		}
		return "(a string the solver did not write out)"
	case goreader.Error:
		n := number(v.atom, Param{Bits: 32})
		if n.Sign() == 0 {
			return "nil"
		}
		for _, sn := range named {
			if n.Int64() == int64(sn.ID) {
				return "error(" + quoteToken(sn.Message) + ")"
			}
		}
		return "error(" + n.String() + ")"
	case goreader.Struct:
		if s.data == nil {
			break
		}
		fields := s.data.variants[0].fields
		var args []sexp
		switch {
		case v.isAtom() && len(fields) == 0:
		case !v.isAtom() && len(v.list) == len(fields)+1:
			args = v.list[1:]
		default:
			return "(a struct the solver did not write out)"
		}
		parts := make([]string, len(fields))
		for i, f := range fields {
			parts[i] = modelToken(args[i], ty.Fields[i].Type, f.sort, named)
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return number(v.atom, Param{Bits: s.bits, Signed: s.signed}).String()
}

// argToken writes v, the i-th argument of f, as a token.
func argToken(f *goreader.Func, i int, v rt.Value) string {
	if i < len(f.Params) {
		return goToken(v, f.Params[i].Type)
	}
	return goValue(v)
}

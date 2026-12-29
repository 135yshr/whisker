package verify_test

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// smtString is s as a string of the solver, whose characters are bytes.
func smtString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			b.WriteString(`""`)
		case c >= 0x20 && c <= 0x7E && c != '\\':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, `\u{%x}`, c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// smtValue is v, a value of the runtime, as a term of the solver of the sort
// sort.
func smtValue(t *testing.T, v rt.Value, sort string) string {
	t.Helper()
	switch v := v.(type) {
	case *rt.String:
		return smtString(v.Val)
	case *rt.Int:
		return fmt.Sprintf("(_ bv%d 64)", uint64(v.Val))
	case *rt.UInt:
		return fmt.Sprintf("(_ bv%d 64)", v.Val)
	case *rt.Bool:
		return fmt.Sprint(v.Val)
	case *rt.List:
		term := "nil_" + sort
		for i := len(v.Items) - 1; i >= 0; i-- {
			term = fmt.Sprintf("(cons_%s %s %s)", sort, smtValue(t, v.Items[i], ""), term)
		}
		return term
	}
	t.Fatalf("no term for %T", v)
	return ""
}

// whiskerType is the Whisker type of an argument like v.
func whiskerType(v rt.Value) string {
	switch v.(type) {
	case *rt.Int:
		return "Int"
	case *rt.UInt:
		return "UInt"
	case *rt.Bool:
		return "Bool"
	case *rt.List:
		return "List[String]"
	}
	return "String"
}

var (
	resultSort = regexp.MustCompile(`\(define-fun result \(\) (\S+)`)
	paramDecl  = regexp.MustCompile(`(?m)^\(declare-const (a\d) (.+)\)$`)
	negation   = regexp.MustCompile(`(?m)^\(assert \(not \(= result result\){3}$`)
)

// stringBuiltinCase is a call of a string builtin on args, and run, the
// runtime's function it is. body is what is translated where it is not the
// call alone.
type stringBuiltinCase struct {
	name string
	args []rt.Value
	run  func(...rt.Value) rt.Value
	body string
}

// Each string builtin, translated, gives what the runtime gives: on each case,
// the script of a function that returns the call of its parameters is given
// the arguments, and the solver has to find the runtime's result the only
// one (and the script not unsatisfiable for another reason). Strings include
// invalid UTF-8, the empty string and separator, overlapping matches, spaces
// of more than one byte and letters whose case changes their length.
func TestTheStringBuiltinsAreTheRuntimes(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	s := func(x string) rt.Value { return rt.NewString(x) }
	i := func(n int64) rt.Value { return rt.NewInt(n) }
	var cases []stringBuiltinCase
	add := func(name string, run func(...rt.Value) rt.Value, args ...rt.Value) {
		cases = append(cases, stringBuiltinCase{name: name, args: args, run: run})
	}
	// An Option is written as the text of what it holds, or "none".
	option := func(name string, run func(rt.Value) rt.Value, arg rt.Value) {
		// A UInt made of an Int is written by way of the Int it came from.
		shown := "toString(n)"
		if name == "toUInt" {
			shown = "match toInt(n) {\n      Some(k) => toString(k)\n      None => \"past\"\n    }"
		}
		cases = append(cases, stringBuiltinCase{
			name: name, args: []rt.Value{arg},
			body: "match " + name + "(a0) {\n    Some(n) => " + shown + "\n    None => \"none\"\n  }",
			run: func(v ...rt.Value) rt.Value {
				o := run(v[0]).(*rt.Struct)
				if len(o.Fields) == 0 {
					return rt.NewString("none")
				}
				if u, ok := o.Fields["value"].(*rt.UInt); ok {
					return rt.NewString(strconv.FormatUint(u.Val, 10))
				}
				return rt.ToString(o.Fields["value"])
			},
		})
	}
	texts := []string{"", "aB", "éÉ", "İx", "ſK", "ß!", "\xff", "a\xc3", "\xe2\x82A", "  b　", "\u0085c\t\n", "a b "}
	for _, x := range texts {
		add("upper", func(v ...rt.Value) rt.Value { return rt.Upper(v[0]) }, s(x))
		add("lower", func(v ...rt.Value) rt.Value { return rt.Lower(v[0]) }, s(x))
		add("trim", func(v ...rt.Value) rt.Value { return rt.Trim(v[0]) }, s(x))
	}
	pairs := [][2]string{{"abc", "b"}, {"abc", ""}, {"", ""}, {"", "a"}, {"éa", "a"}, {"aaa", "aa"}, {"a,b,,c", ","}, {"\xffa\xff", "\xff"}, {"é", "\xa9"}, {"x\xc3y", ""}}
	for _, p := range pairs {
		add("contains", func(v ...rt.Value) rt.Value { return rt.Contains(v[0], v[1]) }, s(p[0]), s(p[1]))
		add("indexOf", func(v ...rt.Value) rt.Value { return rt.IndexOf(v[0], v[1]) }, s(p[0]), s(p[1]))
		add("split", func(v ...rt.Value) rt.Value { return rt.Split(v[0], v[1]) }, s(p[0]), s(p[1]))
	}
	for _, p := range [][3]string{{"aaa", "a", "bb"}, {"aaaa", "aa", "a"}, {"abab", "ab", ""}, {"x", "y", "z"}, {"éé", "é", "e"}, {"\xff\xff", "\xff", "?"}} {
		add("replace", func(v ...rt.Value) rt.Value { return rt.Replace(v[0], v[1], v[2]) }, s(p[0]), s(p[1]), s(p[2]))
	}
	for _, l := range [][]string{{}, {"a"}, {"a", ""}, {"a", "b", "c"}, {"\xff", "é"}} {
		items := make([]rt.Value, len(l))
		for k, x := range l {
			items[k] = s(x)
		}
		for _, sep := range []string{"", ", "} {
			add("join", func(v ...rt.Value) rt.Value { return rt.Join(v[0], v[1]) }, rt.NewList(items...), s(sep))
		}
	}
	for _, x := range []string{"éa", "", "a\xff"} {
		for _, w := range []int64{-4, -1, 0, 2, 3, 5} {
			add("pad", func(v ...rt.Value) rt.Value { return rt.Pad(v[0], v[1]) }, s(x), i(w))
		}
	}
	for _, x := range []string{"aé日", "\xffb\xc3"} {
		for _, r := range [][2]int64{{0, 2}, {1, 10}, {-2, -1}, {-10, 1}, {2, 1}, {3, 3}, {-9223372036854775808, 9223372036854775807}} {
			add("slice", func(v ...rt.Value) rt.Value { return rt.Slice(v[0], v[1], v[2]) }, s(x), i(r[0]), i(r[1]))
		}
	}
	ints := []int64{0, 1, -1, 7, -10, 1234567890, math.MaxInt64, math.MinInt64}
	for _, n := range ints {
		add("toString", func(v ...rt.Value) rt.Value { return rt.ToString(v[0]) }, i(n))
		option("toUInt", rt.ToUInt, i(n))
	}
	for _, b := range []bool{true, false} {
		add("toString", func(v ...rt.Value) rt.Value { return rt.ToString(v[0]) }, rt.NewBool(b))
	}
	add("toString", func(v ...rt.Value) rt.Value { return rt.ToString(v[0]) }, s("é\"\xff"))
	for _, u := range []uint64{0, 1, math.MaxInt64, math.MaxInt64 + 1, math.MaxUint64} {
		option("toInt", rt.UIntToInt, rt.NewUInt(u))
	}
	for _, x := range []string{
		"", " ", "0", "-0", "+7", "-7", " 12\t\n", "\u00a012\u3000", "1 2", "1_000", "0x1f", "+", "-", "++1", "12a", "１", "\xff12",
		"9223372036854775807", "9223372036854775808", "-9223372036854775808", "-9223372036854775809", "99999999999999999999x", "007",
	} {
		option("parseInt", rt.ParseInt, s(x))
	}
	for _, l := range [][]string{{}, {"a"}, {"a", "b"}, {"a", "b", "a", ""}} {
		items := make([]rt.Value, len(l))
		for k, x := range l {
			items[k] = s(x)
		}
		add("reverse", func(v ...rt.Value) rt.Value { return rt.Reverse(v[0]) }, rt.NewList(items...))
	}
	for _, c := range cases {
		params := make([]string, len(c.args))
		names := make([]string, len(c.args))
		for k, a := range c.args {
			names[k] = fmt.Sprintf("a%d", k)
			params[k] = names[k] + " " + whiskerType(a)
		}
		want := c.run(c.args...)
		body := c.body
		if body == "" {
			body = c.name + "(" + strings.Join(names, ", ") + ")"
		}
		src := fmt.Sprintf("fn f(%s) %s\n  ensures result == result\n{\n  %s\n}\n",
			strings.Join(params, ", "), map[string]string{"*rt.String": "String", "*rt.Int": "Int", "*rt.Bool": "Bool", "*rt.List": "List[String]"}[fmt.Sprintf("%T", want)],
			body)
		label := fmt.Sprintf("%s%q", c.name, fmt.Sprint(c.args))
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			v := mustTranslate(t, src, "f")
			var script string
			for _, o := range v.Obligations {
				if o.Kind == "ensures" {
					script = o.Script
				}
			}
			m := resultSort.FindStringSubmatch(script)
			if m == nil || !negation.MatchString(script) {
				t.Fatalf("no ensures of the result in:\n%s", script)
			}
			// As a comparison with Go evaluates a model: with the lemmas,
			// which hold of every string, left out (see stripMarked).
			var kept []string
			for _, l := range strings.SplitAfter(script, "\n") {
				if !strings.HasSuffix(strings.TrimSuffix(l, "\n"), " ; lemma") && !strings.HasSuffix(strings.TrimSuffix(l, "\n"), " ; opaque") &&
					!strings.HasSuffix(strings.TrimSuffix(l, "\n"), " ; instance") && !strings.HasSuffix(strings.TrimSuffix(l, "\n"), " ; length") {
					kept = append(kept, l)
				}
			}
			script = strings.Join(kept, "")
			script = strings.Replace(script, "(declare-fun byte_at (String (_ BitVec 64)) (_ BitVec 8))",
				"(define-fun byte_at ((s String) (i (_ BitVec 64))) (_ BitVec 8) ((_ int2bv 8) (str.to_code (str.at s (bv2nat i)))))", 1)
			script = paramDecl.ReplaceAllStringFunc(script, func(d string) string {
				p := paramDecl.FindStringSubmatch(d)
				var k int
				if _, err := fmt.Sscanf(p[1], "a%d", &k); err != nil {
					t.Fatalf("parameter %s: %v", p[1], err)
				}
				return fmt.Sprintf("(define-fun %s () %s %s)", p[1], p[2], smtValue(t, c.args[k], p[2]))
			})
			differs := negation.ReplaceAllString(script, fmt.Sprintf("(assert (not (= result %s)))", smtValue(t, want, m[1])))
			if got := runZ3(t, z3, differs); got != "unsat" {
				t.Errorf("the solver answered %s to a result other than %s", got, want.String())
			}
			if got := runZ3(t, z3, negation.ReplaceAllString(script, "")); got != "sat" {
				t.Errorf("the solver answered %s to the script with the arguments", got)
			}
		})
	}
}

// runZ3 answers the first line z3 gives to script.
func runZ3(t *testing.T, z3, script string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, z3, "-in", "-T:100")
	cmd.Stdin = strings.NewReader(script)
	out, _ := cmd.CombinedOutput()
	first, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(first)
}

// What the runtime stops on is an obligation: replace with nothing to search
// for, and pad wider than the runtime pads.
func TestTheStringBuiltinsDefectsAreObligations(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"replace": "fn f(s String) String\n{\n  replace(\"ab\", s, \"x\")\n}\n",
		"pad":     "fn f(n Int) String\n  requires n > 0\n{\n  pad(\"a\", n)\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := verifyRuneSrc(t, src, "f"); rep.Status != verify.Counterexample {
				t.Errorf("got %s (%s)", rep.Status, rep.Detail)
			}
		})
	}
	for name, src := range map[string]string{
		"replace": "fn f(s String) String\n  requires s != \"\"\n{\n  replace(\"ab\", s, \"x\")\n}\n",
		"pad":     "fn f(n Int) String\n  requires n > 0 && n <= 1048576\n{\n  pad(\"a\", n)\n}\n",
	} {
		t.Run(name+" kept", func(t *testing.T) {
			t.Parallel()
			if rep := verifyRuneSrc(t, src, "f"); rep.Status != verify.Proved {
				t.Errorf("got %s (%s)", rep.Status, rep.Detail)
			}
		})
	}
}

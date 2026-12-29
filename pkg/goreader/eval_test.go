package goreader_test

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The functions read here are run twice: as Go runs them, and by evaluator,
// which runs what the reader read of them as its documentation says it means. An
// iteration of a loop is given of the one before only what the loop is said to
// carry (For.Accs, While.Accs), so a variable left out of that is seen.

// A value is an int64, a bool, a string, a []int64, a []any of the fields of a
// struct, or a pointer to one of these.
type evaluator struct{ steps int }

var errPanic = errors.New("panic")

// how a list of statements ends.
type ending int

const (
	runsOff ending = iota
	returned
	broke
	continued
)

type stopped struct{ why string }

type pointer struct{ to any }

type nilPointer struct{}

// values evaluates es, a call that gives several values being all of them.
func (ev *evaluator) values(es []goreader.Expr, want int, env map[string]any) ([]any, error) {
	if c, ok := es[0].(*goreader.Call); ok && len(es) == 1 && len(c.Results) > 1 {
		args, err := ev.values(c.Args, len(c.Args), env)
		if err != nil {
			return nil, err
		}
		return ev.call(c.Func, args)
	}
	out := make([]any, len(es))
	for i, e := range es {
		v, err := ev.expr(e, env)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	if want >= 0 && want != len(out) {
		panic(stopped{"the values do not match the targets"})
	}
	return out, nil
}

func (ev *evaluator) call(f *goreader.Func, args []any) (out []any, err error) {
	env := map[string]any{}
	for i, p := range f.Params {
		env[p.Name] = args[i]
	}
	how, vals, err := ev.run(f.Body, env)
	if err != nil {
		return nil, err
	}
	if how != returned {
		panic(stopped{f.Qualified + " ends without returning"})
	}
	return vals, nil
}

func (ev *evaluator) run(list []goreader.Stmt, env map[string]any) (ending, []any, error) {
	for _, s := range list {
		ev.steps++
		if ev.steps > 1_000_000 {
			panic(stopped{"it does not end"})
		}
		switch s := s.(type) {
		case *goreader.Assign:
			var vals []any
			if len(s.Values) > 0 {
				var err error
				if vals, err = ev.values(s.Values, -1, env); err != nil {
					return 0, nil, err
				}
			}
			for i, n := range s.Targets {
				env[n] = vals[i]
			}
		case *goreader.If:
			c, err := ev.expr(s.Cond, env)
			if err != nil {
				return 0, nil, err
			}
			branch := s.Else
			if c.(bool) {
				branch = s.Then
			}
			if how, vals, err := ev.run(branch, env); err != nil || how != runsOff {
				return how, vals, err
			}
		case *goreader.Return:
			if len(s.Values) == 0 {
				return returned, nil, nil
			}
			vals, err := ev.values(s.Values, -1, env)
			if err != nil {
				return 0, nil, err
			}
			return returned, vals, nil
		case *goreader.Panic:
			return 0, nil, errPanic
		case *goreader.Break:
			return broke, nil, nil
		case *goreader.Continue:
			return continued, nil, nil
		case *goreader.For:
			from, err := ev.expr(s.From, env)
			if err != nil {
				return 0, nil, err
			}
			to, err := ev.expr(s.To, env)
			if err != nil {
				return 0, nil, err
			}
			for i := from.(int64); i < to.(int64); i++ {
				turn := maps.Clone(env)
				turn[s.Var] = i
				how, vals, err := ev.run(s.Body, turn)
				if err != nil || how == returned {
					return how, vals, err
				}
				carry(s.Accs, turn, env)
				if how == broke {
					break
				}
			}
		case *goreader.While:
			for {
				turn := maps.Clone(env)
				c, err := ev.expr(s.Cond, turn)
				if err != nil {
					return 0, nil, err
				}
				if !c.(bool) {
					break
				}
				how, vals, err := ev.run(s.Body, turn)
				if err != nil || how == returned {
					return how, vals, err
				}
				carry(s.Accs, turn, env)
				if how == broke {
					break
				}
			}
		default:
			panic(stopped{fmt.Sprintf("a statement %T", s)})
		}
	}
	return runsOff, nil, nil
}

func carry(names []string, from, to map[string]any) {
	for _, n := range names {
		if _, ok := to[n]; !ok {
			panic(stopped{"a loop carries " + n + ", which has no value before it"})
		}
		to[n] = from[n]
	}
}

func (ev *evaluator) expr(e goreader.Expr, env map[string]any) (any, error) {
	sub := func(es ...goreader.Expr) ([]any, error) {
		out := make([]any, len(es))
		for i, x := range es {
			v, err := ev.expr(x, env)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	switch e := e.(type) {
	case *goreader.Std:
		v, err := sub(e.Args...)
		if err != nil {
			return nil, err
		}
		return std(e, v), nil
	case *goreader.Lit:
		switch e.T.Kind {
		case goreader.Error:
			if e.Sentinel != nil {
				return errorValue{id: e.Int.Int64(), msg: e.Sentinel.Message}, nil
			}
			return errorValue{}, nil
		case goreader.Bool:
			return e.Bool, nil
		case goreader.String:
			return e.Str, nil
		}
		return e.Int.Int64(), nil
	case *goreader.Var:
		v, ok := env[e.Name]
		if !ok {
			panic(stopped{e.At.String() + ": " + e.Name + " has no value"})
		}
		return v, nil
	case *goreader.TableRef:
		return ev.expr(e.Table.Value, env)
	case *goreader.Unary:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		if e.Op == "!" {
			return !v[0].(bool), nil
		}
		return -v[0].(int64), nil
	case *goreader.Binary:
		if e.Op == "&&" || e.Op == "||" {
			x, err := ev.expr(e.X, env)
			if err != nil || x.(bool) == (e.Op == "||") {
				return x, err
			}
			return ev.expr(e.Y, env)
		}
		v, err := sub(e.X, e.Y)
		if err != nil {
			return nil, err
		}
		if b, ok := v[0].(bool); ok {
			return (b == v[1].(bool)) == (e.Op == "=="), nil
		}
		if x, ok := v[0].(errorValue); ok {
			return (x.id == v[1].(errorValue).id) == (e.Op == "=="), nil
		}
		if x, ok := v[0].(string); ok {
			switch y := v[1].(string); e.Op {
			case "+":
				return x + y, nil
			case "==":
				return x == y, nil
			case "!=":
				return x != y, nil
			case "<":
				return x < y, nil
			default:
				panic(stopped{"the operator " + e.Op + " on strings"})
			}
		}
		return binary(e.Op, v[0].(int64), v[1].(int64))
	case *goreader.Call:
		v, err := sub(e.Args...)
		if err != nil {
			return nil, err
		}
		out, err := ev.call(e.Func, v)
		if err != nil {
			return nil, err
		}
		if len(out) != 1 {
			panic(stopped{"a call of " + e.Func.Qualified + " as one value"})
		}
		return out[0], nil
	case *goreader.Ref:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		return pointer{v[0]}, nil
	case *goreader.Deref:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		p, ok := v[0].(pointer)
		if !ok {
			return nil, errPanic
		}
		return p.to, nil
	case *goreader.Nil:
		return nilPointer{}, nil
	case *goreader.IsNil:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		_, ok := v[0].(nilPointer)
		return ok, nil
	case *goreader.Slice:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		x, ok := v[0].(string)
		if !ok {
			panic(stopped{"a slice of anything but a string"})
		}
		bounds := []int64{0, int64(len(x))}
		for i, b := range []goreader.Expr{e.Lo, e.Hi} {
			if b == nil {
				continue
			}
			n, err := ev.expr(b, env)
			if err != nil {
				return nil, err
			}
			bounds[i] = n.(int64)
		}
		if bounds[0] < 0 || bounds[0] > bounds[1] || bounds[1] > int64(len(x)) {
			return nil, errPanic
		}
		return x[bounds[0]:bounds[1]], nil
	case *goreader.Select:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		return v[0].([]any)[e.Field], nil
	case *goreader.Len:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		if x, ok := v[0].(string); ok {
			return int64(len(x)), nil
		}
		if x, ok := v[0].([]string); ok {
			return int64(len(x)), nil
		}
		return int64(len(v[0].([]int64))), nil
	case *goreader.Convert:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		if s, ok := v[0].(string); ok {
			return s, nil
		}
		// The low bits, with the sign of a signed type.
		x := v[0].(int64)
		if e.T.Bits < 64 {
			x &= 1<<e.T.Bits - 1
			if e.T.Signed && x >= 1<<(e.T.Bits-1) {
				x -= 1 << e.T.Bits
			}
		}
		return x, nil
	case *goreader.RuneWidth:
		v, err := sub(e.X, e.At)
		if err != nil {
			return nil, err
		}
		x, at := v[0].(string), v[1].(int64)
		if at < 0 || at >= int64(len(x)) {
			panic(stopped{"the width of a rune is asked past the end"})
		}
		_, n := utf8.DecodeRuneInString(x[at:])
		return int64(n), nil
	case *goreader.ByteString:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		return string([]byte{byte(v[0].(int64))}), nil
	case *goreader.Runes:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		out := []int64{}
		for _, r := range v[0].(string) {
			out = append(out, int64(r))
		}
		return out, nil
	case *goreader.RunesString:
		v, err := sub(e.X)
		if err != nil {
			return nil, err
		}
		var out []rune
		for _, r := range v[0].([]int64) {
			out = append(out, rune(r))
		}
		return string(out), nil
	case *goreader.Make:
		v, err := sub(e.N)
		if err != nil {
			return nil, err
		}
		n := v[0].(int64)
		room := n
		if e.Cap != nil {
			c, err := ev.expr(e.Cap, env)
			if err != nil {
				return nil, err
			}
			room = c.(int64)
		}
		if n < 0 || room < n {
			return nil, errPanic
		}
		return make([]int64, n), nil
	case *goreader.Index:
		v, err := sub(e.X, e.I)
		if err != nil {
			return nil, err
		}
		i := v[1].(int64)
		if x, ok := v[0].(string); ok {
			if i < 0 || i >= int64(len(x)) {
				return nil, errPanic
			}
			return int64(x[i]), nil
		}
		if x, ok := v[0].([]string); ok {
			return x[i], nil
		}
		xs := v[0].([]int64)
		if i < 0 || i >= int64(len(xs)) {
			return nil, errPanic
		}
		return xs[i], nil
	case *goreader.Composite:
		v, err := sub(e.Fields...)
		if err != nil {
			return nil, err
		}
		if e.T.Kind == goreader.Struct {
			return v, nil
		}
		if e.T.Elem != nil && e.T.Elem.Kind == goreader.String {
			out := make([]string, len(v))
			for i, x := range v {
				out[i] = x.(string)
			}
			return out, nil
		}
		return ints(v), nil
	case *goreader.Append:
		v, err := sub(append([]goreader.Expr{e.X}, e.Elems...)...)
		if err != nil {
			return nil, err
		}
		return append(append([]int64{}, v[0].([]int64)...), ints(v[1:])...), nil
	case *goreader.Update:
		v, err := sub(e.X, e.I, e.V)
		if err != nil {
			return nil, err
		}
		xs, i := append([]int64{}, v[0].([]int64)...), v[1].(int64)
		if i < 0 || i >= int64(len(xs)) {
			return nil, errPanic
		}
		xs[i] = v[2].(int64)
		return xs, nil
	}
	panic(stopped{fmt.Sprintf("an expression %T", e)})
}

// errorValue is a Go error: nil where it is the zero value, a sentinel by its
// ID, and one made by errors.New by -1.
type errorValue struct {
	id  int64
	msg string
}

// std is what a function of errors, fmt or unicode that is modeled gives of args.
func std(e *goreader.Std, args []any) any {
	switch e.Pkg + "." + e.Name {
	case "errors.New":
		return errorValue{id: -1, msg: args[0].(string)}
	case "unicode.ToLower":
		return int64(unicode.ToLower(rune(args[0].(int64))))
	case "unicode.ToUpper":
		return int64(unicode.ToUpper(rune(args[0].(int64))))
	case "fmt.Sprintf":
		var out strings.Builder
		for _, p := range e.Format {
			if p.Verb == 0 {
				out.WriteString(p.Text)
				continue
			}
			arg := args[0]
			args = args[1:]
			if err, ok := arg.(errorValue); ok {
				switch {
				case err.id != 0:
					out.WriteString(err.msg)
				case p.Verb == 's':
					out.WriteString("%!s(<nil>)")
				default:
					out.WriteString("<nil>")
				}
				continue
			}
			fmt.Fprintf(&out, "%"+string(p.Verb), arg)
		}
		return out.String()
	}
	panic(stopped{"a call of " + e.Pkg + "." + e.Name})
}

func ints(vs []any) []int64 {
	out := make([]int64, len(vs))
	for i, v := range vs {
		out[i] = v.(int64)
	}
	return out
}

func binary(op string, x, y int64) (any, error) {
	switch op {
	case "+":
		return x + y, nil
	case "-":
		return x - y, nil
	case "*":
		return x * y, nil
	case "/", "%":
		if y == 0 {
			return nil, errPanic
		}
		if op == "/" {
			return x / y, nil
		}
		return x % y, nil
	case "==":
		return x == y, nil
	case "!=":
		return x != y, nil
	case "<":
		return x < y, nil
	case "<=":
		return x <= y, nil
	case ">":
		return x > y, nil
	case ">=":
		return x >= y, nil
	}
	panic(stopped{"the operator " + op})
}

// evalInputs are what each function, of a, b int and xs []int, is run on.
func evalInputs() (out [][3]any) {
	for _, a := range []int64{-1, 0, 1, 2, 3, 5} {
		for _, b := range []int64{0, 1, 2, 4} {
			for _, xs := range [][]int64{{}, {3}, {0, 2, 1}, {1, 1, 4, 2, 7}} {
				out = append(out, [3]any{a, b, xs})
			}
		}
	}
	return out
}

// sameAsGo reads the functions names of src, each of a, b int and xs []int and
// giving an int, and runs what is read of each and Go's own on evalInputs.
func sameAsGo(t *testing.T, src string, names []string) {
	t.Helper()
	files := map[string]string{"lib/lib.go": "package lib\n\n" + src + "\n"}
	r := newReader(t, files)
	dir := t.TempDir()
	var main strings.Builder
	main.WriteString("package main\n\nimport (\n\t\"fmt\"\n\n\t\"" + libPath + "\"\n)\n\n" +
		"func try(f func(int, int, []int) int, a, b int, xs []int) {\n\tdefer func() {\n\t\tif recover() != nil {\n\t\t\tfmt.Println(\"panic\")\n\t\t}\n\t}()\n\tfmt.Println(f(a, b, xs))\n}\n\nfunc main() {\n")
	for _, n := range names {
		fmt.Fprintf(&main, "\tfor _, a := range []int{-1, 0, 1, 2, 3, 5} {\n\t\tfor _, b := range []int{0, 1, 2, 4} {\n\t\t\tfor _, xs := range [][]int{{}, {3}, {0, 2, 1}, {1, 1, 4, 2, 7}} {\n\t\t\t\ttry(lib.%s, a, b, xs)\n\t\t\t}\n\t\t}\n\t}\n", n)
	}
	main.WriteString("}\n")
	for name, text := range map[string]string{"go.mod": files["go.mod"], "lib/lib.go": files["lib/lib.go"], "main.go": main.String()} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s\n%s", err, stderr.String(), src)
	}
	want := strings.Split(strings.TrimSpace(string(raw)), "\n")
	inputs := evalInputs()
	if len(want) != len(names)*len(inputs) {
		t.Fatalf("Go gave %d lines for %d functions on %d inputs", len(want), len(names), len(inputs))
	}
	for i, n := range names {
		f, rej := r.Read(libPath, n)
		if rej != nil {
			t.Errorf("%s is not read: %v", n, rej)
			continue
		}
		for k, in := range inputs {
			if got := evaluated(f, in); got != want[i*len(inputs)+k] {
				t.Errorf("%s(%v) is read as %s, and Go gives %s:\n%s", n, in, got, want[i*len(inputs)+k], funcText(src, n))
				break
			}
		}
	}
}

func evaluated(f *goreader.Func, in [3]any) (out string) {
	defer func() {
		if v := recover(); v != nil {
			s, ok := v.(stopped)
			if !ok {
				panic(v)
			}
			out = s.why
		}
	}()
	v, err := (&evaluator{}).call(f, in[:])
	if err != nil {
		return err.Error()
	}
	return big.NewInt(v[0].(int64)).String()
}

// funcText is the text of the function name in src.
func funcText(src, name string) string {
	_, rest, _ := strings.Cut(src, "func "+name+"(")
	body, _, _ := strings.Cut(rest, "\n}\n")
	return "func " + name + "(" + body + "\n}"
}

// loopForms are the forms of loops and jumps, each a body of
// func(a, b int, xs []int) int.
var loopForms = map[string]string{
	"Down":            "s := 0\n\tfor i := len(xs) - 1; i >= 0; i-- {\n\t\ts = s*3 + xs[i]\n\t}\n\treturn s",
	"Step":            "s := 0\n\tfor i := 0; i < len(xs); i += 2 {\n\t\ts = s*3 + xs[i]\n\t}\n\treturn s",
	"AtMost":          "s := 0\n\tfor i := 1; i <= b; i++ {\n\t\ts = s*2 + i\n\t}\n\treturn s",
	"TwoVars":         "s := 0\n\tfor i, j := 0, len(xs)-1; i < j; i, j = i+1, j-1 {\n\t\ts = s*5 + xs[i] - xs[j]\n\t}\n\treturn s",
	"BodySkips":       "s := 0\n\tfor i := 0; i < len(xs); i++ {\n\t\tif xs[i] == 1 {\n\t\t\ti++\n\t\t}\n\t\ts = s*3 + i\n\t}\n\treturn s",
	"BodyMovesBound":  "s, n := 0, b\n\tfor i := 0; i < n; i++ {\n\t\tif i == 1 {\n\t\t\tn--\n\t\t}\n\t\ts = s*3 + i\n\t}\n\treturn s*10 + n",
	"ContinuePosts":   "s := 0\n\tfor i := 0; i <= b; i++ {\n\t\tif i == a {\n\t\t\tcontinue\n\t\t}\n\t\ts = s*3 + i\n\t}\n\treturn s",
	"ContinueSwitch":  "s := 0\n\tfor i := b; i >= 0; i-- {\n\t\tswitch i {\n\t\tcase a:\n\t\t\tcontinue\n\t\tcase 0:\n\t\t\ts += 100\n\t\t}\n\t\ts = s*3 + i\n\t}\n\treturn s",
	"NoPost":          "s := 0\n\tfor i := 0; i < b; {\n\t\ti += 2\n\t\ts = s*3 + i\n\t}\n\treturn s",
	"NoInit":          "s, i := 0, a\n\tfor ; i < b; i++ {\n\t\ts = s*3 + i\n\t}\n\treturn s*10 + i",
	"NoCond":          "s := 0\n\tfor i := a; ; i++ {\n\t\tif i >= b {\n\t\t\treturn s*10 + i\n\t\t}\n\t\ts = s*3 + i\n\t}",
	"ShadowedIndex":   "i := a\n\tfor i := 0; i <= b; i++ {\n\t\ti := i * 2\n\t\ti++\n\t\ta += i\n\t}\n\treturn a*100 + i",
	"RangeKey":        "s := 0\n\tfor i := range xs {\n\t\ti *= 2\n\t\ti++\n\t\ts = s*3 + i\n\t}\n\treturn s",
	"RangeInt":        "s := 0\n\tfor i := range b {\n\t\tif i == a {\n\t\t\ti = 9\n\t\t}\n\t\ts = s*3 + i\n\t}\n\treturn s",
	"RangeValue":      "s := 0\n\tfor i, x := range xs {\n\t\tif x > a {\n\t\t\tx -= a\n\t\t}\n\t\ts = s*3 + x + i\n\t}\n\treturn s",
	"RangeInner":      "s := 0\n\tfor i, x := range xs {\n\t\tfor range b {\n\t\t\tx++\n\t\t\ti--\n\t\t}\n\t\ts = s*3 + x*i\n\t}\n\treturn s",
	"SliceWritten":    "ys := []int{a, b, 3}\n\tfor i := 0; i < len(ys); i++ {\n\t\tys[i] += i\n\t\tif ys[0] == 2 {\n\t\t\tys[0] = 0\n\t\t}\n\t}\n\treturn ys[0]*100 + ys[1]*10 + ys[2]",
	"SliceGrows":      "ys := []int{a, b}\n\tfor i := 0; i < len(ys); i++ {\n\t\tif len(ys) < 5 {\n\t\t\tys = append(ys, ys[i]+1)\n\t\t}\n\t}\n\treturn ys[4]*100 + ys[2]",
	"BreakLabel":      "s := 0\nouter:\n\tfor i := range b {\n\t\tfor _, x := range xs {\n\t\t\tif x == i {\n\t\t\t\tbreak outer\n\t\t\t}\n\t\t\ts = s*2 + x\n\t\t}\n\t\ts += 10\n\t}\n\treturn s",
	"ContinueLabel":   "s := 0\nouter:\n\tfor i := 0; i < b; i++ {\n\t\tfor _, x := range xs {\n\t\t\tif x == i {\n\t\t\t\tcontinue outer\n\t\t\t}\n\t\t\ts = s*2 + x\n\t\t}\n\t\ts += 10\n\t}\n\treturn s",
	"ContinueLowered": "s := 0\nouter:\n\tfor i := b; i > 0; i-- {\n\t\tfor _, x := range xs {\n\t\t\tif x == i {\n\t\t\t\tcontinue outer\n\t\t\t}\n\t\t\ts = s*2 + x\n\t\t}\n\t\ts += 10\n\t}\n\treturn s",
	"ThreeDeep":       "s := 0\nouter:\n\tfor i := range b {\n\tmiddle:\n\t\tfor j := range 3 {\n\t\t\tfor _, x := range xs {\n\t\t\t\tswitch {\n\t\t\t\tcase x == i+j:\n\t\t\t\t\tcontinue outer\n\t\t\t\tcase x == a:\n\t\t\t\t\tbreak middle\n\t\t\t\tcase x == 7:\n\t\t\t\t\tbreak outer\n\t\t\t\t}\n\t\t\t\ts = s*2 + x\n\t\t\t}\n\t\t\ts += 10\n\t\t}\n\t\ts++\n\t}\n\treturn s",
	"OwnLabel":        "s := 0\nloop:\n\tfor _, x := range xs {\n\t\tswitch x {\n\t\tcase 1:\n\t\t\tcontinue loop\n\t\tcase 4:\n\t\t\tbreak loop\n\t\t}\n\t\ts = s*3 + x\n\t}\n\treturn s",
	"LabelSwitch":     "s := a\nout:\n\tswitch {\n\tcase a > 0:\n\t\tfor _, x := range xs {\n\t\t\tif x == b {\n\t\t\t\tbreak out\n\t\t\t}\n\t\t\ts += x\n\t\t}\n\t\ts *= 2\n\tdefault:\n\t\ts--\n\t}\n\treturn s",
	"LabelInner":      "s := a\nout:\n\tswitch {\n\tcase a >= 0:\n\t\tswitch b {\n\t\tcase 1:\n\t\t\tbreak out\n\t\tcase 2:\n\t\t\tbreak\n\t\tdefault:\n\t\t\ts += 3\n\t\t}\n\t\ts *= 2\n\t}\n\treturn s",
	"BreakSwitch":     "s := 0\n\tfor _, x := range xs {\n\t\tswitch {\n\t\tcase x > a:\n\t\t\tif x == b {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\ts += 10\n\t\tcase x == a:\n\t\t\tbreak\n\t\tdefault:\n\t\t\ts++\n\t\t}\n\t\ts *= 2\n\t}\n\treturn s",
	"BreakBothRunOn":  "s := 0\n\tswitch {\n\tcase a > 0:\n\t\tif b > 0 {\n\t\t\tif b == 2 {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\ts++\n\t\t} else {\n\t\t\ts += 2\n\t\t}\n\t\ts *= 5\n\t\tif a == 5 {\n\t\t\tbreak\n\t\t}\n\t\ts += 7\n\t}\n\treturn s",
	"Fallthrough":     "s := 1\n\tswitch a {\n\tcase 0:\n\t\ts *= 2\n\t\tfallthrough\n\tcase 1:\n\t\ts *= 3\n\t\tif b == 1 {\n\t\t\tbreak\n\t\t}\n\t\tfallthrough\n\tdefault:\n\t\ts *= 5\n\t\tfallthrough\n\tcase 2:\n\t\tt := s\n\t\ts = t * 7\n\tcase 3:\n\t\ts = 9\n\t}\n\treturn s",
	"FallInLoop":      "s := 1\n\tfor i := 0; i < 6; i++ {\n\t\tswitch {\n\t\tcase i == a:\n\t\t\ts += 2\n\t\t\tfallthrough\n\t\tcase i == b:\n\t\t\tfor _, x := range xs {\n\t\t\t\ts = s*2 + x\n\t\t\t}\n\t\t\tcontinue\n\t\t}\n\t\ts++\n\t}\n\treturn s",
	"WhileInFor":      "s := 0\n\tfor _, x := range xs {\n\t\tfor x > 0 {\n\t\t\tx /= 2\n\t\t\ts++\n\t\t}\n\t\ts *= 2\n\t}\n\treturn s",
	"ForeverInFor":    "s := 0\n\tfor i := range b {\n\t\tfor {\n\t\t\tif s%3 == i {\n\t\t\t\tbreak\n\t\t\t}\n\t\t\ts++\n\t\t\tif s > 50 {\n\t\t\t\treturn -1\n\t\t\t}\n\t\t}\n\t\ts++\n\t}\n\treturn s",
	"ReturnInner":     "for i := b; i >= 0; i-- {\n\t\tfor j, x := range xs {\n\t\t\tif x == i {\n\t\t\t\treturn i*10 + j\n\t\t\t}\n\t\t}\n\t}\n\treturn -1",
	"CallsLoops":      "s := 0\n\tfor _, x := range xs {\n\t\ts = s*2 + sum(x, b) + depth(x)\n\t}\n\treturn s",
	"RecursesInLoop":  "if a <= 0 {\n\t\treturn 1\n\t}\n\ts := b\n\tfor i := range a {\n\t\ts += RecursesInLoop(i, b, xs)\n\t}\n\treturn s",
	"RecursesAndLoop": "s := 0\n\tfor _, x := range xs {\n\t\ts += x\n\t}\n\tif a <= 0 {\n\t\treturn s\n\t}\n\treturn s*2 + RecursesAndLoop(a-1, b, xs)",
	"PanicsInPost":    "s := 0\n\tfor i := 0; i < b; i += 4 / a {\n\t\ts++\n\t\tif s > 9 {\n\t\t\treturn s\n\t\t}\n\t}\n\treturn s",
	"NamedResult":     "return named(a, b)",
}

const loopHelpers = "func sum(n, b int) int {\n\ts := 0\n\tfor i := n; i > 0; i-- {\n\t\ts += i * b\n\t}\n\treturn s\n}\n\n" +
	"func depth(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\treturn 1 + depth(n/2)\n}\n\n" +
	"func named(a, b int) (r int) {\nloop:\n\tfor {\n\t\tswitch {\n\t\tcase r > a:\n\t\t\tbreak loop\n\t\tcase r == b:\n\t\t\tr += 2\n\t\t\treturn\n\t\t}\n\t\tr++\n\t}\n\treturn\n}\n"

// Each form of a loop, a jump, a switch and a call in a loop that is read does
// what Go does.
func TestLoopsAreReadAsGoRunsThem(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(loopHelpers)
	var names []string
	for n, body := range loopForms {
		names = append(names, n)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\t%s\n}\n", n, body)
	}
	sameAsGo(t, src.String(), names)
}

// generator writes functions of loops, switches and jumps at random.
type generator struct {
	r      *rand.Rand
	b      strings.Builder
	labels int
	vars   int
	// scope are the variables that may be read and assigned, and targets what
	// a jump may name.
	scope   []string
	targets []genTarget
	size    int
	// buffers is set where the buffers w, p and q of bufferStart are in
	// scope.
	buffers bool
	// strings is set where the helper pick is, and a loop may range over
	// the string it gives.
	strings bool
	// calls, where set, writes in place of a statement one that calls what
	// writes through a pointer, and reports whether it did.
	calls func(depth int) bool
}

type genTarget struct {
	label      string
	loop, used bool
}

func (g *generator) line(depth int, format string, args ...any) {
	g.b.WriteString(strings.Repeat("\t", depth) + fmt.Sprintf(format, args...) + "\n")
}

func (g *generator) variable() string { return g.scope[g.r.IntN(len(g.scope))] }

func (g *generator) operand() string {
	switch g.r.IntN(5) {
	case 0, 1:
		return fmt.Sprint(g.r.IntN(6))
	case 2:
		return "len(xs)"
	}
	return g.variable()
}

func (g *generator) cond() string {
	if g.buffers && g.r.IntN(3) == 0 {
		switch g.r.IntN(3) {
		case 0:
			return g.buffer() + ".Len() > " + g.operand()
		case 1:
			return g.buffer() + ".String() == " + g.buffer() + ".String()"
		default:
			return g.buffer() + ".String() < " + g.text()
		}
	}
	return g.operand() + " " + []string{"<", "<=", "==", "!=", ">"}[g.r.IntN(5)] + " " + g.operand()
}

// block writes statements, and reports whether the last one jumps away.
func (g *generator) block(depth int) {
	inScope := len(g.scope)
	for range 1 + g.r.IntN(3) {
		if g.stmt(depth) {
			break
		}
	}
	g.scope = g.scope[:inScope]
}

func (g *generator) stmt(depth int) (jumps bool) {
	g.size++
	if g.calls != nil && g.calls(depth) {
		return false
	}
	if g.buffers && g.r.IntN(3) == 0 {
		g.write(depth)
		return false
	}
	pick := g.r.IntN(12)
	if g.size > 40 || depth > 6 {
		pick = g.r.IntN(4)
	}
	switch pick {
	case 0, 1:
		g.line(depth, "%s = (%s*%d + %s) %% 97", g.variable(), g.variable(), 1+g.r.IntN(3), g.operand())
	case 2:
		g.line(depth, "%s%s", g.variable(), []string{"++", "--"}[g.r.IntN(2)])
	case 3:
		return g.jump(depth)
	case 4:
		g.vars++
		v := fmt.Sprintf("v%d", g.vars)
		g.line(depth, "%s := %s", v, g.operand())
		g.line(depth, "_ = %s", v)
		g.scope = append(g.scope, v)
	case 5, 6:
		g.line(depth, "if %s {", g.cond())
		g.block(depth + 1)
		if g.r.IntN(2) == 0 {
			g.line(depth, "} else {")
			g.block(depth + 1)
		}
		g.line(depth, "}")
	case 7, 8:
		g.choice(depth)
	default:
		g.loop(depth)
	}
	return false
}

// jump writes a break, a continue or a return.
func (g *generator) jump(depth int) bool {
	if len(g.targets) == 0 || g.r.IntN(6) == 0 {
		g.line(depth, "if %s {", g.cond())
		g.line(depth+1, "return %s", g.variable())
		g.line(depth, "}")
		return false
	}
	i := g.r.IntN(len(g.targets))
	to := &g.targets[i]
	word := "break"
	if to.loop && g.r.IntN(2) == 0 {
		word = "continue"
	}
	label := " " + to.label
	if i == len(g.targets)-1 && g.r.IntN(2) == 0 {
		label = ""
	} else {
		to.used = true
	}
	if g.r.IntN(3) > 0 {
		g.line(depth, "if %s {", g.cond())
		g.line(depth+1, "%s%s", word, label)
		g.line(depth, "}")
		return false
	}
	g.line(depth, "%s%s", word, label)
	return true
}

// target writes, with write, a statement a jump may name, with its label where
// one does.
func (g *generator) target(depth int, loop bool, write func()) {
	g.labels++
	outer := g.b
	g.b = strings.Builder{}
	g.targets = append(g.targets, genTarget{label: fmt.Sprintf("l%d", g.labels), loop: loop})
	write()
	to := g.targets[len(g.targets)-1]
	g.targets = g.targets[:len(g.targets)-1]
	text := g.b.String()
	g.b = strings.Builder{}
	g.b.WriteString(outer.String())
	if to.used {
		g.line(depth-1, "%s:", to.label)
	}
	g.b.WriteString(text)
}

func (g *generator) choice(depth int) {
	g.target(depth, false, func() {
		tag := g.r.IntN(2) == 0
		if tag {
			g.line(depth, "switch %s {", g.variable())
		} else {
			g.line(depth, "switch {")
		}
		n := 2 + g.r.IntN(3)
		deflt := g.r.IntN(n + 1)
		for i := range n {
			switch {
			case i == deflt:
				g.line(depth, "default:")
			case tag:
				g.line(depth, "case %d:", i)
			default:
				g.line(depth, "case %s:", g.cond())
			}
			g.block(depth + 1)
			if i < n-1 && g.r.IntN(3) == 0 {
				g.line(depth+1, "fallthrough")
			}
		}
		g.line(depth, "}")
	})
}

func (g *generator) loop(depth int) {
	g.target(depth, true, func() {
		inScope := len(g.scope)
		g.vars++
		v := fmt.Sprintf("v%d", g.vars)
		kind := g.r.IntN(8)
		if g.strings && g.r.IntN(2) == 0 {
			kind = 8 + g.r.IntN(3)
		}
		switch kind {
		case 8:
			g.line(depth, "for %s := range pick(%s) {", v, g.operand())
		case 9, 10:
			r := v + "r"
			g.line(depth, "for %s, %s := range pick(%s) + pick(%s) {", v, r, g.operand(), g.operand())
			g.line(depth+1, "s = (s*31 + int(%s) + %s*7) %% 997", r, v)
		case 0:
			g.line(depth, "for %s := range xs {", v)
		case 1:
			g.line(depth, "for _, %s := range xs {", v)
		case 2:
			g.line(depth, "for %s := range %s {", v, g.operand())
		case 3:
			g.line(depth, "for %s := %s; %s > 0; %s-- {", v, g.operand(), v, v)
		case 4:
			g.line(depth, "for %s := 0; %s < %s; %s += 2 {", v, v, g.operand(), v)
		case 5:
			g.line(depth, "for %s {", g.cond())
			v = ""
		case 6:
			g.line(depth, "for {")
			v = ""
		default:
			g.line(depth, "for %s := 0; %s < %s; %s++ {", v, v, g.operand(), v)
		}
		if v != "" {
			g.line(depth+1, "_ = %s", v)
			g.scope = append(g.scope, v)
		}
		// fuel ends the function where the loops do not.
		g.line(depth+1, "if fuel--; fuel < 0 {")
		g.line(depth+2, "return s")
		g.line(depth+1, "}")
		g.block(depth + 1)
		g.line(depth, "}")
		g.scope = g.scope[:inScope]
	})
}

// Functions of loops, switches, labels and jumps written at random do what is
// read of them.
func TestLoopsWrittenAtRandomAreReadAsGoRunsThem(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	var names []string
	for i := range 300 {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 7)), scope: []string{"a", "b", "s"}}
		for range 2 {
			g.stmt(1)
		}
		g.loop(1)
		name := fmt.Sprintf("R%d", i)
		names = append(names, name)
		fmt.Fprintf(&src, "func %s(a, b int, xs []int) int {\n\ts, fuel := 0, 200\n\t_ = fuel\n%s\treturn s*1000 + a*10 + b\n}\n\n", name, g.b.String())
	}
	sameAsGo(t, src.String(), names)
}

// bufferStart declares the buffers of a function written at random, and
// bufferEnd gives what they hold, and s, a and b, as one number.
const bufferStart = "\tvar w strings.Builder\n\tp := new(bytes.Buffer)\n\tq := bytes.NewBufferString(\"q\\xff\")\n"

const bufferEnd = "\th := 0\n" +
	"\tfor _, t := range []string{w.String(), p.String(), q.String()} {\n\t\th = (h*7 + len(t)) % 1000003\n\t\tfor i := 0; i < len(t); i++ {\n\t\t\th = (h*31 + int(t[i])) % 1000003\n\t\t}\n\t\tfor _, r := range t {\n\t\t\th = (h*37 + int(r)) % 1000003\n\t\t}\n\t}\n" +
	"\treturn h*1000000 + s*1000 + a*10 + b\n"

func (g *generator) buffer() string { return []string{"w", "p", "q"}[g.r.IntN(3)] }

// text is a string: empty, of bytes that are not UTF-8, or not ASCII.
func (g *generator) text() string {
	return []string{`""`, `"a"`, `"é"`, `"\x80"`, `"\xc3"`, `"\x00z"`, `"\U0001F600"`}[g.r.IntN(7)]
}

// write writes a statement that writes to, empties or moves a buffer.
func (g *generator) write(depth int) {
	to := g.buffer()
	switch g.r.IntN(12) {
	case 11:
		// Only while w is short, as below.
		g.line(depth, "if w.Len() < 40 && p.Len() < 200 && q.Len() < 200 {")
		g.vars++
		g.line(depth+1, `n%d, _ := fmt.Fprintf(%s, "%%s|%%v;%%d%%%%", %s.String(), len(xs) > %s, %s.Len()-%s)`, g.vars, []string{"&w", "p", "q"}[g.r.IntN(3)], g.buffer(), g.operand(), g.buffer(), g.operand())
		g.line(depth+1, "s = (s*7 + n%d) %% 97", g.vars)
		g.line(depth, "}")
	case 0:
		g.line(depth, "%s.WriteString(%s)", to, g.text())
	case 1:
		g.line(depth, "%s.WriteByte(byte(len(xs) + %s*%d))", to, g.operand(), []int{1, 37, 64, 129, -1}[g.r.IntN(5)])
	case 2:
		g.line(depth, "%s.WriteRune(rune(%s * %d))", to, g.operand(), []int{1, 100, 0x3000, 0x110000, -1, 0xD800}[g.r.IntN(6)])
	case 3:
		g.line(depth, "p.WriteTo(q)")
	case 4:
		g.line(depth, "_, _ = q.WriteTo(p)")
	case 5:
		g.line(depth, "%s.Reset()", to)
	case 6:
		g.vars++
		g.line(depth, "n%d, err%d := %s.WriteString(%s)", g.vars, g.vars, to, g.text())
		g.line(depth, "if err%d == nil {", g.vars)
		g.line(depth+1, "s = (s*3 + n%d) %% 97", g.vars)
		g.line(depth, "}")
	case 7:
		g.vars++
		v := fmt.Sprintf("t%d", g.vars)
		g.line(depth, "var %s bytes.Buffer", v)
		g.line(depth, "%s.WriteString(w.String())", v)
		g.line(depth, "%s.WriteByte(200)", v)
		g.line(depth, "%s.WriteTo(p)", v)
		g.line(depth, "%s = (%s + %s.Len()) %% 97", g.variable(), g.variable(), v)
	case 8:
		g.line(depth, "%s.Grow(%s)", to, g.operand())
	case 9:
		// Only while w is short, or the strings double at each turn.
		g.line(depth, "if w.Len() < 40 && p.Len() < 200 {")
		g.line(depth+1, "w.WriteString(p.String())")
		g.line(depth, "}")
	default:
		g.vars++
		g.line(depth, "n%d, _ := %s.WriteRune(%s)", g.vars, to, []string{"'a'", "-1", "0xD800", "0x7FF", "0x10FFFF"}[g.r.IntN(5)])
		g.line(depth, "s = (s*5 + n%d) %% 97", g.vars)
	}
}

const bufferImport = "import (\n\t\"bytes\"\n\t\"errors\"\n\t\"fmt\"\n\t\"strings\"\n)\n\nvar (\n\t_     = fmt.Sprint\n\tErrOwn = errors.New(\"own\")\n)\n\n"

// bufferForms are uses of buffers, each a body of func(a, b int, xs []int)
// int that ends with bufferEnd.
var bufferForms = map[string]string{
	"Empty":      "s := w.Len()\n",
	"Bytes":      "s := 0\n\tfor _, x := range xs {\n\t\tp.WriteByte(byte(x + 126))\n\t\tp.WriteByte(byte(a - 1))\n\t}\n\tw.Write(nil)\n",
	"Runes":      "s := 0\n\tfor _, r := range []rune{-1, 0, 'a', 0x80, 0x7ff, 0x800, 0xD800, 0xDFFF, 0xFFFD, 0x10000, 0x10FFFF, 0x110000} {\n\t\tn, _ := w.WriteRune(r)\n\t\ts += n\n\t\tp.WriteRune(r)\n\t}\n",
	"Reuse":      "s := 0\n\tfor i := range b {\n\t\tp.WriteString(\"x\")\n\t\tif i == a {\n\t\t\tp.Reset()\n\t\t}\n\t\tw.Reset()\n\t\tw.WriteString(p.String())\n\t}\n",
	"Chain":      "s := 0\n\tp.WriteString(\"ab\")\n\tn, _ := p.WriteTo(q)\n\tm, _ := q.WriteTo(p)\n\tk, _ := q.WriteTo(p)\n\ts = int(n)*10000 + int(m)*100 + int(k) + p.Len() + q.Len()\n",
	"Early":      "s := 0\n\tfor _, x := range xs {\n\t\tw.WriteByte('a')\n\t\tif x == a {\n\t\t\treturn w.Len()*100 + b\n\t\t}\n\t}\n",
	"BoundGrows": "s := 0\n\tfor i := 0; i < w.Len()+b; i++ {\n\t\tif w.Len() < 4 {\n\t\t\tw.WriteString(\"é\")\n\t\t}\n\t\ts++\n\t}\n",
	"BoundMoves": "s := 0\n\tfor i := 0; i < q.Len(); i++ {\n\t\tq.WriteTo(p)\n\t\ts++\n\t}\n",
	"BoundOnce":  "s := 0\n\tp.WriteString(\"ab\")\n\tfor range p.Len() {\n\t\tp.WriteByte('c')\n\t\ts++\n\t}\n\tfor _, r := range p.String() {\n\t\tp.WriteRune(r)\n\t\ts++\n\t}\n",
	"OwnWrite":   "s := 0\n\tp.WriteString(\"ab\")\n\tn, _ := p.WriteString(p.String() + q.String())\n\ts = n\n",
	"Grow":       "s := 0\n\tw.Grow(a)\n\tp.Grow(b - 1)\n",
	"Room":       "s := 0\n\troom := make([]byte, 0, a+b)\n\tr := bytes.NewBuffer(room)\n\tr.WriteString(\"z\")\n\tr.WriteTo(p)\n",
	"MakeCap":    "ys := make([]int, a, b)\n\tys = append(ys, 7)\n\ts := len(ys)*10 + ys[0]\n",
	"Sprintf":    "s := 0\n\tfor _, x := range []string{\"\", \"é\", \"\\xff%d\", \"<nil>\"} {\n\t\tw.WriteString(fmt.Sprintf(\"%s=%v,%d;%v %%\", x, a-b*3, -a, a == b))\n\t}\n",
	"Widths":     "s := 0\n\tfor _, x := range xs {\n\t\tfmt.Fprintf(&w, \"%d %v %d %v %v;\", int8(x*100), uint8(x-3), 'é'+rune(x), byte(x), uint32(x-2))\n\t}\n",
	"Errors":     "var err error\n\tif a > 0 {\n\t\terr = errors.New(fmt.Sprintf(\"bad %d\", a))\n\t}\n\tif a > 2 {\n\t\terr = ErrOwn\n\t}\n\tfmt.Fprintf(p, \"%v|%s\", err, err)\n\ts := 0\n",
	"Printed":    "s := 0\n\tfor i := range b {\n\t\tn, _ := fmt.Fprintf(&w, \"%d\", w.Len()*1000+i)\n\t\ts += n\n\t\tfmt.Fprintf(q, \"\")\n\t}\n",
	"InPost":     "s := 0\n\tfor i := 0; i < b; w.WriteByte('p') {\n\t\ti++\n\t\tif i == a {\n\t\t\tcontinue\n\t\t}\n\t\ts++\n\t}\n",
}

// Each use of a buffer that is read does what Go does.
func TestBuffersAreReadAsGoRunsThem(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(bufferImport)
	var names []string
	for n, body := range bufferForms {
		names = append(names, n)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n%s\t%s%s}\n", n, bufferStart, body, bufferEnd)
	}
	sameAsGo(t, src.String(), names)
}

// Functions of buffers written to in loops and branches at random do what is
// read of them.
func TestBuffersWrittenAtRandomAreReadAsGoRunsThem(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(bufferImport)
	var names []string
	for i := range 200 {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 11)), scope: []string{"a", "b", "s"}, buffers: true}
		for range 3 {
			g.stmt(1)
		}
		g.loop(1)
		g.write(1)
		name := fmt.Sprintf("B%d", i)
		names = append(names, name)
		fmt.Fprintf(&src, "func %s(a, b int, xs []int) int {\n\ts, fuel := 0, 60\n\t_ = fuel\n%s%s%s}\n\n", name, bufferStart, g.b.String(), bufferEnd)
	}
	sameAsGo(t, src.String(), names)
}

const pointerImport = "import (\n\t\"bytes\"\n\t\"strings\"\n)\n\n"

// pointerHelpers write through what they are given, in each of the forms that
// are read.
const pointerHelpers = "type T struct {\n\tN int\n\tS string\n}\n\n" +
	"func (t *T) add(k int) int {\n\tt.N = (t.N + k) % 97\n\treturn t.N\n}\n\n" +
	"func (t *T) get() int { return t.N*10 + len(t.S) }\n\n" +
	"func (t *T) put(s string) {\n\tif len(t.S) < 6 {\n\t\tt.S += s\n\t\treturn\n\t}\n\tt.S = s\n}\n\n" +
	"func both(t *T, n *int) bool {\n\tr := t.add(3)\n\t*n = (*n + r) % 97\n\tt.put(\"b\")\n\treturn *n > 40\n}\n\n" +
	"func reset(t *T, k int) {\n\tif k > 3 {\n\t\treturn\n\t}\n\t*t = T{N: k}\n}\n\n" +
	"func pad(b *bytes.Buffer, n int) int {\n\tfor b.Len() < n%7 {\n\t\tb.WriteByte('.')\n\t}\n\treturn b.Len()\n}\n\n" +
	"func word(b *strings.Builder, s string) {\n\tif b.Len() < 20 {\n\t\tb.WriteString(s)\n\t}\n}\n\n" +
	"func down(n *int, k int) {\n\tif k <= 0 {\n\t\treturn\n\t}\n\t*n = (*n*3 + k) % 97\n\tdown(n, k-1)\n}\n\n" +
	"func ping(n, m *int, k int) int {\n\tif k <= 0 {\n\t\treturn *n - *m\n\t}\n\t*n = (*n + k) % 97\n\treturn pong(m, n, k-1)\n}\n\n" +
	"func pong(n, m *int, k int) int {\n\tif k <= 0 {\n\t\treturn *n + *m*2\n\t}\n\t*n = (*n + 1) % 97\n\t*m = (*m*5 + 1) % 97\n\tr := ping(m, n, k-1)\n\treturn r + 1\n}\n\n" +
	"func trade(x, y *int) (int, bool) {\n\tt := *x\n\t*x = *y\n\t*y = t\n\treturn t, t > *x\n}\n\n" +
	"func quo(n *int, k int) int {\n\t*n += 1\n\t*n = 60 / (*n - k)\n\treturn *n\n}\n\n"

// handing writes one statement that hands variables of the scope to what
// writes through them. plain are the variables that may be handed: locals of
// the function, or with held the names of parameters that are written through.
func (g *generator) handing(depth int, plain []string, helpers int, held map[string]bool) {
	i := g.r.IntN(len(plain))
	j := (i + 1 + g.r.IntN(len(plain)-1)) % len(plain)
	addr := func(v string) string {
		if held[v] {
			return v
		}
		return "&" + v
	}
	read := func(v string) string {
		if held[v] {
			return "*" + v
		}
		return v
	}
	x, y := addr(plain[i]), addr(plain[j])
	k := fmt.Sprintf("(%s%%5+5)%%5", g.operand())
	to := g.variable()
	call := ""
	switch g.r.IntN(6) {
	case 0:
		g.line(depth, "down(%s, %s)", x, k)
		return
	case 1:
		call = fmt.Sprintf("ping(%s, %s, %s)", x, y, k)
	case 2:
		g.vars++
		n, ok := fmt.Sprintf("n%d", g.vars), fmt.Sprintf("ok%d", g.vars)
		g.line(depth, "%s, %s := trade(%s, %s)", n, ok, x, y)
		g.line(depth, "if %s {", ok)
		g.line(depth+1, "%s = %s %% 97", to, n)
		g.line(depth, "}")
		return
	case 3:
		if g.r.IntN(4) == 0 {
			call = fmt.Sprintf("quo(%s, %s)", x, k)
		} else {
			g.vars++
			g.line(depth, "r%d, _ := trade(%s, %s)", g.vars, x, y)
			g.line(depth, "%s = r%d %% 97", to, g.vars)
			return
		}
	default:
		if helpers == 0 {
			call = fmt.Sprintf("ping(%s, %s, %s)", y, x, k)
		} else {
			call = fmt.Sprintf("h%d(%s, %s, %s)", g.r.IntN(helpers), x, y, k)
		}
	}
	switch g.r.IntN(6) {
	case 5:
		// The only operand of conversions.
		// Assigned to a variable only, not through a pointer.
		if g.r.IntN(2) == 0 && !strings.HasPrefix(to, "*") {
			g.line(depth, "%s = int(int8(%s))", to, call)
		} else {
			g.vars++
			g.line(depth, "n%d := (uint16(%s))", g.vars, call)
			g.line(depth, "%s = int(n%d %% 97)", to, g.vars)
		}
	case 0:
		g.line(depth, "%s", call)
	case 1:
		g.line(depth, "%s = %s", to, call)
	case 2:
		g.line(depth, "%s = %s", read(plain[i]), call)
	case 3:
		g.vars++
		g.line(depth, "if n%d := %s; n%d > 2 {", g.vars, call, g.vars)
		g.line(depth+1, "%s = (%s + n%d) %% 97", to, to, g.vars)
		g.line(depth, "}")
	default:
		g.vars++
		g.line(depth, "var n%d = %s", g.vars, call)
		g.line(depth, "%s = (n%d*3 + %s) %% 97", to, g.vars, read(plain[j]))
	}
}

// onObjects writes one statement about the structs v and p, and the buffers w
// and buf.
func (g *generator) onObjects(depth int) {
	obj := []string{"v", "p"}[g.r.IntN(2)]
	addr := map[string]string{"v": "&v", "p": "p"}[obj]
	to := g.variable()
	switch g.r.IntN(10) {
	case 0:
		g.line(depth, "%s = %s.add(%s)", to, obj, g.operand())
	case 1:
		g.line(depth, "%s.put(\"%s\")", obj, []string{"x", "yz", ""}[g.r.IntN(3)])
	case 2:
		g.line(depth, "%s = %s.get() %% 97", to, obj)
	case 3:
		g.vars++
		g.line(depth, "if ok%d := both(%s, &%s); ok%d {", g.vars, addr, to, g.vars)
		g.line(depth+1, "p.N++")
		g.line(depth, "}")
	case 4:
		g.line(depth, "reset(%s, %s)", addr, g.operand())
	case 5:
		g.vars++
		g.line(depth, "c%d := %s", g.vars, map[string]string{"v": "v", "p": "*p"}[obj])
		g.line(depth, "%s.add(7)", obj)
		g.line(depth, "%s = (c%d.N*3 + %s.N + len(c%d.S)) %% 97", to, g.vars, obj, g.vars)
	case 6:
		g.line(depth, "%s = pad(&w, %s)", to, g.operand())
	case 7:
		g.line(depth, "word(&buf, \"ab\")")
		g.line(depth, "%s = (%s + buf.Len()) %% 97", to, to)
	case 8:
		g.line(depth, "p.N = %s.add(p.N)", obj)
	default:
		g.line(depth, "p.S = \"q\"")
		g.line(depth, "w.WriteByte('a')")
	}
}

// Functions that hand what they hold to what writes through it, written at
// random, do what is read of them.
func TestPointersWrittenAtRandomAreReadAsGoRunsThem(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(pointerImport)
	src.WriteString(pointerHelpers)
	const helpers = 12
	for i := range helpers {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 17)), scope: []string{"*x", "*y", "k", "s"}}
		for range 2 {
			g.stmt(1)
			if i > 0 && g.r.IntN(2) == 0 {
				g.handing(1, []string{"x", "y", "s"}, i, map[string]bool{"x": true, "y": true})
			}
		}
		g.loop(1)
		fmt.Fprintf(&src, "func h%d(x, y *int, k int) int {\n\ts, fuel := 0, 20\n\t_ = fuel\n\txs := []int{k, 1, 2}\n\t_ = xs\n\t*x += 0\n\t*y += 0\n%s\treturn (s*7 + *x + k) %% 97\n}\n\n", i, g.b.String())
	}
	var names []string
	for i := range 250 {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 19)), scope: []string{"a", "b", "s", "c"}}
		g.calls = func(depth int) bool {
			switch g.r.IntN(4) {
			case 0:
				// The variables in scope that are declared here, the index
				// of a loop among them.
				g.handing(depth, g.scope, helpers, nil)
			case 1:
				g.onObjects(depth)
			default:
				return false
			}
			return true
		}
		for range 3 {
			g.stmt(1)
		}
		g.handing(1, g.scope, helpers, nil)
		g.onObjects(1)
		g.loop(1)
		g.handing(1, g.scope, helpers, nil)
		name := fmt.Sprintf("P%d", i)
		names = append(names, name)
		fmt.Fprintf(&src, "func %s(a, b int, xs []int) int {\n\ts, c, fuel := 0, len(xs), 60\n\t_ = fuel\n\tvar v T\n\tp := &T{N: b}\n\tvar w bytes.Buffer\n\tvar buf strings.Builder\n%s\treturn (s*1000+c)*1000 + a*10 + b + (v.get()+p.get()*7+w.Len()*11+buf.Len()*13)*100000000\n}\n\n", name, g.b.String())
	}
	sameAsGo(t, src.String(), names)
}

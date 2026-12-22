package verify_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// goIntTypes are the integer types the reader reads.
var goIntTypes = []string{"int", "int8", "int16", "int32", "int64", "uint8", "uint16", "uint32", "uint64", "uint"}

// constructsLib writes a package that uses every construct the reader reads,
// at every integer type, and answers the names of its exported functions.
func constructsLib() (src string, names []string) {
	var b strings.Builder
	fn := func(name, format string, args ...any) {
		names = append(names, name)
		fmt.Fprintf(&b, format, args...)
		b.WriteString("\n")
	}
	b.WriteString("package lib\n\nimport \"example.com/app/util\"\n\n")
	for _, T := range goIntTypes {
		n := strings.ToUpper(T[:1]) + T[1:]
		// Every binary operator.
		for _, op := range []struct{ name, op string }{
			{"Add", "+"}, {"Sub", "-"}, {"Mul", "*"}, {"Quo", "/"}, {"Rem", "%"},
			{"And", "&"}, {"Or", "|"}, {"Xor", "^"}, {"AndNot", "&^"},
		} {
			fn(op.name+n, "func %s%s(a, b %s) %s { return a %s b }\n", op.name, n, T, T, op.op)
		}
		// Shifts, by a signed count, by an unsigned one, and by one wider
		// than the value.
		fn("Shl"+n, "func Shl%s(a %s, k int) %s { return a << k }\n", n, T, T)
		fn("Shr"+n, "func Shr%s(a %s, k int8) %s { return a >> k }\n", n, T, T)
		fn("ShlU"+n, "func ShlU%s(a %s, k uint8) %s { return a << k }\n", n, T, T)
		fn("ShrU"+n, "func ShrU%s(a %s, k uint64) %s { return a >> k }\n", n, T, T)
		// Unary operators and every comparison, as several results.
		fn("Unary"+n, "func Unary%s(a %s) (%s, %s) { return -a, ^a }\n", n, T, T, T)
		fn("Cmp"+n, "func Cmp%s(a, b %s) (bool, bool, bool, bool, bool, bool) {\n\treturn a < b, a <= b, a > b, a >= b, a == b, a != b\n}\n", n, T)
		// Statements: if and else, a value switch with several values and a
		// default, a switch with no tag, :=, var, =, op-assignment, ++, --,
		// a constant, named results and a bare return, a call of the same
		// package and of another.
		fn("Flow"+n, `func Flow%[1]s(a, b %[2]s) (r %[2]s, ok bool) {
	const c = 3
	var x %[2]s = a
	y := b
	if x > y {
		x -= y
	} else if x == y {
		x++
	} else {
		y = y ^ x
	}
	switch a {
	case 1, 2:
		x <<= 1
	case c:
		x--
	default:
		y += c
	}
	switch {
	case y > 5 && x < 2:
		ok = true
	case y == 0:
		ok = !ok
	}
	r = twice%[1]s(x) + %[2]s(util.Three())
	return
}

func twice%[1]s(a %[2]s) %[2]s { return a * 2 }
`, n, T)
		// Constants made with iota.
		fn("Iota"+n, `const (
	k0%[1]s %[2]s = iota * 5
	k1%[1]s
	k2%[1]s
)

func Iota%[1]s(a %[2]s) %[2]s { return a + k2%[1]s - k1%[1]s }
`, n, T)
		// && and || evaluate only what they need: the division is reached
		// only where it is by something other than zero.
		fn("Short"+n, "func Short%s(a, b %s) bool { return b != 0 && a/b > 1 || b == 0 }\n", n, T)
		// A call of panic.
		fn("Panic"+n, "func Panic%s(a %s) %s {\n\tif a > 100 {\n\t\tpanic(\"too big\")\n\t}\n\treturn a\n}\n", n, T, T)
		// Conversion to every integer type.
		for _, U := range goIntTypes {
			m := strings.ToUpper(U[:1]) + U[1:]
			fn("Conv"+n+"To"+m, "func Conv%sTo%s(a %s) %s { return %s(a) }\n", n, m, T, U, U)
		}
	}
	fn("Bools", "func Bools(a, b bool) (bool, bool, bool, bool, bool) { return a && b, a || b, !a, a == b, a != b }\n")
	return b.String(), names
}

// Every construct the reader reads, at every integer type, does in the model
// what it does in Go, on the edges of the types and on numbers drawn at
// random.
func TestEveryGoConstructAgreesWithGo(t *testing.T) {
	t.Parallel()
	lib, names := constructsLib()
	qualified := make([]string, len(names))
	for i, n := range names {
		qualified[i] = "lib." + n
	}
	z3, funcs, run := goDiffModule(t, map[string]string{
		"lib/lib.go":   lib,
		"util/util.go": "package util\n\nfunc Three() int { return 3 }\n",
	}, qualified...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 1, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatal(err)
			}
			if m != nil {
				t.Error(m)
			}
		})
	}
}

package goreader_test

import (
	"strings"
	"testing"
)

const textImports = "import (\n\t\"errors\"\n\t\"fmt\"\n\t\"strconv\"\n\t\"strings\"\n)\n\nvar _ = strings.Repeat\nvar _ = errors.Is\n\nvar _ = errors.New\nvar _ = fmt.Sprint\nvar _ = strconv.Itoa\nvar ErrA = errors.New(\"a\")\n\n"

// readsText reads each source as a function F, and says it is hard to prove.
func readsText(t *testing.T, imports string, sources map[string]string) {
	t.Helper()
	for name, src := range sources {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, imports+src), "F")
			if !f.HardToProve() {
				t.Error("a form newly read is not marked as hard to prove")
			}
		})
	}
}

// refuses reads each source and wants F refused for the reason.
func refuses(t *testing.T, imports string, cases []struct{ name, src, reason string }) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, imports+c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}

// An error made in a body is read.
func TestErrorsMadeInABodyAreRead(t *testing.T) {
	t.Parallel()
	readsText(t, textImports, map[string]string{
		"errors.New":    "func F(n int) error {\n\tif n < 0 {\n\t\treturn errors.New(\"negative\")\n\t}\n\treturn nil\n}",
		"of a value":    "func F(s string) (int, error) {\n\treturn 0, errors.New(\"bad \" + s)\n}",
		"fmt.Errorf":    "func F() error {\n\treturn fmt.Errorf(\"always\")\n}",
		"kept":          "func F(n int) error {\n\terr := errors.New(\"x\")\n\tif n > 0 {\n\t\terr = nil\n\t}\n\tif err != nil && err != ErrA {\n\t\treturn err\n\t}\n\treturn ErrA\n}",
		"in a loop":     "func F(xs []int) error {\n\tvar err error\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\terr = errors.New(\"negative\")\n\t\t}\n\t}\n\treturn err\n}",
		"by a sentinel": "func F() bool {\n\terr := errors.New(\"a\")\n\tswitch err {\n\tcase ErrA:\n\t\treturn true\n\t}\n\treturn false\n}",
		"switched on":   "func F() bool {\n\terr := errors.New(\"a\")\n\tswitch ErrA {\n\tcase err:\n\t\treturn true\n\t}\n\treturn false\n}",
	})
}

// What would compare two errors made, or make one that is not modeled, is
// refused.
func TestMadeErrorsAreNotComparedOrWrapped(t *testing.T) {
	t.Parallel()
	const compared = "comparing two errors is read only where one is nil or a sentinel"
	refuses(t, textImports, []struct{ name, src, reason string }{
		{"two made", "func F() bool {\n\treturn errors.New(\"a\") == errors.New(\"a\")\n}", compared},
		{"one twice", "func F() bool {\n\te := errors.New(\"a\")\n\treturn e == e\n}", compared},
		{"in a variable", "func F() bool {\n\te, s := errors.New(\"a\"), ErrA\n\treturn e != s\n}", compared},
		{"switched on", "func F() int {\n\ta, b := errors.New(\"a\"), errors.New(\"a\")\n\tswitch a {\n\tcase b:\n\t\treturn 1\n\t}\n\treturn 0\n}", compared},
		{"wrapped", "func F() error {\n\treturn fmt.Errorf(\"x: %w\", ErrA)\n}", "has %w"},
		{"a format not constant", "func F(s string) error {\n\treturn fmt.Errorf(s)\n}", "with a constant format"},
		{"errors.Is", "func F() bool {\n\treturn errors.Is(errors.New(\"a\"), ErrA)\n}", "a call of errors.Is, which is outside the module"},
		{"errors.Join", "func F() error {\n\treturn errors.Join(ErrA, ErrA)\n}", "a call of errors.Join, which is outside the module"},
		{"its message", "func F() string {\n\treturn errors.New(\"a\").Error()\n}", "is not read"},
		{"in a struct", "type S struct{ E error }\n\nfunc F() bool {\n\ts := S{errors.New(\"a\")}\n\treturn s == s\n}", "a struct with a field of type error is not read"},
		{"in a slice", "func F() int {\n\treturn len([]error{errors.New(\"a\")})\n}", "is not read"},
		{"as any", "func F() bool {\n\tvar a any = errors.New(\"a\")\n\treturn a == a\n}", "interfaces are not read"},
		{"a function value", "func F() error {\n\tf := errors.New\n\treturn f(\"a\")\n}", "is not read"},
	})
}

// The parses and the writings of strconv are read with a constant base 10 and
// a constant bit size.
func TestNumbersParsedAreRead(t *testing.T) {
	t.Parallel()
	readsText(t, textImports, map[string]string{
		"Atoi":       "func F(s string) (int, error) {\n\treturn strconv.Atoi(s)\n}",
		"taken":      "func F(s string) int {\n\tn, err := strconv.ParseInt(s, 10, 32)\n\tif err != nil {\n\t\treturn -1\n\t}\n\treturn int(n)\n}",
		"unsigned":   "func F(s string) uint64 {\n\tn, _ := strconv.ParseUint(s, 10, 0)\n\treturn n\n}",
		"a bool":     "func F(s string) bool {\n\tb, err := strconv.ParseBool(s)\n\treturn b || err != nil\n}",
		"written":    "func F(n int, u uint64, b bool) string {\n\treturn strconv.Itoa(n) + strconv.FormatInt(int64(n), 10) + strconv.FormatUint(u, 10) + strconv.FormatBool(b)\n}",
		"in a loop":  "func F(xs []string) int {\n\ts := 0\n\tfor _, x := range xs {\n\t\tn, err := strconv.Atoi(x)\n\t\tif err == nil {\n\t\t\ts += n\n\t\t}\n\t}\n\treturn s\n}",
		"a constant": "const ten = 10\n\nfunc F(s string) (int64, error) {\n\treturn strconv.ParseInt(s, ten, 2*32)\n}",
	})
}

func TestNumbersParsedOtherwiseAreNotRead(t *testing.T) {
	t.Parallel()
	const ten, size = "with the constant base 10", "with a constant bit size of 0, 8, 16, 32 or 64"
	refuses(t, textImports, []struct{ name, src, reason string }{
		{"base 0", "func F(s string) (int64, error) {\n\treturn strconv.ParseInt(s, 0, 64)\n}", ten},
		{"base 16", "func F(s string) (uint64, error) {\n\treturn strconv.ParseUint(s, 16, 64)\n}", ten},
		{"a base not constant", "func F(s string, b int) (int64, error) {\n\treturn strconv.ParseInt(s, b, 64)\n}", ten},
		{"written in base 2", "func F(n int64) string {\n\treturn strconv.FormatInt(n, 2)\n}", ten},
		{"unsigned in base 36", "func F(n uint64) string {\n\treturn strconv.FormatUint(n, 36)\n}", ten},
		{"bit size 7", "func F(s string) (int64, error) {\n\treturn strconv.ParseInt(s, 10, 7)\n}", size},
		{"bit size 65", "func F(s string) (uint64, error) {\n\treturn strconv.ParseUint(s, 10, 65)\n}", size},
		{"a negative bit size", "func F(s string) (int64, error) {\n\treturn strconv.ParseInt(s, 10, -1)\n}", size},
		{"a bit size not constant", "func F(s string, b int) (int64, error) {\n\treturn strconv.ParseInt(s, 10, b)\n}", size},
		{"floats", "func F(s string) bool {\n\t_, err := strconv.ParseFloat(s, 64)\n\treturn err == nil\n}", "is not read"},
		{"Quote", "func F(s string) string {\n\treturn strconv.Quote(s)\n}", "a call of strconv.Quote, which is outside the module"},
		{"AppendInt", "func F(n int64) int {\n\treturn len(strconv.AppendInt(nil, n, 10))\n}", "is not read"},
		{"a function value", "func F(s string) int {\n\tf := strconv.Atoi\n\tn, _ := f(s)\n\treturn n\n}", "is not read"},
		{"the error read", "func F(s string) string {\n\t_, err := strconv.Atoi(s)\n\treturn err.Error()\n}", "is not read"},
		{"a NumError", "func F(s string) bool {\n\t_, err := strconv.Atoi(s)\n\t_, ok := err.(*strconv.NumError)\n\treturn ok\n}", "is not read"},
		{"two errors", "func F(s string) bool {\n\t_, a := strconv.Atoi(s)\n\t_, b := strconv.Atoi(s)\n\treturn a == b\n}", "comparing two errors"},
	})
}

// A format of simple verbs is read, and Fprintf into a buffer of the
// function.
func TestFormatsAreRead(t *testing.T) {
	t.Parallel()
	readsText(t, textImports, map[string]string{
		"Sprintf":       "func F(s string, n int) string {\n\treturn fmt.Sprintf(\"%s=%d 100%%\", s, n)\n}",
		"no verb":       "func F() string {\n\treturn fmt.Sprintf(\"x\")\n}",
		"every kind":    "type Name string\n\ntype Age uint8\n\nfunc F(a Name, b Age, r rune, u uint64, ok bool) string {\n\treturn fmt.Sprintf(\"%v %s %d %v %d %v\", a, a, b, r, u, ok)\n}",
		"an error":      "func F(s string) string {\n\t_, err := strconv.Atoi(s)\n\treturn fmt.Sprintf(\"%s %v\", err, ErrA)\n}",
		"Errorf":        "func F(s string, n int) error {\n\t_, err := strconv.Atoi(s)\n\treturn fmt.Errorf(\"%q at %d: %v\", s, n, err)\n}",
		"Fprintf":       "func F(xs []int) string {\n\tvar b strings.Builder\n\tfor i, x := range xs {\n\t\tfmt.Fprintf(&b, \"%d:%d,\", i, x)\n\t}\n\treturn b.String()\n}",
		"to a pointer":  "func F(n int) (int, error) {\n\tb := &strings.Builder{}\n\tk, err := fmt.Fprintf(b, \"%d\", n)\n\treturn k + b.Len(), err\n}",
		"of itself":     "func F() string {\n\tvar b strings.Builder\n\tb.WriteString(\"a\")\n\tfmt.Fprintf((&b), \"%s%d\", b.String(), b.Len())\n\treturn b.String()\n}",
		"Fprintf alone": "func F() int {\n\tvar b strings.Builder\n\t_, _ = fmt.Fprintf(&b, \"ab\")\n\treturn b.Len()\n}",
	})
}

func TestOtherFormatsAreNotRead(t *testing.T) {
	t.Parallel()
	const verbs, count = "without flags or width", "with an operand for each verb"
	sprintf := func(format, operands string) string {
		return "func F(s string, n int, b bool, bs []byte) string {\n\terr := errors.New(s)\n\t_ = err\n\treturn fmt.Sprintf(" + format + operands + ")\n}"
	}
	refuses(t, textImports, []struct{ name, src, reason string }{
		{"a width", sprintf(`"%5d"`, ", n"), verbs},
		{"a flag", sprintf(`"%+d"`, ", n"), verbs},
		{"a precision", sprintf(`"%.2s"`, ", s"), verbs},
		{"an index", sprintf(`"%[1]d"`, ", n"), verbs},
		{"x", sprintf(`"%x"`, ", n"), verbs},
		{"T", sprintf(`"%T"`, ", n"), verbs},
		{"t", sprintf(`"%t"`, ", b"), verbs},
		{"q outside Errorf", sprintf(`"%q"`, ", s"), verbs},
		{"a % at the end", sprintf(`"a%"`, ""), verbs},
		{"too few", sprintf(`"%s %s"`, ", s"), count},
		{"too many", sprintf(`"%s"`, ", s, n"), count},
		{"none taken", sprintf(`"%%"`, ", n"), count},
		{"a string with d", sprintf(`"%d"`, ", s"), "with %d is not read"},
		{"an int with s", sprintf(`"%s"`, ", n"), "with %s is not read"},
		{"a bool with d", sprintf(`"%d"`, ", b"), "with %d is not read"},
		{"an error with d", sprintf(`"%d"`, ", err"), "only with %s and %v"},
		{"bytes", sprintf(`"%s"`, ", bs"), "of the type []byte with %s is not read"},
		{"a slice", sprintf(`"%v"`, ", []int{n}"), "is not read"},
		{"a float", sprintf(`"%v"`, ", 1.5"), "is not read"},
		{"nil", sprintf(`"%v"`, ", nil"), "that is nil"},
		{"a pointer", sprintf(`"%v"`, ", &n"), "is not read"},
		{"spread", "func F() string {\n\treturn fmt.Sprintf(\"%v\", []any{1}...)\n}", "with ... is not read"},
		{"a String method", "type N int\n\nfunc (N) String() string { return \"n\" }\n\nfunc F(n N) string {\n\treturn fmt.Sprintf(\"%d\", n)\n}", "has a method String"},
		{"an Error method", "type N string\n\nfunc (N) Error() string { return \"n\" }\n\nfunc F(n N) string {\n\treturn fmt.Sprintf(\"%v\", n)\n}", "has a method Error"},
		{"a Format method", "type N int\n\nfunc (N) Format(fmt.State, rune) {}\n\nfunc F(n N) string {\n\treturn fmt.Sprintf(\"%v\", n)\n}", "has a method Format"},
		{"a GoString method", "type N int\n\nfunc (N) GoString() string { return \"n\" }\n\nfunc F(n N) string {\n\treturn fmt.Sprintf(\"%v\", n)\n}", "has a method GoString"},
		{"a format not constant", "func F(s string) string {\n\treturn fmt.Sprintf(s)\n}", "with a constant format"},
		{"Sprint", "func F(n int) string {\n\treturn fmt.Sprint(n)\n}", "a call of fmt.Sprint, which is outside the module"},
		{"Sprintln", "func F(n int) string {\n\treturn fmt.Sprintln(n)\n}", "a call of fmt.Sprintln, which is outside the module"},
		{"Fprint", "func F() int {\n\tvar b strings.Builder\n\tfmt.Fprint(&b, \"a\")\n\treturn b.Len()\n}", "is a buffer"},
		{"Fprintf elsewhere", "func F(b *strings.Builder) {\n\tfmt.Fprintf(b, \"a\")\n}", "it takes the pointer to a buffer b"},
		{"Fprintf as a value", "func F() (int, error) {\n\tvar b strings.Builder\n\treturn fmt.Fprintf(&b, \"a\")\n}", "is read only"},
		{"a buffer as an operand", "func F() string {\n\tvar b strings.Builder\n\treturn fmt.Sprintf(\"%v\", &b)\n}", "is a buffer"},
		{"a buffer formatted into itself", "func F() int {\n\tvar b strings.Builder\n\tfmt.Fprintf(&b, \"%v\", &b)\n\treturn b.Len()\n}", "is a buffer"},
		{"a format too", "func F() int {\n\tvar b strings.Builder\n\tfmt.Fprintf(&b, b.String()+\"a\")\n\treturn b.Len()\n}", "with a constant format"},
	})
}

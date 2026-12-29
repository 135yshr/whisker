package goreader_test

import (
	"strings"
	"testing"
)

const textImports = "import (\n\t\"errors\"\n\t\"fmt\"\n\t\"strconv\"\n)\n\nvar _ = errors.New\nvar _ = fmt.Sprint\nvar _ = strconv.Itoa\nvar ErrA = errors.New(\"a\")\n\n"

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
		{"wrapped", "func F() error {\n\treturn fmt.Errorf(\"x: %w\", ErrA)\n}", "with a constant format that has no verb"},
		{"a verb", "func F() error {\n\treturn fmt.Errorf(\"x %d\", 1)\n}", "no verb"},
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

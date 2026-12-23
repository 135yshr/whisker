package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// [決定] A package variable is never a local, however it is reached.
func TestPackageVariableThroughADotImportIsRefused(t *testing.T) {
	t.Parallel()
	state := "package state\n\nvar Counter int\n"
	for name, body := range map[string]string{
		"read":     "func F(a int) int { return a + Counter }",
		"write":    "func F(a int) int { Counter = a; return a }",
		"compound": "func F(a int) int { Counter += a; return a }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReader(t, map[string]string{
				"state/state.go": state,
				"lib/lib.go":     "package lib\n\nimport . \"example.com/m/state\"\n\n" + body + "\n",
			})
			_, rej := r.Read(libPath, "F")
			if rej == nil {
				t.Fatal("should be refused")
			}
			if !strings.HasPrefix(rej.Error(), "lib/lib.go:3: a dot import is not read") {
				t.Errorf("got %q", rej.Error())
			}
		})
	}
}

func TestPackageVariableOfTheStandardLibraryThroughADotImportIsRefused(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{"lib/lib.go": "package lib\n\nimport . \"runtime\"\n\nfunc F(a int) int { MemProfileRate = a; return a }\n"})
	if _, rej := r.Read(libPath, "F"); rej == nil || !strings.Contains(rej.Error(), "a dot import is not read") {
		t.Errorf("got %v", rej)
	}
}

func TestADotImportInAnyFileOfThePackageRefusesIt(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"lib/lib.go": "package lib\n\nfunc F(a int) int { return a }\n",
		"lib/dot.go": "package lib\n\nimport . \"math/bits\"\n\nvar _ = Len\n",
	})
	_, rej := r.Read(libPath, "F")
	if rej == nil || !strings.HasPrefix(rej.Error(), "lib/dot.go:3: a dot import is not read") {
		t.Errorf("got %v", rej)
	}
}

// [決定] panic is read only with a value of a basic type: printing a panic
// calls Error or String of a named type, which is the user's code.
func TestPanicWithAConstantOfANamedTypeIsRefused(t *testing.T) {
	t.Parallel()
	src := "type E int\n\nfunc (E) Error() string { return \"boom\" }\n\nconst C E = 1\n\nfunc F(a int) int {\n\tif a < 0 {\n\t\tpanic(C)\n\t}\n\treturn a\n}"
	_, rej := lib(t, src).Read(libPath, "F")
	if rej == nil || !strings.HasPrefix(rej.Error(), "lib/lib.go:11: panic with a value of a named type is not read") {
		t.Errorf("got %v", rej)
	}
}

func TestPanicWithBasicConstantsIsRead(t *testing.T) {
	t.Parallel()
	for _, arg := range []string{`"no"`, `1`, `true`, `string("x")`} {
		if _, rej := lib(t, "func F(a int) int { if a < 0 { panic("+arg+") }; return a }").Read(libPath, "F"); rej != nil {
			t.Errorf("panic(%s): %v", arg, rej)
		}
	}
}

func TestEveryLocalNameIsDistinct(t *testing.T) {
	t.Parallel()
	src := "func F(a, b int) int {\n\tswitch a {\n\tcase 100:\n\t\treturn 0\n\t}\n\ttag := 1\n\tif b > 0 {\n\t\ttag := 2\n\t\tswitch b {\n\t\tcase 100:\n\t\t\treturn 0\n\t\t}\n\t\treturn tag\n\t}\n\treturn tag\n}"
	f := mustRead(t, lib(t, src), "F")
	// Each of these variables is set once; a repeated target would mean two
	// variables share a name.
	seen := map[string]int{}
	var walk func([]goreader.Stmt)
	walk = func(list []goreader.Stmt) {
		for _, s := range list {
			switch s := s.(type) {
			case *goreader.Assign:
				for _, n := range s.Targets {
					seen[n]++
				}
			case *goreader.If:
				walk(s.Then)
				walk(s.Else)
			}
		}
	}
	walk(f.Body)
	for name, n := range seen {
		if n > 1 {
			t.Errorf("%s is assigned %d times", name, n)
		}
	}
	if len(seen) != 4 {
		t.Errorf("got %v", seen)
	}
}

// int and uint are as wide as the target says.
func TestIntWidthFollowsTheTarget(t *testing.T) {
	t.Parallel()
	files := map[string]string{"lib/lib.go": "package lib\n\nfunc F(a int, b uint, c uint64) int { return a }\n"}
	for arch, bits := range map[string]int{"amd64": 64, "386": 32, "arm": 32, "arm64": 64} {
		f, rej := newReaderArch(t, files, arch).Read(libPath, "F")
		if rej != nil {
			t.Fatal(rej)
		}
		a, b, c := f.Params[0].Type, f.Params[1].Type, f.Params[2].Type
		if a.Bits != bits || !a.Signed || b.Bits != bits || b.Signed || c.Kind != goreader.UInt || c.Bits != 64 {
			t.Errorf("%s: int %+v uint %+v uint64 %+v", arch, a, b, c)
		}
	}
}

// With a target that is not known, go/types would fold constants with another
// one's sizes, so nothing is read.
func TestAnUnknownTargetRefusesEveryFunction(t *testing.T) {
	t.Parallel()
	r := newReaderArch(t, map[string]string{"lib/lib.go": "package lib\n\nfunc G(a int64) int64 { return a + int64(^uint(0)>>63) }\n\nfunc H(a int64) int64 { return a }\n"}, "nosuch")
	for _, name := range []string{"G", "H"} {
		if _, rej := r.Read(libPath, name); rej == nil || !strings.Contains(rej.Error(), "the target architecture is not known") {
			t.Errorf("%s: got %v", name, rej)
		}
	}
}

// A dot import refuses the functions of the package that has it, and no other:
// a package that only imports it can still use its constants.
func TestADotImportDoesNotPoisonAPackageThatImportsIt(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"b/b.go":     "package b\n\nimport . \"math/bits\"\n\nconst K = 7\n\nfunc N(a uint) int { return Len(a) }\n",
		"lib/lib.go": "package lib\n\nimport \"example.com/m/b\"\n\nfunc F(a int) int { return a + b.K }\n",
	})
	if _, rej := r.Read(libPath, "F"); rej != nil {
		t.Errorf("lib.F uses only a constant: %v", rej)
	}
	_, rej := r.Read(module+"/b", "N")
	if rej == nil || !strings.HasPrefix(rej.Error(), "b/b.go:3: a dot import is not read") {
		t.Errorf("got %v", rej)
	}
}

func TestAParseErrorUnderALineDirectiveKeepsTheRealFile(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "//line fake.go:100\nfunc F( {").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "lib/lib.go") || strings.Contains(rej.Error(), "fake.go") {
		t.Errorf("got %v", rej)
	}
}

func TestPanicWithAConstantOfAnAliasOfABasicTypeIsRead(t *testing.T) {
	t.Parallel()
	src := "type A = int\n\nconst C A = 1\n\nfunc F(a int) int { if a < 0 { panic(C) }; return a }"
	if _, rej := lib(t, src).Read(libPath, "F"); rej != nil {
		t.Error(rej)
	}
}

func TestPositionsIgnoreLineDirectives(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "//line other.go:99\nfunc F(a int) int {\n\tfor i := 0; ; i++ {\n\t}\n}").Read(libPath, "F")
	if rej == nil || !strings.HasPrefix(rej.Error(), "lib/lib.go:5: a loop without a condition is not read") {
		t.Errorf("got %v", rej)
	}
}

func TestAPackageThatCannotBeReadIsShownWithItsFileAndLine(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "func F(a int) int { return b }").Read(libPath, "F")
	if rej == nil || !strings.HasPrefix(rej.Error(), "lib/lib.go:3: the package cannot be read: ") || strings.Contains(rej.Error(), "/tmp") {
		t.Errorf("got %v", rej)
	}
	r := newReader(t, map[string]string{"lib/lib.go": "package lib\n\nfunc F( {"})
	_, rej = r.Read(libPath, "F")
	if rej == nil || strings.Contains(rej.Error(), ":0") || strings.Contains(rej.Error(), "/tmp") || !strings.Contains(rej.Error(), "lib/lib.go") {
		t.Errorf("got %v", rej)
	}
}

func TestADeepExpressionIsReadQuickly(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("func F(a int) int { return a")
	for range 3000 {
		b.WriteString(" + a")
	}
	b.WriteString(" }")
	if _, rej := lib(t, b.String()).Read(libPath, "F"); rej != nil {
		t.Fatal(rej)
	}
}

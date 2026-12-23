package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// pureApp is a module with packages that are read completely and ones that are
// not, and a main.wsk with the given source.
func pureApp(t *testing.T, mainWsk string) string {
	t.Helper()
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":               "module example.com/app\n\ngo 1.27\n",
		"password/password.go": passwordGo,
		"loop/loop.go":         "package loop\n\nfunc Sum(n int) int {\n\ttotal := 0\n\tfor i := 1; i <= n; i++ {\n\t\ttotal += i\n\t}\n\treturn total\n}\n",
		"calc/calc.go":         "package calc\n\nimport \"example.com/app/password\"\n\nfunc Quad(n int) int { return password.Double(password.Double(n)) }\n",
		"viaLoop/vialoop.go":   "package viaLoop\n\nimport \"example.com/app/loop\"\n\nfunc Twice(n int) int { return loop.Sum(n) * 2 }\n",
		"main.wsk":             mainWsk,
	})
	return dir
}

const pureImports = "import go \"example.com/app/password\"\nimport go \"example.com/app/loop\"\nimport go \"example.com/app/calc\"\nimport go \"example.com/app/viaLoop\"\n\n"

// A pure fn may call a Go function of the user's module that is read
// completely, in the same package or in another one of the module.
func TestPureFnCallsAGoFunctionThatIsRead(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"fn twice(n Int) Int { password.double(n) }\nfn four(n Int) Int { calc.quad(n) }\nprint(twice(21))\nprint(four(5))\n")
	before := treeSnapshot(t, app)
	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "42\n20\n" {
		t.Fatalf("got %q, %v", out, err)
	}
	after := treeSnapshot(t, app)
	if len(after) != len(before) {
		t.Errorf("files changed under the module:\nbefore %v\nafter  %v", before, after)
	}
	for name, text := range before {
		if after[name] != text {
			t.Errorf("%s changed", name)
		}
	}
}

// A pure fn calling a Go function with a loop does not compile, and the error
// says where the Go function stops being readable.
func TestPureFnCallingAGoFunctionWithALoopFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"fn total(n Int) Int { loop.sum(n) }\nprint(total(3))\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil {
		t.Fatal("should not compile")
	}
	for _, want := range []string{
		"function total is pure, so it cannot call loop.sum, which has side effects",
		"loop/loop.go:5: a loop whose condition is not i < a bound that does not change is not read",
		"declare it as effect fn",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

// What a Go function calls is read too, across packages: the reason points at
// the function that has the loop.
func TestPureFnCallingAGoFunctionThatCallsALoopFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"fn total(n Int) Int { viaLoop.twice(n) }\nprint(total(3))\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "loop/loop.go:5: a loop whose condition is not i < a bound that does not change is not read") {
		t.Fatalf("got %v", err)
	}
}

// An effect fn may call any Go function, as it always could.
func TestEffectFnCallsAnyGoFunction(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"effect fn a(n Int) Int { password.double(n) }\neffect fn b(n Int) Int { loop.sum(n) }\nprint(a(21))\nprint(b(4))\n")
	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "42\n10\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

// A package of the standard library that verify has no model of is never
// read: a pure fn still cannot call it, with the message it always had.
func TestPureFnCallingTheStandardLibraryStillFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"import go \"strconv\"\n\nfn up(n Int) String { strconv.itoa(n) }\nprint(up(1))\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil {
		t.Fatal("should not compile")
	}
	want := "function up is pure, so it cannot call strconv.itoa, which has side effects; declare it as effect fn to let it have side effects"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("missing %q in:\n%v", want, err)
	}
}

// With no go.mod of the user's around, every Go function that is not modeled
// has effects, as it did.
func TestPureFnCallingGoOutsideAModuleStillFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{"main.wsk": "import go \"strconv\"\n\nfn up(n Int) String { strconv.itoa(n) }\nprint(up(1))\n"})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function up is pure, so it cannot call strconv.itoa") {
		t.Fatalf("got %v", err)
	}
}

// strings, unicode and unicode/utf8 are modeled for verify, so a pure fn calls
// them, with no module of the user's around as well.
func TestPureFnCallsAModeledPackageOfTheStandardLibrary(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{"main.wsk": "import go \"strings\"\n\nfn up(s String) String { strings.toUpper(s) }\nprint(up(\"a\"))\n"})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "A\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

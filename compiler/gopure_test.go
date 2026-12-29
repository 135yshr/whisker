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
		"loop/loop.go":         "package loop\n\nfunc Sum(n int) int {\n\ttotal, i := 0, 1\nagain:\n\tif i <= n {\n\t\ttotal, i = total+i, i+1\n\t\tgoto again\n\t}\n\treturn total\n}\n",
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

// A pure fn calls a Go function that is not read, here for its loop, when it is
// shown to have no effects: run and transpile accept it, through another
// package too.
func TestPureFnCallsAGoFunctionWithALoopThatHasNoEffects(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"fn total(n Int) Int { loop.sum(n) }\nfn both(n Int) Int { viaLoop.twice(n) }\nprint(total(3))\nprint(both(3))\n")
	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "6\n12\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

// A Go function with a loop that has an effect does not compile, and the error
// says where the reader stops and where the effect is, across packages.
func TestPureFnCallingAGoFunctionWithAnEffectFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	const count = "package count\n\nvar calls int\n\nfunc Sum(n int) int {\n\ttotal, i := 0, 1\nagain:\n\tif i <= n {\n\t\ttotal, i = total+i, i+1\n\t\tgoto again\n\t}\n\tcalls++\n\treturn total\n}\n"
	const via = "package via\n\nimport \"example.com/app/count\"\n\nfunc Twice(n int) int { return count.Sum(n) * 2 }\n"
	for call, name := range map[string]string{"count.sum": "count", "via.twice": "via"} {
		app := pureApp(t, "import go \"example.com/app/"+name+"\"\n\nfn total(n Int) Int { "+call+"(n) }\nprint(total(3))\n")
		writeModTree(t, app, map[string]string{"count/count.go": count, "via/via.go": via})
		_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
		if err == nil {
			t.Fatal("should not compile")
		}
		for _, want := range []string{
			"function total is pure, so it cannot call " + call + ", which has side effects",
			"count/count.go:7: a label on anything but a loop or a switch is not read",
			"count/count.go:12: it changes",
			"declare it as effect fn",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("missing %q in:\n%v", want, err)
			}
		}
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

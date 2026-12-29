package compiler_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// [決定] A package variable reached through a dot import is state, not a local:
// a pure fn may not call the function that touches it.
func TestPureFnCallingAGoFunctionWithADotImportFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"state/state.go": "package state\n\nvar Counter int\n",
		"lib/lib.go":     "package lib\n\nimport . \"example.com/app/state\"\n\nfunc Next(a int) int {\n\tCounter += 1\n\treturn Counter + a\n}\n",
		"main.wsk":       "import go \"example.com/app/lib\"\n\nfn next(n Int) Int { lib.next(n) }\nprint(next(0))\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "lib/lib.go:3: a dot import is not read") {
		t.Fatalf("got %v", err)
	}
}

// A package under a go.mod of its own is another module, even inside the
// user's directory and reached by a replace: it is not read, so what a pure fn
// calls of it has to be shown to have no effects.
func TestPureFnCallingAGoFunctionOfANestedModule(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ./sub\n",
		"sub/go.mod":     "module example.com/app/sub\n\ngo 1.27\n",
		"sub/sub.go":     "package sub\n\nfunc Double(n int) int { return n * 2 }\n\nvar n int\n\nfunc Next() int { n++; return n }\n",
		"other/other.go": "package other\n\nfunc One() int { return 1 }\n",
		"main.wsk":       "import go \"example.com/app/sub\"\nimport go \"example.com/app/other\"\n\nfn twice(n Int) Int { sub.double(n) }\nfn one() Int { other.one() }\nfn next() Int { sub.next() }\nprint(one())\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function next is pure, so it cannot call sub.next") {
		t.Fatalf("a function of another module may have effects: %v", err)
	}
	if strings.Contains(err.Error(), "function one is pure") || strings.Contains(err.Error(), "function twice is pure") {
		t.Errorf("a function with no effects is refused: %v", err)
	}
}

// transpile reads the user's module as run and check do.
func TestTranspileAcceptsAPureFnCallingAReadGoFunction(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"fn twice(n Int) Int { password.double(n) }\nprint(twice(21))\n")
	path := filepath.Join(app, "main.wsk")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, app)
	goSrc, err := compilerIn(env).CompileToGo(string(src), path)
	if err != nil || !strings.Contains(goSrc, "Double") {
		t.Fatalf("got %v\n%s", err, goSrc)
	}
	if after := treeSnapshot(t, app); len(after) != len(before) {
		t.Errorf("files changed under the module")
	}
	bad := pureApp(t, pureImports+"fn total(n Int) Int { loop.count(n) }\nprint(total(3))\n")
	writeModTree(t, bad, map[string]string{"loop/count.go": "package loop\n\nvar calls int\n\nfunc Count(n int) int {\n\tcalls += n\n\treturn calls\n}\n"})
	path = filepath.Join(bad, "main.wsk")
	src, _ = os.ReadFile(path)
	if _, err := compilerIn(env).CompileToGo(string(src), path); err == nil || !strings.Contains(err.Error(), "loop/count.go:6: it changes") {
		t.Errorf("got %v", err)
	}
}

// A function of the user's module may use a constant of a nested module: that
// module is type checked as any package outside is, and is not read. A call
// into it runs, when it has no effects.
func TestPureFnCallingAGoFunctionThatUsesANestedModulesConstantBuilds(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ./sub\n",
		"sub/go.mod": "module example.com/app/sub\n\ngo 1.27\n",
		"sub/sub.go": "package sub\n\nconst Limit = 10\n\nfunc Double(n int) int { return n * 2 }\n",
		"lib/lib.go": "package lib\n\nimport \"example.com/app/sub\"\n\nfunc Cap(n int) int {\n\tif n > sub.Limit {\n\t\treturn sub.Limit\n\t}\n\treturn n\n}\n\nfunc Twice(n int) int { return sub.Double(n) }\n",
		"main.wsk":   "import go \"example.com/app/lib\"\n\nfn cap(n Int) Int { lib.cap(n) }\nprint(cap(42))\n",
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "10\n" {
		t.Fatalf("got %q, %v", out, err)
	}
	if werr := os.WriteFile(filepath.Join(dir, "main.wsk"), []byte("import go \"example.com/app/lib\"\n\nfn twice(n Int) Int { lib.twice(n) }\nprint(twice(4))\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	out, err = buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "8\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

// With an overlay, the build compiles files that are not the ones on disk,
// which are what the reader reads: nothing is read, and the error says why.
func TestAnOverlayInGOFLAGSStopsTheReader(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := pureApp(t, pureImports+"fn twice(n Int) Int { password.double(n) }\nprint(twice(21))\n")
	replacement := filepath.Join(t.TempDir(), "password.go")
	if err := os.WriteFile(replacement, []byte("package password\n\nvar calls int\n\nfunc Double(n int) int {\n\tcalls++\n\treturn n * 2\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(t.TempDir(), "overlay.json")
	spec := `{"Replace":{` + strconv.Quote(filepath.Join(app, "password", "password.go")) + `:` + strconv.Quote(replacement) + `}}`
	if err := os.WriteFile(overlay, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	// go env keeps the quotes GOFLAGS was written with, and the go command
	// still compiles the overlay, so each spelling has to stop the reader.
	for _, goflags := range []string{
		"-mod=mod -overlay=" + overlay,
		`-mod=mod "-overlay=` + overlay + `"`,
		`-mod=mod '--overlay=` + overlay + `'`,
		"-mod=mod\n-overlay=" + overlay,
	} {
		t.Run(goflags, func(t *testing.T) {
			t.Parallel()
			_, err := buildAndRunFile(t, append(env[:len(env):len(env)], "GOFLAGS="+goflags), filepath.Join(app, "main.wsk"))
			if err == nil {
				t.Fatal("should not compile: the function built is not the one on disk")
			}
			for _, want := range []string{
				"function twice is pure, so it cannot call password.double",
				"-overlay",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("missing %q in:\n%v", want, err)
				}
			}
		})
	}
}

// [限界] A package outside the module whose types come from its export data
// may import a package of the module: its copy of that package is not the one
// read from source, so the two disagree on the module's named types. The
// package of the module that meets both is not read, and the error for a
// function with an effect says Go's reason; nothing is accepted that should not
// be.
func TestAPackageOfTheModuleSeenThroughAnOutsidePackageIsNotRead(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":           "module example.com/app\n\ngo 1.27\n\nrequire example.com/ext v0.0.0\n\nreplace example.com/ext => ./ext\n",
		"shared/shared.go": "package shared\n\ntype N int\n",
		"ext/go.mod":       "module example.com/ext\n\ngo 1.27\n\nrequire example.com/app v0.0.0\n",
		"ext/ext.go":       "package ext\n\nimport \"example.com/app/shared\"\n\nconst C shared.N = 3\n",
		"lib/lib.go":       "package lib\n\nimport (\n\t\"example.com/app/shared\"\n\t\"example.com/ext\"\n)\n\nvar calls int\n\nfunc Add(n int) int {\n\tcalls++\n\tvar x shared.N = ext.C\n\treturn n + int(x)\n}\n",
		"main.wsk":         "import go \"example.com/app/lib\"\n\nfn add(n Int) Int { lib.add(n) }\nprint(add(1))\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function add is pure, so it cannot call lib.add") || !strings.Contains(err.Error(), "lib/lib.go:12: the package cannot be read") {
		t.Fatalf("got %v", err)
	}
}

// transpile judges what a pure fn calls of another module as run does, when
// the program has no module of its own. What it calls of the standard library
// keeps the message it had.
func TestPureCallsModule(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	path := filepath.Join(t.TempDir(), "main.wsk")
	_, err := compilerIn(env).CompileToGo("import go \"example.com/none/lib\"\n\nfn a(n Int) Int { lib.a(n) }\nprint(a(1))\n", path)
	if err == nil {
		t.Error("a module that is not there was not looked for")
	}
	if _, err := compilerIn(env).CompileToGo("import go \"example.com/none/lib\"\n\neffect fn a(n Int) Int { lib.a(n) }\nprint(a(1))\n", path); err != nil {
		t.Errorf("a program that is only shown: %v", err)
	}
	for name, src := range map[string]string{
		"the contract of an effect fn": "effect fn a(n Int) Int\n  ensures lib.a(result) == 1\n{ n }\nprint(a(1))\n",
		"a clause of a type":           "type A struct { n Int } requires lib.a(n) == 1\nprint(1)\n",
	} {
		if _, err := compilerIn(env).CompileToGo("import go \"example.com/none/lib\"\n\n"+src, path); err == nil {
			t.Errorf("%s: a module that is not there was not looked for", name)
		}
	}
}

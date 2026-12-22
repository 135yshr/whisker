package compiler_test

import (
	"os"
	"path/filepath"
	"slices"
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
// user's directory and reached by a replace.
func TestPureFnCallingAGoFunctionOfANestedModuleFails(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ./sub\n",
		"sub/go.mod":     "module example.com/app/sub\n\ngo 1.27\n",
		"sub/sub.go":     "package sub\n\nfunc Double(n int) int { return n * 2 }\n",
		"other/other.go": "package other\n\nfunc One() int { return 1 }\n",
		"main.wsk":       "import go \"example.com/app/sub\"\nimport go \"example.com/app/other\"\n\nfn twice(n Int) Int { sub.double(n) }\nfn one() Int { other.one() }\nprint(one())\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function twice is pure, so it cannot call sub.double") {
		t.Fatalf("a function of another module is not read: %v", err)
	}
	if strings.Contains(err.Error(), "function one is pure") {
		t.Errorf("a function of the user's module is read: %v", err)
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
	bad := pureApp(t, pureImports+"fn total(n Int) Int { loop.sum(n) }\nprint(total(3))\n")
	path = filepath.Join(bad, "main.wsk")
	src, _ = os.ReadFile(path)
	if _, err := compilerIn(env).CompileToGo(string(src), path); err == nil || !strings.Contains(err.Error(), "loop/loop.go:5: a loop whose condition is not i < a bound that does not change is not read") {
		t.Errorf("got %v", err)
	}
}

// A function of the user's module may use a constant of a nested module: that
// module is type checked as any package outside is, and is not read.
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
	_, err = buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function twice is pure, so it cannot call lib.twice") || !strings.Contains(err.Error(), "another module") {
		t.Errorf("a call into the nested module is not read: %v", err)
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
			_, err := buildAndRunFile(t, append(slices.Clip(env), "GOFLAGS="+goflags), filepath.Join(app, "main.wsk"))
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
// package of the module that meets both is not read, and the error says Go's
// reason; nothing is accepted that should not be.
func TestAPackageOfTheModuleSeenThroughAnOutsidePackageIsNotRead(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":           "module example.com/app\n\ngo 1.27\n\nrequire example.com/ext v0.0.0\n\nreplace example.com/ext => ./ext\n",
		"shared/shared.go": "package shared\n\ntype N int\n",
		"ext/go.mod":       "module example.com/ext\n\ngo 1.27\n\nrequire example.com/app v0.0.0\n",
		"ext/ext.go":       "package ext\n\nimport \"example.com/app/shared\"\n\nconst C shared.N = 3\n",
		"lib/lib.go":       "package lib\n\nimport (\n\t\"example.com/app/shared\"\n\t\"example.com/ext\"\n)\n\nfunc Add(n int) int {\n\tvar x shared.N = ext.C\n\treturn n + int(x)\n}\n",
		"main.wsk":         "import go \"example.com/app/lib\"\n\nfn add(n Int) Int { lib.add(n) }\nprint(add(1))\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "function add is pure, so it cannot call lib.add") || !strings.Contains(err.Error(), "lib/lib.go:9: the package cannot be read") {
		t.Fatalf("got %v", err)
	}
}

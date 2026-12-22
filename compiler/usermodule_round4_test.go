package compiler_test

import (
	"path/filepath"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// [R2] A module the user's go.mod requires at the path the build module would
// take does not become the build module: the build takes another name.
func TestBuildModuleNameIsNotADependencyOfTheUsersModule(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"wb/go.mod":              "module example.com/app/whisker_build\n\ngo 1.27\n",
		"wb/w.go":                "package whisker_build\n\nfunc Seven() int { return 7 }\n",
		"app/go.mod":             "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/whisker_build v0.0.0\n\nreplace example.com/app/whisker_build => ../wb\n",
		"app/use/use.go":         "package use\n\nimport \"example.com/app/whisker_build\"\n\nfunc S() int { return whisker_build.Seven() }\n",
		"app/internal/calc/c.go": "package calc\n\nfunc Double(n int) int { return n * 2 }\n",
		"app/main.wsk":           "import go \"example.com/app/use\"\nimport go \"example.com/app/internal/calc\"\n\nprint(calc.double(use.s()))\n",
	})
	out, err := buildAndRunFile(t, env, filepath.Join(root, "app", "main.wsk"))
	if err != nil || out != "14\n" {
		t.Fatalf("got %q, %v; want 14", out, err)
	}
}

// [R3] A .wsk in a subdirectory may import the internal packages a Go file in
// that directory may, and not only those at the module's root.
func TestWskInASubdirectoryImportsTheInternalPackagesBesideIt(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	app := myapp(t, "")
	writeModTree(t, app, map[string]string{
		"cmd/x/internal/y/y.go":      "package y\n\nfunc Nine() int { return 9 }\n",
		"cmd/x/w/whisker_build/b.go": "package whisker_build\n",
		"cmd/x/w/main.wsk":           "import go \"example.com/app/cmd/x/internal/y\"\n\nprint(y.nine())\n",
	})
	out, err := buildAndRunFile(t, env, filepath.Join(app, "cmd", "x", "w", "main.wsk"))
	if err != nil || out != "9\n" {
		t.Fatalf("got %q, %v; want 9", out, err)
	}
	// Inside an internal directory, and with capitals in the path.
	writeModTree(t, app, map[string]string{
		"cmd/x/internal/Tool/main.wsk": "import go \"example.com/app/cmd/x/internal/y\"\n\nprint(y.nine())\n",
	})
	out, err = buildAndRunFile(t, env, filepath.Join(app, "cmd", "x", "internal", "Tool", "main.wsk"))
	if err != nil || out != "9\n" {
		t.Fatalf("got %q, %v; want 9", out, err)
	}
	// A + or ~ in the directory's name is one Go takes in an import path.
	writeModTree(t, app, map[string]string{
		"cmd/a+b/internal/calc/calc.go": "package calc\n\nfunc Ten() int { return 10 }\n",
		"cmd/a+b/main.wsk":              "import go \"example.com/app/cmd/a+b/internal/calc\"\n\nprint(calc.ten())\n",
		"cmd/a~b/internal/calc/calc.go": "package calc\n\nfunc Ten() int { return 10 }\n",
		"cmd/a~b/main.wsk":              "import go \"example.com/app/cmd/a~b/internal/calc\"\n\nprint(calc.ten())\n",
	})
	for _, dir := range []string{"a+b", "a~b"} {
		out, err = buildAndRunFile(t, env, filepath.Join(app, "cmd", dir, "main.wsk"))
		if err != nil || out != "10\n" {
			t.Fatalf("%s: got %q, %v; want 10", dir, out, err)
		}
	}
}

// [R1] A nested module the user's go.mod requires and replaces is reached
// through that replace, whether its directory is inside the module or beside
// it: it is not refused as a package the module lacks.
func TestNestedModuleTheUsersGoModProvides(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	for name, files := range map[string]map[string]string{
		"inside": {
			"app/go.mod":       "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ./sub\n",
			"app/sub/go.mod":   "module example.com/app/sub\n\ngo 1.27\n",
			"app/sub/pkg/p.go": "package pkg\n\nfunc One() int { return 1 }\n",
			"app/main.wsk":     "import go \"example.com/app/sub/pkg\"\n\nprint(pkg.one())\n",
		},
		"outside": {
			"app/go.mod":     "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ../n2sub\n",
			"n2sub/go.mod":   "module example.com/app/sub\n\ngo 1.27\n",
			"n2sub/pkg/p.go": "package pkg\n\nfunc One() int { return 1 }\n",
			"app/main.wsk":   "import go \"example.com/app/sub/pkg\"\n\nprint(pkg.one())\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeModTree(t, root, files)
			out, err := buildAndRunFile(t, env, filepath.Join(root, "app", "main.wsk"))
			if err != nil || out != "1\n" {
				t.Fatalf("got %q, %v; want 1", out, err)
			}
		})
	}
}

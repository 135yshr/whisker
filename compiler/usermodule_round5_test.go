package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// [C4] A package of the user's module that a package the program imports
// needs, by its code or by its tests, is looked for in the module's directory
// before go mod tidy, not asked of the module proxy, and the error names both.
func TestMissingPackageAPackageOfTheUsersModuleImportsIsNotLookedUp(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"by its code": {
			"calc/calc.go": "package calc\n\nimport _ \"example.com/app/missing\"\n\nfunc One() int { return 1 }\n",
		},
		"by its tests": {
			"calc/calc.go":      "package calc\n\nfunc One() int { return 1 }\n",
			"calc/calc_test.go": "package calc\n\nimport _ \"example.com/app/missing\"\n",
		},
		"two steps away": {
			"calc/calc.go": "package calc\n\nimport \"example.com/app/mid\"\n\nfunc One() int { return mid.One() }\n",
			"mid/mid.go":   "package mid\n\nimport _ \"example.com/app/missing\"\n\nfunc One() int { return 1 }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			asked := recordingProxy(t)
			app := myapp(t, "import go \"example.com/app/calc\"\n\nprint(calc.one())\n")
			writeModTree(t, app, files)
			_, err := buildAndRunFile(t, filepath.Join(app, "main.wsk"))
			if err == nil {
				t.Fatal("want an error: example.com/app/missing does not exist")
			}
			for _, p := range asked() {
				if strings.Contains(p, "example.com/app") {
					t.Errorf("the module proxy was asked for %s", p)
				}
			}
			for _, want := range []string{`"example.com/app/missing", which "example.com/app/`, "imports, is not in the module"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error lacks %q:\n%v", want, err)
				}
			}
		})
	}
}

// [C4] Packages of the module that import each other, a cycle through tests
// included, are each read once, and a module whose packages are all there
// builds as before.
func TestPackagesOfTheUsersModuleThatImportEachOtherBuild(t *testing.T) {
	offlineGo(t)
	app := myapp(t, "import go \"example.com/app/calc\"\n\nprint(calc.one())\n")
	writeModTree(t, app, map[string]string{
		"calc/calc.go":      "package calc\n\nimport \"example.com/app/mid\"\n\nfunc One() int { return mid.One() }\n",
		"calc/calc_test.go": "package calc_test\n\nimport _ \"example.com/app/calc\"\n",
		"mid/mid.go":        "package mid\n\nfunc One() int { return 1 }\n",
		"mid/mid_test.go":   "package mid_test\n\nimport _ \"example.com/app/calc\"\n",
	})
	out, err := buildAndRunFile(t, filepath.Join(app, "main.wsk"))
	if err != nil || out != "1\n" {
		t.Fatalf("got %q, %v; want 1", out, err)
	}
}

// [C3] A .wsk in a directory whose name starts with a dot imports the internal
// packages beside it, as a Go file there may.
func TestWskInADotDirectoryImportsTheInternalPackagesBesideIt(t *testing.T) {
	offlineGo(t)
	app := myapp(t, "")
	writeModTree(t, app, map[string]string{
		"cmd/.hidden/internal/calc/calc.go": "package calc\n\nfunc Ten() int { return 10 }\n",
		"cmd/.hidden/main.wsk":              "import go \"example.com/app/cmd/.hidden/internal/calc\"\n\nprint(calc.ten())\n",
	})
	out, err := buildAndRunFile(t, filepath.Join(app, "cmd", ".hidden", "main.wsk"))
	if err != nil || out != "10\n" {
		t.Fatalf("got %q, %v; want 10", out, err)
	}
}

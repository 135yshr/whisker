package compiler_test

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// recordingProxy is a module proxy on the loopback that knows no module and
// records what it was asked for, so that a test can see a lookup without
// going out to the network. It answers what it was asked for so far, and the
// environment that has the Go commands of a test ask it.
func recordingProxy(t *testing.T) (asked func() []string, env []string) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}, withEnv("GOPROXY="+srv.URL, "GOSUMDB=off", "GOFLAGS=-mod=mod")
}

// [F4] A package the user's module does not have is refused before go mod
// tidy, which would otherwise ask the module proxy for it, and the error says
// where it was looked for.
func TestMissingPackageOfTheUsersModuleIsNotLookedUp(t *testing.T) {
	t.Parallel()
	asked, env := recordingProxy(t)
	app := myapp(t, "import go \"example.com/app/missing\"\n\nprint(1)\n")
	_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err == nil {
		t.Fatal("want an error: example.com/app/missing does not exist")
	}
	for _, p := range asked() {
		if strings.Contains(p, "example.com/app") {
			t.Errorf("the module proxy was asked for %s", p)
		}
	}
	for _, want := range []string{"example.com/app/missing", "not in the module", app} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

// [F4] A directory with only tests, and one inside a nested module, is no
// package of the user's module either.
func TestPackageOutsideTheUsersModuleIsNotLookedUp(t *testing.T) {
	t.Parallel()
	for name, files := range map[string]map[string]string{
		"only tests": {"onlytests/x_test.go": "package onlytests\n"},
		"nested module": {
			"nested/go.mod":    "module example.com/app/nested\n\ngo 1.27\n",
			"nested/calc/c.go": "package calc\n\nfunc One() int { return 1 }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			asked, env := recordingProxy(t)
			pkg := map[string]string{"only tests": "onlytests", "nested module": "nested/calc"}[name]
			app := myapp(t, "import go \"example.com/app/"+pkg+"\"\n\nprint(1)\n")
			writeModTree(t, app, files)
			_, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
			if err == nil || !strings.Contains(err.Error(), "not in the module") {
				t.Fatalf("want an error saying the package is not in the module, got %v", err)
			}
			for _, p := range asked() {
				if strings.Contains(p, "example.com/app") {
					t.Errorf("the module proxy was asked for %s", p)
				}
			}
		})
	}
}

// [F5] A go.mod of the imported module that cannot be read still gets the word
// on go.work, since the module was the one the program imports.
func TestUnreadableGoModOfTheImportedModuleSaysGoWorkIsNotRead(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"go.work":          "go 1.27\n\nuse ./app\n",
		"app/go.mod":       "module example.com/app\n\ngo 1.27\n\ngarbage\n",
		"app/calc/calc.go": "package calc\n\nfunc One() int { return 1 }\n",
		"app/main.wsk":     "import go \"example.com/app/calc\"\n\nprint(calc.one())\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(root, "app", "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "go.work is not read") {
		t.Fatalf("want the note on go.work, got %v", err)
	}
}

// [F6] A build compiles every imported package, so one that does not compile
// fails it, even when none of its members is used.
func TestBuildFailsWhenAnImportedPackageDoesNotCompile(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "import go \"example.com/app/broken\"\n\nprint(1)\n")
	writeModTree(t, app, map[string]string{"broken/broken.go": "package broken\n\nvar X int = \"bad\"\n"})
	if _, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk")); err == nil {
		t.Fatal("want an error: example.com/app/broken does not compile")
	}
}

// [F7] A program beside the module's go.mod may import the module's internal
// packages, as a Go file there may.
func TestWskImportsAnInternalPackageOfItsModule(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	app := myapp(t, "import go \"example.com/app/internal/calc\"\n\nprint(calc.double(21))\n")
	writeModTree(t, app, map[string]string{"internal/calc/calc.go": "package calc\n\nfunc Double(n int) int { return n * 2 }\n"})
	out, err := buildAndRunFile(t, env, filepath.Join(app, "main.wsk"))
	if err != nil || out != "42\n" {
		t.Fatalf("got %q, %v; want 42", out, err)
	}
}

// [F7] The build module is named below the user's module, by a name the
// module has no package at: a package whisker_build of the user's own does not
// make the build ambiguous. Modules of a major version take internal packages
// too.
func TestInternalPackageWithAWhiskerBuildPackageBeside(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	for _, path := range []string{"example.com/app", "github.com/foo/bar/v2", "gopkg.in/app.v3"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":                "module " + path + "\n\ngo 1.27\n",
				"internal/calc/calc.go": "package calc\n\nfunc Double(n int) int { return n * 2 }\n",
				"whisker_build/w.go":    "package whisker_build\n\nfunc Seven() int { return 7 }\n",
				"whisker_build2/w.go":   "package whisker_build2\n\nfunc Eight() int { return 8 }\n",
				"main.wsk": "import go \"" + path + "/internal/calc\"\nimport go \"" + path + "/whisker_build\"\n\n" +
					"print(calc.double(21) + whisker_build.seven())\n",
			})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if err != nil || out != "49\n" {
				t.Fatalf("got %q, %v; want 49", out, err)
			}
		})
	}
}

// [F5] A module the program does not import gets no word on go.work.
func TestUnrelatedModuleGetsNoGoWorkNote(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"go.work":        "go 1.27\n\nuse ./other\n",
		"other/go.mod":   "module example.com/other\n\ngo 1.27\n\ngarbage\n",
		"other/main.wsk": "import go \"example.com/nowhere/pkg\"\n\nprint(1)\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(root, "other", "main.wsk"))
	if err == nil {
		t.Fatal("want an error: example.com/nowhere/pkg does not exist")
	}
	if strings.Contains(err.Error(), "go.work") {
		t.Errorf("the module is not imported, yet: %v", err)
	}
}

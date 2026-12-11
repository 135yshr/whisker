package compiler_test

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// recordingProxy is a module proxy on the loopback that knows no module and
// records what it was asked for, so that a test can see a lookup without
// going out to the network.
func recordingProxy(t *testing.T) func() []string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GOPROXY", srv.URL)
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod")
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

// [F4] A package the user's module does not have is refused before go mod
// tidy, which would otherwise ask the module proxy for it, and the error says
// where it was looked for.
func TestMissingPackageOfTheUsersModuleIsNotLookedUp(t *testing.T) {
	asked := recordingProxy(t)
	app := myapp(t, "import go \"example.com/app/missing\"\n\nprint(1)\n")
	_, err := buildAndRunFile(t, filepath.Join(app, "main.wsk"))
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
	for name, files := range map[string]map[string]string{
		"only tests": {"onlytests/x_test.go": "package onlytests\n"},
		"nested module": {
			"nested/go.mod":    "module example.com/app/nested\n\ngo 1.27\n",
			"nested/calc/c.go": "package calc\n\nfunc One() int { return 1 }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			asked := recordingProxy(t)
			pkg := map[string]string{"only tests": "onlytests", "nested module": "nested/calc"}[name]
			app := myapp(t, "import go \"example.com/app/"+pkg+"\"\n\nprint(1)\n")
			writeModTree(t, app, files)
			_, err := buildAndRunFile(t, filepath.Join(app, "main.wsk"))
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
	offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"go.work":          "go 1.27\n\nuse ./app\n",
		"app/go.mod":       "module example.com/app\n\ngo 1.27\n\ngarbage\n",
		"app/calc/calc.go": "package calc\n\nfunc One() int { return 1 }\n",
		"app/main.wsk":     "import go \"example.com/app/calc\"\n\nprint(calc.one())\n",
	})
	_, err := buildAndRunFile(t, filepath.Join(root, "app", "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "go.work is not read") {
		t.Fatalf("want the note on go.work, got %v", err)
	}
}

// [F6] A build compiles every imported package, so one that does not compile
// fails it, even when none of its members is used.
func TestBuildFailsWhenAnImportedPackageDoesNotCompile(t *testing.T) {
	offlineGo(t)
	app := myapp(t, "import go \"example.com/app/broken\"\n\nprint(1)\n")
	writeModTree(t, app, map[string]string{"broken/broken.go": "package broken\n\nvar X int = \"bad\"\n"})
	if _, err := buildAndRunFile(t, filepath.Join(app, "main.wsk")); err == nil {
		t.Fatal("want an error: example.com/app/broken does not compile")
	}
}

// [F5] A module the program does not import gets no word on go.work.
func TestUnrelatedModuleGetsNoGoWorkNote(t *testing.T) {
	offlineGo(t)
	root := t.TempDir()
	writeModTree(t, root, map[string]string{
		"go.work":        "go 1.27\n\nuse ./other\n",
		"other/go.mod":   "module example.com/other\n\ngo 1.27\n\ngarbage\n",
		"other/main.wsk": "import go \"example.com/nowhere/pkg\"\n\nprint(1)\n",
	})
	_, err := buildAndRunFile(t, filepath.Join(root, "other", "main.wsk"))
	if err == nil {
		t.Fatal("want an error: example.com/nowhere/pkg does not exist")
	}
	if strings.Contains(err.Error(), "go.work") {
		t.Errorf("the module is not imported, yet: %v", err)
	}
}

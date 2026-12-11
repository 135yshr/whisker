package compiler

import (
	"strings"
	"testing"
)

// [R1] A path that a longer module of the user's require or replace list
// covers is left to that module, at a published version or replaced; only a
// path of the user's module itself is looked for in its directory.
func TestCheckPackagesLeavesModulesTheUsersGoModNames(t *testing.T) {
	app := t.TempDir()
	writeTree(t, app, map[string]string{"go.mod": "module example.com/app\n\ngo 1.27\n\nrequire (\n\texample.com/app/pub v1.2.0\n\texample.com/app/sub v0.0.0\n)\n\nreplace example.com/app/sub => ./sub\n\nreplace example.com/app/only => ../only\n"})
	um, err := whiskerCompiler().readUserModule(t.TempDir(), app)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"example.com/app/pub", "example.com/app/pub/x", "example.com/app/sub/pkg", "example.com/app/only/y"} {
		if err := um.checkPackages([]string{p}); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"example.com/app/missing", "example.com/app/publisher", "example.com/app"} {
		if err := um.checkPackages([]string{p}); err == nil || !strings.Contains(err.Error(), "not in the module") {
			t.Errorf("%s: want an error, got %v", p, err)
		}
	}
}

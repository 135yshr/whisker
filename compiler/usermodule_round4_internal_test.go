package compiler

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// [R2] The build module takes no path a module of the user's go.mod has, holds,
// or lies under.
func TestBuildModulePathAvoidsTheUsersNamedModules(t *testing.T) {
	t.Parallel()
	app := t.TempDir()
	um := &userModule{path: "example.com/app", dir: app,
		requires: []string{"example.com", "example.com/app", "example.com/app/whisker_build"},
		replaces: []userReplace{
			{oldPath: "example.com/app/whisker_build2/x", newPath: "../x"},
			{oldPath: "example.com/app/whisker_build3", newPath: "../y"},
		},
	}
	if got, want := um.buildModulePath(filepath.Join(app, "main.wsk")), "example.com/app/whisker_build4"; got != want {
		t.Errorf("buildModulePath = %s, want %s", got, want)
	}
}

// [R3] The build module is named below the .wsk's own directory, by a name
// free there, so that it may import what a Go file in that directory may. A
// directory whose path cannot be an import path, or one that lies in a module
// the go.mod names, leaves the name at the module's root.
func TestBuildModulePathFollowsTheWskDirectory(t *testing.T) {
	t.Parallel()
	app := t.TempDir()
	writeTree(t, app, map[string]string{
		"go.mod":                     "module example.com/app\n\ngo 1.27\n",
		"cmd/x/w/whisker_build/b.go": "package whisker_build\n",
	})
	um := &userModule{path: "example.com/app", dir: app, requires: []string{"example.com/app/lib"}}
	for dir, want := range map[string]string{
		".":         "example.com/app/whisker_build",
		"cmd/x":     "example.com/app/cmd/x/whisker_build",
		"cmd/x/w":   "example.com/app/cmd/x/w/whisker_build2",
		"my dir":    "example.com/app/whisker_build",
		"a/.hidden": "example.com/app/a/.hidden/whisker_build",
		"con":       "example.com/app/whisker_build",
		"Aux.x":     "example.com/app/whisker_build",
		"trail.":    "example.com/app/whisker_build",
		"vendor/v":  "example.com/app/whisker_build",
		"lib/tool":  "example.com/app/whisker_build",
		"Café":      "example.com/app/whisker_build",
		"cmd/a+b":   "example.com/app/cmd/a+b/whisker_build",
		"cmd/a~b":   "example.com/app/cmd/a~b/whisker_build",
		"GIT~1":     "example.com/app/whisker_build",
		"GIT~1.x":   "example.com/app/whisker_build",
	} {
		// Windows drops a dot at the end of a name: there is no such directory.
		if dir == "trail." && runtime.GOOS == "windows" {
			continue
		}
		src := filepath.Join(app, filepath.FromSlash(dir), "main.wsk")
		if got := um.buildModulePath(src); got != want {
			t.Errorf("%s: buildModulePath = %s, want %s", dir, got, want)
		}
	}
}

// [R1] A path that a longer module of the user's require or replace list
// covers is left to that module, at a published version or replaced; only a
// path of the user's module itself is looked for in its directory.
func TestCheckPackagesLeavesModulesTheUsersGoModNames(t *testing.T) {
	t.Parallel()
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

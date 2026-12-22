package compiler

import (
	"path/filepath"
	"strconv"
	"testing"
)

// [C5] The build module's name is searched for until one is free, past any
// number of names already taken, and never falls back to a taken one.
func TestBuildModulePathSearchesPastManyTakenNames(t *testing.T) {
	t.Parallel()
	app := t.TempDir()
	files := map[string]string{"whisker_build/a.go": "package whisker_build\n"}
	for i := 2; i <= 120; i++ {
		files["whisker_build"+strconv.Itoa(i)+"/a.go"] = "package whisker_build\n"
	}
	writeTree(t, app, files)
	um := &userModule{path: "example.com/app", dir: app}
	if got, want := um.buildModulePath(filepath.Join(app, "main.wsk")), "example.com/app/whisker_build121"; got != want {
		t.Errorf("buildModulePath = %s, want %s", got, want)
	}
}

// [C3] A directory element that starts with a dot is one Go takes in a module
// path, so the build module is named below it; "." and ".." are not.
func TestImportPathElementsTakeALeadingDot(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		".hidden":    true,
		"a/.hidden":  true,
		"..b":        true,
		".":          false,
		"..":         false,
		"a/../b":     false,
		"a/./b":      false,
		"-dash":      false,
		"a/trail.":   false,
		".hidden/x.": false,
	} {
		if got := importPathElements(rel); got != want {
			t.Errorf("importPathElements(%q) = %v, want %v", rel, got, want)
		}
	}
}

// [C4] packageImports reads imports as go mod tidy does: tests included,
// files for any system included, files tagged ignore and files tidy skips by
// name left out.
func TestPackageImportsReadsWhatTidyReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"a.go":          "package p\n\nimport \"example.com/app/a\"\n",
		"a_test.go":     "package p\n\nimport \"example.com/app/t\"\n",
		"x_test.go":     "package p_test\n\nimport \"example.com/app/xt\"\n",
		"win.go":        "//go:build windows && !linux\n\npackage p\n\nimport \"example.com/app/win\"\n",
		"old.go":        "// +build plan9\n\npackage p\n\nimport \"example.com/app/old\"\n",
		"gen.go":        "//go:build ignore\n\npackage main\n\nimport \"example.com/app/gen\"\n",
		"notgen.go":     "//go:build !ignore\n\npackage p\n\nimport \"example.com/app/notgen\"\n",
		"_skip.go":      "package p\n\nimport \"example.com/app/underscore\"\n",
		".skip.go":      "package p\n\nimport \"example.com/app/dot\"\n",
		"broken.go":     "package p\n\nimport (\n",
		"after.go":      "package p\n\nimport \"example.com/app/after\"\n\n//go:build ignore\n",
		"sub/nested.go": "package sub\n\nimport \"example.com/app/sub\"\n",
	})
	got := map[string]bool{}
	for _, p := range packageImports(dir) {
		got[p] = true
	}
	for _, p := range []string{"a", "t", "xt", "win", "old", "notgen", "after"} {
		if !got["example.com/app/"+p] {
			t.Errorf("packageImports lacks example.com/app/%s: %v", p, got)
		}
	}
	for _, p := range []string{"gen", "underscore", "dot", "sub"} {
		if got["example.com/app/"+p] {
			t.Errorf("packageImports has example.com/app/%s: %v", p, got)
		}
	}
}

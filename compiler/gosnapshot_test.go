package compiler_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A link that leads nowhere stops nothing: the files after it are read.
func TestASnapshotPassesOverALinkThatLeadsNowhere(t *testing.T) {
	t.Parallel()
	dir, elsewhere := t.TempDir(), t.TempDir()
	lib := filepath.Join(dir, "lib.go")
	for path, text := range map[string]string{
		filepath.Join(dir, "go.mod"): "module example.com/app\n\ngo 1.27\n",
		lib:                          "package app\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	nowhere := filepath.Join(elsewhere, "nowhere")
	for link, to := range map[string]string{
		filepath.Join(elsewhere, "missing.go"): nowhere,
		filepath.Join(dir, "aab.go"):           nowhere,
		filepath.Join(dir, "aaa"):              elsewhere,
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Skipf("no symbolic links: %v", err)
		}
	}
	sources, err := compiler.New(nil).SnapshotGoSources(filepath.Join(dir, "main.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib, []byte("package app // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := sources.Changed(); err != nil || !slices.Equal(changed, []string{"lib.go"}) {
		t.Errorf("changed %v, %v", changed, err)
	}
}

// Whether the program imports the module is told from the go.mod as it was: one
// taken away since is a change.
func TestASnapshotKnowsItsModuleWithoutItsGoMod(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	gomod := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(gomod, []byte("module example.com/app\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sources, err := compiler.New(nil).SnapshotGoSources(filepath.Join(dir, "main.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gomod); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{"example.com/app/lib": true, "example.com/apple": false, "strings": false} {
		prog, errs := whisker.Parse("import go \""+path+"\"\n", "main.wsk")
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		if got := sources.ImportedBy(prog); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
	if changed, err := sources.Changed(); err != nil || !slices.Equal(changed, []string{"go.mod"}) {
		t.Errorf("changed %v, %v", changed, err)
	}
}

// A file that a build reads is in the snapshot, wherever Go finds it, and an
// edit of one that it does not read is no change.
func TestASnapshotHoldsTheFilesOfABuild(t *testing.T) {
	t.Parallel()
	embed := func(patterns string) string {
		return "package app\n\nimport \"embed\"\n\n//go:embed" + patterns + "\nvar files embed.FS\n"
	}
	for name, c := range map[string]struct {
		lib, file string
		unread    bool
	}{
		"embedded, a word":                  {embed(" data/*"), "data/a.txt", false},
		"embedded, after a tab":             {embed("\tdata/*"), "data/a.txt", false},
		"embedded, the second word":         {embed(" none.txt data/a.txt"), "data/a.txt", false},
		"embedded, a string with a space":   {embed(` "some data/*"`), "some data/a.txt", false},
		"embedded, a raw string":            {embed(" `some data/a.txt`"), "some data/a.txt", false},
		"embedded, after a string":          {embed(` "some data/b.txt" data/a.txt`), "data/a.txt", false},
		"embedded, hidden with all":         {embed(` "all:some data"`), "some data/.a.txt", false},
		"embedded, hidden and named":        {embed(" data/.a.txt"), "data/.a.txt", false},
		"in a folder embedded, hidden":      {embed(" data"), "data/.a.txt", true},
		"in a folder embedded, _":           {embed(" data"), "data/_drafts/a.txt", true},
		"a word that only starts as embed":  {embed("ded data/a.txt"), "data/a.txt", true},
		"a package Go passes over":          {"package app\n", "_hidden/lib.go", false},
		"a package in a linked folder":      {"package app\n", "linked/lib.go", false},
		"a file that is no part of a build": {"package app\n", "lib/_lib.go", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, elsewhere := t.TempDir(), t.TempDir()
			if err := os.Symlink(elsewhere, filepath.Join(dir, "linked")); err != nil {
				t.Skipf("no symbolic links: %v", err)
			}
			write := func(name, text string) {
				t.Helper()
				path := filepath.Join(dir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", "module example.com/app\n\ngo 1.27\n")
			write("lib.go", c.lib)
			write(c.file, "package lib\n")
			sources, err := compiler.New(nil).SnapshotGoSources(filepath.Join(dir, "main.wsk"))
			if err != nil {
				t.Fatal(err)
			}
			changed, err := sources.Changed()
			if err != nil || len(changed) != 0 {
				t.Fatalf("changed before an edit: %v, %v", changed, err)
			}
			write(c.file, "package lib // edited\n")
			var want []string
			if !c.unread {
				want = []string{c.file}
			}
			changed, err = sources.Changed()
			if err != nil || !slices.Equal(changed, want) {
				t.Errorf("changed %v, %v, want %v", changed, err, want)
			}
		})
	}
}

// A module reached by a link that is pointed elsewhere after the snapshot has
// changed.
func TestASnapshotSeesALinkPointedElsewhere(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("making a link needs a privilege on Windows")
	}
	root := t.TempDir()
	const gomod = "module example.com/app\n\ngo 1.27\n"
	for name, text := range map[string]string{
		"v1/go.mod": gomod, "v1/lib.go": "package app\n",
		"v2/go.mod": gomod, "v2/lib.go": "package app\n\nvar N int\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(root, "app")
	if err := os.Symlink(filepath.Join(root, "v1"), app); err != nil {
		t.Fatal(err)
	}
	snap, err := whiskerCompiler().SnapshotGoSources(filepath.Join(app, "main.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "v2"), app); err != nil {
		t.Fatal(err)
	}
	if changed, err := snap.Changed(); err != nil || len(changed) == 0 {
		t.Errorf("changed %v, %v: want the files of v2", changed, err)
	}
}

package compiler_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/135yshr/whisker/compiler"
)

// A file that a go:embed line names is part of what a build reads, however
// the pattern is written: an edit of it is a change.
func TestASnapshotHoldsTheFilesGoEmbeds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ patterns, file string }{
		"a word":                {"data/*", "data/a.txt"},
		"the second word":       {"none.txt data/a.txt", "data/a.txt"},
		"a string with a space": {`"some data/*"`, "some data/a.txt"},
		"a raw string":          {"`some data/a.txt`", "some data/a.txt"},
		"after a string":        {`"some data/b.txt" data/a.txt`, "data/a.txt"},
		"all of a folder":       {`"all:some data"`, "some data/.a.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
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
			write("lib.go", "package app\n\nimport \"embed\"\n\n//go:embed "+c.patterns+"\nvar files embed.FS\n")
			write(c.file, "before")
			sources, err := compiler.New(nil).SnapshotGoSources(filepath.Join(dir, "main.wsk"))
			if err != nil {
				t.Fatal(err)
			}
			changed, err := sources.Changed()
			if err != nil || len(changed) != 0 {
				t.Fatalf("changed before an edit: %v, %v", changed, err)
			}
			write(c.file, "after")
			changed, err = sources.Changed()
			if err != nil || !slices.Equal(changed, []string{c.file}) {
				t.Errorf("changed %v, %v, want %s", changed, err, c.file)
			}
		})
	}
}

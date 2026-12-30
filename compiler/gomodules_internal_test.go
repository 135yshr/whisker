package compiler

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// versionedProxy serves module example.com/<name> at each of versions, as a
// file: GOPROXY. The one function of the package, Version, answers its version.
func versionedProxy(t *testing.T, name string, versions ...string) string {
	t.Helper()
	root := t.TempDir()
	v := filepath.Join(root, "example.com", name, "@v")
	if err := os.MkdirAll(v, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(file string, body []byte) {
		if err := os.WriteFile(filepath.Join(v, file), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gomod := []byte("module example.com/" + name + "\n\ngo 1.21\n")
	for _, version := range versions {
		var zbuf bytes.Buffer
		zw := zip.NewWriter(&zbuf)
		for file, body := range map[string]string{
			"go.mod":     string(gomod),
			name + ".go": "package " + name + "\n\nfunc Version() string { return \"" + version + "\" }\n",
		} {
			w, err := zw.Create("example.com/" + name + "@" + version + "/" + file)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		write(version+".zip", zbuf.Bytes())
		write(version+".mod", gomod)
		write(version+".info", []byte(`{"Version":"`+version+`","Time":"2024-01-01T00:00:00Z"}`))
	}
	write("list", []byte(strings.Join(versions, "\n")+"\n"))
	p := filepath.ToSlash(root)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// fetchingFrom is the environment of a compiler that fetches from proxy alone,
// into a module cache of its own.
func fetchingFrom(t *testing.T, proxy string) []string {
	t.Helper()
	return withEnv("GOPROXY="+proxy, "GOSUMDB=off", "GOFLAGS=-mod=mod -modcacherw", "GOMODCACHE="+t.TempDir())
}

// modulesSaid checks the program source at path and answers what is said of the
// modules its Go imports were read from.
func modulesSaid(t *testing.T, env []string, path, source string) ([]string, error) {
	t.Helper()
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	c := whiskerCompiler()
	c.SetEnv(env)
	prog, err := c.parse(source, path)
	if err != nil {
		t.Fatal(err)
	}
	gp, release, err := c.GoPackages(prog, path)
	defer release()
	if err != nil {
		return nil, err
	}
	var said []string
	for _, m := range GoModulesRead(gp) {
		said = append(said, m.String())
	}
	return said, nil
}

// The version read of a module is said, with what chose it: the latest where
// nothing names one, and the one an @ names.
func TestGoModulesReadSaysTheVersion(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, versionedProxy(t, "versioned", "v1.0.0", "v1.1.0"))
	for _, tc := range []struct{ name, spec, want string }{
		{"no version", "example.com/versioned",
			"Go module example.com/versioned v1.1.0: chosen by Go, as no @version is given"},
		{"pinned", "example.com/versioned@v1.0.0",
			"Go module example.com/versioned v1.0.0: the version that @v1.0.0 names"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "p.wsk")
			said, err := modulesSaid(t, env, path, "import go \""+tc.spec+"\"\nimport go \"strings\"\n\nprint(versioned.version() + strings.toUpper(\"a\"))\n")
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(said, []string{tc.want}) {
				t.Errorf("said %q, want %q", said, tc.want)
			}
		})
	}
}

// An import with no @version under a go.mod that requires or replaces its
// module reads what that go.mod gives, whether or not the program imports the
// module of the go.mod. An @version still wins, and with no requirement the
// latest is read, as with no go.mod.
func TestGoModulesReadFollowsTheGoMod(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, versionedProxy(t, "versioned", "v1.0.0", "v1.1.0", "v1.2.0"))
	const (
		mod      = "module example.com/app\n\ngo 1.27\n"
		use      = "\nimport go \"example.com/versioned\"\n\nprint(versioned.version())\n"
		own      = "import go \"example.com/app/calc\"\n" + "import go \"example.com/versioned\"\n\nprint(calc.one() + len(versioned.version()))\n"
		calc     = "package calc\n\nimport \"example.com/versioned\"\n\nfunc One() int { return len(versioned.Version()) }\n"
		latest   = "Go module example.com/versioned v1.2.0: chosen by Go, as no @version is given"
		required = "Go module example.com/versioned v1.0.0: the version that GOMOD requires"
		local    = "Go module example.com/versioned: replaced by LOCAL, as GOMOD says"
	)
	for _, tc := range []struct {
		name, gomod, source, want, wantErr string
	}{
		{name: "required", gomod: mod + "require example.com/versioned v1.0.0\n", source: use, want: required},
		{name: "indirect", gomod: mod + "require example.com/versioned v1.0.0 // indirect\n", source: use, want: required},
		{name: "required, the module imported too", gomod: mod + "require example.com/versioned v1.0.0\n", source: own, want: required},
		{name: "replaced by a directory", gomod: mod + "require example.com/versioned v1.0.0\nreplace example.com/versioned => ./local\n", source: use, want: local},
		{name: "replaced and not required", gomod: mod + "replace example.com/versioned => ./local\n", source: use, want: local},
		{name: "replaced by a version", gomod: mod + "require example.com/versioned v1.0.0\nreplace example.com/versioned => example.com/versioned v1.1.0\n", source: use,
			want: "Go module example.com/versioned v1.0.0: replaced by example.com/versioned v1.1.0, as GOMOD says"},
		{name: "@ wins", gomod: mod + "require example.com/versioned v1.0.0\n", source: "import go \"example.com/versioned@v1.1.0\"\n\nprint(versioned.version())\n",
			want: "Go module example.com/versioned v1.1.0: the version that @v1.1.0 names"},
		{name: "@ wins over a replace", gomod: mod + "require example.com/versioned v1.0.0\nreplace example.com/versioned => ./local\n",
			source: strings.Replace(own, "versioned\"", "versioned@v1.1.0\"", 1),
			want:   "Go module example.com/versioned v1.1.0: the version that @v1.1.0 names"},
		{name: "not required", gomod: mod, source: use, want: latest},
		{name: "another one required", gomod: mod + "require example.com/other v1.0.0\n", source: use, want: latest},
		{name: "a go.mod that cannot be read", gomod: mod + "nonsense here\n", source: use, wantErr: "name a version with @"},
		{name: "a go.mod that cannot be read and @", gomod: mod + "nonsense here\n", source: "import go \"example.com/versioned@v1.0.0\"\n\nprint(versioned.version())\n",
			want: "Go module example.com/versioned v1.0.0: the version that @v1.0.0 names"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, text := range map[string]string{
				"go.mod":           tc.gomod,
				"calc/calc.go":     calc,
				"local/go.mod":     "module example.com/versioned\n\ngo 1.21\n",
				"local/version.go": "package versioned\n\nfunc Version() string { return \"local\" }\n",
			} {
				path := filepath.Join(dir, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			said, err := modulesSaid(t, env, filepath.Join(dir, "p.wsk"), tc.source)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := strings.NewReplacer("GOMOD", filepath.Join(dir, "go.mod"), "LOCAL", filepath.Join(dir, "local")).Replace(tc.want)
			said = slices.DeleteFunc(said, func(s string) bool { return strings.Contains(s, "own module") })
			if !slices.Equal(said, []string{want}) {
				t.Errorf("said %q, want %q", said, want)
			}
			if _, err := os.Stat(filepath.Join(dir, "go.sum")); err == nil {
				t.Error("a go.sum was written in the module")
			}
		})
	}
}

// A module replaced with a directory is read with no import of the go.mod's own
// module, so a change to it counts as a change to what the program is built of.
func TestGoSnapshotImportedByAReplacedDirectory(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	dir := t.TempDir()
	for file, text := range map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\nreplace example.com/dep => ./dep\n",
		"dep/go.mod":   "module example.com/dep\n\ngo 1.27\n",
		"dep/dep.go":   "package dep\n",
		"other/x.wsk":  "",
		"other/go.txt": "",
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := whiskerCompiler()
	s, err := c.SnapshotGoSources(filepath.Join(dir, "p.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	for source, want := range map[string]bool{
		"import go \"example.com/dep\"\n":   true,
		"import go \"example.com/other\"\n": false,
	} {
		prog, err := c.parse(source, "p.wsk")
		if err != nil {
			t.Fatal(err)
		}
		if got := s.ImportedBy(prog); got != want {
			t.Errorf("ImportedBy(%q) = %v, want %v", source, got, want)
		}
	}
}

// A .wsk in a copy of a library with no go.mod is not checked against the
// published library without a word: it is refused, with what to do about it.
// Go files that are not that package change nothing.
func TestAGoImportBesideACopyOfThePackageIsRefused(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, versionedProxy(t, "versioned", "v1.0.0"))
	const (
		source = "import go \"example.com/versioned\"\n\nprint(versioned.version())\n"
		copied = "package versioned\n\nfunc Version() string { return \"beside\" }\n"
		other  = "package helpers\n\nfunc Help() {}\n"
	)
	for _, tc := range []struct {
		name, at string
		files    map[string]string
		refused  bool
	}{
		{"in the copy", "p.wsk", map[string]string{"v.go": copied}, true},
		{"below the copy", "checks/p.wsk", map[string]string{"v.go": copied}, true},
		{"beside unrelated Go", "p.wsk", map[string]string{"h.go": other}, false},
		{"beside a main package", "p.wsk", map[string]string{"main.go": "package main\n\nfunc main() {}\n"}, false},
		{"only a test is of the package", "p.wsk", map[string]string{"v_test.go": copied}, false},
		{"with a go.mod", "p.wsk", map[string]string{"v.go": copied, "go.mod": "module example.com/fork\n\ngo 1.27\n"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.files["checks/.keep"] = ""
			for file, text := range tc.files {
				path := filepath.Join(dir, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			at := filepath.Join(dir, filepath.FromSlash(tc.at))
			_, err := modulesSaid(t, env, at, source)
			if !tc.refused {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			for _, want := range []string{"go mod init example.com/versioned` in " + dir, `"example.com/versioned@v1.0.0"`} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("error %v, want %q", err, want)
				}
			}
			if _, err := modulesSaid(t, env, at, strings.Replace(source, "versioned\"", "versioned@v1.0.0\"", 1)); err != nil {
				t.Errorf("with a version named: %v", err)
			}
		})
	}
}

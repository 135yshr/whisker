package compiler

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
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
		{"a file no build takes", "p.wsk", map[string]string{"v.go": "//go:build ignore\n\n" + copied}, false},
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

// pinning serves the modules the tests of @ versions read: up requires dep
// v1.2.0, and dep/nested is a module of its own inside the path of dep.
func pinning(t *testing.T) string {
	t.Helper()
	mod := func(path, rest string) string { return "module " + path + "\n\ngo 1.21\n" + rest }
	dep := func(version string) map[string]string {
		return map[string]string{
			"go.mod": mod("example.com/dep", ""),
			"dep.go": "package dep\n\nfunc Version() string { return \"" + version + "\" }\n",
		}
	}
	return goproxytest.Serve(t, map[string]map[string]string{
		"example.com/dep@v1.0.0": dep("v1.0.0"),
		"example.com/dep@v1.1.0": dep("v1.1.0"),
		"example.com/dep@v1.2.0": dep("v1.2.0"),
		"example.com/dep/nested@v1.0.0": {
			"go.mod": mod("example.com/dep/nested", ""),
			"n.go":   "package nested\n\nfunc N() int { return 1 }\n",
		},
		"example.com/up@v1.1.0": {
			"go.mod": mod("example.com/up", "\nrequire example.com/dep v1.2.0\n"),
			"up.go":  "package up\n\nimport \"example.com/dep\"\n\nfunc V() string { return dep.Version() }\n",
		},
	})
}

// An @ version that the build does not settle on is refused: nothing says that
// a version is the one @ names when it is another. A module nested in the path
// of another is its own, and pinning it keeps the replace of the outer one. A
// requirement that cannot be read is named.
func TestGoVersionsThatCannotBeHad(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, pinning(t))
	const mod = "module example.com/app\n\ngo 1.27\n"
	run := func(t *testing.T, gomod, source string) ([]string, string, error) {
		t.Helper()
		dir := t.TempDir()
		for file, text := range map[string]string{
			"go.mod":       gomod,
			"local/go.mod": "module example.com/dep\n\ngo 1.21\n",
			"local/d.go":   "package dep\n\nfunc Version() string { return \"local\" }\n",
		} {
			path := filepath.Join(dir, filepath.FromSlash(file))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		said, err := modulesSaid(t, env, filepath.Join(dir, "p.wsk"), source)
		return said, dir, err
	}
	t.Run("another version than @", func(t *testing.T) {
		_, _, err := run(t, mod+"require example.com/up v1.1.0\nrequire example.com/dep v1.2.0\n",
			"import go \"example.com/up\"\nimport go \"example.com/dep@v1.1.0\"\n\nprint(up.v() + dep.version())\n")
		want := "an import names example.com/dep@v1.1.0, but the build reads example.com/dep v1.2.0, which example.com/up@v1.1.0 requires"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
	})
	t.Run("a nested module", func(t *testing.T) {
		said, dir, err := run(t, mod+"require example.com/dep v1.0.0\nreplace example.com/dep => ./local\n",
			"import go \"example.com/dep\"\nimport go \"example.com/dep/nested@v1.0.0\"\n\nprint(dep.version() + nested.n().toString())\n")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{
			"Go module example.com/dep: replaced by " + filepath.Join(dir, "local") + ", as " + filepath.Join(dir, "go.mod") + " says",
			"Go module example.com/dep/nested v1.0.0: the version that @v1.0.0 names",
		}
		if !slices.Equal(said, want) {
			t.Errorf("said %q, want %q", said, want)
		}
	})
	t.Run("a requirement that cannot be read", func(t *testing.T) {
		_, dir, err := run(t, mod+"require example.com/private v1.0.0\nrequire example.com/dep v1.0.0\n",
			"import go \"example.com/dep\"\nimport go \"example.com/up\"\n\nprint(dep.version() + up.v())\n")
		want := "go.mod requires example.com/private v1.0.0, which could not be read"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
		// What is printed may be kept or shown: it names no directory of
		// the user's.
		if err != nil && strings.Contains(err.Error(), dir) {
			t.Errorf("error %v names %s", err, dir)
		}
	})
}

// A version the module excludes is not the one selected: the next one is, as
// for the module itself.
func TestGoModulesReadKeepsTheExcludes(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, pinning(t))
	dir := t.TempDir()
	const mod = "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n\nexclude example.com/dep v1.2.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	// up requires v1.2.0, which is excluded: no later one is there to take
	// its place, so dep stays at what the module requires.
	said, err := modulesSaid(t, env, filepath.Join(dir, "p.wsk"), "import go \"example.com/up\"\nimport go \"example.com/dep\"\n\nprint(up.v() + dep.version())\n")
	if err != nil {
		t.Fatal(err)
	}
	const want = "Go module example.com/dep v1.0.0: "
	if !slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, want) }) {
		t.Errorf("said %q, want %q", said, want)
	}
}

// A go.mod that is there and cannot be read says which version to read of an
// import with no @version, so the latest is not read in its place.
func TestAGoModThatCannotBeReadStopsAnUnpinnedImport(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the file no one can read is one of Linux's /proc")
	}
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, versionedProxy(t, "versioned", "v1.0.0"))
	dir := t.TempDir()
	// A regular file whose reading fails, for root too.
	if err := os.Symlink("/proc/self/mem", filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(dir, "p.wsk")
	_, err := modulesSaid(t, env, at, "import go \"example.com/versioned\"\n\nprint(versioned.version())\n")
	if err == nil || !strings.Contains(err.Error(), "name a version with @") {
		t.Errorf("error %v", err)
	}
	if _, err := modulesSaid(t, env, at, "import go \"example.com/versioned@v1.0.0\"\n\nprint(versioned.version())\n"); err != nil {
		t.Errorf("with a version named: %v", err)
	}
}

// What says which module a pinned path is in sees the module's other replaces:
// what the pinned version imports may be found by one of them alone.
func TestGoVersionPinnedKeepsTheOtherReplaces(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	env := fetchingFrom(t, goproxytest.Serve(t, map[string]map[string]string{
		"example.com/dep@v1.0.0": {
			"go.mod": "module example.com/dep\n\ngo 1.21\n\nrequire example.com/private v1.0.0\n",
			"dep.go": "package dep\n\nimport \"example.com/private\"\n\nfunc Version() string { return private.Name() }\n",
		},
	}))
	dir := t.TempDir()
	for file, text := range map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n\nreplace example.com/dep => ./local\n\nreplace example.com/private => ./private\n",
		"calc/c.go":      "package calc\n\nfunc One() int { return 1 }\n",
		"local/go.mod":   "module example.com/dep\n\ngo 1.21\n",
		"local/d.go":     "package dep\n\nfunc Version() string { return \"local\" }\n",
		"private/go.mod": "module example.com/private\n\ngo 1.21\n",
		"private/p.go":   "package private\n\nfunc Name() string { return \"private\" }\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	said, err := modulesSaid(t, env, filepath.Join(dir, "p.wsk"), "import go \"example.com/app/calc\"\nimport go \"example.com/dep@v1.0.0\"\n\nprint(dep.version() + calc.one().toString())\n")
	if err != nil {
		t.Fatal(err)
	}
	const want = "Go module example.com/dep v1.0.0: the version that @v1.0.0 names"
	if !slices.Contains(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
}

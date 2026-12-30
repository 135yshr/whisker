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

// Package goproxytest serves modules made up for a test as a file: GOPROXY, so
// that a test can fetch several versions of one with no network.
package goproxytest

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Serve answers the GOPROXY of modules, each named path@version and holding the
// files given, named with slashes. go.mod is one of them.
func Serve(t testing.TB, modules map[string]map[string]string) string {
	t.Helper()
	root := t.TempDir()
	versions := map[string][]string{}
	for module, files := range modules {
		path, version, _ := strings.Cut(module, "@")
		dir := filepath.Join(root, filepath.FromSlash(path), "@v")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		var zipped bytes.Buffer
		zw := zip.NewWriter(&zipped)
		for name, body := range files {
			w, err := zw.Create(module + "/" + name)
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
		for name, body := range map[string][]byte{
			version + ".zip":  zipped.Bytes(),
			version + ".mod":  []byte(files["go.mod"]),
			version + ".info": []byte(`{"Version":"` + version + `","Time":"2024-01-01T00:00:00Z"}`),
		} {
			if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		versions[dir] = append(versions[dir], version)
	}
	for dir, of := range versions {
		if err := os.WriteFile(filepath.Join(dir, "list"), []byte(strings.Join(of, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.ToSlash(root)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

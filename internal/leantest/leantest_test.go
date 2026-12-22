package leantest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A Lean the library is not built with, outside the supported range or one
// that cannot say its version as an elan proxy with no toolchain, is no Lean
// to the tests: Library answers no library and no error, so the package's
// tests run, and LookLean refuses it, so those that need Lean skip.
func TestALeanTheLibraryIsNotBuiltWithIsNoLeanToTheTests(t *testing.T) {
	// Not parallel: it sets PATH, where Library finds lean, and Library sets
	// the package's unusable, which LookLean reads.
	if runtime.GOOS == "windows" {
		t.Skip("the fake lean is a shell script")
	}
	for name, script := range map[string]string{
		"unsupported":  "#!/bin/sh\necho 'Lean (version 4.36.0, x86_64-unknown-linux-gnu, Release)'\n",
		"no toolchain": "#!/bin/sh\necho 'error: no default toolchain configured' >&2\nexit 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "lean"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			t.Cleanup(func() { unusable = nil })
			lib, cleanup, err := Library()
			defer cleanup()
			if lib != "" || err != nil {
				t.Fatalf("Library answered %q, %v", lib, err)
			}
			if _, err := LookLean(); err == nil || !strings.Contains(err.Error(), "whisker's Lean library needs Lean") {
				t.Errorf("LookLean answered %v", err)
			}
		})
	}
}

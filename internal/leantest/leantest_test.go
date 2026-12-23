package leantest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanprove"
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
	// The pre-push hook sets it for a push that changes Lean's part.
	t.Setenv(leanprove.LeanRequiredEnv, "")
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

// With the requirement on (see leanprove.LeanRequiredEnv), a Lean that is
// missing or unusable is an error, so that the tests that need Lean fail
// rather than skip; without it, they skip, as before.
func TestALeanThatIsRequiredIsAnErrorWhenItIsMissingOrUnusable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake lean is a shell script")
	}
	missing := func(string) (string, error) { return "", exec.ErrNotFound }
	if _, _, err := library(true, missing); err == nil || !strings.Contains(err.Error(), leanprove.LeanRequiredEnv) {
		t.Errorf("required, missing: answered %v", err)
	}
	if lib, cleanup, err := library(false, missing); err != nil || lib != "" {
		cleanup()
		t.Errorf("not required, missing: answered %q, %v", lib, err)
	}
	bin := filepath.Join(t.TempDir(), "lean")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'Lean (version 4.36.0, x86_64-unknown-linux-gnu, Release)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unusable = nil })
	found := func(string) (string, error) { return bin, nil }
	if _, _, err := library(true, found); err == nil || !strings.Contains(err.Error(), "4.36.0") {
		t.Errorf("required, unsupported: answered %v", err)
	}
}

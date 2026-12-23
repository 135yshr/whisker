// Package leantest puts Whisker's Lean library on Lean's path for the tests
// that run Lean on what export lean writes: every such file imports it.
package leantest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// unusable says why the Lean on the PATH is one the library is not built
// with, when Library found such a Lean: a version outside the supported
// range, or one that cannot say its version, as an elan proxy with no
// toolchain does. LookLean answers it, and the tests that need Lean skip.
var unusable error

// Main runs the tests of m, as a TestMain does, with the library built by the
// Lean on the PATH, in a folder of their own, on the LEAN_PATH of every Lean
// they run. With no Lean on the PATH, or one the library is not built with,
// the tests run as they are, and those that need Lean skip it (see
// LookLean). It answers the exit status.
func Main(m *testing.M) int {
	lib, cleanup, err := Library()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer cleanup()
	if lib != "" {
		if err = os.Setenv("LEAN_PATH", lib); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return m.Run()
}

// Library builds the library with the Lean on the PATH in a temporary folder,
// and answers the folder Lean finds it in, and what removes it; "" when Lean
// is not installed, or is a Lean the library is not built with, which
// LookLean then refuses. A supported Lean that does not build the library is
// an error.
func Library() (lib string, cleanup func(), err error) {
	return library(leanprove.LeanRequired(), exec.LookPath)
}

// library is Library, with the lean the PATH gives found by lookPath, and
// required as LeanRequired says: then a Lean that is missing or unusable is an
// error, and the tests that need Lean would otherwise skip.
func library(required bool, lookPath func(string) (string, error)) (lib string, cleanup func(), err error) {
	cleanup = func() {}
	bin, err := lookPath("lean")
	if err != nil {
		if required {
			return "", cleanup, fmt.Errorf("%s=1: lean is not on the PATH, and the tests that need it would skip", leanprove.LeanRequiredEnv)
		}
		return "", cleanup, nil
	}
	ctx := context.Background()
	bin = leanprove.ResolveLean(ctx, bin)
	version := leanprove.LeanVersion(ctx, bin)
	if unusable = leanprove.SupportedLean(version); unusable != nil {
		if required {
			return "", cleanup, fmt.Errorf("%s=1: %w", leanprove.LeanRequiredEnv, unusable)
		}
		fmt.Fprintf(os.Stderr, "note: the tests that need Lean skip: %v\n", unusable)
		return "", cleanup, nil
	}
	dir, err := os.MkdirTemp("", "whisker-lean-library-")
	if err != nil {
		return "", cleanup, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	built, err := leanprove.BuildLibrary(ctx, leanprove.LibraryOptions{
		Lean: bin, LeanVersion: version, Version: "test", Cache: filepath.Join(dir, "cache"),
	})
	if err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("the tests need whisker's Lean library: %w", err)
	}
	return built.Path, cleanup, nil
}

// LookLean answers the Lean the tests run, as exec.LookPath("lean") does,
// and an error when there is none on the PATH or when Library found it to be
// a Lean the library is not built with: a test that needs Lean skips then.
func LookLean() (string, error) {
	if unusable != nil {
		return "", fmt.Errorf("the lean on the PATH cannot run the tests: %w", unusable)
	}
	return exec.LookPath("lean")
}

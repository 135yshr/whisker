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

// Main runs the tests of m, as a TestMain does, with the library built by the
// Lean on the PATH, in a folder of their own, on the LEAN_PATH of every Lean
// they run. With no Lean on the PATH the tests run as they are, and those
// that need Lean skip it. It answers the exit status.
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
// is not installed.
func Library() (lib string, cleanup func(), err error) {
	cleanup = func() {}
	bin, err := exec.LookPath("lean")
	if err != nil {
		return "", cleanup, nil
	}
	dir, err := os.MkdirTemp("", "whisker-lean-library-")
	if err != nil {
		return "", cleanup, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	ctx := context.Background()
	bin = leanprove.ResolveLean(ctx, bin)
	built, err := leanprove.BuildLibrary(ctx, leanprove.LibraryOptions{
		Lean: bin, LeanVersion: leanprove.LeanVersion(ctx, bin), Version: "test", Cache: filepath.Join(dir, "cache"),
	})
	if err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("the tests need whisker's Lean library: %w", err)
	}
	return built.Path, cleanup, nil
}

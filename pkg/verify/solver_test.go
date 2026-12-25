package verify_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// FindSolver takes a z3 of a supported release and no other: on another one a
// proof can end unknown or rest on a model that differs from Go.
func TestFindSolverHoldsZ3ToItsVersions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the z3 stand-in is a shell script")
	}
	for _, tc := range []struct {
		says, version string
		ok            bool
	}{
		{"Z3 version 4.13.3 - 64 bit", "4.13.3", true},
		{"Z3 version 4.13.4 - 64 bit", "4.13.4", true},
		{"Z3 version 4.13.0 - 64 bit", "4.13.0", false},
		{"Z3 version 4.12.6 - 64 bit", "4.12.6", false},
		{"Z3 version 4.14.1 - 64 bit", "4.14.1", false},
		{"Z3 version 5.5.0 - 64 bit", "5.5.0", false},
		{"Z3 version 4.130.0 - 64 bit", "4.130.0", false},
		{"not a solver", "", false},
	} {
		t.Run(tc.says, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "z3")
			if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+tc.says+"'\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			got, err := verify.FindSolver()
			if tc.ok {
				if err != nil || got != path {
					t.Fatalf("got %q, %v, want %q", got, err, path)
				}
				return
			}
			u, is := errors.AsType[*verify.UnsupportedSolver](err)
			if !is || u.Version != tc.version {
				t.Fatalf("got %q, %v, want version %q refused", got, err, tc.version)
			}
			for _, want := range []string{"is not supported", "4.13.3 or a later 4.13 only", "z3-solver==4.13.3.0"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q does not say %q", err, want)
				}
			}
		})
	}
}

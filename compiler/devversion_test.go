package compiler

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A binary built from a checkout is stamped with a version made from the
// commit. The proxy has never heard of it unless that commit was pushed, so
// requiring it broke every build made outside the source tree.
func TestADevelopmentVersionIsNotRequired(t *testing.T) {
	t.Parallel()
	tests := []struct {
		version string
		dev     bool
	}{
		{"v0.26.6", false},
		{"v1.2.3-rc.1", false},
		{"v0.0.0-20261123001255-2fa51f44a78d", true},
		{"v0.26.7-0.20261123001255-2fa51f44a78d", true},
		{"v0.26.6+dirty", true},
		{"v0.0.0-20261123001255-2fa51f44a78d+dirty", true},
	}
	for _, tt := range tests {
		if got := isDevelopmentVersion(tt.version); got != tt.dev {
			t.Errorf("isDevelopmentVersion(%q) = %v, want %v", tt.version, got, tt.dev)
		}
	}
}

// A build that fails because `go` failed is a failure to build. Handed up as an
// *exec.ExitError it was taken for the program's own exit status and passed
// through without a word, so `whisker run` said nothing at all.
func TestARunThatFailsToBuildIsNotTakenForTheProgramsExit(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "p.wsk")
	if err := os.WriteFile(src, []byte("import go nope \"example.invalid/nothing/here\"\nprint(nope.x())\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := New(nil)
	c.SetEnv(withEnv("GOPROXY=off", "GOFLAGS=-modcacherw"))
	err := c.Run(src)
	if err == nil {
		t.Fatal("expected the build to fail")
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		t.Errorf("a build failure was reported as the program's exit status: %v", err)
	}
}

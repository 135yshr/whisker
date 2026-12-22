package cli

import (
	"io"
	"sync"
)

// SetLeanCache has prove build Whisker's Lean library in dir, for the tests
// of the package cli_test: TestMain gives them a folder of their own.
func SetLeanCache(dir string) { leanCache = dir }

// The tests that run prove with the Lean on the PATH run side by side, and
// share the folder TestMain gives the library: the first to set Lean up
// builds the library there, and the others wait for it and find it built,
// rather than each building one of its own at the same time.
func init() {
	setUp := proveLean
	var building sync.Mutex
	proveLean = func(bin, dir string, stderr io.Writer) (leanSetup, error) {
		building.Lock()
		defer building.Unlock()
		return setUp(bin, dir, stderr)
	}
}

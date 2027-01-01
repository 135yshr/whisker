// Package exectest writes the programs a test stands in for another with, such
// as a shell script that answers as z3 or Lean would.
package exectest

import (
	"os"
	"syscall"
	"testing"
)

// Write writes text to path as a program that can be run at once.
//
// os.WriteFile is not enough for that. A command that a parallel test starts
// while the file is open for writing is forked holding that descriptor, and
// keeps it until it execs: running the file meanwhile fails with "text file
// busy" (ETXTBSY, https://go.dev/issue/22315). ForkLock keeps this process
// from forking between the open and the close, so no child ever holds it.
func Write(t testing.TB, path, text string) {
	t.Helper()
	if err := write(path, text); err != nil {
		t.Fatal(err)
	}
}

func write(path, text string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		return err
	}
	// A file that was there keeps its mode, and a new one loses what the
	// umask says.
	return os.Chmod(path, 0o755)
}

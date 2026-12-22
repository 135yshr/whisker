package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// [AC6] A proof file deleted while its file still has contracts is a
// loosening guard reports; one of a file with no contract is not.
func TestGuardReportsAProofFileRemoved(t *testing.T) {
	// Not parallel: names files relative to the working directory, which is the whole process's.
	plain := "fn plain(x Int) Int { x }\n"
	dir := guardRepo(t, map[string]string{"a.wsk": absWhisker, "a.lean": "-- proofs\n", "b.wsk": plain, "b.lean": "-- proofs\n"})
	for _, name := range []string{"a.lean", "b.lean"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"-since", "HEAD"}, {"-since", "HEAD", "a.wsk", "b.wsk"}} {
		out, errs, code := guardInWorkingDir(t, dir, args...)
		if code != 1 || !strings.Contains(out, "a.wsk: proof file a.lean removed, and the file still has contracts: check no longer checks their Lean proofs\n") ||
			strings.Contains(out, "b.lean") || !strings.Contains(errs, "loosened since HEAD") {
			t.Errorf("%v: code %d\nstdout:\n%s\nstderr:\n%s", args, code, out, errs)
		}
	}

	// A proof file that is there, or never was, is not reported.
	clean := guardRepo(t, map[string]string{"a.wsk": absWhisker, "a.lean": "-- proofs\n", "c.wsk": absWhisker})
	writeGuardFile(t, clean, "a.lean", "-- proofs, changed\n")
	out, errs, code := guardIn(t, clean, "-since", "HEAD")
	if code != 0 || strings.Contains(out, "proof file") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

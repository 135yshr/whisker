package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stringsApp is a module example.com/app with the packages of
// testdata/strings, the file of edit changed by it, and
// testdata/strings/main.wsk as main.wsk: the acceptance test of issue #119.
func stringsApp(t *testing.T, file string, edit func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	for _, f := range []string{"name/name.go", "email/email.go", "main.wsk"} {
		src, err := os.ReadFile(filepath.Join("testdata", "strings", f))
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		if f == file {
			text = edit(text)
		}
		writeGuardFile(t, dir, f, text)
	}
	return filepath.Join(dir, "main.wsk")
}

// check proves the theorems about the Go packages as they are, which call
// strings, unicode and unicode/utf8, with no contract written for the Go side,
// and writes nothing in the module. The models are compared with Go on 20
// inputs: each one maps and classifies runes by tables in the solver, which
// takes it a while.
func TestCheckProvesTheStringTheoremsAgainstTheGoCode(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	path := stringsApp(t, "", nil)
	before := snapshot(t, filepath.Dir(path))
	// Every theorem is proved in seconds on an idle machine; z3 is given the
	// time a busy one needs, with the other tests running beside this one, as
	// the regexp and password theorems are (#191).
	out, errs, code := checkIn(t, "-timeout", "120s", path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	for _, want := range []string{
		"proved: name1\n  reads Go: name.Valid (name/name.go:10)\n",
		"proved: name2\n", "proved: name3\n", "proved: name4\n",
		"proved: email1\n  reads Go: email.Normalize (email/email.go:17)\n",
		"proved: email2\n  reads Go: email.Parse (email/email.go:22), email.Normalize (email/email.go:17), email.Address.String (email/email.go:31)\n",
		"proved: builtin1\n", "proved: builtin2\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	unchanged(t, filepath.Dir(path), before)
}

// Each bug planted in the Go packages is a counterexample to one of the
// theorems, and running the Go function on it shows the same.
func TestAPlantedBugInTheStringPackagesIsACounterexampleGoConfirms(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "1")
	for _, c := range []struct {
		name, file string
		edit       func(string) string
		want       string
	}{
		{"21 characters", "name/name.go", replaceIn(t, "n > 20", "n > 21"), "counterexample: name2"},
		{"the last space is not looked at", "name/name.go", replaceIn(t, "return !unicode.IsSpace(first) && !unicode.IsSpace(last)", "return !unicode.IsSpace(first) || last == 0"), "counterexample: name4"},
		{"the parts are joined by a dot", "email/email.go", replaceIn(t, `a.local + "@" + a.domain`, `a.local + "." + a.domain`), "counterexample: email2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := stringsApp(t, c.file, c.edit)
			out, errs, code := verifyIn(t, "-timeout", "30s", path)
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "confirmed by a run") {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// replaceIn is an edit that replaces old, which must be there, by with. It
// fails t, and does not stop it: it runs in t's subtests.
func replaceIn(t *testing.T, old, with string) func(string) string {
	t.Helper()
	return func(src string) string {
		if !strings.Contains(src, old) {
			t.Errorf("%q is not in the file", old)
		}
		return strings.Replace(src, old, with, 1)
	}
}

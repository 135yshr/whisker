package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// regexpApp is a module example.com/app with the packages of
// testdata/regexp, the file of edit changed by it, and testdata/regexp/main.wsk
// as main.wsk: the acceptance test of issue #120.
func regexpApp(t *testing.T, file string, edit func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	for _, f := range []string{"product/product.go", "letters/letters.go", "main.wsk"} {
		src, err := os.ReadFile(filepath.Join("testdata", "regexp", f))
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

// check proves the theorems about the Go packages as they are, which match
// with regexp, with no contract written for the Go side, and writes nothing
// in the module.
//
// letters1 takes z3 one to two seconds when the machine is idle, and more
// than the default 10 when the packages that call z3 run at once (#190): the
// test gives it more. It still has to be proved: an unknown fails it.
func TestCheckProvesTheRegexpTheoremsAgainstTheGoCode(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	path := regexpApp(t, "", nil)
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	for _, want := range []string{
		"proved: code1\n  reads Go: product.Valid (product/product.go:10)\n",
		"proved: code2\n  reads Go: product.Valid (product/product.go:10)\n",
		"proved: letters1\n  reads Go: letters.ByPattern (letters/letters.go:10), letters.ByLoop (letters/letters.go:16)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	unchanged(t, filepath.Dir(path), before)
}

// Each bug planted in the Go packages is a counterexample to one of the
// theorems, and running the Go function on it shows the same.
func TestAPlantedBugInTheRegexpPackagesIsACounterexampleGoConfirms(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "1")
	for _, c := range []struct {
		name, file string
		edit       func(string) string
		want       string
	}{
		{"three digits are enough", "product/product.go", replaceIn(t, "[0-9]{4}", "[0-9]{3,4}"), "counterexample: code1"},
		{"lower case letters are accepted", "product/product.go", replaceIn(t, "[A-Z]{3}", "[A-Za-z]{3}"), "counterexample: code2"},
		{"the pattern is not anchored", "letters/letters.go", replaceIn(t, "`^\\pL+$`", "`\\pL+`"), "counterexample: letters1"},
		{"the loop takes digits too", "letters/letters.go", replaceIn(t, "!unicode.IsLetter(r)", "!unicode.IsLetter(r) && !unicode.IsDigit(r)"), "counterexample: letters1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := regexpApp(t, c.file, c.edit)
			// With -no-try, so that it is what the model says of the pattern
			// that finds the input, and not a trial.
			out, errs, code := verifyIn(t, "-no-try", path)
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "confirmed by a run") {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// refusedRegexpGo matches with a pattern made as it runs, and finds a match,
// neither of which verify models.
const refusedRegexpGo = `package lib

import "regexp"

// Has reports whether s has a match of the pattern p.
func Has(p, s string) bool {
	return regexp.MustCompile(p).MatchString(s)
}

// First is the first run of digits in s.
func First(s string) string {
	return regexp.MustCompile(` + "`[0-9]+`" + `).FindString(s)
}
`

// verify proves nothing that reads a pattern made at run time, or FindString,
// and says which (#120): the contracts are tried.
func TestStrictProvesNothingOfWhatIsNotModeledOfRegexp(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn has(p String, s String) Bool\n  requires p == \"a\" || p == \"[0-9]\"\n  ensures result == result\n{\n  lib.has(p, s)\n}\n\n"+
		"fn first(s String) String\n  ensures len(result) <= len(s)\n{\n  lib.first(s)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", refusedRegexpGo)
	out, errs, code := verifyIn(t, "-strict", path)
	if code != 0 || strings.Contains("\n"+out, "\nproved: ") || strings.Count(out, "not proved: ") != 2 {
		t.Errorf("verify -strict proved it:\n%s%s", out, errs)
	}
	for _, want := range []string{
		"the pattern given to regexp.MustCompile is read only as a constant: a pattern made as the program runs is not modeled",
		"a call of regexp.Regexp.FindString is not read: of a Regexp, only MatchString and Match are modeled",
	} {
		if !strings.Contains(out+errs, want) {
			t.Errorf("missing %q in:\n%s%s", want, out, errs)
		}
	}
}

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// passwordApp is a module example.com/app with testdata/password/password.go,
// changed by edit, as the package password, and testdata/password/password.wsk
// as main.wsk: the acceptance test of issue #117.
func passwordApp(t *testing.T, edit func(string) string) string {
	t.Helper()
	goSrc, err := os.ReadFile(filepath.Join("testdata", "password", "password.go"))
	if err != nil {
		t.Fatal(err)
	}
	wsk, err := os.ReadFile(filepath.Join("testdata", "password", "password.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "password/password.go", edit(string(goSrc)))
	writeGuardFile(t, dir, "main.wsk", string(wsk))
	return filepath.Join(dir, "main.wsk")
}

// replaceOnce is an edit that replaces old, which must be there, by with.
func replaceOnce(t *testing.T, old, with string) func(string) string {
	t.Helper()
	return func(src string) string {
		if !strings.Contains(src, old) {
			t.Fatalf("%q is not in password.go", old)
		}
		return strings.Replace(src, old, with, 1)
	}
}

const (
	passwordLoop = "\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] < 0x21 || s[i] > 0x7e {\n\t\t\treturn Password{}, ErrInvalidCharacter\n\t\t}\n\t}\n"
	passwordLen  = "\tif len(s) < 12 || len(s) > 64 {\n\t\treturn Password{}, ErrInvalidLength\n\t}\n"
)

// check proves the three theorems about the Go package as it is, with no
// contract written for the Go side, and writes nothing in the module.
func TestCheckProvesThePasswordTheoremsAgainstTheGoCode(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := passwordApp(t, func(s string) string { return s })
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	for _, want := range []string{
		"proved: password1\n  reads Go: password.NewPassword (password/password.go:12)\n",
		"proved: password2\n  reads Go: password.NewPassword (password/password.go:12)\n",
		"proved: password3\n  reads Go: password.NewPassword (password/password.go:12), password.Password.String (password/password.go:24)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	unchanged(t, filepath.Dir(path), before)
}

// Each bug planted in the Go package is a counterexample to one of the
// theorems, and running the Go function on it shows the same.
//
// The model is compared with Go on one input only: the test above compares it
// on the default number, and a counterexample is confirmed by a run either way.
// A string of 64 bytes takes z3 5.5 close to the default time, and z3 4.13
// past 30 seconds when CI runs the packages that call z3 at once, so the test
// gives it more.
func TestAPlantedBugInThePasswordPackageIsACounterexampleGoConfirms(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	t.Setenv("WHISKER_PROP_COUNT", "1")
	for _, c := range []struct {
		name string
		edit func(string) string
		want string
	}{
		{"0x7e is 0x7d", replaceOnce(t, "s[i] > 0x7e", "s[i] > 0x7d"), "counterexample: password"},
		{"> 64 is >= 64", replaceOnce(t, "len(s) > 64", "len(s) >= 64"), "counterexample: password3"},
		{"the value drops a byte", replaceOnce(t, "Password{value: s}", "Password{value: s[1:]}"), "counterexample: password3"},
		{"the checks swapped", replaceOnce(t, passwordLoop+passwordLen, passwordLen+passwordLoop), "counterexample: password1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := passwordApp(t, c.edit)
			before := snapshot(t, filepath.Dir(path))
			out, errs, code := verifyIn(t, "-timeout", "120s", path)
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "confirmed by a run") {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
			if strings.Contains(out, "may not be a real counterexample") {
				t.Errorf("every counterexample should be one:\n%s", out)
			}
			unchanged(t, filepath.Dir(path), before)
		})
	}
}

// twinGo has two sentinels with the same message.
const twinGo = `package twin

import "errors"

var (
	ErrA = errors.New("same")
	ErrB = errors.New("same")
	ErrC = errors.New("other")
)

func Pick(n int) error {
	if n > 0 {
		return ErrA
	}
	return ErrC
}
`

// A theorem that uses a sentinel whose message another sentinel shares is
// refused, naming both and the message; one that uses only a sentinel with a
// message of its own is proved.
func TestASentinelWithATwinIsRefused(t *testing.T) {
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/twin\"\n\nfn usesTwin(n Int) Bool\n  requires n > 0\n  ensures result\n{\n  twin.errA != \"\"\n}\n\nfn usesOther(n Int) Bool\n  ensures result\n{\n  twin.errC == \"other\"\n}\n")
	writeGuardFile(t, filepath.Dir(path), "twin/twin.go", twinGo)
	out, errs, code := verifyIn(t, "-strict", path)
	if code != 1 || strings.Contains(out, "proved: usesTwin") || !strings.Contains(out, "proved: usesOther") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	want := "skipped: usesTwin (twin.errA is not supported: twin.ErrA and twin.ErrB (twin/twin.go:7) have the same message \"same\""
	if !strings.Contains(out+errs, want) {
		t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", want, out, errs)
	}
}

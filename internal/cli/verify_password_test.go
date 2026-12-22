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
// It fails t, and does not stop it: it runs in t's subtests.
func replaceOnce(t *testing.T, old, with string) func(string) string {
	t.Helper()
	return func(src string) string {
		if !strings.Contains(src, old) {
			t.Errorf("%q is not in password.go", old)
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
//
// Each model z3 evaluates to compare with Go takes it about a second when the
// machine is idle, and more than the 30 seconds it is given by default when
// the packages that call z3 run at once (#190): the test gives it more, as
// -timeout gives the evaluation the solver's time when that is longer. It
// still has to be proved: an unknown fails it.
func TestCheckProvesThePasswordTheoremsAgainstTheGoCode(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := passwordApp(t, func(s string) string { return s })
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, "-timeout", "120s", path)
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
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "1")
	for _, c := range []struct {
		name string
		edit func(string) string
		want string
	}{
		{"0x7e is 0x7d", replaceOnce(t, "s[i] > 0x7e", "s[i] > 0x7d"), "counterexample: password"},
		// The clause broken is named by its requirement ID (#204).
		{"> 64 is >= 64", replaceOnce(t, "len(s) > 64", "len(s) >= 64"), "breaks: PASSWORD-3 (ensures result)"},
		{"the value drops a byte", replaceOnce(t, "Password{value: s}", "Password{value: s[1:]}"), "counterexample: password3"},
		{"the checks swapped", replaceOnce(t, passwordLoop+passwordLen, passwordLen+passwordLoop), "breaks: PASSWORD-1 (ensures result)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := passwordApp(t, c.edit)
			before := snapshot(t, filepath.Dir(path))
			// The cases run side by side, and beside the other tests: z3 is
			// given the time a busy machine needs to find the counterexample
			// of PASSWORD-3, which it finds in seconds on an idle one, and
			// which ran past 120s under that load (see #191).
			out, errs, code := verifyIn(t, "-timeout", "300s", path)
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

func Pick(n int) (int, error) {
	if n > 0 {
		return 0, ErrA
	}
	return 0, ErrC
}
`

// Two sentinels with the same message are told apart: == with a sentinel is
// errors.Is, which the proof reads as the identity of the Go error. Pick
// returns ErrA, which has ErrB's message too, so a theorem that it is ErrA is
// proved, one that it is ErrB is refuted with the input, and comparing its
// message still finds the message.
func TestTwoSentinelsWithOneMessageAreToldApart(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	head := "import go \"example.com/app/twin\"\n\n"
	theorem := func(name, cond string) string {
		return "fn " + name + "(n Int) Bool\n  requires n > 0\n  ensures result\n{\n  match twin.pick(n) {\n    Ok(u) => false\n    Err(e) => " + cond + "\n  }\n}\n\n"
	}
	path := goApp(t, head+
		theorem("isA", "e == twin.errA")+
		theorem("isB", "e == twin.errB")+
		theorem("notB", "e != twin.errB")+
		theorem("bound", "{\n      x := e\n      x == twin.errA && twin.errB != x\n    }")+
		theorem("message", "e == \"same\""))
	writeGuardFile(t, filepath.Dir(path), "twin/twin.go", twinGo)
	out, errs, code := verifyIn(t, "-strict", path)
	for _, w := range []string{"proved: isA\n", "proved: notB\n", "proved: bound\n", "proved: message\n", "counterexample: isB (n = "} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
		}
	}
	if code != 1 || strings.Contains(out, "proved: isB") || strings.Contains(out, "unknown:") || strings.Contains(out, "skipped:") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// Where the proof does not know which Go error a value holds, == with a
// sentinel is refused, not read as a comparison of messages.
func TestAnErrorOfUnknownIdentityIsNotComparedWithASentinel(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/twin\"\n\nfn isA(n Int) Bool\n  requires n > 0\n  ensures result\n{\n  r := if n > 5 { twin.pick(n) } else { twin.pick(n + 1) }\n  match r {\n    Ok(u) => false\n    Err(e) => e == twin.errA\n  }\n}\n")
	writeGuardFile(t, filepath.Dir(path), "twin/twin.go", twinGo)
	out, errs, _ := verifyIn(t, "-strict", path)
	want := "skipped: isA (e == twin.errA is not supported: which Go error e holds is known only where"
	if !strings.Contains(out+errs, want) || strings.Contains(out, "proved: isA") {
		t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", want, out, errs)
	}
}

// marshalGo has a MarshalJSON that fails with a sentinel, which json.Marshal
// wraps in a *json.MarshalerError: errors.Is finds the sentinel through it.
const marshalGo = `package js

import (
	"encoding/json"
	"errors"
)

var ErrNeg = errors.New("negative")

type T struct{ N int }

func (t T) MarshalJSON() ([]byte, error) {
	if t.N < 0 {
		return []byte("x"), ErrNeg
	}
	return []byte("1"), nil
}

func Enc(n int) (string, error) {
	b, err := json.Marshal(T{N: n})
	if err != nil {
		return "", err
	}
	return string(b), nil
}
`

// An error the standard library made may wrap a sentinel, so whether it is
// one is not proved either way; and a lambda's parameter compared with a
// sentinel is compared as a Go error, as the program does, never by its
// message.
func TestAnErrorThatMayWrapASentinelIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/js\"\nimport go \"example.com/app/twin\"\n\n"+
		"fn encNotNeg(n Int) Bool\n  requires n < 0 && n > -100\n  ensures result\n{\n  match js.enc(n) {\n    Ok(u) => false\n    Err(e) => e != js.errNeg\n  }\n}\n\n"+
		"fn lam(n Int) Bool\n  ensures result\n{\n  g := fn(x) { x == twin.errA }\n  g(\"same\")\n}\n")
	writeGuardFile(t, filepath.Dir(path), "js/js.go", marshalGo)
	writeGuardFile(t, filepath.Dir(path), "twin/twin.go", twinGo)
	// -no-try: what is checked is what the proof says; a run would report
	// what lam does on an input instead of why it is skipped.
	out, errs, _ := verifyIn(t, "-strict", "-no-try", path)
	if strings.Contains(out, "proved: encNotNeg") || strings.Contains(out, "proved: lam") {
		t.Errorf("proved what a run breaks:\nstdout:\n%s\nstderr:\n%s", out, errs)
	}
	if !strings.Contains(out, "skipped: lam (x == twin.errA is not supported") {
		t.Errorf("lam not refused:\nstdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// In a function given to map, what is left open of an error the standard
// library made would be one symbol for every element, where Go's answers may
// differ: the comparison is refused there.
func TestAnErrorComparedForEachElementIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/js\"\n\n"+
		"fn allNeg(xs List[Int]) Bool\n  ensures result\n{\n  ys := map(xs, fn(x) {\n    match js.enc(x) {\n      Ok(u) => true\n      Err(e) => e == js.errNeg\n    }\n  })\n  len(ys) >= 0\n}\n")
	writeGuardFile(t, filepath.Dir(path), "js/js.go", marshalGo)
	out, errs, _ := verifyIn(t, "-strict", path)
	if strings.Contains(out, "proved: allNeg") || !strings.Contains(out, "in a function given to map, filter or fold is not supported: whether an error the standard library made wraps a sentinel") {
		t.Errorf("not refused:\nstdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// Two sentinels named in a function given to map are known for every
// element, with nothing left open: their comparison is not refused there.
func TestTwoSentinelsComparedForEachElementAreProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/twin\"\n\n"+
		"fn none(xs List[Int]) List[Bool]\n  ensures len(result) == len(xs)\n{\n  map(xs, fn(x) { twin.errA != twin.errB })\n}\n")
	writeGuardFile(t, filepath.Dir(path), "twin/twin.go", twinGo)
	out, errs, _ := verifyIn(t, "-strict", path)
	if !strings.Contains(out, "proved: none") {
		t.Errorf("not proved:\nstdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// Which Go error a String holds is not carried through a function's result
// or parameter, nor into a binding written String: a run holds plain text
// there, at least where the function's types are known, and a sentinel is
// not it. Such a comparison is refused, not proved by identity.
func TestAnErrorIsNotKnownThroughAStringBoundary(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/twin\"\n\n"+
		"fn message() String { twin.errA }\n\n"+
		"fn viaCall() Bool\n  ensures result\n{\n  g := fn(x) { x == twin.errA }\n  g(message())\n}\n\n"+
		"fn viaBinding() Bool\n  ensures result\n{\n  m String := twin.errA\n  g := fn(x) { x == twin.errA }\n  g(m)\n}\n\n"+
		"fn same(s String) Bool { g := fn(x) { x == twin.errA }\n  g(s) }\n\n"+
		"fn viaParam() Bool\n  ensures result\n{\n  same(twin.errA)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "twin/twin.go", twinGo)
	out, errs, _ := verifyIn(t, "-strict", path)
	for _, name := range []string{"viaCall", "viaBinding", "viaParam"} {
		if strings.Contains(out, "proved: "+name) {
			t.Errorf("proved %s, which a run breaks:\nstdout:\n%s\nstderr:\n%s", name, out, errs)
		}
	}
}

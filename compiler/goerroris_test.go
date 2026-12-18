package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// twinGo has two sentinel errors with the same message, which only their
// identity tells apart, and an error wrapping one of them.
const twinGo = `package twin

import (
	"errors"
	"fmt"
)

var (
	ErrA = errors.New("bad")
	ErrB = errors.New("bad")
)

func Pick(n int) (int, error) {
	if n < 0 {
		return 0, ErrA
	}
	if n > 9 {
		return 0, ErrB
	}
	return n, nil
}

func Wrapped() error { return fmt.Errorf("wrapped: %w", ErrB) }
`

// == of a Go error with a sentinel error is errors.Is: two sentinels with the
// same message are told apart, an error that wraps one is it, and a sentinel
// goes where Go wants an error as itself.
func TestAGoErrorIsComparedWithASentinelByIdentity(t *testing.T) {
	offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk": `import go "errors"
import go "example.com/app/twin"

fn which(n Int) String {
  match twin.pick(n) {
    Ok(v) => "ok"
    Err(e) => if e == twin.errA { "a" } else if e != twin.errB { "neither" } else { "b " + e }
  }
}

effect fn wrapsB() Bool {
  match twin.wrapped() {
    Ok(u) => false
    Err(e) => e == twin.errB
  }
}

print(which(-1))
print(which(10))
print(which(3))
print(wrapsB())
print(twin.errA == twin.errB)
print(twin.errA == twin.errA)
print(errors.is(twin.errA, twin.errB))
print(twin.errA)
`,
	})
	out, err := buildAndRunFile(t, filepath.Join(dir, "main.wsk"))
	want := "a\nb bad\nok\ntrue\nfalse\ntrue\nfalse\nbad\n"
	if err != nil || out != want {
		t.Fatalf("got %q, %v\nwant %q", out, err, want)
	}
}

// A String has no Go error behind it, so comparing one with a sentinel is a
// compile error that says how to compare messages.
func TestAStringComparedWithASentinelIsACompileError(t *testing.T) {
	offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk":     "import go \"example.com/app/twin\"\n\nfn isA(s String) Bool { s == twin.errA }\nprint(isA(\"bad\"))\n",
	})
	_, err := buildAndRunFile(t, filepath.Join(dir, "main.wsk"))
	want := "twin.errA is a sentinel error, compared by identity with errors.Is"
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "m String := twin.errA") {
		t.Fatalf("got %v, want %q", err, want)
	}
}

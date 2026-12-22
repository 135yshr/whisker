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
	t.Parallel()
	env := offlineGo(t)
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
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	want := "a\nb bad\nok\ntrue\nfalse\ntrue\nfalse\nbad\n"
	if err != nil || out != want {
		t.Fatalf("got %q, %v\nwant %q", out, err, want)
	}
}

// A String has no Go error behind it, so comparing one with a sentinel is a
// compile error that says how to compare messages.
func TestAStringComparedWithASentinelIsACompileError(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk":     "import go \"example.com/app/twin\"\n\nfn isA(s String) Bool { s == twin.errA }\nprint(isA(\"bad\"))\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	want := "twin.errA is a sentinel error, compared by identity with errors.Is"
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "m String := twin.errA") {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// codeGo has a Go type that is an error, a named string type with an Is
// method, as the field of a struct, and a function that returns one as its
// error. Is panics: the module's own Is is never called.
const codeGo = `package code

import "errors"

var (
	ErrA = errors.New("bad")
	ErrB = errors.New("bad")
)

type Code string

func (c Code) Error() string        { return "code " + string(c) }
func (c Code) Is(target error) bool { panic("Is ran") }

type Box struct{ C Code }

func Get() Box { return Box{C: Code("x")} }

func Fail() (int, error) { return 0, Code("x") }
`

// A value of a Go type that is an error is compared with a sentinel as a Go
// error too: by identity, following only the wrapping the standard library
// does, so a method of the module's, which may do anything, is not run.
func TestAGoValueThatIsAnErrorIsComparedWithASentinelByIdentity(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"code/code.go": codeGo,
		"main.wsk": `import go "example.com/app/code"

b := code.get()
print(b.c == code.errA)
print(b.c == code.errB)
print(b.c != code.errA)
print(b.c)
`,
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	want := "false\nfalse\ntrue\nx\n"
	if err != nil || out != want {
		t.Fatalf("got %q, %v\nwant %q", out, err, want)
	}
}

// Text made from a Go error's message is a String: it has no Go error behind
// it, so it does not go where Go wants an error.
func TestTextMadeFromAGoErrorIsAString(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk":     "import go \"errors\"\nimport go \"example.com/app/twin\"\n\nfn f(n Int) Bool {\n  match twin.pick(n) {\n    Ok(v) => false\n    Err(e) => errors.is(\"ctx: \" + e, twin.errA)\n  }\n}\nprint(f(-1))\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.Contains(err.Error(), "a String has no Go error behind it") {
		t.Fatalf("got %v, want a compile error about a String where Go wants an error", err)
	}
}

// A Go function that returns an error and panics gives an Err that holds a
// Go error, as one that returns its error does: Go takes it as an error.
func TestThePanicOfAGoCallIsAGoError(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"boom/boom.go": "package boom\n\nimport \"errors\"\n\nvar ErrA = errors.New(\"a\")\n\nfunc Boom() error { panic(\"no\") }\n",
		"main.wsk":     "import go \"errors\"\nimport go \"example.com/app/boom\"\n\neffect fn f() Bool {\n  match boom.boom() {\n    Ok(u) => true\n    Err(e) => errors.is(e, boom.errA) || e == boom.errA\n  }\n}\nprint(f())\n",
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "false\n" {
		t.Fatalf("got %q, %v; want \"false\\n\"", out, err)
	}
}

// A Go error goes where a function wants a String as its text, in a function
// whose types are known too; and a binding annotated String holds text, with
// no Go error behind it, so it is no sentinel even where its type is not known.
func TestAGoErrorBecomesTextWhereAStringIsWanted(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk": `import go "example.com/app/twin"

fn size(s String) Int { len(s) }

fn sized(n Int) Int {
  e := twin.errA
  size(e) + n
}

fn plain() Bool {
  m String := twin.errA
  g := fn(x) { x == twin.errA }
  g(m)
}

print(sized(1))
print(plain())
`,
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "4\nfalse\n" {
		t.Fatalf("got %q, %v; want \"4\\nfalse\\n\"", out, err)
	}
}

// A Go error of a named string type joined to text is text: its message
// once, which Go takes as text, not as a value of the error's type.
func TestAGoErrorOfANamedStringTypeJoinsAsItsMessage(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"code/code.go": codeGo,
		"main.wsk":     "import go \"fmt\"\nimport go \"example.com/app/code\"\n\neffect fn f() String {\n  match code.fail() {\n    Ok(n) => \"ok\"\n    Err(e) => fmt.sprint(\"ctx: \" + e)\n  }\n}\nprint(f())\n",
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "ctx: code x\n" {
		t.Fatalf("got %q, %v; want \"ctx: code x\\n\"", out, err)
	}
}

// A binding annotated String whose value's type is not known holds text too,
// with no Go error behind it.
func TestAStringBindingOfAnUnknownValueHoldsText(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk": `import go "example.com/app/twin"

fn plain() Bool {
  id := fn(x) { x }
  m String := id(twin.errA)
  g := fn(x) { x == twin.errA }
  g(m)
}

print(plain())
`,
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "false\n" {
		t.Fatalf("got %q, %v; want \"false\\n\"", out, err)
	}
}

// A Go error passed on in a tail call to a function that wants a String goes
// as its text, as in any other call.
func TestAGoErrorInATailCallBecomesText(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"twin/twin.go": twinGo,
		"main.wsk": `import go "example.com/app/twin"

fn count(s String, n Int) Int {
  e := twin.errA
  if n == 0 { len(s) } else { count(e, n - 1) }
}

print(count("", 2))
`,
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err != nil || out != "3\n" {
		t.Fatalf("got %q, %v; want \"3\\n\"", out, err)
	}
}

package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// modelApp writes a module with the files of Go and the program main.wsk.
func modelApp(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/app\n\ngo 1.27\n"
	writeModTree(t, dir, files)
	return filepath.Join(dir, "main.wsk")
}

// A fuzz target that calls a modeled Go function builds with the adapter.
func TestModelInAFuzzTarget(t *testing.T) {
	t.Parallel()
	path := modelApp(t, map[string]string{
		"gauge/g.go": "package gauge\n\ntype Gauge interface{ Get() int }\n\nfunc Read(g Gauge) int { return g.Get() }\n",
		"main.wsk": `import go "example.com/app/gauge"

fn get(t Int) (Int, Int) { (t, t) }

model gauge.Gauge for Int
  get = get

fn fuzzRead(n Int) {
  seed(1)
  (_, r) := gauge.read(n)
  assertEq(r, n)
}
`,
	})
	out, err := fuzzOutput(compilerIn(offlineGo(t)), path, "1x")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// Two interfaces that are spelled alike once the dot is replaced get an
// adapter each.
func TestModelsSpelledAlikeKeepTheirOwnFunctions(t *testing.T) {
	t.Parallel()
	path := modelApp(t, map[string]string{
		"foo_B/c.go": "package foo_B\n\ntype C interface{ Get() int }\n\nfunc Use(c C) int { return c.Get() }\n",
		"foo/b.go":   "package foo\n\ntype B_C interface{ Get() int }\n\nfunc Use(c B_C) int { return c.Get() }\n",
		"main.wsk": `import go "example.com/app/foo_B"
import go "example.com/app/foo"

fn one(t Int) (Int, Int) { (t, 1) }
fn two(t Int) (Int, Int) { (t, 2) }

model foo_B.C for Int
  get = one

model foo.B_C for Int
  get = two

(_, a) := foo_B.use(0)
(_, b) := foo.use(0)
print(a)
print(b)
`,
	})
	out, err := buildAndRunFile(t, offlineGo(t), path)
	if err != nil || out != "1\n2\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

// A model function may be named like a parameter of the generated method.
func TestModelFunctionNamedLikeAParameter(t *testing.T) {
	t.Parallel()
	path := modelApp(t, map[string]string{
		"bank/bank.go": bankGo,
		"main.wsk": `import go "example.com/app/bank"

fn get(t Int) (Int, Int) { (t, t) }
fn p0(t Int, n Int) (Int, Result[Unit, error]) { (t + n, Ok(())) }

model bank.Counter for Int
  get = get
  add = p0

(t, _) := bank.bump(1, 2)
print(t)
`,
	})
	out, err := buildAndRunFile(t, offlineGo(t), path)
	if err != nil || out != "3\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

// Go that recovers the panic of an unlisted method, or of a model function
// that cannot go on, does not keep the program running.
func TestModelDefectSurvivesARecoveringGo(t *testing.T) {
	t.Parallel()
	const safeGo = `package safe

import "fmt"

type Store interface {
	Get() int
	Purge()
}

func Wipe(s Store) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("recovered: %v", r)
		}
	}()
	s.Purge()
	return nil
}

func Read(s Store) int {
	defer func() { _ = recover() }()
	return s.Get()
}
`
	for name, tc := range map[string]struct{ call, want string }{
		"unlisted method": {"wipe", "Go called Purge of safe.Store, which its model does not list"},
		"failing model":   {"read", "Division by zero"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := modelApp(t, map[string]string{
				"safe/safe.go": safeGo,
				"main.wsk": `import go "example.com/app/safe"

fn get(t Int) (Int, Int) { (t, 1 / t) }

model safe.Store for Int
  get = get

(_, r) := safe.` + tc.call + `(0)
print("went on")
`,
			})
			out, err := buildAndRunFile(t, offlineGo(t), path)
			if err == nil || !strings.Contains(out, tc.want) || strings.Contains(out, "went on") {
				t.Fatalf("got %v\n%s", err, out)
			}
		})
	}
}

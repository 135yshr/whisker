package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// tokenGo is a package of the user's module with sentinel errors, a struct, a
// method with a value receiver and one with a pointer receiver that only reads.
const tokenGo = `package token

import "errors"

type Token struct{ word string }

var (
	ErrEmpty   = errors.New("token is empty")
	ErrTooLong = errors.New("token is too long")
)

func NewToken(s string) (Token, error) {
	if len(s) == 0 {
		return Token{}, ErrEmpty
	}
	if len(s) > 8 {
		return Token{}, ErrTooLong
	}
	return Token{word: s}, nil
}

func (t Token) Word() string { return t.word }

func Short() *Token { return &Token{word: "hi"} }

func (t *Token) Len() int { return len(t.word) }
`

// A sentinel error of the user's module is read as its message, a String, at
// run time as in verify, and a pure fn compares the error of a Result with it;
// methods read completely are pure.
func TestASentinelOfTheUsersModuleIsReadAsItsMessage(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"token/token.go": tokenGo,
		"main.wsk": `import go "example.com/app/token"

fn describe(s String) String {
  match token.newToken(s) {
    Ok(t) => "token " + t.word()
    Err(e) => if e == token.errEmpty { "empty" } else { "error: " + e }
  }
}

fn shortLen() Int { token.short().len() }

print(token.errTooLong)
print(describe("cat"))
print(describe(""))
print(describe("caterpillar"))
print(shortLen())
`,
	})
	out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	want := "token is too long\ntoken cat\nempty\nerror: token is too long\n2\n"
	if err != nil || out != want {
		t.Fatalf("got %q, %v\nwant %q", out, err, want)
	}
}

// A package variable that is assigned in the module is no sentinel: it keeps
// the type it had, and is not a String.
func TestAnAssignedErrorVariableIsNoSentinel(t *testing.T) {
	t.Parallel()
	env := offlineGo(t)
	dir := t.TempDir()
	writeModTree(t, dir, map[string]string{
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"token/token.go": "package token\n\nimport \"errors\"\n\nvar ErrEmpty = errors.New(\"token is empty\")\n\nfunc Reset() { ErrEmpty = errors.New(\"other\") }\n",
		"main.wsk":       "import go \"example.com/app/token\"\n\nfn empty() String { token.errEmpty }\nprint(empty())\n",
	})
	_, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
	if err == nil {
		t.Fatal("an assigned error variable should not be a String")
	}
}

// go list's module/... leaves out the packages under testdata, but one is
// built into the program when a package of the module, or the program
// itself, imports it: an assignment there is found too.
func TestAnErrorAssignedUnderTestdataIsNoSentinel(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	const tok = "package token\n\nimport \"errors\"\n\nvar ErrEmpty = errors.New(\"token is empty\")\n\nfunc Empty(n int) error { return ErrEmpty }\n"
	const mut = "package mut\n\nimport (\n\t\"errors\"\n\n\t\"example.com/app/token\"\n)\n\nfunc init() { token.ErrEmpty = errors.New(\"changed\") }\n\nfunc One() int { return 1 }\n"
	for name, files := range map[string]map[string]string{
		"imported by a package": {
			"use/use.go": "package use\n\nimport \"example.com/app/testdata/mut\"\n\nfunc Two() int { return mut.One() + 1 }\n",
			"main.wsk":   "import go \"example.com/app/token\"\nimport go \"example.com/app/use\"\n\nfn empty() String { token.errEmpty }\nprint(use.two())\nprint(empty())\n",
		},
		"imported by the program": {
			"main.wsk": "import go \"example.com/app/token\"\nimport go \"example.com/app/testdata/mut\"\n\nfn empty() String { token.errEmpty }\nprint(mut.one())\nprint(empty())\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			files["go.mod"] = "module example.com/app\n\ngo 1.27\n"
			files["token/token.go"] = tok
			files["testdata/mut/mut.go"] = mut
			writeModTree(t, dir, files)
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if err == nil {
				t.Fatalf("an error assigned under testdata should not be a String; the program printed %q", out)
			}
		})
	}
}

// A sentinel, and the Err of a Go call, are the Go errors they hold: they go
// where Go wants an error as themselves. A String is no Go error: passing one
// there is a compile error that says so, rather than a defect when the
// program runs.
func TestASentinelGoesWhereGoWantsAnError(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	for name, c := range map[string]struct{ src, want string }{
		"a sentinel":  {"import go \"errors\"\nimport go \"example.com/app/token\"\n\nprint(errors.is(token.errEmpty, token.errEmpty))\nprint(errors.is(token.errEmpty, token.errTooLong))\n", "true\nfalse\n"},
		"an Err":      {"import go \"errors\"\nimport go \"example.com/app/token\"\n\nprint(match token.newToken(\"\") {\n  Ok(t) => false\n  Err(e) => errors.is(e, token.errEmpty)\n})\n", "true\n"},
		"a String":    {"import go \"errors\"\n\nprint(errors.is(\"a\", \"a\"))\n", "errors.is argument 1: Go wants an error, and a String is not one"},
		"its message": {"import go \"errors\"\nimport go \"example.com/app/token\"\n\nm String := token.errEmpty\nprint(errors.is(m, m))\n", "errors.is argument 1: Go wants an error, and a String is not one"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":         "module example.com/app\n\ngo 1.27\n",
				"token/token.go": tokenGo,
				"main.wsk":       c.src,
			})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if strings.HasSuffix(c.want, "\n") {
				if err != nil || out != c.want {
					t.Fatalf("got %v\n%q, want %q", err, out, c.want)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// A Go method held as a value takes what a call of it takes: a String where
// Go wants an error is a compile error there too. (), an error held from Go
// and a sentinel are passed.
func TestAGoMethodValueTakesWhatACallTakes(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	const sinkGo = "package sink\n\nimport \"errors\"\n\ntype Sink struct{ n int }\n\nvar ErrHeld = errors.New(\"held\")\n\nfunc Reset() { ErrHeld = nil }\n\ntype PtrError string\n\nfunc (e *PtrError) Error() string { return string(*e) }\n\nvar HeldPtr PtrError = \"ptr\"\n\nfunc NewSink() Sink { return Sink{} }\n\nfunc (s Sink) Has(err error) bool { return err != nil }\n"
	const imports = "import go \"example.com/app/sink\"\nimport go \"example.com/app/token\"\n\ns := sink.newSink()\nf := s.has\n"
	for name, c := range map[string]struct{ src, want string }{
		"a sentinel":           {imports + "print(f(token.errEmpty))\n", "true\n"},
		"a String":             {imports + "print(f(\"a\"))\n", "Go wants an error, and a String is not one"},
		"nil and a held error": {imports + "print(f(()))\nprint(f(sink.errHeld))\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":         "module example.com/app\n\ngo 1.27\n",
				"token/token.go": tokenGo,
				"sink/sink.go":   sinkGo,
				"main.wsk":       c.src,
			})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if c.want == "" || strings.HasSuffix(c.want, "\n") {
				want := c.want
				if want == "" {
					want = "false\ntrue\n"
				}
				if err != nil || out != want {
					t.Fatalf("got %v\n%s", err, out)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v (%q), want %q", err, out, c.want)
			}
		})
	}
}

// A Go method held as a value and given to a generic function takes what it
// takes when called: an error held from Go, a value of a Go type that is an
// error, and (); a String is still a compile error.
func TestAGoMethodValueGivenToAGenericFunctionTakesAnError(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	const sinkGo = "package sink\n\nimport \"errors\"\n\ntype Sink struct{ n int }\n\ntype Held struct{ n int }\n\nfunc (Held) Error() string { return \"held\" }\n\nvar HeldValue = Held{}\n\nvar ErrHeld = errors.New(\"held\")\n\nfunc Reset() { ErrHeld = nil }\n\ntype PtrError string\n\nfunc (e *PtrError) Error() string { return string(*e) }\n\nvar HeldPtr PtrError = \"ptr\"\n\nfunc NewSink() Sink { return Sink{} }\n\nfunc (s Sink) Has(err error) bool { return err != nil }\n"
	const head = "import go \"example.com/app/sink\"\n\ns := sink.newSink()\n\nfn invoke[A](x A, f fn(A) Bool) Bool { f(x) }\n\n"
	for name, c := range map[string]struct{ src, want string }{
		"a held value": {head + "print(invoke(sink.heldValue, s.has))\n", "true\n"},
		"a held error": {head + "print(invoke(sink.errHeld, s.has))\n", "true\n"},
		"nil":          {head + "print(invoke((), s.has))\n", "false\n"},
		"a String":     {head + "print(invoke(\"a\", s.has))\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":       "module example.com/app\n\ngo 1.27\n",
				"sink/sink.go": sinkGo,
				"main.wsk":     c.src,
			})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if c.want == "" {
				if err == nil || !strings.Contains(err.Error(), "expected fn(String) Bool but got fn(go.error) Bool") {
					t.Fatalf("got %v (%q), want a compile error", err, out)
				}
				return
			}
			if err != nil || out != c.want {
				t.Fatalf("got %v\n%q", err, out)
			}
		})
	}
}

// A named Go string type that is an error is held as a String, but it is a Go
// error: it goes where Go wants one, called directly, through a method value
// and through a generic function. A plain String and a sentinel still do not,
// and neither does a named string type that is no error.
func TestANamedGoStringTypeThatIsAnErrorGoesWhereGoWantsAnError(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	env := offlineGo(t)
	const sinkGo = "package sink\n\nimport \"errors\"\n\ntype Sink struct{ n int }\n\ntype TextError string\n\nfunc (e TextError) Error() string { return string(e) }\n\nvar HeldValue TextError = \"held\"\n\ntype Label string\n\nvar Plain Label = \"plain\"\n\nvar ErrHeld = errors.New(\"held\")\n\ntype PtrError string\n\nfunc (e *PtrError) Error() string { return string(*e) }\n\nvar HeldPtr PtrError = \"ptr\"\n\nfunc NewSink() Sink { return Sink{} }\n\nfunc (s Sink) Has(err error) bool { return err != nil }\n"
	const head = "import go \"example.com/app/sink\"\nimport go \"example.com/app/token\"\n\ns := sink.newSink()\nf := s.has\n\nfn invoke[A](x A, g fn(A) Bool) Bool { g(x) }\n\n"
	for name, c := range map[string]struct{ src, want string }{
		"called directly":                   {head + "print(s.has(sink.heldValue))\n", "true\n"},
		"through a method value":            {head + "print(f(sink.heldValue))\n", "true\n"},
		"through a generic":                 {head + "print(invoke(sink.heldValue, s.has))\n", "true\n"},
		"a String":                          {head + "print(s.has(\"a\"))\n", "Go wants an error, and a String is not one"},
		"a sentinel":                        {head + "print(s.has(token.errEmpty))\n", "true\n"},
		"a sentinel, held":                  {head + "print(f(token.errEmpty))\n", "true\n"},
		"a String, generic":                 {head + "print(invoke(\"a\", s.has))\n", "expected fn(String) Bool but got fn(go.error) Bool"},
		"a named string, no error":          {head + "print(s.has(sink.plain))\n", "Go wants an error, and a String is not one"},
		"an error by its pointer":           {head + "print(s.has(sink.heldPtr))\n", "Go wants an error, and a String is not one"},
		"a String annotated":                {head + "x sink.TextError := \"held\"\nprint(s.has(x))\n", "a String is not a Go error, only a value held from Go is; convert it to make one"},
		"a mixed list":                      {head + "xs List[sink.TextError] := [sink.heldValue, \"a\"]\nprint(f(xs[1]))\n", "a String is not a Go error"},
		"a mixed list, String first":        {head + "xs List[sink.TextError] := [\"a\", sink.heldValue]\nprint(f(xs[0]))\n", "a String is not a Go error"},
		"a mixed list, inferred":            {head + "xs := [sink.heldValue, \"a\"]\nprint(f(xs[1]))\n", "Go wants an error, and a String is not one"},
		"a list of held values":             {head + "xs List[sink.TextError] := [sink.heldValue, sink.heldValue]\nprint(f(xs[1]))\n", "true\n"},
		"widened":                           {head + "narrow fn(sink.TextError) Bool := s.has\nwide fn(String) Bool := narrow\nprint(wide(\"a\"))\n", "a String is not a Go error"},
		"a list of tuples":                  {head + "xs := [(sink.heldValue, \"a\"), (\"b\", sink.heldValue)]\n(_, x) := xs[0]\nprint(f(x))\n", "Go wants an error, and a String is not one"},
		"a list of tuples, String first":    {head + "xs := [(\"b\", sink.heldValue), (sink.heldValue, \"a\")]\n(_, x) := xs[1]\nprint(f(x))\n", "Go wants an error, and a String is not one"},
		"a list of tuples, held":            {head + "xs := [(sink.heldValue, 1), (sink.heldValue, 2)]\n(x, _) := xs[0]\nprint(f(x))\n", "true\n"},
		"an Option":                         {head + "x Option[sink.TextError] := Some(\"a\")\nprint(match x {\n  Some(e) => f(e),\n  None => false\n})\n", "declared as Option[sink.TextError] but assigned"},
		"an Option, held":                   {head + "x Option[sink.TextError] := Some(sink.heldValue)\nprint(match x {\n  Some(e) => f(e),\n  None => false\n})\n", "true\n"},
		"a String where a String is wanted": {head + "fn g(m String) Int { len(m) }\nprint(g(sink.heldValue))\n", "4\n"},
		"converted":                         {head + "print(s.has(sink.TextError(\"held\")))\n", "true\n"},
		"held, annotated":                   {head + "x sink.TextError := sink.heldValue\nprint(s.has(x))\n", "true\n"},
		"a String returned":                 {head + "fn e(m String) sink.TextError { m }\nprint(s.has(e(\"a\")))\n", "a String is not a Go error, only a value held from Go is; convert it to make one"},
		"a list of Strings":                 {head + "xs List[sink.TextError] := [\"a\"]\nprint(xs)\n", "a String is not a Go error, only a value held from Go is; convert it to make one"},
		"a String annotated, held":          {head + "x sink.TextError := \"held\"\nprint(f(x))\n", "a String is not a Go error, only a value held from Go is; convert it to make one"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeModTree(t, dir, map[string]string{
				"go.mod":         "module example.com/app\n\ngo 1.27\n",
				"token/token.go": tokenGo,
				"sink/sink.go":   sinkGo,
				"main.wsk":       c.src,
			})
			out, err := buildAndRunFile(t, env, filepath.Join(dir, "main.wsk"))
			if strings.HasSuffix(c.want, "\n") {
				if err != nil || out != c.want {
					t.Fatalf("got %v\n%q", err, out)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v (%q), want %q", err, out, c.want)
			}
		})
	}
}

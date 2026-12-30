package link_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/link"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/whisker"
)

type files map[string]string

// write makes the files, and answers the directory they are in.
func write(t *testing.T, fs files) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range fs {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func parse(path, name string) (*ast.Program, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	prog, errs := whisker.Parse(string(src), name)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return prog, nil
}

// checked links the roots in dir and checks the program. It answers the errors
// found.
func checked(t *testing.T, dir string, roots ...string) (prog *ast.Program, info *checker.TypeInfo, errs []string) {
	t.Helper()
	var rs []link.Root
	for _, r := range roots {
		at := filepath.Join(dir, filepath.FromSlash(r))
		root, err := parse(at, filepath.Base(at))
		if err != nil {
			t.Fatal(err)
		}
		rs = append(rs, link.Root{Path: at, Name: filepath.Base(at), Prog: root})
	}
	prog, lerrs, err := link.Program(rs, parse)
	if err != nil {
		return nil, nil, []string{err.Error()}
	}
	for _, e := range lerrs {
		errs = append(errs, e.Error())
	}
	if len(errs) > 0 {
		return nil, nil, errs
	}
	info, terrs := checker.New().Check(prog)
	for _, e := range terrs {
		errs = append(errs, e.Error())
	}
	return prog, info, errs
}

// run runs the program of the roots in dir on the interpreter. It answers what
// it prints, or the errors found.
func run(t *testing.T, dir string, roots ...string) (out string, errs []string) {
	t.Helper()
	prog, info, errs := checked(t, dir, roots...)
	if len(errs) > 0 {
		return "", errs
	}
	var buf bytes.Buffer
	in := interpreter.New(&buf)
	in.SetTypeInfo(info)
	if err := in.RunSafe(prog); err != nil {
		return buf.String(), []string{err.Error()}
	}
	return buf.String(), nil
}

func TestAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		files files
		want  string
	}{
		"a name declared in two files": {files{
			"main.wsk": "import \"a\"\nimport \"b\"\nfn f() Int { 0 }\nprint(f(), a.f(), b.f(), b.fromA())\n",
			"a.wsk":    "fn f() Int { 1 }\n",
			"b.wsk":    "import \"a\"\nfn f() Int { 2 }\nfn fromA() Int { a.f() * 10 + f() }\n",
		}, "0 1 2 12\n"},
		"a file imported from two is one": {files{
			"main.wsk": "import \"a\"\nimport \"b\"\nprint(a.mk() == b.mk())\n",
			"a.wsk":    "import \"c\"\nfn mk() c.T { c.T(1) }\n",
			"b.wsk":    "import other \"c\"\nfn mk() other.T { other.T(1) }\n",
			"c.wsk":    "type T struct { n Int }\n",
		}, "true\n"},
		"a file above": {files{
			"main.wsk":  "import \"sub/a\"\nprint(a.x)\n",
			"sub/a.wsk": "import \"../b\"\nx := b.x + 1\n",
			"b.wsk":     "x := 1\n",
		}, "2\n"},
		"files of one name in two folders": {files{
			"main.wsk":   "import one \"a/util\"\nimport two \"b/util\"\nprint(one.x, two.x, one.T(1), two.T(2))\n",
			"a/util.wsk": "type T struct { a Int }\nx := 1\n",
			"b/util.wsk": "type T struct { b Int }\nx := 2\n",
		}, "1 2 T{a: 1} T{b: 2}\n"},
		"a file name of any characters": {files{
			"main.wsk":             "import rules \"2-Order rules.v1\"\nimport 税 \"税\"\nprint(rules.x, 税.率)\n",
			"2-Order rules.v1.wsk": "x := 1\n",
			"税.wsk":                "率 := 10\n",
		}, "1 10\n"},
		// The file run may take the place of a builtin for itself alone.
		"a builtin of the file run": {files{
			"main.wsk": "import \"a\"\nfn len(x List) Int { 100 }\nprint(len([1]), a.size([1]))\n",
			"a.wsk":    "fn size(x List) Int { len(x) }\n",
		}, "100 1\n"},
		"a builtin of a file imported": {files{
			"main.wsk": "import \"a\"\nprint(len([1]), a.len([1]), a.size([1]))\n",
			"a.wsk":    "fn len(x List) Int { 100 }\nfn size(x List) Int { len(x) }\n",
		}, "1 100 100\n"},
		// Nor do the predeclared types change with one another file declares.
		"a predeclared type declared again": {files{
			"main.wsk": "import \"a\"\nprint(Some(1), a.Some(\"x\", 2), a.first([5]), match a.Some(\"y\", 3) { a.Some(s, n) => n, _ => 0 })\n",
			"a.wsk":    "import \"b\"\ntype Option struct {\n  Some(s String, n Int)\n  None\n}\nfn first(xs List[Int]) Int { b.first(xs) }\n",
			"b.wsk":    "fn first(xs List[Int]) Int {\n  match find(xs, fn(x) { true }) {\n    Some(x) => x\n    None => 0\n  }\n}\n",
		}, "Some(1) Some(x, 2) 5 3\n"},
		"what is bound inside a function": {files{
			"main.wsk": "import \"a\"\nfn f(y Int) Int {\n  x := y + a.x\n  x\n}\nprint(f(1), a.f(1), a.g(3), a.h)\n",
			"a.wsk":    "x := 10\nfn f(x Int) Int { x }\nfn g(n Int) Int {\n  y := x + n\n  x := y * 2\n  x\n}\nh := map([1], fn(x) { x + 5 })\n",
		}, "11 1 26 [6]\n"},
		"a value named as the import": {files{
			"main.wsk": "import \"a\"\ntype P struct { x Int }\nfn f(a P) Int { a.x }\nprint(f(P(5)), a.x)\n",
			"a.wsk":    "x := 1\n",
		}, "5 1\n"},
		"imports are not passed on": {files{
			"main.wsk": "import \"a\"\nprint(a.x)\n",
			"a.wsk":    "import \"b\"\nx := b.x\n",
			"b.wsk":    "x := 3\n",
		}, "3\n"},
		"the last match of a function": {files{
			"main.wsk": "import \"a\"\nfn f(c Int) a.L {\n  match c {\n    1 => a.Low\n    2 => { a.High }\n    3 => match a.x { 7 => a.High, _ => a.Low }\n    _ => if c > 9 { a.High } else { a.Low }\n  }\n}\nprint(f(1), f(2), f(3), f(4), f(10))\n",
			"a.wsk":    "type L struct {\n  Low\n  High\n}\nx := 7\n",
		}, "Low High High Low High\n"},
		"a file named as a test function": {files{
			"main.wsk":      "import d \"prop-data\"\nimport \"test\"\nimport other \"a/test\"\nfn f(n Int) Int { d.load(n) + test.x(1) + other.x(1) }\nprint(f(1))\n",
			"prop-data.wsk": "fn load(n Int) Int { n + 1 }\n",
			"test.wsk":      "fn x(n Int) Int { n + 10 }\n",
			"a/test.wsk":    "fn x(n Int) Int { n + 100 }\n",
		}, "114\n"},
		"a requirement ID of two files": {files{
			"main.wsk": "import \"a\"\nfn f(n Int) Int\n  requires \"R-1\": n > 0\n{ a.f(n) }\nprint(f(1))\n",
			"a.wsk":    "fn f(n Int) Int\n  requires \"R-1\": n > 0\n{ n }\n",
		}, "1\n"},
		"bindings are bound in the order of the imports": {files{
			"main.wsk": "import \"b\"\nx := b.y + 1\nprint(x)\n",
			"b.wsk":    "import \"a\"\ny := a.f(2)\n",
			"a.wsk":    "k := 5\nfn f(n Int) Int { n * k }\n",
		}, "11\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, errs := run(t, write(t, tc.files), "main.wsk")
			if len(errs) > 0 {
				t.Fatalf("errors:\n%s", strings.Join(errs, "\n"))
			}
			if out != tc.want {
				t.Errorf("printed %q, want %q", out, tc.want)
			}
		})
	}
}

func TestErrorsOfAProgramOfSeveralFiles(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		files files
		want  []string // each the whole of an error, or what it starts with before …
	}{
		"no such file": {files{"main.wsk": "import \"money\"\nprint(money.x)\n"},
			[]string{`main.wsk:1:1: error: cannot find money.wsk, looked for from main.wsk; a Go package is imported by its path, as import go "net/url"`}},
		"a Go package by a bare name": {files{"main.wsk": "import \"json\"\n"},
			[]string{`main.wsk:1:1: error: "json" is not a Whisker package; use …`}},
		"itself": {files{"main.wsk": "import \"main\"\n"},
			[]string{"main.wsk:1:1: error: files cannot import each other in a circle: main.wsk -> main.wsk"}},
		"a name of the importing file": {files{
			"main.wsk": "import \"a\"\nfn secret() Int { 42 }\nprint(a.f())\n",
			"a.wsk":    "fn f() Int { secret() }\n",
		}, []string{"a.wsk:1:14: error: undefined variable secret"}},
		"a type of the importing file": {files{
			"main.wsk": "import \"a\"\ntype Secret struct { n Int }\nprint(a.f(1))\n",
			"a.wsk":    "fn f(n Int) Int { Secret(n).n }\n",
		}, []string{"a.wsk:1:19: error: undefined variable Secret"}},
		"a Go package another file imports": {files{
			"main.wsk": "import \"a\"\nprint(strings.toUpper(a.x))\n",
			"a.wsk":    "import go \"strings\"\nx := \"a\"\neffect fn f() String { strings.toUpper(x) }\n",
		}, []string{"main.wsk:2:7: error: undefined variable strings"}},
		"a Go package with a builtin's name": {files{
			"main.wsk": "import \"a\"\nimport go sort \"strings\"\nprint(a.f(), sort.toUpper(\"a\"))\n",
			"a.wsk":    "effect fn f() String { sort.toUpper(\"a\") }\n",
		}, []string{"a.wsk:1:24: error: undefined variable sort"}},
		"what is quoted is left": {files{
			"main.wsk": "import \"a\"\nprint(a.x)\n",
			"a.wsk":    "x := 1\nfn f(n Int) Int\n  requires \"whisker:a·b\": n > 0\n{ n }\n",
		}, []string{"a.wsk:3:29: error: requirement ID \"whisker:a·b\" …"}},
		"a circle": {files{
			"main.wsk":  "import \"a\"\n",
			"a.wsk":     "import \"sub/b\"\n",
			"sub/b.wsk": "import \"../a\"\n",
		}, []string{"sub/b.wsk:1:1: error: files cannot import each other in a circle: a.wsk -> sub/b.wsk -> a.wsk"}},
		"twice": {files{"main.wsk": "import \"a\"\nimport b \"a\"\n", "a.wsk": "x := 1\n"},
			[]string{"main.wsk:2:1: error: a.wsk is already imported, as a"}},
		"one name for two": {files{"main.wsk": "import \"a\"\nimport a \"b\"\n", "a.wsk": "x := 1\n", "b.wsk": "x := 1\n"},
			[]string{`main.wsk:2:1: error: import name 'a' already used for "a.wsk"`}},
		"one name for a file and a Go package": {files{"main.wsk": "import \"strings\"\nimport go \"strings\"\n", "strings.wsk": "x := 1\n"},
			[]string{`main.wsk:2:1: error: import name 'strings' already used for "strings.wsk"`}},
		"a name declared too": {files{"main.wsk": "import \"a\"\na := 1\n", "a.wsk": "x := 1\n"},
			[]string{`main.wsk:1:1: error: 'a' is declared in this file too; give the import another name (e.g., import a2 "a")`}},
		"the extension": {files{"main.wsk": "import \"a.wsk\"\n", "a.wsk": "x := 1\n"},
			[]string{`main.wsk:1:1: error: a file is imported without its extension: import "a"`}},
		"a path in two ways": {files{"main.wsk": "import \"./a\"\n", "a.wsk": "x := 1\n"},
			[]string{`main.wsk:1:1: error: write the path in one way: import "a"`}},
		"a path from the root": {files{"main.wsk": "import \"/a\"\n"},
			[]string{`main.wsk:1:1: error: a file is imported by its path from this one, not from the root of the disk: "/a"`}},
		"nothing": {files{"main.wsk": "import \"\"\n"},
			[]string{`main.wsk:1:1: error: an import names a file…`}},
		"no name to write": {files{"main.wsk": "import \"order-rules\"\n", "order-rules.wsk": "x := 1\n"},
			[]string{`main.wsk:1:1: error: a program cannot write "order-rules" as a name, so give the file one: import name "order-rules"`}},
		"a test file": {files{"main.wsk": "import \"a_test\"\n", "a_test.wsk": "x := 1\n"},
			[]string{"main.wsk:1:1: error: a_test.wsk is a test file, which is run by whisker test and not imported"}},
		"a directory": {files{"main.wsk": "import \"a\"\n", "a.wsk/x": ""},
			[]string{"main.wsk:1:1: error: cannot find a.wsk…"}},
		"another Go module": {files{
			"main.wsk": "import \"sub/a\"\n", "go.mod": "module m\n",
			"sub/a.wsk": "x := 1\n", "sub/go.mod": "module m/sub\n",
		}, []string{"main.wsk:1:1: error: sub/a.wsk is in another Go module than main.wsk…"}},
		"what is not declared": {files{
			"main.wsk": "import \"a\"\nfn f(x a.T) Int { a.y }\nprint(match f { a.C(x) => x, _ => a.b })\n",
			"a.wsk":    "import \"b\"\nx := 1\n", "b.wsk": "x := 1\n",
		}, []string{
			"main.wsk:2:8: error: a.wsk declares no T",
			"main.wsk:3:17: error: a.wsk declares no C",
			"main.wsk:2:19: error: a.wsk declares no y",
			"main.wsk:3:35: error: a.wsk declares no b",
		}},
		"a syntax error": {files{"main.wsk": "import \"a\"\n", "a.wsk": "fn ( {\n"},
			[]string{"a.wsk:1:6: error: …"}},
		"a top level that prints": {files{"main.wsk": "import \"a\"\n", "a.wsk": "x := 1\nprint(x)\n"},
			[]string{"a.wsk:2:1: error: a.wsk is imported, so its top level only declares: put this in a function, or in the file that is run"}},
		"a binding that prints": {files{"main.wsk": "import \"a\"\n", "a.wsk": "x := print(1)\n"},
			[]string{"a.wsk:1:…: error: a.wsk is imported, so its top level cannot …"}},
		"a binding that calls what prints": {files{"main.wsk": "import \"a\"\n", "a.wsk": "effect fn f() Int {\n  print(1)\n  2\n}\nx := f()\n"},
			[]string{"a.wsk:5:…: error: a.wsk is imported, so its top level cannot …"}},
		// An error says each name as the file it is in writes it.
		"the names of an error": {files{
			"main.wsk":  "import m \"money\"\nfn f(x m.Price) Int { m.add(x, 1) }\n",
			"money.wsk": "type Price struct { n Int }\nfn add(a Price, b Price) Int { a.n }\nfn g(p Price) String { p }\n",
		}, []string{
			"money.wsk:3:24: error: Return type mismatch: expected String but got Price",
			"main.wsk:2:28: error: Argument 2: expected m.Price but got Int",
		}},
		"a builtin's name in an error": {files{
			"main.wsk": "import \"a\"\nfn len(x Int) Int { x }\nx := len(1, 2, 3)\n", "a.wsk": "x := 1\n",
		}, []string{"main.wsk:3:…: error: Function len expects at most 1 arguments…"}},
		"the names the imports give": {files{
			"main.wsk":  "import a \"t/lib\"\nimport b \"lib\"\nx a.Money := b.mk(1)\n",
			"t/lib.wsk": "type Money struct { n Int }\n",
			"lib.wsk":   "type Money struct { n Int }\nfn mk(n Int) Money { Money(n) }\n",
		}, []string{"main.wsk:3:…: error: …a.Money but assigned b.Money"}},
		"a function named as a test": {files{
			"main.wsk": "import \"a\"\nfn f() Int { a.testRate(1) }\n", "a.wsk": "fn testRate(n Int) Int { n }\n",
		}, []string{"main.wsk:2:…: error: function f is pure, so it cannot call a.testRate, which its name makes a test…"}},
		"what is not bound yet": {files{
			"main.wsk": "import \"a\"\nprint(a.a)\n", "a.wsk": "a := f(1)\nfn f(x Int) Int { x + b }\nb := 2\n",
		}, []string{"…error: b is used before it is bound…"}},
		"a requirement ID twice in a file imported": {files{
			"main.wsk": "import \"a\"\n", "a.wsk": "fn f(n Int) Int\n  requires \"R-1\": n > 0\n  requires \"R-1\": n > 1\n{ n }\n",
		}, []string{"a.wsk:3:…: error: requirement ID \"R-1\" is given to two clauses…"}},
		"an effect of another file": {files{
			"main.wsk": "import \"a\"\nfn f() Int { a.f() }\n", "a.wsk": "effect fn f() Int {\n  print(1)\n  2\n}\n",
		}, []string{"main.wsk:2:…: error: function f is pure, so it cannot call a.f, which has side effects…"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, errs := run(t, write(t, tc.files), "main.wsk")
			if len(errs) != len(tc.want) {
				t.Fatalf("errors:\n%s\nwant:\n%s", strings.Join(errs, "\n"), strings.Join(tc.want, "\n"))
			}
			for i, want := range tc.want {
				if !matches(errs[i], want) {
					t.Errorf("error %q, want %q", errs[i], want)
				}
			}
		})
	}
}

// matches reports whether got is want, where … stands for any text.
func matches(got, want string) bool {
	parts := strings.Split(want, "…")
	if len(parts) == 1 {
		return got == want
	}
	got, ok := strings.CutPrefix(got, parts[0])
	for _, p := range parts[1:] {
		if !ok {
			return false
		}
		_, got, ok = strings.Cut(got, p)
	}
	return ok
}

// macOS and Windows find a file by other capitals than it has, where Linux
// does not. Every system refuses it.
func TestTheCapitalsOfAFileAreItsOwn(t *testing.T) {
	t.Parallel()
	dir := write(t, files{"main.wsk": "import a \"sub/Money\"\n", "sub/money.wsk": "x := 1\n"})
	_, errs := run(t, dir, "main.wsk")
	if len(errs) != 1 || !strings.Contains(errs[0], "Money.wsk") {
		t.Errorf("errors %q, want one of Money.wsk", errs)
	}
}

// A file reached by a link is the file the link is to.
func TestAFileReachedInTwoWaysIsOne(t *testing.T) {
	t.Parallel()
	dir := write(t, files{
		"main.wsk": "import \"a\"\nimport b \"link\"\nprint(a.x, b.x)\n", "a.wsk": "x := 1\n",
	})
	if err := os.Symlink(filepath.Join(dir, "a.wsk"), filepath.Join(dir, "link.wsk")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	_, errs := run(t, dir, "main.wsk")
	if want := "main.wsk:2:1: error: a.wsk is already imported, as a"; len(errs) != 1 || errs[0] != want {
		t.Errorf("errors %q, want %q", errs, want)
	}
}

// A test file and the file it tests are two roots, which know each other's
// names, and a file imported by the test may import the file under test.
func TestATestAndTheFileItTests(t *testing.T) {
	t.Parallel()
	fs := files{
		"money.wsk":      "import \"rate\"\ntype P struct { n Int }\nfn tax(n Int) Int { n * rate.x }\nfn helper() Int { 7 }\n",
		"rate.wsk":       "x := 2\n",
		"order.wsk":      "import \"money\"\nfn total(tax Int) Int { money.tax(tax) + helper() }\nfn helper() Int { 1 }\nfn mk() money.P { money.P(1) }\n",
		"money_test.wsk": "import \"order\"\nimport \"rate\"\nprint(tax(4), order.total(5), rate.x, helper(), order.mk() == P(1))\n",
	}
	out, errs := run(t, write(t, fs), "money.wsk", "money_test.wsk")
	if want := "8 11 2 7 true\n"; len(errs) > 0 || out != want {
		t.Errorf("printed %q with errors %q, want %q", out, errs, want)
	}
	fs["money_test.wsk"] = "import \"money\"\n"
	_, errs = run(t, write(t, fs), "money.wsk", "money_test.wsk")
	if want := "money_test.wsk:1:1: error: money_test.wsk is read together with money.wsk, whose names it uses as they are, without an import"; !slices.Equal(errs, []string{want}) {
		t.Errorf("errors %q, want %q", errs, want)
	}
}

// What the language declares is there for every file, whatever another file or a
// Go package it imports has the name of.
func TestWhatTheLanguageDeclaresIsInEveryFile(t *testing.T) {
	t.Parallel()
	const modelFile = "import go \"ex.com/c\"\ntype Tally struct { n Int }\nmodel c.Adder for Tally\n  add = tallyAdd\n" +
		"fn tallyAdd(t Tally, n Int) (Tally, Result[Unit, error]) { (t, Ok(())) }\nx := 1\n"
	for name, fs := range map[string]files{
		"a Go package called as a builtin": {
			"main.wsk": "import \"a\"\nimport go sort \"strings\"\nx := sort.toUpper(\"a\")\n",
			"a.wsk":    "fn f(xs List[Int]) List[Int] { sort(xs) }\n",
		},
		"and in the other file": {
			"main.wsk": "import \"a\"\nprint(sort([2, 1]), a.x)\n",
			"a.wsk":    "import go sort \"strings\"\nx := 1\neffect fn f() String { sort.toUpper(\"a\") }\n",
		},
		"a type": {
			"main.wsk": "import \"a\"\ntype Decoder struct { n Int }\ntype Dynamic struct { n Int }\nprint(Decoder(1).n, Dynamic(2).n, a.f(1))\n",
			"a.wsk":    "fn f(n Dynamic) Dynamic { n }\nfn d(x Decoder[Int]) Int { 1 }\n",
		},
		"the type error": {
			"main.wsk": "import \"a\"\nerror := \"bad\"\nprint(a.x, error)\n",
			"a.wsk":    modelFile,
		},
		"a Go package called as the type error": {
			"main.wsk": "import \"a\"\nimport go error \"net/url\"\nfn f(x error.URL) Int { a.error(1) }\n",
			"a.wsk":    "fn error(n Int) Int { n }\n",
		},
		"a value called as the type error": {
			"main.wsk": "import \"a\"\nprint(a.x)\n",
			"a.wsk":    modelFile + "fn error(n Int) Int { n }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, errs := checked(t, write(t, fs), "main.wsk"); len(errs) > 0 {
				t.Errorf("errors %q", errs)
			}
		})
	}
}

// One root can import another: it is read once, and in either order.
func TestARootThatImportsAnother(t *testing.T) {
	t.Parallel()
	dir := write(t, files{
		"a.wsk": "import \"b\"\nprint(b.x + 1)\n",
		"b.wsk": "x := 1\n",
	})
	for _, roots := range [][]string{{"a.wsk", "b.wsk"}, {"b.wsk", "a.wsk"}} {
		if out, errs := run(t, dir, roots...); len(errs) > 0 || out != "2\n" {
			t.Errorf("%v printed %q with errors %q", roots, out, errs)
		}
	}
}

// A file can have a name in any letters, as what it declares can.
func TestAFileNamedInOtherLetters(t *testing.T) {
	t.Parallel()
	dir := write(t, files{"main.wsk": "import \"税\"\nprint(税.x)\n", "税.wsk": "x := 1\n"})
	if out, errs := run(t, dir, "main.wsk"); len(errs) > 0 || out != "1\n" {
		t.Errorf("printed %q with errors %q", out, errs)
	}
}

// Each Go package has one name in the program, whatever the files call it.
func TestGoPackagesOfSeveralFiles(t *testing.T) {
	t.Parallel()
	dir := write(t, files{
		"main.wsk": "import \"a\"\nimport \"b\"\nimport go \"text/template\"\nfn str(x Int) Int { x }\n",
		"a.wsk":    "import go \"html/template\"\nimport go s \"strings\"\nfn f() String { s.toUpper(template.hTMLEscapeString(\"x\")) }\n",
		"b.wsk":    "import go \"strings\"\nimport go \"text/template\"\nfn f(s String) String { strings.toUpper(template.hTMLEscapeString(s)) }\n",
	})
	at := filepath.Join(dir, "main.wsk")
	prog, err := parse(at, "main.wsk")
	if err != nil {
		t.Fatal(err)
	}
	all, errs, err := link.Program([]link.Root{{Path: at, Name: "main.wsk", Prog: prog}}, parse)
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	got := map[string]string{}
	for _, s := range all.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok {
			if had := got[f.Name()]; had != "" {
				t.Errorf("%s is %q and %q", f.Name(), had, f.Path)
			}
			got[f.Name()] = f.Path
		}
	}
	want := map[string]string{"template": "html/template", "s2": "strings", "strings": "strings", "template2": "text/template"}
	if !maps.Equal(got, want) {
		t.Errorf("the packages are %v, want %v", got, want)
	}
}

// A test file calls a Go package that the file it tests imports by the name it
// has there, whatever the program calls it.
func TestATestCallsTheGoPackagesOfTheFileItTests(t *testing.T) {
	t.Parallel()
	dir := write(t, files{
		"util.wsk":     "fn strings(n Int) Int { n }\n",
		"app.wsk":      "import \"util\"\nimport go \"strings\"\nfn f(s String) String { strings.toUpper(s) }\n",
		"app_test.wsk": "x := strings.toUpper(\"a\")\n",
	})
	var roots []link.Root
	for _, name := range []string{"app.wsk", "app_test.wsk"} {
		prog, err := parse(filepath.Join(dir, name), name)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, link.Root{Path: filepath.Join(dir, name), Name: name, Prog: prog})
	}
	prog, errs, err := link.Program(roots, parse)
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	last := prog.Stmts[len(prog.Stmts)-1].(*ast.VarStmt)
	if of := last.Value.(*ast.CallExpr).Fn.(*ast.MemberExpr).Object.(*ast.Ident).Name; of != "strings2" {
		t.Errorf("the test calls %s, want strings2", of)
	}
}

// A {name} in the name of a test is the binding in sight there.
func TestTheNameOfATest(t *testing.T) {
	t.Parallel()
	dir := write(t, files{
		"cases.wsk":  "rate := 3\nfn mk(n Int) Test { test(\"{rate} {n} {{rate}}\", fn() { assertEq(rate, 3) }) }\n",
		"b_test.wsk": "import \"cases\"\nlen := 5\nfn mk(len Int) Test { test(\"{len}\", fn() { assertEq(len, 9) }) }\ntestA := mk(9)\ntestB := test(\"{len}\", fn() { assertEq(len, 5) })\ntestC := cases.mk(1)\n",
	})
	prog, err := parse(filepath.Join(dir, "b_test.wsk"), "b_test.wsk")
	if err != nil {
		t.Fatal(err)
	}
	all, errs, err := link.Program([]link.Root{{Path: filepath.Join(dir, "b_test.wsk"), Name: "b_test.wsk", Prog: prog}}, parse)
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	var got []string
	scope.EachNode(reflect.ValueOf(all), func(c *ast.CallExpr) bool {
		if fn, ok := c.Fn.(*ast.Ident); ok && fn.Name == "test" {
			got = append(got, c.Args[0].(*ast.StringLit).Value)
		}
		return true
	})
	if want := []string{"{cases·rate} {n} {{rate}}", "{len}", "{bTest·len}"}; !slices.Equal(got, want) {
		t.Errorf("the names are %q, want %q", got, want)
	}
}

// What the files imported answer is the error, as it is.
func TestAFileThatCannotBeRead(t *testing.T) {
	t.Parallel()
	dir := write(t, files{"main.wsk": "import \"a\"\n", "a.wsk": ""})
	at := filepath.Join(dir, "main.wsk")
	prog, err := parse(at, "main.wsk")
	if err != nil {
		t.Fatal(err)
	}
	broken := errors.New("broken")
	_, _, err = link.Program([]link.Root{{Path: at, Name: "main.wsk", Prog: prog}}, func(string, string) (*ast.Program, error) { return nil, broken })
	if !errors.Is(err, broken) {
		t.Errorf("error %v, want %v", err, broken)
	}
}

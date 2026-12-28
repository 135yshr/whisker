package link_test

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/link"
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

// run links the roots in dir, checks the program and runs it on the
// interpreter. It answers what it prints, or the errors found.
func run(t *testing.T, dir string, roots ...string) (out string, errs []string) {
	t.Helper()
	var rs []link.Root
	for _, r := range roots {
		at := filepath.Join(dir, filepath.FromSlash(r))
		prog, err := parse(at, filepath.Base(at))
		if err != nil {
			t.Fatal(err)
		}
		rs = append(rs, link.Root{Path: at, Name: filepath.Base(at), Prog: prog})
	}
	prog, lerrs, err := link.Program(rs, parse)
	if err != nil {
		return "", []string{err.Error()}
	}
	for _, e := range lerrs {
		errs = append(errs, e.Error())
	}
	if len(errs) > 0 {
		return "", errs
	}
	info, terrs := checker.New().Check(prog)
	for _, e := range terrs {
		errs = append(errs, e.Error())
	}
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
			[]string{`main.wsk:1:1: error: cannot find money.wsk, looked for from main.wsk; a Go package is imported with go, as import go "net/url"`}},
		"a Go package by a bare name": {files{"main.wsk": "import \"json\"\n"},
			[]string{`main.wsk:1:1: error: "json" is not a Whisker package; use …`}},
		"itself": {files{"main.wsk": "import \"main\"\n"},
			[]string{"main.wsk:1:1: error: files cannot import each other in a circle: main.wsk -> main.wsk"}},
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
		// An error says a name of the file it is in as the file writes it, and
		// one of another by the file.
		"the names of an error": {files{
			"main.wsk":  "import m \"money\"\nfn f(x m.Price) Int { m.add(x, 1) }\n",
			"money.wsk": "type Price struct { n Int }\nfn add(a Price, b Price) Int { a.n }\nfn g(p Price) String { p }\n",
		}, []string{
			"money.wsk:3:24: error: Return type mismatch: expected String but got Price",
			"main.wsk:2:28: error: Argument 2: expected money.Price but got Int",
		}},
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

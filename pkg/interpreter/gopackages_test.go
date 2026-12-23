package interpreter

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// handTable is a small table of Go names, made by hand, so these tests do not
// depend on the generated one.
func handTable() GoPackages {
	return GoPackages{
		"strings": {
			"ToUpper": reflect.ValueOf(strings.ToUpper),
			"Repeat":  reflect.ValueOf(strings.Repeat),
			"Foo":     reflect.ValueOf(func() string { return "Foo" }),
			"FOO":     reflect.ValueOf(func() string { return "FOO" }),
			"Bar":     reflect.ValueOf(func() string { return "Bar" }),
		},
		"math":    {"Pi": reflect.ValueOf(math.Pi)},
		"strconv": {"Atoi": reflect.ValueOf(strconv.Atoi)},
		"encoding/json": {
			"Unmarshal": reflect.ValueOf(json.Unmarshal),
		},
		"regexp": {"MustCompile": reflect.ValueOf(regexp.MustCompile)},
	}
}

// runGo runs a Whisker source with table as the Go packages it may reach. It
// answers what was printed and the error the run ended with, if any.
func runGo(t *testing.T, table GoPackages, source string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	prog, ti := parseAndCheck(t, source)
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	interp.SetGoPackages(table)
	err := interp.RunSafe(prog)
	return buf.String(), err
}

// runHandTable runs source against handTable and fails the test if it errs.
func runHandTable(t *testing.T, source string) string {
	t.Helper()
	out, err := runGo(t, handTable(), source)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return out
}

func TestGoPackageFunctionCall(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go "strings"
print(strings.toUpper("tama"))
`)
	if got != "TAMA\n" {
		t.Errorf("got %q", got)
	}
}

func TestGoPackageConstant(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go "math"
print(math.pi)
`)
	if got != "3.141592653589793\n" {
		t.Errorf("got %q", got)
	}
}

// A name is found as Whisker spells it, in camelCase.
func TestGoMemberSpellings(t *testing.T) {
	t.Parallel()
	out, err := runGo(t, handTable(), "import go \"strings\"\nprint(strings.toUpper(\"tama\"))\n")
	if err != nil || out != "TAMA\n" {
		t.Errorf("got %q, %v", out, err)
	}
}

// A name written exactly as Go spells it wins over one that merely looks like
// it; when only looking alike is left and it names several, the program is
// told which.
func TestGoMemberExactWinsAndAmbiguityIsRefused(t *testing.T) {
	t.Parallel()
	pick := func(name string) (string, error) {
		return runGo(t, handTable(), "import go \"strings\"\nprint(strings."+name+"())\n")
	}
	if out, err := pick("foo"); err != nil || out != "Foo\n" {
		t.Errorf("foo: %q, %v", out, err)
	}
	if out, err := pick("FOO"); err != nil || out != "FOO\n" {
		t.Errorf("FOO: %q, %v", out, err)
	}
	if out, err := pick("bar"); err != nil || out != "Bar\n" {
		t.Errorf("bar: %q, %v", out, err)
	}
	_, err := pick("fOo")
	if err == nil || !strings.Contains(err.Error(), "FOO or Foo") {
		t.Errorf("fOo: want a defect listing FOO and Foo, got %v", err)
	}
}

// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestGoUnknownMember(t *testing.T) {
	_, err := runGo(t, handTable(), "import go \"strings\"\nprint(strings.nope())\n")
	if err == nil {
		t.Fatal("expected a defect")
	}
	for _, want := range []string{"strings has no nope", "test.wsk:2:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// A Go function that can fail answers a Result, as it does compiled.
func TestGoErrorBecomesAResult(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go "strconv"
print(unwrapOr(strconv.atoi("x"), -1))
print(unwrapOr(strconv.atoi("5"), -1))
match strconv.atoi("x") {
  Ok(n) => print("ok"),
  Err(e) => print("err")
}
`)
	if got != "-1\n5\nerr\n" {
		t.Errorf("got %q", got)
	}
}

// _ marks the out-parameter: json.unmarshal(text, _) answers what it wrote.
func TestGoOutParameter(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go "encoding/json"
effect fn nameOf(text String) Result[String, String] {
  cat := json.unmarshal(text, _)?
  Ok(cat["name"])
}
effect fn show(text String) String {
  match json.unmarshal(text, _) {
    Ok(cat) => cat["name"] + " is " + toString(cat["age"]),
    Err(e) => "bad json"
  }
}
print(show("{\"name\": \"Tama\", \"age\": 3}"))
print(show("{"))
print(nameOf("{\"name\": \"Mochi\"}"))
`)
	if got != "Tama is 3\nbad json\nOk(Mochi)\n" {
		t.Errorf("got %q", got)
	}
}

// An alias is the only name the package has.
func TestGoImportAlias(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go j "encoding/json"
print(j.unmarshal("[1]", _)?)
`)
	if got != "[1]\n" {
		t.Errorf("got %q", got)
	}
	prog, perrs := whisker.Parse("import go s \"strings\"\nprint(strings.toUpper(\"a\"))\n", "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	if _, errs := checker.New().Check(prog); len(errs) == 0 {
		t.Error("the package's own name is still usable beside its alias")
	}
}

// A handle a Go function gives back is held, and its methods are called.
func TestGoHandleMethods(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go "regexp"
re := regexp.mustCompile("[0-9]+")
print(re.findString("a12b"))
print(re.string())
`)
	if got != "12\n[0-9]+\n" {
		t.Errorf("got %q", got)
	}
}

func TestGoWrongArgumentCount(t *testing.T) {
	t.Parallel()
	_, err := runGo(t, handTable(), "import go \"strings\"\nprint(strings.repeat(\"a\"))\n")
	if err == nil || !strings.Contains(err.Error(), "wants 2 arguments") {
		t.Errorf("got %v", err)
	}
}

// A program that imports what the playground cannot reach is refused before it
// runs: nothing is printed, and the refusal names the import as written, the
// packages that are available and how to run it with the command line.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestRefusalComesBeforeAnyOutput(t *testing.T) {
	out, err := runGo(t, handTable(), "print(\"before\")\nimport go \"net/http\"\n")
	if out != "" {
		t.Errorf("printed %q before refusing", out)
	}
	if err == nil {
		t.Fatal("expected a refusal")
	}
	msg := err.Error()
	for _, want := range []string{
		`import go "net/http"`, "not supported in the playground",
		"encoding/json, math, regexp, strconv, strings",
		"whisker run file.wsk", "test.wsk:2:1",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q lacks %q", msg, want)
		}
	}
}

// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestRefusalSpeaksTheDialect(t *testing.T) {
	out, err := runGo(t, handTable(), "print(\"before\")\nimport go \"os\"\n")
	if out != "" || err == nil {
		t.Fatalf("out %q, err %v", out, err)
	}
	msg := err.Error()
	for _, want := range []string{`import go "os"`, "whisker run file.wsk", "test.wsk:2:1"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q lacks %q", msg, want)
		}
	}
}

// A pinned import is out of reach too, even when the package without the pin
// is not, and is named as it was written.
func TestRefusalOfPinnedImports(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"strings@v1.2.3", "net/url@v1.2.3"} {
		out, err := runGo(t, handTable(), "print(\"before\")\nimport go \""+path+"\"\n")
		if out != "" || err == nil || !strings.Contains(err.Error(), `import go "`+path+`"`) {
			t.Errorf("%s: out %q, err %v", path, out, err)
		}
	}
}

// With no table every Go import is refused, and says so without a list.
func TestRefusalWithNoPackages(t *testing.T) {
	t.Parallel()
	out, err := runGo(t, nil, "print(\"before\")\nimport go \"strings\"\n")
	if out != "" || err == nil {
		t.Fatalf("out %q, err %v", out, err)
	}
	msg := err.Error()
	for _, want := range []string{`import go "strings"`, "no Go packages", "whisker run file.wsk"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q lacks %q", msg, want)
		}
	}
}

// A package of the language's own, which no Whisker program can import, is
// refused before the run too, in the words it always was. The checker turns it
// away first, so this goes to the interpreter past it.
func TestRefusalOfAStdlibPackageComesBeforeAnyOutput(t *testing.T) {
	t.Parallel()
	prog := parseForTest(t, "print(\"before\")\nimport \"file\"\n")
	ti, _ := checker.New().Check(prog)
	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	interp.SetGoPackages(handTable())
	err := interp.RunSafe(prog)
	if buf.String() != "" || err == nil {
		t.Fatalf("out %q, err %v", buf.String(), err)
	}
	msg := err.Error()
	if !strings.Contains(msg, `error: import "file" is not supported in the playground`) {
		t.Errorf("got %q", msg)
	}
	if strings.Contains(msg, "run file") {
		t.Errorf("a stdlib package has no Go list or CLI hint: %q", msg)
	}
}

// Effects are as they are compiled: a call to Go makes a function impure, so a
// pure function may not make one. (Starts green: the checker already says so.)
func TestGoCallNeedsAnEffect(t *testing.T) {
	t.Parallel()
	check := func(src string) []*checker.TypeError {
		prog, perrs := whisker.Parse(src, "t.wsk")
		if len(perrs) > 0 {
			t.Fatal(perrs)
		}
		_, errs := checker.New().Check(prog)
		return errs
	}
	if errs := check("import go \"strings\"\nfn up(s String) String {\n  strings.toUpper(s)\n}\n"); len(errs) == 0 {
		t.Error("a pure function called Go")
	}
	if errs := check("import go \"strings\"\neffect fn up(s String) String {\n  strings.toUpper(s)\n}\n"); len(errs) != 0 {
		t.Errorf("an effect function was refused: %v", errs)
	}
}

// parseAndCheck reads and checks a Whisker source, failing the test on any
// error.
func parseAndCheck(t *testing.T, source string) (*ast.Program, *checker.TypeInfo) {
	t.Helper()
	prog, perrs := whisker.Parse(source, "test.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("checker errors: %v", errs)
	}
	return prog, ti
}

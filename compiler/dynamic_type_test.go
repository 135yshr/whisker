package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/formatter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// checkSource reads and checks src as Whisker, and gives the parse and
// check errors, one string each.
func checkSource(t *testing.T, src string) []string {
	t.Helper()
	prog, perrs := whisker.Parse(src, progFile)
	var out []string
	for _, e := range perrs {
		out = append(out, e.Error())
	}
	if len(perrs) > 0 {
		return out
	}
	_, errs := checker.New().Check(prog)
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

func wantNoErrors(t *testing.T, src string) {
	t.Helper()
	if errs := checkSource(t, src); len(errs) > 0 {
		t.Fatalf("unexpected errors:\n%s", strings.Join(errs, "\n"))
	}
}

func wantError(t *testing.T, src, want string) {
	t.Helper()
	errs := checkSource(t, src)
	if !strings.Contains(strings.Join(errs, "\n"), want) {
		t.Fatalf("errors %q, want one containing %q", errs, want)
	}
}

func TestWhiskerDynamicIsATypeName(t *testing.T) {
	t.Parallel()
	wantNoErrors(t, "fn id(x Dynamic) Dynamic { x }\nprint(id(1))\n")
}

func TestADynamicParameterIsReadAndConverted(t *testing.T) {
	t.Parallel()
	wantNoErrors(t, `fn nameOf(v Dynamic) Dynamic { v["name"] }
fn first(v Dynamic) Dynamic { v[0] }
fn toDyn(n Int) Dynamic { n }
fn fromDyn(v Dynamic) Int { v }
print(fromDyn(toDyn(3)))
`)
}

func TestAProgramsOwnDynamicTypeWins(t *testing.T) {
	t.Parallel()
	src := "type Dynamic struct { x Int }\nfn f(d Dynamic) Int { d.x }\nprint(f(Dynamic(1)))\n"
	wantNoErrors(t, src)
	wantError(t, src+"print(f(3))\n", "Dynamic")
}

func TestDynamicTakesNoTypeArguments(t *testing.T) {
	t.Parallel()
	wantError(t, "fn f(d Dynamic[Int]) Int { 1 }\n", "Dynamic is not a generic type, so it takes no type arguments")
}

func TestMessagesSpellTheDynamicType(t *testing.T) {
	t.Parallel()
	wantError(t, "xs List[Dynamic] := 3\n", "List[Dynamic]")
	wantError(t, "fn f(g fn(Dynamic) Int) Int { 1 }\nprint(f(3))\n", "fn(Dynamic) Int")
}

func TestFormatKeepsTheDynamicTypeNamesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	const src = "fn id(x Dynamic) Dynamic {\n  x\n}\n"
	once := formatter.FormatSource(src, progFile)
	if once != src {
		t.Errorf("format changed the source:\n%s", once)
	}
	if twice := formatter.FormatSource(once, progFile); twice != once {
		t.Errorf("format is not idempotent:\n%s", twice)
	}
}

func TestDynamicSignaturesRunTheSameInBothBackends(t *testing.T) {
	t.Parallel()
	const src = `fn nameOf(v Dynamic) Dynamic { v["name"] }
fn first(v Dynamic) Dynamic { v[0] }
fn asDynamic(n Int) Dynamic { n }
fn asInt(v Dynamic) Int { v }
print(nameOf({"name": "Tama"}))
print(first(["a", "b"]))
print(asInt(asDynamic(3)) + 1)
`
	bin, interp := runBinary(t, src), runInterp(t, src)
	if bin != interp {
		t.Errorf("binary %+v, interpreter %+v", bin, interp)
	}
	if bin.stdout != "Tama\na\n4\n" {
		t.Errorf("printed %q", bin.stdout)
	}
}

func TestDynamicInAResultReturnedFromJSON(t *testing.T) {
	t.Parallel()
	wantNoErrors(t, `import go "encoding/json"

effect fn load(text String) Result[Dynamic, String] {
  v := json.unmarshal(text, _)?
  Ok(v)
}
`)
}

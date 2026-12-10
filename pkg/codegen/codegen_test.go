package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// check parses Whisker source and type-checks it the way the compiler does:
// the checker is what turns a Whisker builtin's name into the runtime's.
func check(t *testing.T, input, filename string, opts ...checker.Option) (*ast.Program, *checker.TypeInfo) {
	t.Helper()
	prog, errs := whisker.Parse(input, filename)
	if len(errs) > 0 {
		for _, e := range errs {
			t.Errorf("parse error: %s", e)
		}
		t.FailNow()
	}
	ti, checkErrs := checker.NewWithDialect(dialect.Whisker, opts...).Check(prog)
	if len(checkErrs) > 0 {
		for _, e := range checkErrs {
			t.Errorf("checker error: %s", e)
		}
		t.FailNow()
	}
	return prog, ti
}

func TestHelloWorld(t *testing.T) {
	code := generateTyped(t, `name := "Nyantyu"
print(name)`)
	if !strings.Contains(code, `meow.NewString("Nyantyu")`) {
		t.Error("expected meow.NewString")
	}
	if !strings.Contains(code, `meow.Nya(name)`) {
		t.Error("expected meow.Nya")
	}
}

func TestFuncGen(t *testing.T) {
	code := generateTyped(t, `fn greet(who Dynamic) Dynamic {
  "Hello, " + who + "!"
}
name := "Nyantyu"
print(greet(name))`)
	if !strings.Contains(code, "func greet(who meow.Value) meow.Value") {
		t.Error("expected function declaration")
	}
	if !strings.Contains(code, "meow.Add(") {
		t.Error("expected meow.Add")
	}
}

func TestArithmetic(t *testing.T) {
	code := generateTyped(t, `x := 1 + 2 * 3`)
	if !strings.Contains(code, "meow.Add(") {
		t.Error("expected meow.Add")
	}
	if !strings.Contains(code, "meow.Mul(") {
		t.Error("expected meow.Mul")
	}
}

func TestImportGoAndMemberCall(t *testing.T) {
	code := generateTyped(t, `import go "os"
content := os.getenv("HOME")
print(content)`)
	if !strings.Contains(code, `import go_os "os"`) {
		t.Error("expected go_os import")
	}
	if !strings.Contains(code, `go_os.Getenv,`) {
		t.Error("expected go_os.Getenv call")
	}
	if !strings.Contains(code, `meow.Nya(content)`) {
		t.Error("expected meow.Nya")
	}
}

func TestPipeToNya(t *testing.T) {
	code := generateTyped(t, `lines := ["a", "b"]
lines |> map(fn(line) { "=> " + line }) |> print()`)
	if !strings.Contains(code, "meow.Nya(meow.Lick(") {
		t.Error("expected piped nya call")
	}
}

func TestPipeToBareNya(t *testing.T) {
	code := generateTyped(t, `lines := ["a", "b"]
lines |> map(fn(line) { "=> " + line }) |> print`)
	if !strings.Contains(code, "meow.Nya(meow.Lick(") {
		t.Error("expected piped bare nya call")
	}
}

func TestImportGoAndCallAsAStatement(t *testing.T) {
	code := generateTyped(t, `import go "time"
time.sleep(10)`)
	if !strings.Contains(code, `import go_time "time"`) {
		t.Error("expected go_time import")
	}
	if !strings.Contains(code, `go_time.Sleep,`) {
		t.Error("expected go_time.Sleep call")
	}
}

func TestMapLitGen(t *testing.T) {
	code := generateTyped(t, `opts := {"maxBodyBytes": 2097152}`)
	if !strings.Contains(code, `meow.NewMap(map[string]meow.Value{"maxBodyBytes": meow.NewInt(2097152)})`) {
		t.Errorf("expected Map codegen, got:\n%s", code)
	}
}

func TestEmptyMapLitGen(t *testing.T) {
	code := generateTyped(t, `m := {}`)
	if !strings.Contains(code, `meow.NewMap(map[string]meow.Value{})`) {
		t.Errorf("expected empty Map codegen, got:\n%s", code)
	}
}

func TestMapAsArgGen(t *testing.T) {
	code := generateTyped(t, `import go "os"
res := os.getenv("HOME", {"maxBodyBytes": 2097152})`)
	if !strings.Contains(code, `go_os.Getenv, meow.NewString("HOME"), meow.NewMap(map[string]meow.Value{"maxBodyBytes": meow.NewInt(2097152)}))`) {
		t.Errorf("expected Map arg codegen, got:\n%s", code)
	}
}

func generateTest(t *testing.T, input string) string {
	t.Helper()
	prog, ti := check(t, input, "calc_test.wsk", checker.WithTestFile())
	g := codegen.NewTest()
	g.SetDialect(dialect.Whisker)
	g.SetTypeInfo(ti)
	code, err := g.GenerateTest(prog)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestGenerateTestMode(t *testing.T) {
	code := generateTest(t, `testAdd := test("add", fn() {
  result := 1 + 2
  assertEq(result, 3)
})

testBool := test("bool", fn() {
  assert(true)
})

fn helper() Int {
  42
}`)
	if !strings.Contains(code, `import meow_testing "github.com/135yshr/whisker/runtime/testing"`) {
		t.Error("expected meow_testing import")
	}
	if !strings.Contains(code, `meow_testing.NewTest(meow.NewString("add")`) {
		t.Error("expected a test named add")
	}
	if !strings.Contains(code, `meow_testing.NewTest(meow.NewString("bool")`) {
		t.Error("expected a test named bool")
	}
	if !strings.Contains(code, `meow_testing.RunTests(testAdd, testBool)`) {
		t.Error("expected both tests to be run")
	}
	if strings.Contains(code, `NewString("helper")`) || strings.Contains(code, "RunTests(testAdd, testBool, helper") {
		t.Error("helper should not be auto-run as test")
	}
	if !strings.Contains(code, `meow_testing.Report()`) {
		t.Error("expected Report call")
	}
	if !strings.Contains(code, `meow_testing.Expect(`) {
		t.Error("expected Expect call in generated code")
	}
	if !strings.Contains(code, `meow_testing.Judge(`) {
		t.Error("expected Judge call in generated code")
	}
}

func TestGenerateImplicitReturn(t *testing.T) {
	code := generateTyped(t, `effect fn greet(who Dynamic) {
  print(who)
}`)
	if !strings.Contains(code, "return meow.NewUnit()") {
		t.Error("expected a unit return when the function declares no result")
	}
}

func TestGenerateNoUnitReturnWhenTheBodyGivesAValue(t *testing.T) {
	code := generateTyped(t, `fn greet(who String) String {
  "Hello, " + who + "!"
}`)
	if strings.Count(code, "return ") != 1 {
		t.Errorf("expected one return, of the last expression, and no unit return:\n%s", code)
	}
}

func TestGenerateTestRefuse(t *testing.T) {
	code := generateTest(t, `testFalsy := test("falsy", fn() {
  assertNot(false)
})`)
	if !strings.Contains(code, `meow_testing.Refuse(`) {
		t.Error("expected Refuse call")
	}
}

func TestIfElse(t *testing.T) {
	code := generateTyped(t, `x := 1
if x > 0 {
  print(x)
} else {
  print(0)
}`)
	if !strings.Contains(code, "if meow.Cond(") {
		t.Error("expected if statement")
	}
	if !strings.Contains(code, "} else {") {
		t.Error("expected else clause")
	}
}

func generateTestWithCoverage(t *testing.T, input, filename string) string {
	t.Helper()
	prog, ti := check(t, input, filename, checker.WithTestFile())
	g := codegen.NewTest()
	g.SetDialect(dialect.Whisker)
	g.SetTypeInfo(ti)
	g.EnableCoverage(filename)
	code, err := g.GenerateTest(prog)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestCoverageImports(t *testing.T) {
	code := generateTestWithCoverage(t, `testAdd := test("add", fn() {
  result := 1 + 2
  assertEq(result, 3)
})`, "basic_test.wsk")
	if !strings.Contains(code, `import meow_coverage "github.com/135yshr/whisker/runtime/coverage"`) {
		t.Errorf("expected meow_coverage import, got:\n%s", code)
	}
	if !strings.Contains(code, `import "os"`) {
		t.Errorf("expected os import for coverage, got:\n%s", code)
	}
}

func TestCoverageHitCalls(t *testing.T) {
	code := generateTestWithCoverage(t, `testAdd := test("add", fn() {
  result := 1 + 2
  assertEq(result, 3)
})`, "basic_test.wsk")
	if !strings.Contains(code, "meow_coverage.Hit(0)") {
		t.Errorf("expected Hit(0) call, got:\n%s", code)
	}
	if !strings.Contains(code, "meow_coverage.Hit(2)") {
		t.Errorf("expected Hit(2) call, got:\n%s", code)
	}
}

func TestCoverageRegisterInInit(t *testing.T) {
	code := generateTestWithCoverage(t, `testAdd := test("add", fn() {
  result := 1 + 2
  assertEq(result, 3)
})`, "basic_test.wsk")
	if !strings.Contains(code, "func init()") {
		t.Errorf("expected init function, got:\n%s", code)
	}
	if !strings.Contains(code, `meow_coverage.Register("basic_test.wsk"`) {
		t.Errorf("expected Register call with filename, got:\n%s", code)
	}
}

// A block is one block, not one character. Recorded as a character the block's
// coverage entry — and that of any block ending in one — highlighted the word
// `if` alone instead of the lines it stands for.
func TestCoverageSpansAConditionalBlock(t *testing.T) {
	code := generateTestWithCoverage(t, `effect fn probe() {
  if true {
    print("looking")
    print("again")
  }
}

testProbe := test("probe", fn() {
  probe()
})`, "probe_test.wsk")

	if !strings.Contains(code, `meow_coverage.Register("probe_test.wsk", 2, 3, 5, 1, 1)`) {
		t.Errorf("expected the if block to span lines 2 to 5, got:\n%s", code)
	}
}

func TestCoverageReportInMain(t *testing.T) {
	code := generateTestWithCoverage(t, `testAdd := test("add", fn() {
  result := 1 + 2
  assertEq(result, 3)
})`, "basic_test.wsk")
	if !strings.Contains(code, "meow_coverage.Report(os.Stdout)") {
		t.Errorf("expected coverage Report call, got:\n%s", code)
	}
	if !strings.Contains(code, `os.Getenv("MEOW_COVERPROFILE")`) {
		t.Errorf("expected MEOW_COVERPROFILE env check, got:\n%s", code)
	}
	// Report should come before meow_testing.Report
	reportIdx := strings.Index(code, "meow_coverage.Report(os.Stdout)")
	testingReportIdx := strings.Index(code, "meow_testing.Report()")
	if reportIdx > testingReportIdx {
		t.Error("coverage Report should appear before testing Report")
	}
}

func TestCoverageDisabledByDefault(t *testing.T) {
	code := generateTest(t, `testAdd := test("add", fn() {
  result := 1 + 2
  assertEq(result, 3)
})`)
	if strings.Contains(code, "meow_coverage") {
		t.Error("coverage should not appear when not enabled")
	}
}

func TestImportGoWithAliasAndMemberCall(t *testing.T) {
	code := generateTyped(t, `import go e "os"
content := e.getenv("HOME")
print(content)`)
	if !strings.Contains(code, `import go_e "os"`) {
		t.Error("expected the os import under its alias")
	}
	if !strings.Contains(code, `go_e.Getenv, meow.NewString("HOME"))`) {
		t.Error("expected go_e.Getenv call via alias")
	}
}

func TestImportGoWithAliasMemberExpr(t *testing.T) {
	code := generateTyped(t, `import go c "time"
res := c.now()
print(res)`)
	if !strings.Contains(code, `import go_c "time"`) {
		t.Error("expected the time import under its alias")
	}
	if !strings.Contains(code, `go_c.Now)`) {
		t.Error("expected go_c.Now call via alias 'c'")
	}
}

// generateTyped generates code the way the compiler does, with the checker's
// type information in place, so that a fully typed function takes the typed
// path rather than the boxed one.
func generateTyped(t *testing.T, input string) string {
	t.Helper()
	prog, ti := check(t, input, "test.wsk")
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	g.SetTypeInfo(ti)
	code, err := g.Generate(prog)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// Where the checker knows the result is a native Go type there is nothing to
// check: the unboxing raises a Furball on its way out, so wrapping it again
// would say the same thing twice.
func TestTypedNativeCallStatementIsNotWrapped(t *testing.T) {
	code := generateTyped(t, `fn doubled(xs List) String {
  xs[0] + 1
}

fn caller(n Int) Int {
  _ := doubled(["oops"])
  n
}

print(caller(5))`)
	if !strings.Contains(code, "meow.AsString(doubled(") {
		t.Errorf("expected the native result to be unboxed, got:\n%s", code)
	}
	if strings.Contains(code, "meow.Propagate(meow.AsString(") {
		t.Error("an unboxed native result should not be wrapped again")
	}
}

// A builtin named rather than called is the builtin itself. A runtime builtin
// is a plain Go function of a fixed arity, which nothing taking a meow.Value
// can be handed, so it is wrapped into the value it has to be.
func TestABuiltinNamedRatherThanCalledIsWrapped(t *testing.T) {
	code := generateTyped(t, `f := upper
print(f("hi"))
`)
	if !strings.Contains(code, `meow.BuiltinFunc("upper", 1,`) {
		t.Errorf("expected upper to be wrapped as a value, got:\n%s", code)
	}
}

// Calling one is unchanged: the wrapper is for the value position only, and a
// call still goes straight to the runtime function.
func TestACalledBuiltinIsNotWrapped(t *testing.T) {
	code := generateTyped(t, `print(upper("hi"))`)
	if !strings.Contains(code, `meow.Upper(`) {
		t.Errorf("expected a direct call, got:\n%s", code)
	}
	if strings.Contains(code, `meow.BuiltinFunc(`) {
		t.Errorf("expected no wrapper for a call, got:\n%s", code)
	}
}

// A name a binding took over is the binding's, as it already was.
func TestABindingKeepsItsNameFromABuiltinInCodegen(t *testing.T) {
	code := generateTyped(t, `fn shadowed() List {
  upper := fn(s) { s + "!" }
  map(["a"], upper)
}
print(shadowed())
`)
	if strings.Contains(code, `meow.BuiltinFunc("upper"`) {
		t.Errorf("expected the binding to keep the name, got:\n%s", code)
	}
}

// The two backends drifting over which names exist is what #140 and #141 were,
// and the guard added with them covers the checker and the interpreter. Naming
// a builtin as a value needs codegen to know its arity too, so a name added to
// the checker without one here would compile to nothing callable.
func TestEveryAcceptedBuiltinCanBeNamedAsAValue(t *testing.T) {
	for _, name := range checker.BuiltinNames() {
		if !codegen.HasBuiltinValue(name) {
			t.Errorf("the checker accepts %q but codegen cannot name it as a value", name)
		}
	}
	// And the other way: an entry left behind after the checker stops
	// accepting a name would be arity bookkeeping for a builtin nothing can
	// reach, and would go on claiming a runtime function that may be gone.
	accepted := make(map[string]bool)
	for _, name := range checker.BuiltinNames() {
		accepted[name] = true
	}
	for _, name := range codegen.BuiltinValueNames() {
		if !accepted[name] {
			t.Errorf("codegen can name %q as a value but the checker does not accept it", name)
		}
	}
}

// `_` is written to Go as the blank identifier, so it can be repeated in one
// scope and declares nothing.
func TestDiscardIsTheBlankIdentifier(t *testing.T) {
	code := generateTyped(t, "_ := 1 + 2\n_ := 3 + 4\n")
	if strings.Count(code, "_ = meow.Add(") != 2 {
		t.Errorf("expected two blank assignments, got:\n%s", code)
	}
	if strings.Contains(code, "meow_kw__") {
		t.Errorf("_ was given a name, got:\n%s", code)
	}
}

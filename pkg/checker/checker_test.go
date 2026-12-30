package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/whisker"
)

func check(t *testing.T, input string) (*checker.TypeInfo, []*checker.TypeError) {
	t.Helper()
	prog, errs := whisker.Parse(input, "test.wsk")
	if len(errs) > 0 {
		for _, e := range errs {
			t.Errorf("parse error: %s", e)
		}
		t.FailNow()
	}
	return checker.New().Check(prog)
}

func TestInferIntLiteral(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := 42`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.IntType); !ok {
		t.Errorf("expected int, got %v", info.VarTypes["x"])
	}
}

func TestInferFloatLiteral(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := 3.14`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.FloatType); !ok {
		t.Errorf("expected float, got %v", info.VarTypes["x"])
	}
}

func TestInferStringLiteral(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := "hello"`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.StringType); !ok {
		t.Errorf("expected string, got %v", info.VarTypes["x"])
	}
}

func TestInferBoolLiteral(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := true`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.BoolType); !ok {
		t.Errorf("expected bool, got %v", info.VarTypes["x"])
	}
}

func TestTypedVarMatchesLiteral(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x Int := 42`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestTypedVarMismatch(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x Int := "hello"`)
	if len(errs) == 0 {
		t.Fatal("expected type error, got none")
	}
}

func TestInferAddIntInt(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := 1 + 2`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.IntType); !ok {
		t.Errorf("expected int, got %v", info.VarTypes["x"])
	}
}

func TestInferAddStringString(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := "a" + "b"`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.StringType); !ok {
		t.Errorf("expected string, got %v", info.VarTypes["x"])
	}
}

func TestErrorAddIntString(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x := 1 + "hello"`)
	if len(errs) == 0 {
		t.Fatal("expected type error, got none")
	}
}

func TestInferComparison(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := 1 < 2`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.BoolType); !ok {
		t.Errorf("expected bool, got %v", info.VarTypes["x"])
	}
}

func TestUntypedParamRequiresAnnotation(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn greet(name) {
  "Hello, " + name
}
`)
	if len(errs) == 0 {
		t.Fatal("expected error for missing type annotation, got none")
	}
}

func TestMissingReturnTypeWithTrailingValue(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn greet(name String) {
  "Hello, " + name
}
`)
	if len(errs) == 0 {
		t.Fatal("expected error for missing return type, got none")
	}
}

func TestVoidFunctionNoReturnType(t *testing.T) {
	t.Parallel()
	// Void functions (no result type) give unit
	_, errs := check(t, `
fn noop() {
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestTypedFuncCallTypeCheck(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn add(a Int, b Int) Int {
  a + b
}
result := add(1, 2)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestTypedFuncCallTypeMismatch(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn add(a Int, b Int) Int {
  a + b
}
result := add(1, "two")
`)
	if len(errs) == 0 {
		t.Fatal("expected type error for argument mismatch")
	}
}

func TestInferFuncReturnType(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
fn double(x Int) Int {
  x + x
}
result := double(5)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["result"].(types.IntType); !ok {
		t.Errorf("expected int for result, got %v", info.VarTypes["result"])
	}
}

func TestTruncateReturnsInt(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := truncate(3.14)`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.IntType); !ok {
		t.Errorf("expected int, got %v", info.VarTypes["x"])
	}
}

func TestToStringReturnsString(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `x := toString(42)`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.StringType); !ok {
		t.Errorf("expected string, got %v", info.VarTypes["x"])
	}
}

func TestReturnTypeMismatch(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn greet(name String) Int {
  "hello"
}
`)
	if len(errs) == 0 {
		t.Fatal("expected return type mismatch error, got none")
	}
}

func TestReturnTypeMatch(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn add(a Int, b Int) Int {
  a + b
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestUntypedFunctionRejected(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn identity(x) {
  x
}
`)
	if len(errs) == 0 {
		t.Fatal("expected errors for untyped function, got none")
	}
}

func TestTypedIdentityPasses(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn identity(x Int) Int {
  x
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestIfNonBoolCondition(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `if 42 {}`)
	if len(errs) == 0 {
		t.Fatal("expected error for non-Bool if condition, got none")
	}
}

func TestSameScopeRedeclaration(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
x := 1
x := 2
`)
	if len(errs) == 0 {
		t.Fatal("expected error for same-scope redeclaration, got none")
	}
}

func TestCrossScopeShadowingAllowed(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
x := 1
if true {
  x := 2
  print(x)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for cross-scope shadowing: %v", errs)
	}
}

func TestMatchArmTypeMismatch(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
x := 1
y := match x {
  1 => 42,
  2 => "hello",
  _ => 0
}
`)
	if len(errs) == 0 {
		t.Fatal("expected error for match arm type mismatch, got none")
	}
}

func TestAndNonBoolOperands(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x := 1 && 2`)
	if len(errs) == 0 {
		t.Fatal("expected error for non-Bool AND operands, got none")
	}
}

func TestFuncArityTooMany(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn add(a Int, b Int) Int {
  a + b
}
x := add(1, 2, 3)
`)
	if len(errs) == 0 {
		t.Fatal("expected error for too many arguments, got none")
	}
}

func TestFuncPartialApplication(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
fn add(a Int, b Int) Int {
  a + b
}
x := add(1)
y := x(2)
`)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors for partial application: %v", errs)
	}
	// x should be a FuncType (int) -> int
	xType := info.VarTypes["x"]
	if xType == nil {
		t.Fatal("x should have a type")
	}
	ft, ok := xType.(types.FuncType)
	if !ok {
		t.Fatalf("x should be FuncType, got %T", xType)
	}
	if len(ft.Params) != 1 {
		t.Fatalf("partial add(1) should have 1 remaining param, got %d", len(ft.Params))
	}
	// y should be IntType (result of calling x(2))
	if _, ok := info.VarTypes["y"].(types.IntType); !ok {
		t.Fatalf("y should be int, got %T", info.VarTypes["y"])
	}
}

func TestLambdaUntypedParam(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `f := fn(x) { x }`)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors for untyped lambda parameter: %v", errs)
	}
}

func TestFuncNotAllPathsReturn(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn f(x Int) Int {
  y := x
}
`)
	if len(errs) == 0 {
		t.Fatal("expected error for not returning on all paths, got none")
	}
	if !strings.Contains(errs[0].Message, "does not return on all paths") {
		t.Errorf("error = %q, want it to say the function does not return on all paths", errs[0].Message)
	}
}

func TestFuncAllPathsReturn(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn abs(x Int) Int {
  if x < 0 {
    -x
  } else {
    x
  }
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// A list of mixed things is a list of anything. `[Cat(...), Dog(...)]` was
// always read that way; primitives alone were refused on top of it, so the two
// halves of the same idea disagreed — and the playground, which does not run
// the checker, ran both.
func TestListOfMixedThingsIsAListOfAnything(t *testing.T) {
	t.Parallel()
	inputs := []string{
		`xs := [1, "hello"]`,
		`xs := [1, true, "a", 2.5]`,
		`xs := [1, ()]`,
	}
	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			info, errs := check(t, input)
			if len(errs) > 0 {
				t.Fatalf("got %v, want no errors", errs)
			}
			list, ok := info.VarTypes["xs"].(types.ListType)
			if !ok {
				t.Fatalf("got %v, want a list", info.VarTypes["xs"])
			}
			if !types.IsAny(list.Elem) {
				t.Errorf("elements are %v, want anything", list.Elem)
			}
		})
	}
}

// One kind all the way through still says which kind it is.
func TestListOfOneKindKeepsIt(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `xs := [1, 2, 3]`)
	if len(errs) > 0 {
		t.Fatalf("got %v, want no errors", errs)
	}
	list, ok := info.VarTypes["xs"].(types.ListType)
	if !ok {
		t.Fatalf("got %v, want a list", info.VarTypes["xs"])
	}
	if _, ok := list.Elem.(types.IntType); !ok {
		t.Errorf("elements are %v, want int", list.Elem)
	}
}

func TestNotNeedsABool(t *testing.T) {
	t.Parallel()
	// There is no truthiness: `!` negates a bool, and gives one.
	if _, errs := check(t, `x := !123`); len(errs) == 0 || !strings.Contains(errs[0].Message, "needs a bool") {
		t.Fatalf("expected !123 to be refused, got %v", errs)
	}
	info, errs := check(t, `x := !true`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["x"].(types.BoolType); !ok {
		t.Errorf("expected bool, got %v", info.VarTypes["x"])
	}
}

func TestNotBoolOperand(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x := !true`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestAliasForwardReference(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Score = Points
type Points = Int
s Score := 42
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for type alias forward reference: %v", errs)
	}
}

func TestUnknownNamedType(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x Nonexistent := 42`)
	if len(errs) == 0 {
		t.Fatal("expected error for unknown named type, got none")
	}
}

func TestAliasInCondition(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Flag = Bool
f Flag := true
if f {
  print(f)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for type alias in condition: %v", errs)
	}
}

func TestAliasInRange(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Count = Int
n Count := 5
xs := range(0, n)
print(xs)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for type alias in range: %v", errs)
	}
}

func TestAliasUnaryMinus(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Num = Int
x Num := 42
y := -x
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for type alias unary minus: %v", errs)
	}
}

func TestNewTypeForwardReferenceToAlias(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Wrapper Points
type Points = Int
w := Wrapper(42)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for defined-type forward reference to alias: %v", errs)
	}
}

func TestAliasToNewTypeMemberAccess(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type UserId Int
type MyId = UserId
id MyId := UserId(42)
v := id.value
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for type alias to defined type member access: %v", errs)
	}
}

func TestAliasToStructMemberAccess(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
type Cat struct {
  name String,
  age Int
}
type Pet = Cat
p Pet := Cat("Tama", 3)
n := p.name
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for type alias to struct member access: %v", errs)
	}
	if _, ok := info.VarTypes["n"].(types.StringType); !ok {
		t.Errorf("expected string for n, got %v", info.VarTypes["n"])
	}
}

func TestAliasToNewTypeForwardChain(t *testing.T) {
	t.Parallel()
	// alias -> defined type -> alias chain with forward references
	_, errs := check(t, `
type Wrapped = MyNewType
type MyNewType Points
type Points = Int
w Wrapped := MyNewType(42)
v := w.value
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for alias->newtype->alias forward chain: %v", errs)
	}
}

// A call written like a method on a value of a type the program declares is
// the error that names the function to write, whatever the type is.
func TestACallOnADeclaredTypeIsMethodsGone(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"struct":       "type Cat struct { name String }\nc := Cat(\"x\")\ns := c.nonexistent()\n",
		"defined type": "type Label String\nl := Label(\"x\")\ns := l.display()\n",
		"sum":          "type Shape struct { Circle(r Float), Dot }\nd := Dot\ns := d.area()\n",
		"in a fn":      "type Cat struct { name String }\nfn f(c Cat) String { c.shout() }\n",
		"on a pipe":    "type Cat struct { name String }\nc := Cat(\"x\")\ns := 1 |> c.add()\n",
	} {
		_, errs := check(t, src)
		found := false
		for _, e := range errs {
			if contains(e.Message, "methods are gone: write a function that takes the value as its first argument, e.g. fn area(s Shape) Float, and call it as area(s) or s |> area") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want the methods-are-gone error, got %v", name, errs)
		}
	}
}

// A field holding a function is still called with a dot: it is a field, not a
// method.
func TestAFieldHoldingAFunctionIsStillCalled(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Handler struct { run fn(Int) Int }
h := Handler(fn(x Int) { x + 1 })
r := h.run(2)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// A member that is not a field is an error, and says so where it is written.
func TestAMemberThatIsNotAFieldIsRefused(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
type Cat struct {
    name String
}
c := Cat("Tama")
f := c.purr
`)
	found := false
	for _, e := range errs {
		if contains(e.Message, "Cat has no field purr") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected it to name the member, got: %v", errs)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && searchString(s, sub)
}

func searchString(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestNewTypeToNewTypeForwardRef(t *testing.T) {
	t.Parallel()
	// defined type whose underlying is another defined type (resolved later)
	// Outer wraps Inner, so Outer(Inner(42)) is valid but Outer(42) is not
	_, errs := check(t, `
type Outer Inner
type Inner Int
o := Outer(Inner(42))
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for defined type->defined type forward ref: %v", errs)
	}
}

func TestImportVarCollision(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
import go "os"
os := 1
`)
	if len(errs) == 0 {
		t.Fatal("expected error for import-variable name collision, got none")
	}
	found := false
	for _, e := range errs {
		if contains(e.Message, "shadows imported package") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'shadows imported package' error, got: %v", errs)
	}
}

func TestImportAliasAvoidCollision(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
import go f "os"
os := 1
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: alias should avoid collision: %v", errs)
	}
}

func TestImportAliasCollision(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
import go f "os"
f := 1
`)
	if len(errs) == 0 {
		t.Fatal("expected error for alias-variable collision, got none")
	}
	found := false
	for _, e := range errs {
		if contains(e.Message, "shadows imported package") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'shadows imported package' error, got: %v", errs)
	}
}

func TestImportDuplicateAlias(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
import go f "os"
import go f "net/http"
`)
	if len(errs) == 0 {
		t.Fatal("expected error for duplicate import alias, got none")
	}
	found := false
	for _, e := range errs {
		if contains(e.Message, "import name 'f' already used") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected 'import name already used' error, got: %v", errs)
	}
}

func TestImportBlockScopeNoCollision(t *testing.T) {
	t.Parallel()
	// Block-level variable should not collide with import
	_, errs := check(t, `
import go "time"
effect fn inner() {
  time := 1
  print(time)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: block-level var should not collide: %v", errs)
	}
}

// hasPurityError reports whether any error is a purity violation. All purity
// messages share the "must not" phrasing, so matching it confirms the purity
// rule fired rather than an incidental parse/type error.
func hasPurityError(errs []*checker.TypeError) bool {
	for _, e := range errs {
		if contains(e.Error(), "is pure, so it cannot") {
			return true
		}
	}
	return false
}

func TestPureFuncCallsImpureBuiltin(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn noisy(a Int) Int {
  print(a)
  a
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for a function calling print, got: %v", errs)
	}
}

// A failure is a value, so making one is pure.
func TestPureFuncMakesAnErr(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn boom(a Int) Result[Int, String] {
  Err("bad")
}
`)
	if hasPurityError(errs) || len(errs) > 0 {
		t.Fatalf("a pure function may make an Err, got: %v", errs)
	}
}

func TestPureFuncCallsPrintAsAnExpressionStatement(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn loud(a Int) Int {
  print(a)
  a
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for a function calling print, got: %v", errs)
	}
}

func TestPureFuncCallsNonPureFunc(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
effect fn helper(a Int) Int {
  print(a)
  a + 1
}
fn user(a Int) Int {
  helper(a)
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for a function calling an effect function, got: %v", errs)
	}
}

func TestPureFuncCallsImportedPackage(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
import "http"
fn grab(url String) Result[any, String] {
  http.effect(url)
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for a function using an imported package, got: %v", errs)
	}
}

func TestPureFuncDefinesImpureNestedFunc(t *testing.T) {
	t.Parallel()
	// A function nested inside a body is judged on its own.
	_, errs := check(t, `
fn f(x Int) Int {
  fn noisy(y Int) Int {
    print(y)
    y
  }
  x
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for a nested function that prints, got: %v", errs)
	}
}

func TestPureFuncPassesImpureLambdaToMap(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn shout(xs List) List {
  map(xs, fn(x Int) { print(x) })
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for an effect lambda passed to map, got: %v", errs)
	}
}

func TestPureFuncCallsPureFuncAndBuiltins(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn inc(a Int) Int {
  a + 1
}
fn twice(a Int) Int {
  inc(inc(a))
}
fn sized(xs List) Int {
  len(xs)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for pure functions: %v", errs)
	}
}

func TestPureFuncFullyPure(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn square(a Int) Int {
  r := a * a
  r
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for a fully pure function: %v", errs)
	}
}

// --- effect functions named as values ---

// Naming a function with effects is not calling it, so a pure function may
// bind one; it may not call it through the binding.
func TestPureFuncBindsEffectFuncAsValue(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
effect fn helper(a Int) Int {
  print(a)
  a
}
fn user(a Int) Int {
  f := helper
  a
}
`)
	if len(errs) > 0 {
		t.Fatalf("naming an effect function is allowed, got: %v", errs)
	}
	_, errs = check(t, `
effect fn helper(a Int) Int {
  print(a)
  a
}
fn user(a Int) Int {
  f := helper
  f(a)
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for calling the effect function through a binding, got: %v", errs)
	}
}

func TestPureFuncPassesEffectFuncAsArg(t *testing.T) {
	t.Parallel()
	// Handing a function with effects to a higher-order builtin is an effect
	// call of that builtin.
	_, errs := check(t, `
effect fn dbl(a Int) Int {
  print(a)
  a * 2
}
fn user(xs List) List {
  map(xs, dbl)
}
`)
	if !hasPurityError(errs) {
		t.Fatalf("expected an effect error for an effect function passed to map, got: %v", errs)
	}
}

func TestPureFuncReturnsEffectFuncAsValue(t *testing.T) {
	t.Parallel()
	// A function may hand out a function that has effects, if its type says so.
	_, errs := check(t, `
effect fn helper(a Int) Int {
  print(a)
  a
}
fn user() effect fn(Int) Int {
  helper
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestPureFuncReferencesPureFuncAsValue(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn inc(a Int) Int {
  a + 1
}
fn user(a Int) Int {
  f := inc
  a
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors for pure function referenced as value: %v", errs)
	}
}

// `x = ...` on a name that is already bound declares a new one rather than
// assigning, so inside a block it shadows the outer binding and leaves it
// untouched. That used to pass the checker and produce Go that either did
// nothing useful or failed to compile with "declared and not used", so it is
// now reported directly.
func TestImplicitReassignmentInBlockIsRejected(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
total := 0
if true {
  total = total + 1
}
print(total)
`)
	if len(errs) == 0 {
		t.Fatal("expected an error for reassigning an outer binding")
	}
	if !strings.Contains(errs[0].Message, "cannot be reassigned") {
		t.Errorf("expected a reassignment error, got %q", errs[0].Message)
	}
}

func TestImplicitReassignmentInsideFunctionIsRejected(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn tally(n Int) Int {
  total := 0
  if true {
    total = total + 1
  }
  total
}
`)
	if len(errs) == 0 {
		t.Fatal("expected an error for reassigning an outer binding")
	}
}

// Declaring a fresh name in an inner scope is not a reassignment. Whisker
// writes it with :=; a fresh name written with = is refused by the parser,
// which says what to write.
func TestImplicitDeclarationOfNewNameIsAllowed(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
total := 0
if true {
  running := total + 1
  print(running)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	_, perrs := whisker.Parse("total := 0\nif true {\n  running = total + 1\n  print(running)\n}\n", "test.wsk")
	if len(perrs) == 0 || !strings.Contains(perrs[0].Error(), "running = ... is not a binding; write running := ...") {
		t.Errorf("a fresh name written with = got %v, want the parser to point at :=", perrs)
	}
}

// An explicit := declaration still shadows, which is a deliberate act rather
// than a mistaken assignment.
func TestExplicitShadowingIsAllowed(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
total := 0
if true {
  total := 2
  print(total)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// () is the unit value and is not "missing": only a unit compares with it, and
// a value Go or JSON handed back (of any type) may be asked.
func TestCompareAgainstUnit(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`x := ()
same := x == ()`,
		`import go "os"
x := os.getenv("HOME")
same := x == ()`,
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("unexpected errors for %q: %v", src, errs)
		}
	}
	for _, src := range []string{
		`x := "cat"
missing := x == ()`,
		`x := 42
present := () != x`,
	} {
		if _, errs := check(t, src); !hasError(errs, "Cannot compare") {
			t.Errorf("%q: expected Cannot compare, got %v", src, errs)
		}
	}
}

func TestCompareMismatchedTypesStillErrors(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `bad := 1 == "one"`)
	if len(errs) == 0 {
		t.Fatal("expected a type error comparing Int and String")
	}
	if !strings.Contains(errs[0].Error(), "Cannot compare") {
		t.Errorf("expected a Cannot compare error, got %v", errs[0])
	}
}

// hasError reports whether any error's message contains want.
func hasError(errs []*checker.TypeError, want string) bool {
	for _, e := range errs {
		if strings.Contains(e.Message, want) {
			return true
		}
	}
	return false
}

// A Go import path can end in something that is not a name a program can
// write. Rather than invent one, the program is asked to name it.
func TestGoImportThatCannotBeNamed(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `import go "github.com/aws/aws-sdk-go-v2"`)

	if len(errs) == 0 {
		t.Fatal("got no errors, want one asking for a name")
	}
	if !strings.Contains(errs[0].Error(), "give it a name") {
		t.Errorf("says %q, want it to say what to do about it", errs[0])
	}
}

// Given a name, the same path is fine.
func TestGoImportNamedWithATag(t *testing.T) {
	t.Parallel()
	if _, errs := check(t, `import go aws "github.com/aws/aws-sdk-go-v2"`); len(errs) > 0 {
		t.Errorf("got %v, want no errors", errs)
	}
}

// Two imports cannot share one name, however each came by it.
func TestGoImportsThatCollide(t *testing.T) {
	t.Parallel()
	_, errs := check(t, "import go \"net/url\"\nimport go \"example.com/url\"")

	if len(errs) == 0 {
		t.Fatal("got no errors, want one about the name being taken")
	}
	if !strings.Contains(errs[0].Error(), "url") {
		t.Errorf("says %q, want it to name the name", errs[0])
	}
}

// Which declaration a name reaches is settled by the scope it was written in.
// A local holding a function has the same type as the function it shadows, so
// the type cannot say which is which and the resolution is recorded instead.
func TestWhichDeclarationANameReaches(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
fn double(n Int) Int { n * 2 }
fn shadowed() List {
    double := fn(x) { x + 100 }
    map([1, 2], double)
}
print(map([1, 2], double))
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}

	var reaching, taken int
	for node := range info.ExprTypes {
		id, isIdent := node.(*ast.Ident)
		if !isIdent || id.Name != "double" {
			continue
		}
		if info.FuncRefs[id] {
			reaching++
			continue
		}
		taken++
	}
	if reaching != 1 || taken != 1 {
		t.Errorf("%d occurrences reach the function and %d were taken over, want 1 of each", reaching, taken)
	}
}

// A call through a name a local took over is checked against what the local
// is. Checking it against the function it shadows would refuse a call that is
// perfectly good — here, one that takes two arguments where the top-level
// function takes one.
func TestACallThroughALocalIsCheckedAgainstTheLocal(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn greet(who String) String { "hi " + who }
fn shadowed() String {
    greet := fn(a, b) { a + "/" + b }
    greet("x", "y")
}
print(shadowed())
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// And a call that still reaches the top-level function is checked against it.
func TestACallThatReachesTheFunctionIsStillChecked(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn greet(who String) String { "hi " + who }
print(greet("x", "y"))
`)
	if len(errs) == 0 {
		t.Fatal("expected an error for too many arguments, got none")
	}
}

// A name a local took over reaches no top-level function, so what the function
// it shadows does is not the local's business. A pure body may call a pure
// local of its own even where an impure function shares the name.
func TestAPureBodyMayCallAPureLocalThatShadowsAnImpureFunction(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
effect fn helper(x Int) Int {
    print("side effect")
    x + 1
}
fn adds(n Int) Int {
    helper := fn(x) { x + 1 }
    helper(n)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// What the guard is for is untouched: an impure function reached by its own
// name is still refused, wherever it is written. A name in a range pattern is
// an expression like any other.
func TestAPureBodyStillRefusesAnImpureFunction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		says string
	}{
		{"called", "impure(n)", "cannot call impure, which has side effects"},
		{"referenced as a value", "map([n], impure)[0]", "cannot call map with a function that has side effects"},
		{"called in a range pattern", "match n {\n    1..impure(2) => 1\n    _ => 0\n}", "cannot call impure, which has side effects"},
		{"inside a nested function", "fn inner(k Int) Int { impure(k) }\n    inner(n)", "function inner is pure, so it cannot call impure, which has side effects"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := check(t, `
effect fn impure(x Int) Int {
    print("side effect")
    x + 1
}
fn bad(n Int) Int {
    `+tt.body+`
}
`)
			if len(errs) == 0 {
				t.Fatal("expected an error, got none")
			}
			found := false
			for _, e := range errs {
				if contains(e.Message, tt.says) {
					found = true
				}
			}
			if !found {
				t.Errorf("expected %q, got: %v", tt.says, errs)
			}
		})
	}
}

// A builtin named rather than called has to be told apart from a local that
// took its name, and the type cannot say which is which: a local holding a
// function of one argument looks exactly like `upper`. The scope it was
// written in settles it, so the checker records the occurrences that still
// reach the builtin.
func TestWhichOccurrencesReachABuiltin(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
fn shadowed() List {
    upper := fn(s) { s + "!" }
    map(["a", "b"], upper)
}
print(map(["a", "b"], upper))
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}

	var reaching, taken int
	for node := range info.ExprTypes {
		id, isIdent := node.(*ast.Ident)
		if !isIdent || id.Name != "upper" {
			continue
		}
		if info.BuiltinRefs[id] {
			reaching++
			continue
		}
		taken++
	}
	if reaching != 1 || taken != 1 {
		t.Errorf("%d occurrences reach the builtin and %d were taken over, want 1 of each", reaching, taken)
	}
}

// A bare reference to an impure builtin handed to map is an effect call of
// map: print still gets invoked.
func TestAPureBodyRefusesAnImpureBuiltinReferencedAsAValue(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn bad(xs List) List {
    map(xs, print)
}
`)
	if len(errs) == 0 {
		t.Fatal("expected an error, got none")
	}
	if !strings.Contains(errs[0].Message, "cannot call map with a function that has side effects") {
		t.Errorf("got %q, want it to name print as impure", errs[0].Message)
	}
}

// A pure builtin named as a value is fine.
func TestAPureBodyMayReferenceAPureBuiltinAsAValue(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn ok(xs List) List {
    map(xs, upper)
}
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

// A top-level binding is hoisted to package scope, so a function written
// above it can still read it once it runs — the same rule #136 documented for
// a top-level function is true for any top-level name, builtin-shaped or not.
// bound() alone cannot see this, because it only reflects the scope stack at
// the point checking has reached, not what the pre-pass already knows.
func TestATopLevelBindingWrittenBelowStillShadowsABuiltin(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
fn f() List {
    map(["a"], upper)
}
upper := fn(s) { s + "!" }
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	for node := range info.ExprTypes {
		id, isIdent := node.(*ast.Ident)
		if !isIdent || id.Name != "upper" {
			continue
		}
		if info.BuiltinRefs[id] {
			t.Errorf("expected the later top-level binding to shadow the builtin, but it was recorded as reaching upper")
		}
	}
}

func TestTypeErrorUsesPositionPrefix(t *testing.T) {
	t.Parallel()
	e := &checker.TypeError{Pos: token.Position{Line: 3, Column: 7}, Message: "boom"}
	if got, want := e.Error(), e.Pos.String()+": error: boom"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// A parameter named as a property is named is not the property: what is said
// of calling it is what is said of any function with effects.
func TestAShadowingNameIsNotSaidToBeKeptForTheRunner(t *testing.T) {
	const src = "fn propHolds(n Int) Bool { n == n }\n" +
		"fn use(propHolds effect fn(Int) Bool, n Int) Bool {\n  propHolds(n)\n}\n" +
		"fn each(propHolds effect fn(Int) Bool) List[Bool] {\n  map([1], propHolds)\n}\n"
	prog, perrs := whisker.Parse(src, "p.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	_, errs := checker.New().Check(prog)
	if len(errs) != 2 {
		t.Fatalf("errors %v, want 2", errs)
	}
	for _, e := range errs {
		if contains(e.Message, "kept for what the test runner calls") {
			t.Error(e.Message)
		}
	}
}

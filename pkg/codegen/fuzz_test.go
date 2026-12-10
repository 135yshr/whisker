package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
)

// generateFuzz runs the fuzz generator the way the compiler does, with the
// checker's type information in place.
func generateFuzz(t *testing.T, input string) (helpers, tests string) {
	t.Helper()
	prog, ti := check(t, input, "test.wsk", checker.WithTestFile())
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	g.SetTypeInfo(ti)
	helpers, tests, _, err := g.GenerateFuzz(prog)
	if err != nil {
		t.Fatal(err)
	}
	return helpers, tests
}

const fuzzSource = `fn half(x Int) Int {
  x / 2
}

fn fuzzHalfRoundTrip(x Int) {
  seed(1)
  assertEq(half(x) * 2, x)
}
`

// The body of a fuzz target ends its statements with `return __f` for a
// Furball, so it cannot be generated into the f.Fuzz closure, which returns
// nothing. It gets a function of its own instead.
func TestFuzzBodyIsAFunctionOfItsOwn(t *testing.T) {
	helpers, tests := generateFuzz(t, fuzzSource)

	if !strings.Contains(helpers, "func fuzzHalfRoundTrip(x meow.Value) meow.Value {") {
		t.Errorf("expected a boxed body function, got:\n%s", helpers)
	}
	if strings.Contains(tests, "return __f") {
		t.Errorf("a Furball returned from inside the f.Fuzz closure would not compile, got:\n%s", tests)
	}
}

// A Furball reaching the closure is what the fuzzer was run to find, so it
// fails the case, naming both the assertion and the input that provoked it.
func TestAFuzzFailureIsRaisedOnTheTestingT(t *testing.T) {
	_, tests := generateFuzz(t, fuzzSource)

	if !strings.Contains(tests, "meow.IsErr(__f)") {
		t.Errorf("expected the closure to call the body and inspect its answer, got:\n%s", tests)
	}
	if !strings.Contains(tests, `__t.Fatalf("Hiss! fuzzHalfRoundTrip(x=%#v) failed, nya~: %s", x_raw, meow.TryError(__f).String())`) {
		t.Errorf("expected a failure naming the target, the input and the message, got:\n%s", tests)
	}
}

// The testing.T is named __t, so that a fuzz parameter called `t` shadows
// nothing the failure report needs.
func TestAFuzzParameterMayBeCalledT(t *testing.T) {
	_, tests := generateFuzz(t, `fn fuzzShadow(t Int) {
  seed(1)
  assert(t == t)
}
`)

	if !strings.Contains(tests, "func(__t *testing.T, t_raw int64)") {
		t.Errorf("expected the testing.T to be named __t, got:\n%s", tests)
	}
	if !strings.Contains(tests, "__t.Fatalf(") {
		t.Errorf("expected the failure to be raised on __t, got:\n%s", tests)
	}
}

// Naming the handle __t only moves the collision if nothing checks for it: a
// parameter is converted with := in the closure's own scope, so a target
// taking one called __t would redeclare the handle rather than shadow it.
func TestAFuzzParameterMayBeCalledLikeTheHandle(t *testing.T) {
	_, tests := generateFuzz(t, `fn fuzzShadow(__t Int) {
  seed(1)
  assert(__t == __t)
}
`)

	if !strings.Contains(tests, "func(__t_ *testing.T, __t_raw int64)") {
		t.Errorf("expected the testing.T to step aside for the parameter, got:\n%s", tests)
	}
	if !strings.Contains(tests, "__t_.Fatalf(") {
		t.Errorf("expected the failure to be raised on the renamed handle, got:\n%s", tests)
	}
	if strings.Contains(tests, "__t := ") && !strings.Contains(tests, "__t := meow.") {
		t.Errorf("expected the parameter's own conversion to keep the name, got:\n%s", tests)
	}
}

// Go's testing package answers a fuzz target it cannot feed with a panic and
// a stack, which says nothing about the .wsk file that caused it.
func TestAFuzzTargetWithoutParametersIsRefused(t *testing.T) {
	prog := parseWhisker(t, `fn fuzzNothing() {
  assert(1 == 1)
}
`)
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	_, _, _, err := g.GenerateFuzz(prog)
	if err == nil {
		t.Fatal("expected a fuzz target with no parameters to be refused")
	}
	if !strings.Contains(err.Error(), "fuzzNothing takes no parameters") {
		t.Errorf("expected the error to name the target, got: %v", err)
	}
}

// A package imported for a fuzz target and used nowhere else is imported by the
// file that holds the bodies, and by no other: an import the test file never
// mentions would not compile.
func TestAPackageUsedOnlyByAFuzzBodyIsImportedWhereTheBodyIs(t *testing.T) {
	helpers, tests := generateFuzz(t, `import go "os"

fn fuzzReads(name String) {
  seed("nope")
  text := os.getenv(name)
  assert(len(text) >= 0)
}
`)

	if !strings.Contains(helpers, `go_os "os"`) {
		t.Errorf("expected the os package to be imported beside the body, got:\n%s", helpers)
	}
	if strings.Contains(tests, "go_os") {
		t.Errorf("the test file neither uses nor should import the os package, got:\n%s", tests)
	}
}

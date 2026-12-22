package interpreter

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// run runs a Whisker source as the playground does, and answers what it
// printed. Any parse, check or run error fails the test.
func run(t *testing.T, source string) string {
	t.Helper()
	out, err := runErr(t, source)
	if err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	return out
}

// runErr runs source and answers with what it printed and the error it ended
// with, if any. The run has to finish before the buffer is read: a return
// statement evaluates its operands left to right, so returning buf.String()
// beside the call would hand back the buffer as it was before the program ran.
func runErr(t *testing.T, source string) (string, error) {
	t.Helper()
	prog := parseForTest(t, source)
	ti, checkErrs := checker.New().Check(prog)
	if len(checkErrs) > 0 {
		t.Fatalf("checker errors: %v", checkErrs)
	}
	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	err := interp.RunSafe(prog)
	return buf.String(), err
}

// runError runs a program that is expected to fail, and answers the failure's
// text.
func runError(t *testing.T, source string) string {
	t.Helper()
	prog := parseForTest(t, source)
	// Checker errors intentionally ignored — some error tests may have type issues
	ti, _ := checker.New().Check(prog)

	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	err := interp.RunSafe(prog)
	if err == nil {
		t.Fatal("expected error but got none")
	}
	return err.Error()
}

func TestHelloWorld(t *testing.T) {
	t.Parallel()
	got := run(t, `print("Hello, World!")`)
	if got != "Hello, World!\n" {
		t.Errorf("got %q, want %q", got, "Hello, World!\n")
	}
}

func TestPrintMultipleArgs(t *testing.T) {
	t.Parallel()
	got := run(t, `print("hello", "world")`)
	if got != "hello world\n" {
		t.Errorf("got %q, want %q", got, "hello world\n")
	}
}

func TestIntLiterals(t *testing.T) {
	t.Parallel()
	got := run(t, `print(42)`)
	if got != "42\n" {
		t.Errorf("got %q, want %q", got, "42\n")
	}
}

func TestFloatLiterals(t *testing.T) {
	t.Parallel()
	got := run(t, `print(3.14)`)
	if got != "3.14\n" {
		t.Errorf("got %q, want %q", got, "3.14\n")
	}
}

func TestBoolLiterals(t *testing.T) {
	t.Parallel()
	got := run(t, "print(true)\nprint(false)")
	if got != "true\nfalse\n" {
		t.Errorf("got %q", got)
	}
}

func TestUnitLiteral(t *testing.T) {
	t.Parallel()
	got := run(t, `print(())`)
	if got != "()\n" {
		t.Errorf("got %q, want %q", got, "()\n")
	}
}

func TestVariable(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 10
print(x)
`)
	if strings.TrimSpace(got) != "10" {
		t.Errorf("got %q", got)
	}
}

func TestArithmetic(t *testing.T) {
	t.Parallel()
	got := run(t, `
a := 10
b := 3
print(a + b)
print(a - b)
print(a * b)
print(a / b)
print(a % b)
`)
	expected := "13\n7\n30\n3\n1\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestComparison(t *testing.T) {
	t.Parallel()
	got := run(t, `
print(3 < 5)
print(5 > 3)
print(3 == 3)
print(3 != 4)
print(3 <= 3)
print(3 >= 3)
`)
	expected := "true\ntrue\ntrue\ntrue\ntrue\ntrue\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestUnaryOps(t *testing.T) {
	t.Parallel()
	got := run(t, `
print(-5)
print(!true)
print(!false)
`)
	expected := "-5\nfalse\ntrue\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestLogicalShortCircuit(t *testing.T) {
	t.Parallel()
	got := run(t, `
print(true && false)
print(false && true)
print(true || false)
print(false || true)
`)
	expected := "false\nfalse\ntrue\ntrue\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestIfStmt(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 10
if x > 5 {
    print("big")
} else {
    print("small")
}
`)
	if strings.TrimSpace(got) != "big" {
		t.Errorf("got %q", got)
	}
}

func TestIfElse(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 2
if x > 5 {
    print("big")
} else {
    print("small")
}
`)
	if strings.TrimSpace(got) != "small" {
		t.Errorf("got %q", got)
	}
}

func TestFunction(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn add(a Int, b Int) Int {
    a + b
}
print(add(3, 4))
`)
	if strings.TrimSpace(got) != "7" {
		t.Errorf("got %q", got)
	}
}

func TestRecursion(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn factorial(n Int) Int {
    if n <= 1 {
        1
    } else {
        n * factorial(n - 1)
    }
}
print(factorial(5))
`)
	if strings.TrimSpace(got) != "120" {
		t.Errorf("got %q", got)
	}
}

func TestFibonacci(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn fib(n Int) Int {
    if n <= 1 {
        n
    } else {
        fib(n - 1) + fib(n - 2)
    }
}
print(fib(10))
`)
	if strings.TrimSpace(got) != "55" {
		t.Errorf("got %q", got)
	}
}

func TestLambda(t *testing.T) {
	t.Parallel()
	got := run(t, `
double := fn(x Int) { x * 2 }
print(double(5))
`)
	if strings.TrimSpace(got) != "10" {
		t.Errorf("got %q", got)
	}
}

func TestClosure(t *testing.T) {
	t.Parallel()
	got := run(t, `
count := 0
c := fn() { count + 1 }
print(c())
`)
	if strings.TrimSpace(got) != "1" {
		t.Errorf("got %q", got)
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	got := run(t, `
xs := [1, 2, 3]
print(xs)
print(xs[0])
print(xs[2])
print(len(xs))
`)
	expected := "[1, 2, 3]\n1\n3\n3\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestListOps(t *testing.T) {
	t.Parallel()
	got := run(t, `
xs := [1, 2, 3, 4, 5]
doubled := map(xs, fn(x Int) { x * 2 })
print(doubled)
evens := filter(xs, fn(x Int) { x % 2 == 0 })
print(evens)
sum := fold(xs, 0, fn(acc Int, x Int) { acc + x })
print(sum)
`)
	expected := "[2, 4, 6, 8, 10]\n[2, 4]\n15\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestHeadTail(t *testing.T) {
	t.Parallel()
	got := run(t, `
xs := [10, 20, 30]
print(unwrapOr(head(xs), 0))
print(tail(xs))
`)
	expected := "10\n[20, 30]\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestAppendList(t *testing.T) {
	t.Parallel()
	got := run(t, `
xs := [1, 2]
ys := append(xs, 3)
print(ys)
`)
	if strings.TrimSpace(got) != "[1, 2, 3]" {
		t.Errorf("got %q", got)
	}
}

func TestStringConcat(t *testing.T) {
	t.Parallel()
	got := run(t, `
a := "hello"
b := " world"
print(a + b)
`)
	if strings.TrimSpace(got) != "hello world" {
		t.Errorf("got %q", got)
	}
}

func TestConversions(t *testing.T) {
	t.Parallel()
	got := run(t, `
print(truncate(3.14))
print(toFloat(42))
print(toString(123))
`)
	expected := "3\n42\n123\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestPipe(t *testing.T) {
	t.Parallel()
	got := run(t, `
xs := [1, 2, 3]
result := xs |> map(fn(x Int) { x * 10 })
print(result)
`)
	if strings.TrimSpace(got) != "[10, 20, 30]" {
		t.Errorf("got %q", got)
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 3
result := match x {
    1 => "one"
    2 => "two"
    3 => "three"
    _ => "other"
}
print(result)
`)
	if strings.TrimSpace(got) != "three" {
		t.Errorf("got %q", got)
	}
}

func TestMatchRange(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 15
result := match x {
    1..10 => "small"
    11..20 => "medium"
    _ => "large"
}
print(result)
`)
	if strings.TrimSpace(got) != "medium" {
		t.Errorf("got %q", got)
	}
}

func TestMatchWildcard(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 999
result := match x {
    1 => "one"
    _ => "other"
}
print(result)
`)
	if strings.TrimSpace(got) != "other" {
		t.Errorf("got %q", got)
	}
}

func TestStruct(t *testing.T) {
	t.Parallel()
	got := run(t, `
type Cat struct {
    name String
    age Int
}
c := Cat("Tama", 3)
print(c.name)
print(c.age)
`)
	expected := "Tama\n3\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestNewType(t *testing.T) {
	t.Parallel()
	got := run(t, `
type UserId Int
id := UserId(42)
print(id.value)
`)
	if strings.TrimSpace(got) != "42" {
		t.Errorf("got %q", got)
	}
}

func TestAnErrAtTheTopLevelIsAnError(t *testing.T) {
	t.Parallel()
	errMsg := runError(t, `Err("something went wrong")?`)
	if !strings.Contains(errMsg, "error:") {
		t.Errorf("expected an error: message, got %q", errMsg)
	}
}

func TestFetchUnsupported(t *testing.T) {
	t.Parallel()
	errMsg := runError(t, `import "file"`)
	if !strings.Contains(errMsg, "not supported") {
		t.Errorf("expected unsupported error, got %q", errMsg)
	}
}

// A Go package is as out of reach here as one of the language's own, there being no Go
// toolchain in the playground. Whichever was written, the message says so and
// says it back the way the program wrote it.
func TestFetchUnsupportedSaysWhatWasWritten(t *testing.T) {
	t.Parallel()
	tests := []struct {
		source string
		want   string
	}{
		{`import "file"`, `import "file"`},
		{`import f "file"`, `import f "file"`},
		{`import go "net/url"`, `import go "net/url"`},
		{`import go u "net/url"`, `import go u "net/url"`},
		{`import go "net/url@v1.2.3"`, `import go "net/url@v1.2.3"`},
		{`import go u "net/url@v1.2.3"`, `import go u "net/url@v1.2.3"`},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			t.Parallel()
			errMsg := runError(t, tt.source)
			if !strings.Contains(errMsg, tt.want) {
				t.Errorf("says %q, want it to name %q", errMsg, tt.want)
			}
			if !strings.Contains(errMsg, "not supported") {
				t.Errorf("says %q, want it to say it is not supported", errMsg)
			}
		})
	}
}

func TestStepLimit(t *testing.T) {
	t.Parallel()
	prog := parseForTest(t, `
fn loop() {
    loop()
}
loop()
`)
	ti, _ := checker.New().Check(prog)

	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	interp.SetStepLimit(1000)
	err := interp.RunSafe(prog)
	if err == nil {
		t.Fatal("expected step limit error")
	}
	if !strings.Contains(err.Error(), "step limit") {
		t.Errorf("expected step limit error, got %q", err.Error())
	}
}

func TestFizzBuzz(t *testing.T) {
	t.Parallel()
	got := run(t, `
each(range(1, 16), fn(i) {
    if i % 15 == 0 {
        print("FizzBuzz")
    } else {
        if i % 3 == 0 {
            print("Fizz")
        } else {
            if i % 5 == 0 {
                print("Buzz")
            } else {
                print(i)
            }
        }
    }
})
`)
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 15 {
		t.Fatalf("expected 15 lines, got %d: %q", len(lines), got)
	}
	if lines[0] != "1" {
		t.Errorf("line 1: got %q", lines[0])
	}
	if lines[2] != "Fizz" {
		t.Errorf("line 3: got %q", lines[2])
	}
	if lines[4] != "Buzz" {
		t.Errorf("line 5: got %q", lines[4])
	}
	if lines[14] != "FizzBuzz" {
		t.Errorf("line 15: got %q", lines[14])
	}
}

func TestMapLiteral(t *testing.T) {
	t.Parallel()
	got := run(t, `
m := {"name": "Tama", "color": "white"}
print(m["name"])
print(m["color"])
`)
	expected := "Tama\nwhite\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestFirstClassFunction(t *testing.T) {
	t.Parallel()
	got := run(t, `
double := fn(n Int) { n * 2 }
result := double(5)
print(result)
`)
	if strings.TrimSpace(got) != "10" {
		t.Errorf("got %q", got)
	}
}

func TestNestedFunction(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn outer(x Int) Int {
    fn inner(y Int) Int {
        x + y
    }
    inner(10)
}
print(outer(5))
`)
	if strings.TrimSpace(got) != "15" {
		t.Errorf("got %q", got)
	}
}

func TestPipeChain(t *testing.T) {
	t.Parallel()
	got := run(t, `
xs := [1, 2, 3, 4, 5]
result := xs |> filter(fn(x Int) { x > 2 }) |> map(fn(x Int) { x * 10 })
print(result)
`)
	if strings.TrimSpace(got) != "[30, 40, 50]" {
		t.Errorf("got %q", got)
	}
}

// Indexing is shared with the transpiler through rt.Index, so the
// interpreter that backs the WASM playground must agree with compiled output.
func TestIndexLiteralSubscript(t *testing.T) {
	t.Parallel()
	got := run(t, `
nums := [10, 20, 30]
print(nums[0])
print(nums[2])
i := 1
print(nums[i])
print(nums[i + 1])
`)
	expected := "10\n30\n20\n30\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestIndexChained(t *testing.T) {
	t.Parallel()
	got := run(t, `
data := {"items": [1, 2, 3], "inner": {"value": 7}}
print(data["items"][1])
print(data["inner"]["value"])
grid := [[1, 2], [3, 4]]
print(grid[1][0])
`)
	expected := "2\n7\n3\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func TestIndexMapMissingKey(t *testing.T) {
	t.Parallel()
	err := runExpectingFailure(t, `
m := {"name": "Tama"}
print(m["owner"])
`)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("got %v, want a defect naming the missing key", err)
	}
}

func TestGetGivesAnOption(t *testing.T) {
	t.Parallel()
	got := run(t, `
m := {"name": "Tama"}
print(get(m, "name"))
print(get(m, "owner"))
print(unwrapOr(get(m, "owner"), "none"))
`)
	if want := "Some(Tama)\nNone\nnone\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUnitInEveryPlaceThatHasNoValue(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn quiet() { x := 1 }
print(quiet())
print(print("a"))
print(if false { print("never") })
print(fn() { }())
print(each([1], fn(x) { x }))
print(() == ())
print([()])
`)
	if want := "()\na\n()\n()\n()\n()\ntrue\n[()]\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Lambda bodies may be statement blocks, not just single expressions.
func TestLambdaBlockBody(t *testing.T) {
	t.Parallel()
	got := run(t, `
classify := fn(n) { if n > 10 { "big" } else { "small" } }
print(classify(5))
print(classify(50))
`)
	if got != "small\nbig\n" {
		t.Errorf("got %q, want %q", got, "small\nbig\n")
	}
}

// A trailing expression statement is the result, the same way the
// single-expression form yields its value.
func TestLambdaBlockTrailingExpr(t *testing.T) {
	t.Parallel()
	got := run(t, `
area := fn(w, h) {
  a := w * h
  a + 1
}
print(area(3, 4))
`)
	if strings.TrimSpace(got) != "13" {
		t.Errorf("got %q, want %q", got, "13")
	}
}

func TestLambdaSingleExpressionBodyUnchanged(t *testing.T) {
	t.Parallel()
	got := run(t, `
double := fn(x Int) { x * 2 }
print(double(21))
`)
	if strings.TrimSpace(got) != "42" {
		t.Errorf("got %q, want %q", got, "42")
	}
}

// String builtins must behave the same on the interpreter that backs the
// WASM playground as they do in compiled output.
func TestStringBuiltins(t *testing.T) {
	t.Parallel()
	got := run(t, `
s := "hello,world,tama"
print(contains(s, "world"))
print(indexOf(s, "world"))
print(indexOf(s, "dog"))
print(split(s, ","))
print(join(split(s, ","), " / "))
print(slice(s, 0, 5))
print(slice(s, -4, 16))
`)
	expected := "true\n6\n-1\n[hello, world, tama]\nhello / world / tama\nhello\ntama\n"
	if got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

// fn() {} has an empty block body, which must yield () rather than being
// mistaken for an expression body.
func TestLambdaEmptyBlockBody(t *testing.T) {
	t.Parallel()
	got := run(t, `
nothing := fn() { }
print(nothing())
`)
	if got != "()\n" {
		t.Errorf("got %q, want %q", got, "()\n")
	}
}

// A lambda parameter shadows an outer binding of the same name.
func TestLambdaParamShadowsOuter(t *testing.T) {
	t.Parallel()
	got := run(t, `
x := 100
bump := fn(x) { x + 1 }
print(bump(5))
print(x)
`)
	if got != "6\n100\n" {
		t.Errorf("got %q, want %q", got, "6\n100\n")
	}
}

// each walks whatever list it is given, whose type the checker may not know:
// the call of a builtin, or a lookup in a dict.
func TestEachOverUntypedListExpressions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"append", `each(append(["a"], "b"), fn(w) { print(w) })`, "a\nb\n"},
		{"map", `each(map(["a"], fn(x) { x + x }), fn(w) { print(w) })`, "aa\n"},
		{"filter", `each(filter(["a", "bb"], fn(x) { len(x) > 1 }), fn(w) { print(w) })`, "bb\n"},
		{"tail", `each(tail(["x", "y"]), fn(w) { print(w) })`, "y\n"},
		{"a list inside a dict", `c := {"h": ["p", "q"]}
each(c["h"], fn(w) { print(w) })`, "p\nq\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := run(t, tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Escapes are decoded by the parser, so both backends see the same string.
func TestStringEscapesAreDecoded(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"newline", `print("a\nb")`, "a\nb\n"},
		{"tab length", `print(len("\t"))`, "1\n"},
		{"double quote", `print("{\"n\": 1}")`, "{\"n\": 1}\n"},
		{"backslash", `print("C:\\tmp")`, "C:\\tmp\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := run(t, tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Top-level bindings are visible inside functions. The interpreter has always
// put them in the global environment; the compiler used to make them locals of
// the wrapper that runs the program, so a function could not see them at all.
func TestGlobalBindingsVisibleInFunctions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"read a global", `limit := 5
fn under(n Int) Bool { n < limit }
print(under(3))`, "true\n"},
		{"parameter shadows the global", `limit := 5
fn shadow(limit Int) Int { limit }
print(shadow(99))`, "99\n"},
		{"walk a global list", `hosts := ["h1", "h2"]
effect fn show() Int {
  each(hosts, fn(h) { print(h) })
  len(hosts)
}
print(show())`, "h1\nh2\n2\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := run(t, tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Reaching a top-level binding from a function that runs before the binding
// does is a mistake, and both backends have to name it the same way — as a
// binding not there yet, not as an undefined name (#161).
func TestGlobalBindingBeforeItIsBound(t *testing.T) {
	t.Parallel()
	got := runError(t, `fn f() Int { truncate(limit) }
print(f())
limit := 5`)
	if !strings.Contains(got, "limit is used before it is bound") {
		t.Errorf("got %q, want it to name the unbound variable", got)
	}
}

// `&&` and `||` take bools and give one. An operand whose type is unknown stays
// boxed rather than being read as the other side's Go type, and what it holds
// is tested when it is used.
func TestLogicalOperandsAreBools(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"comparison on the left of and", `fn either(flag Bool) Bool {
  m := {"x": "yes"}
  m["x"] != "" && flag
}
print(either(true))`, "true\n"},
		{"and gives a bool", `a := true
print(a && false)`, "false\n"},
		{"empty string compared on the left of or", `fn fallback(flag Bool) Bool {
  m := {"x": ""}
  m["x"] == "" || flag
}
print(fallback(true))`, "true\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := run(t, tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Where the checker cannot see what a condition is, the run does not take a
// string, a number or a list for a bool: it is a defect.
func TestAConditionThatIsNotABoolIsADefect(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, src string }{
		{"and", "m := {\"x\": \"yes\"}\nprint(m[\"x\"] && true)"},
		{"or", "m := {\"x\": 1}\nprint(m[\"x\"] || true)"},
		{"not", "m := {\"x\": 1}\nprint(!m[\"x\"])"},
		{"if", "m := {\"x\": 1}\nif m[\"x\"] { print(1) }"},
		{"guard", "m := {\"x\": 1}\nprint(match 1 { _ if m[\"x\"] => 1, _ => 2 })"},
		{"right of and", "m := {\"x\": 1}\nprint(true && m[\"x\"])"},
		{"assert", "m := {\"x\": 1}\nassert(m[\"x\"])"},
		{"assertNot", "m := {\"x\": 1}\nassertNot(m[\"x\"])"},
		{"a requires clause", "m := {\"x\": 1}\nfn f(n Int) Int\n  requires m[\"x\"]\n{\n  n\n}\nprint(f(1))"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := runErr(t, tt.src)
			if err == nil || !strings.Contains(err.Error(), "condition must be bool, got Int") && !strings.Contains(err.Error(), "condition must be bool, got String") {
				t.Errorf("got %v, want a defect naming the condition", err)
			}
		})
	}
}

// keys lists a dict's keys in sorted order, and the value of each is one
// lookup away. Both backends use the same runtime function, so they agree on
// the order.
func TestDictKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"keys in sorted order", `m := {"b": 2, "a": 1}
each(keys(m), fn(k) { print(k) })`, "a\nb\n"},
		{"key and value", `m := {"b": 2, "a": 1}
each(keys(m), fn(k) { print(k + "=" + toString(m[k])) })`, "a=1\nb=2\n"},
		{"length", `print(len({"a": 1, "b": 2}))`, "2\n"},
		{"empty dict", `each(keys({}), fn(k) { print(k) })
print("done")`, "done\n"},
		{"dict from a call", `fn settings() Dict { {"x": 1} }
each(keys(settings()), fn(k) { print(k) })`, "x\n"},
		{"nested dict", `t := {"outer": {"inner": "leaf"}}
each(keys(t["outer"]), fn(k) { print(k) })`, "inner\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := run(t, tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// The text, list and number helpers, so the playground answers as the
// compiler does.
func TestTextAndListHelpers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"upper", `print(upper("cat"))`, "CAT\n"},
		{"toBytes", `print(toBytes("aé"))`, "[97, 195, 169]\n"},
		{"toBytes of empty", `print(toBytes(""))`, "[]\n"},
		{"lower", `print(lower("CAT"))`, "cat\n"},
		{"trim", `print("[" + trim("  cat  ") + "]")`, "[cat]\n"},
		{"replace", `print(replace("a-b", "-", "+"))`, "a+b\n"},
		{"pad right", `print("[" + pad("ab", 4) + "]")`, "[ab  ]\n"},
		{"pad left", `print("[" + pad("ab", 0 - 4) + "]")`, "[  ab]\n"},
		{"pad leaves a wide string whole", `print(pad("abcdef", 2))`, "abcdef\n"},
		{"sort numbers", `print(sort([3, 1, 2]))`, "[1, 2, 3]\n"},
		{"sort strings", `print(sort(["pear", "apple"]))`, "[apple, pear]\n"},
		{"reverse", `print(reverse([1, 2, 3]))`, "[3, 2, 1]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := run(t, tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// exit ends the run where it was called. The playground has no process to hand
// a status to, so the run simply stops and keeps whatever was printed on the
// way — which is the part a reader of the playground can still use.
func TestExitStopsTheProgram(t *testing.T) {
	t.Parallel()
	got := run(t, `
print("before")
exit(3)
print("after")
`)
	if got != "before\n" {
		t.Errorf("got %q, want %q", got, "before\n")
	}
}

func TestExitReportsItsStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		source string
		want   int
	}{
		{"a status", `exit(3)`, 3},
		{"no argument means success", `exit()`, 0},
		// A run that reached the end on its own succeeded, as a process that
		// ran out of statements does.
		{"never exited", `print("done")`, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			interp, _, prog := interpFor(t, tt.source)
			if err := interp.RunSafe(prog); err != nil {
				t.Fatalf("runtime error: %v", err)
			}
			if got := interp.ExitCode(); got != tt.want {
				t.Errorf("exit code %d, want %d", got, tt.want)
			}
		})
	}
}

// A status no process could report is a misuse of exit, a defect, exactly as
// it is in a compiled program — and nothing ends the way it asked to.
func TestExitRefusesAStatusAProcessCannotReport(t *testing.T) {
	t.Parallel()
	out, err := runErr(t, `
print("before")
print(exit(300))
print("still running")
`)
	if out != "before\n" {
		t.Errorf("printed %q", out)
	}
	if err == nil || !strings.Contains(err.Error(), "exit expects a status of 0 to 255") {
		t.Errorf("err = %v, want the defect", err)
	}
}

// A program asking to end ends, whatever surrounds the call.
func TestExitEndsTheProgram(t *testing.T) {
	t.Parallel()
	interp, buf, prog := interpFor(t, "print(\"before\")\nprint(exit(3))\nprint(\"after\")\n")
	if err := interp.RunSafe(prog); err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if buf.String() != "before\n" {
		t.Errorf("got %q, want %q", buf.String(), "before\n")
	}
	if interp.ExitCode() != 3 {
		t.Errorf("exit code %d, want 3", interp.ExitCode())
	}
}

// The playground reports a failure the same way a compiled program does, down
// to the position: the statement where the top-level ? ended the program.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestAFailureSaysWhereItHappened(t *testing.T) {
	source := "fn read(s String) Result[Float, String] {\n  Err(\"Cannot read \\\"\" + s + \"\\\" as a Float\")\n}\nprint(\"starting\")\nprint(toString(read(\"not a number\")?))\n"

	err := runExpectingFailure(t, source)

	want := "test.wsk:5:1: error: Cannot read \"not a number\" as a Float"
	if err.Error() != want {
		t.Errorf("got %q, want %q", err.Error(), want)
	}
}

// A failure is not something to print. Printing it would put the message in the
// program's output and let the program run on, where a compiled one stops.
func TestPrintDoesNotPrintAFailure(t *testing.T) {
	t.Parallel()
	source := "fn read(s String) Result[Float, String] {\n  Err(s)\n}\nprint(\"before\")\nprint(read(\"not a number\")?)\nprint(\"after\")\n"

	interp, buf, prog := interpFor(t, source)
	err := interp.RunSafe(prog)

	if err == nil {
		t.Fatal("expected the program to fail")
	}
	if buf.String() != "before\n" {
		t.Errorf("got %q, want only what ran before the failure", buf.String())
	}
}

// runExpectingFailure runs source and returns the failure it reported.
func runExpectingFailure(t *testing.T, source string) error {
	t.Helper()
	var buf bytes.Buffer
	prog := parseForTest(t, source)
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("checker errors: %v", errs)
	}
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	err := interp.RunSafe(prog)
	if err == nil {
		t.Fatal("expected the program to fail")
	}
	return err
}

// parseForTest parses source, failing the test on any parse error.
// interpFor parses and checks source and makes an interpreter for it, as the
// playground does, but does not run it: the test sets what it needs first.
func interpFor(t *testing.T, source string) (*Interpreter, *bytes.Buffer, *ast.Program) {
	t.Helper()
	prog := parseForTest(t, source)
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("checker errors: %v", errs)
	}
	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	return interp, &buf, prog
}

func parseForTest(t *testing.T, source string) *ast.Program {
	t.Helper()
	prog, parseErrs := whisker.Parse(source, "test.wsk")
	if len(parseErrs) > 0 {
		t.Fatalf("parse errors: %v", parseErrs)
	}
	return prog
}

// A call that comes back must leave the program where the call was made. It
// used to leave it inside the function it returned from, so a failure later in
// the same statement was blamed on the callee's last line — code that worked.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestAFailureAfterACallBlamesTheCaller(t *testing.T) {
	source := "fn ok(n Int) Int {\n  doubled := n * 2\n  doubled\n}\nfn bad(n Int) Result[Int, String] {\n  Err(\"bad\")\n}\nprint(\"starting\")\nprint(toString(ok(1)), toString(bad(1)?))\n"

	err := runExpectingFailure(t, source)

	want := "test.wsk:9:1: error: bad"
	if err.Error() != want {
		t.Errorf("got %q, want %q", err.Error(), want)
	}
}

// A failure inside the call keeps the callee's line: that is where it happened.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestAFailureInsideACallBlamesTheCallee(t *testing.T) {
	source := "effect fn bad(s String) Result[Float, String] {\n  print(\"converting\")\n  Err(s)\n}\nprint(toString(bad(\"nope\")?))\n"

	err := runExpectingFailure(t, source)

	want := "test.wsk:5:1: error: nope"
	if err.Error() != want {
		t.Errorf("got %q, want %q", err.Error(), want)
	}
}

// A program that will not stop is exactly the one whose reader needs to know
// which line it is going round.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestTheStepLimitSaysWhereItGaveUp(t *testing.T) {
	source := "fn forever(n Int) Int {\n  forever(n + 1)\n}\nprint(toString(forever(1)))\n"

	interp, _, prog := interpFor(t, source)
	interp.SetStepLimit(1000)
	err := interp.RunSafe(prog)

	if err == nil {
		t.Fatal("expected the program to give up")
	}
	if !strings.HasPrefix(err.Error(), "test.wsk:2:3: error: step limit exceeded") {
		t.Errorf("got %q, want it to say where it gave up", err.Error())
	}
}

func TestReadingAMemberThatIsNotThere(t *testing.T) {
	t.Parallel()
	got := runError(t, `
type Cat struct { name String }
pick := fn(c) { c.purr }
print(pick(Cat("tama")))
`)
	if !strings.Contains(got, "purr") {
		t.Errorf("says %q, want it to name the member asked for", got)
	}
}

func TestAFunctionNamedRatherThanCalledIsAValue(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn double(n Int) Int { n * 2 }
f := double
print(f(21))
print(3 |> double)
print(map([1, 2, 3], double))
print(double)
`)
	want := "42\n6\n[2, 4, 6]\n<fn double>\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A name a local has taken over is the local's, even when what it holds is a
// function and so has the same type as the one it shadows.
func TestALocalFunctionValueShadowsATopLevelFunction(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn double(n Int) Int { n * 2 }
fn shadowed() List {
  double := fn(x) { x + 100 }
  map([1, 2], double)
}
print(shadowed())
print(map([1, 2], double))
`)
	want := "[101, 102]\n[2, 4]\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Calling through a name a local took over goes to the local, in the
// playground as in the compiler.
func TestCallingThroughALocalThatShadowsATopLevelFunction(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn double(n Int) Int { n * 2 }
fn shadowed() String {
  double := fn(a, b) { a + "/" + b }
  double("x", "y")
}
print(shadowed())
print(double(21))
`)
	want := "x/y\n42\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// An operation that cannot be done is a defect: nothing catches it, in a typed
// function or an untyped one, and the program ends with status 3 where it
// stands (#255).
func TestAnOperationThatCannotBeDoneIsADefect(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		stmt string
		want string
	}{
		{name: "call", stmt: `_ := boom(["oops"])`, want: "Cannot add String and Int"},
		{name: "pipe", stmt: `_ := ["oops"] |> boom`, want: "Cannot add String and Int"},
		{name: "index", stmt: `_ := [1, 2][9]`, want: "out of range"},
		{name: "arithmetic", stmt: `_ := n / 0`, want: "Division by zero"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			interp, buf, prog := interpFor(t, `
fn boom(xs List) String { xs[0] + 1 }
effect fn caller(n Int) Int {
  `+tt.stmt+`
  print("kept going")
  n
}
print(toString(caller(5)))
`)
			err := interp.RunSafe(prog)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want a defect saying %q", err, tt.want)
			}
			if buf.String() != "" {
				t.Errorf("printed %q, want nothing after the defect", buf.String())
			}
			if interp.ExitCode() != 3 {
				t.Errorf("exit code %d, want 3", interp.ExitCode())
			}
		})
	}
}

// --- Assertions: assert, assertEq, assertNot, seed ---

// An assertion that holds is worth no output at all, exactly as it is worth
// none under `whisker test`, where only the enclosing test's PASS line is printed.
func TestAnAssertionThatHoldsIsSilent(t *testing.T) {
	t.Parallel()
	got := run(t, `
assert(true)
assert(1 + 1 == 2, "math works")
assertEq(1 + 1, 2)
assertEq("a" + "b", "ab", "strings join")
assertNot(false)
assertNot(1 == 2, "one is not two")
print("all good")
`)
	if got != "all good\n" {
		t.Errorf("got %q, want %q", got, "all good\n")
	}
}

// A failed assertion answers with a failure carrying the same message the
// compiled path's runtime/testing builds, so the playground reports the wording
// `whisker test` reports and the program stops there rather than running on.
func TestAnAssertionThatFailsStopsTheProgram(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		call string
		want string
	}{
		{"assert", `assert(false)`, "assertion failed: expected true"},
		{"assert with a message", `assert(false, "nope")`, "nope"},
		{"assertEq", `assertEq(1, 2)`, "expected 2, got 1"},
		{"assertEq with a message", `assertEq(1, 2, "counting")`, "counting: expected 2, got 1"},
		{"assertNot", `assertNot(true)`, "assertion failed: expected false"},
		{"assertNot with a message", `assertNot(true, "should not hold")`, "should not hold"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := runErr(t, tt.call+"\nprint(\"unreached\")\n")
			if err == nil {
				t.Fatalf("expected the run to stop, got output %q", out)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %q, want it to contain %q", err.Error(), tt.want)
			}
			if out != "" {
				t.Errorf("printed %q, want nothing", out)
			}
		})
	}
}

// A failed assertion ends the program, or the test it is in; nothing catches
// it. One that holds answers with ().
func TestAFailedAssertionEndsTheRun(t *testing.T) {
	t.Parallel()
	out, err := runErr(t, `
print(assert(true))
print(assert(false, "nope"))
print("unreachable")
`)
	if out != "()\n" {
		t.Errorf("printed %q", out)
	}
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("err = %v, want the assertion's message", err)
	}
}

// An assertion handed too few arguments says so rather than reaching for one
// that is not there — the same failure runtime/testing answers with.
func TestAnAssertionNeedsItsArguments(t *testing.T) {
	t.Parallel()
	tests := []struct {
		call string
		want string
	}{
		{`assert()`, "error: assert expects at least 1 argument"},
		{`assertEq(1)`, "error: assertEq expects at least 2 arguments"},
		{`assertNot()`, "error: assertNot expects at least 1 argument"},
	}
	for _, tt := range tests {
		t.Run(tt.call, func(t *testing.T) {
			t.Parallel()
			got := runError(t, tt.call)
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want it to contain %q", got, tt.want)
			}
		})
	}
}

// seed states a fuzz corpus entry. Only `whisker test -fuzz` has anything to do
// with one, and the compiled path outside that context answers () and
// carries on, so this does too rather than dying as an undefined name.
func TestSeedIsANoOpOutsideAFuzzRun(t *testing.T) {
	t.Parallel()
	got := run(t, `
seed(1, 2)
seed("abc")
print(seed(3))
print("after seed")
`)
	want := "()\nafter seed\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// --- A name piped into rather than called ---

// A builtin named bare as a pipe target is the builtin, the way it is in a call
// position. The compiled path has always read it that way; the interpreter used
// to look the name up as a variable and die on `|> print`, which is the form the
// tutorial teaches throughout.
func TestABareBuiltinIsAPipeTarget(t *testing.T) {
	t.Parallel()
	got := run(t, `
nums := [1, 2, 3]
nums |> map(fn(x) { x * 2 }) |> print
"zz" |> upper |> print
[3, 1, 2] |> sort |> print
42 |> toString |> print
[1, 2, 3] |> len |> print
`)
	want := "[2, 4, 6]\nZZ\n[1, 2, 3]\n42\n3\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The same for a function of the program's own, which already worked, and for
// a struct or alias constructor, which did not.
func TestABareNameOfTheProgramsOwnIsAPipeTarget(t *testing.T) {
	t.Parallel()
	got := run(t, `
type Point struct {
  x Int
}
type Age Int
fn double(n Int) Int { n * 2 }

p := 5 |> Point
a := 7 |> Age
print(3 |> double)
print(p.x)
print(a.value)
`)
	want := "6\n5\n7\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A binding takes a builtin's name wherever the name is written — read,
// called, or piped into. The builtin used to win the call and the pipe while
// losing the read, so the same name meant two different things in one scope
// (#154). The compiled path answers the same way, from the same record.
func TestABindingTakesABuiltinsNameInEveryPosition(t *testing.T) {
	t.Parallel()
	got := run(t, `
upper := fn(s) { s + "!" }
print(upper("hi"))
print("hi" |> upper)
held := upper
print(held("hi"))
`)
	want := "hi!\nhi!\nhi!\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// And a builtin nothing has bound over is still the builtin.
func TestABuiltinNothingHasBoundOverIsStillTheBuiltin(t *testing.T) {
	t.Parallel()
	got := run(t, `
print(upper("hi"))
print("hi" |> upper)
`)
	want := "HI\nHI\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A binding made inside a body takes the name only there.
func TestABindingTakesTheNameOnlyWhereItIsInScope(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn shout(s String) String {
  upper := fn(x) { x + "!" }
  upper(s)
}
print(shout("hi"))
print(upper("hi"))
`)
	want := "hi!\nHI\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// And a constructor nothing has bound over still builds its struct or alias.
func TestAConstructorNothingHasBoundOverStillBuilds(t *testing.T) {
	t.Parallel()
	got := run(t, `
type Point struct {
  x Int
}
type Age Int
p := Point(2)
a := Age(7)
q := 3 |> Point
print(p.x)
print(a.value)
print(q.x)
`)
	want := "2\n7\n3\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A name that holds something other than a function says what it found, and
// says it the same way whether it was called or piped into — the wording the
// compiled path uses. A call used to name the name and a pipe used to say only
// "pipe target is not callable"; neither was what a compiled program printed.
func TestANameThatIsNotAFunctionSaysWhatItIs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		call string
	}{
		{"called", `print(f(1))`},
		{"piped into", `print(1 |> f)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := runError(t, "f := 5\n"+tt.call+"\n")
			want := "error: Int is not callable"
			if !strings.Contains(got, want) {
				t.Errorf("got %q, want it to contain %q", got, want)
			}
		})
	}
}

// --- Drift guard ---

// The checker decides which names a program may use without an import; this
// package decides what those names do. Nothing in the compiler links the two,
// so a builtin added to one and forgotten in the other type-checks and then
// dies at run time — which is exactly how assert, assertEq, assertNot and seed came
// to be accepted by the checker, compiled by codegen, and undefined here.
//
// Both sides are tables rather than switches so that this comparison is a
// reading of the real thing and not of a third list kept by hand.
func TestTheBuiltinTableAndTheCheckerAgree(t *testing.T) {
	t.Parallel()
	accepted := make(map[string]bool)
	for _, name := range checker.BuiltinNames() {
		accepted[name] = true
	}

	for name := range accepted {
		if _, ok := builtinTable[name]; !ok {
			t.Errorf("the checker accepts %q but the interpreter has no builtin for it: "+
				"a program using it type-checks and then dies in the playground", name)
		}
	}
	for name := range builtinTable {
		if !accepted[name] {
			t.Errorf("the interpreter implements %q but the checker does not accept it: "+
				"a program using it is rejected before it ever runs", name)
		}
	}
}

// Every name the two tables agree on can actually be reached: a call of it
// resolves to the builtin rather than falling through to "undefined function".
// The tables could agree on a name that dispatch never consults.
func TestEveryAcceptedBuiltinIsReachableByName(t *testing.T) {
	t.Parallel()
	interp := New(io.Discard)
	for _, name := range checker.BuiltinNames() {
		if name == "exit" {
			// exit leaves by panicking with the status it was given, so there
			// is nothing to come back and report; that it is in the table is
			// what the test above checks.
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if r := recover(); r != nil {
					// A wrong number of arguments is a fine answer here — it
					// means the name reached its builtin. "undefined function"
					// means it did not.
					if msg, ok := r.(string); ok && strings.Contains(msg, "undefined function") {
						t.Errorf("%s is not reachable: %s", name, msg)
					}
				}
			}()
			if _, ok := interp.dispatchBuiltin(name, nil); !ok {
				t.Errorf("%s is in the builtin table but dispatch does not answer to it", name)
			}
		})
	}
}

// A builtin named rather than called is the builtin itself, so it can be kept,
// piped into, or mapped over a list like any other function value.
func TestABuiltinNamedRatherThanCalledIsAValue(t *testing.T) {
	t.Parallel()
	got := run(t, `
f := upper
print(f("hi"))
print(map(["a", "b"], upper))
print("tama" |> upper)
print(upper)
`)
	want := "HI\n[A, B]\nTAMA\n<fn upper>\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A name a binding took over is the binding's, even though what it holds is a
// function of the same shape as the builtin it shadows. Note this is the value
// position only: a *called* name still reaches the builtin, which is #154.
func TestABindingShadowsABuiltinInValuePosition(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn shadowed() List {
  upper := fn(s) { s + "!" }
  map(["a", "b"], upper)
}
print(shadowed())
print(map(["a", "b"], upper))
`)
	want := "[a!, b!]\n[A, B]\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Called with the wrong number of arguments, a builtin held as a value says so
// the way the builtin says it, rather than falling over as a Go index panic.
func TestABuiltinValueCalledWithTheWrongCountSaysSo(t *testing.T) {
	t.Parallel()
	got := runError(t, `
f := upper
print(f())
`)
	want := "error: upper requires 1 argument(s), got 0"
	if !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
}

// The playground checks a program before it interprets one — `run` does
// what `cmd/playground` does — so a builtin called with the wrong number of
// arguments never reaches dispatch at all. It used to: the interpreter counted
// them itself and answered with a failure, while the CLI handed the same
// program to the Go compiler and got a build failure naming `rt.Lower`
// (#155). One count, reported in one place, is what makes the two agree.
func TestABuiltinCalledWithTheWrongNumberOfArgumentsIsRefusedBeforeRunning(t *testing.T) {
	t.Parallel()
	prog := parseForTest(t, `print(lower())`)

	_, checkErrs := checker.New().Check(prog)
	if len(checkErrs) != 1 {
		t.Fatalf("expected one checker error, got %d: %v", len(checkErrs), checkErrs)
	}
	if got := checkErrs[0].Message; !strings.Contains(got, "lower requires 1 argument(s), got 0") {
		t.Errorf("says %q, want the count the runtime would have said", got)
	}
}

// The wording is not a second reading of what a wrong count means: a builtin
// held as a value answers with the same sentence, from the runtime, when it is
// called through the name holding it.
func TestTheArityWordingIsTheRuntimesOwn(t *testing.T) {
	t.Parallel()
	said := runError(t, `g := lower
print(g())`)
	if !strings.Contains(said, "lower requires 1 argument(s), got 0") {
		t.Errorf("says %q, want the same sentence the checker says", said)
	}
}

// A self tail call that is the value of an if branch is still a tail call: it
// runs a million turns, more than the depth limit allows calls, without
// growing the stack or the depth.
func TestTailCallInAnIfValueRunsInConstantDepth(t *testing.T) {
	t.Parallel()
	prog := parseForTest(t, `
fn count(n Int, acc Int) Int {
  if n == 0 { acc } else { count(n - 1, acc + 1) }
}
print(count(1000000, 0))
`)
	ti, checkErrs := checker.New().Check(prog)
	if len(checkErrs) > 0 {
		t.Fatalf("checker errors: %v", checkErrs)
	}
	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	interp.SetStepLimit(100_000_000)
	if err := interp.RunSafe(prog); err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if got := buf.String(); got != "1000000\n" {
		t.Errorf("printed %q", got)
	}
}

// A self tail call that ends an arm of a match that ends a function is a tail
// call: it runs a million turns, more than the depth limit allows calls,
// without growing the stack or the depth.
func TestTailCallInAMatchArmRunsInConstantDepth(t *testing.T) {
	t.Parallel()
	prog := parseForTest(t, `
fn count(n Int, acc Int) Int {
  match n {
    0 => acc,
    _ => count(n - 1, acc + 1)
  }
}
print(count(1000000, 0))
`)
	ti, checkErrs := checker.New().Check(prog)
	if len(checkErrs) > 0 {
		t.Fatalf("checker errors: %v", checkErrs)
	}
	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	interp.SetStepLimit(100_000_000)
	if err := interp.RunSafe(prog); err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if got := buf.String(); got != "1000000\n" {
		t.Errorf("printed %q", got)
	}
}

// A self tail call that ends the function after a ? in a branch is a tail call
// too: the rest of the function is not copied into the branch, so it runs a
// million turns, more than the depth limit allows calls, without growing the
// stack or the depth.
func TestTailCallAfterATryInABranchRunsInConstantDepth(t *testing.T) {
	t.Parallel()
	prog := parseForTest(t, `
fn step(n Int) Result[Int, String] {
  Ok(1)
}
fn count(n Int, acc Int) Result[Int, String] {
  k := if n > 0 { step(n)? } else { 0 }
  if n == 0 { Ok(acc) } else { count(n - 1, acc + k) }
}
print(count(1000000, 0))
`)
	ti, checkErrs := checker.New().Check(prog)
	if len(checkErrs) > 0 {
		t.Fatalf("checker errors: %v", checkErrs)
	}
	var buf bytes.Buffer
	interp := New(&buf)
	interp.SetTypeInfo(ti)
	interp.SetStepLimit(100_000_000)
	if err := interp.RunSafe(prog); err != nil {
		t.Fatalf("runtime error: %v", err)
	}
	if got := buf.String(); got != "Ok(1000000)\n" {
		t.Errorf("printed %q", got)
	}
}

func TestPreludeOptionFromHeadAndFind(t *testing.T) {
	t.Parallel()
	got := run(t, `
print(head([5, 6]))
print(head([]))
print(find([1, 2, 3], fn(x) { x > 1 }))
print(find([1, 2, 3], fn(x) { x > 5 }))
print(unwrapOr(head([]), "none"))
print(unwrapOr(find([1, 2, 3], fn(x) { x > 1 }), 0))
print(match head([9]) { Some(x) => x + 1, None => 0 })
`)
	want := "Some(5)\nNone\nSome(2)\nNone\nnone\n2\n10\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestOkAndErrTakeAResultApart(t *testing.T) {
	t.Parallel()
	got := run(t, `
fn half(n Int) Result[Int, String] {
  if n % 2 != 0 { Err("odd") } else { Ok(n / 2) }
}
fn show(r Result[Int, String]) String {
  match r {
    Ok(v) => "ok " + toString(v),
    Err(_) => "failed"
  }
}
print(show(half(8)))
print(show(half(3)))
print(unwrapOr(half(3), -1))
fn quarter(n Int) Result[Int, String] {
  h := half(n)?
  half(h)
}
print(show(quarter(12)))
print(show(quarter(6)))
`)
	want := "ok 4\nfailed\n-1\nok 3\nfailed\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A ? that finds an Err ends a function with it and runs nothing after it; a
// ? that finds an Ok goes on with the value, in the order the program wrote.
func TestATryBindsTheRestOfTheBlock(t *testing.T) {
	t.Parallel()
	got := run(t, `
effect fn half(n Int) Result[Int, String] {
  print("half " + toString(n))
  if n % 2 != 0 { Err("odd") } else { Ok(n / 2) }
}
effect fn both(a Int, b Int) Result[Int, String] {
  s := half(a)? + half(b)?
  print("sum " + toString(s))
  Ok(s)
}
print(both(4, 8))
print(both(3, 8))
print(both(4, 7))
`)
	want := "half 4\nhalf 8\nsum 6\nOk(6)\nhalf 3\nErr(odd)\nhalf 4\nhalf 7\nErr(odd)\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAProgramMayDeclareItsOwnOptionAndResult(t *testing.T) {
	t.Parallel()
	got := run(t, `
type Option struct { Some(value Int), None }
type Result struct { Ok(value Int), Err(why String) }
fn f(o Option) Int { match o { Some(x) => x, None => 0 } }
print(f(Some(3)))
print(unwrapOr(head([4]), 0))
print(match Ok(1) { Ok(x) => x, Err(w) => 0 })
`)
	if want := "3\n4\n1\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAnOptionQuestionMarkAtTheTopEndsTheProgram(t *testing.T) {
	t.Parallel()
	// A None ends the program the way an Err does: nothing after it runs.
	got, err := runErr(t, `print("before")
print(head([])?)
print("after")
`)
	if err == nil {
		t.Fatalf("the program went on: %q", got)
	}
	if got != "before\n" {
		t.Errorf("printed %q before ending, want only the first line", got)
	}
}

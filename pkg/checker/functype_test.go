package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

func TestFuncTypesAreChecked(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `fn twice(f fn(Int) Int, x Int) Int { f(f(x)) }
fn adder(n Int) fn(Int) Int { fn(x Int) { x + n } }
fn double(n Int) Int { n * 2 }
a := twice(double, 1)
b := twice(fn(x) { x + 1 }, 1)
c := adder(1)(2)
g := adder(3)`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	for _, name := range []string{"a", "c"} {
		if _, ok := info.VarTypes[name].(types.IntType); !ok {
			t.Errorf("%s: expected int, got %v", name, info.VarTypes[name])
		}
	}
	if got := info.VarTypes["g"].String(); got != "fn(int) int" {
		t.Errorf("g: expected fn(int) int, got %s", got)
	}
}

func TestFuncTypeErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, src, want string
	}{
		{"wrong function", `fn twice(f fn(Int) Int, x Int) Int { f(f(x)) }
print(twice(fn(s String) { s }, 1))`, "expected fn(Int) Int but got fn(String) String"},
		{"not a function", `fn twice(f fn(Int) Int, x Int) Int { f(x) }
print(twice(5, 1))`, "expected fn(Int) Int but got Int"},
		{"argument type", `fn app(f fn(Int) Int) Int { f("a") }`, "expected Int but got String"},
		{"return type", `fn app(f fn(Int) Int) String { f(1) }`, "expected String but got Int"},
		{"too many arguments", `fn app(f fn(Int) Int) Int { f(1, 2) }`, "expects at most 1 arguments"},
		{"returned function", `fn mk() fn(Int) Int { fn(s String) { s } }`, "expected fn(Int) Int but got fn(String) String"},
		{"calling a string", `fn app(f String, x Int) Int { f(x) }`, "not a function"},
		{"calling a list", `fn app(f List, x Int) Int { f(x) }`, "not a function"},
		{"calling a non-function field", "type H struct { run Int }\nh := H(1)\nprint(h.run(2))", "H.run is Int, not a function"},
		{"calling a value", `print([1, 2][0](3))`, "cannot call a value of type Int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, errs := check(t, tt.src)
			for _, e := range errs {
				if strings.Contains(e.Message, tt.want) {
					return
				}
			}
			t.Fatalf("expected %q, got %v", tt.want, errs)
		})
	}
}

func TestFunctionFieldsAndFunctionParameters(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `type Handler struct { run fn(String) String }
h := Handler(fn(s String) { upper(s) })
out String := h.run("x")
type Nums struct { items List }
fn mapAll(n Nums, f fn(Int) Int) List { map(n.items, f) }
fn use(m fn(fn(Int) Int) List) List { m(fn(x) { x }) }
print(use(fn(f fn(Int) Int) { mapAll(Nums([1]), f) }))`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestFuncTypesSeeThroughAliases(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `type Cat struct { age Int }
type CatId = Cat
fn use(f fn(Cat) Int) Int { f(Cat(1)) }
fn age(c CatId) Int { c.age }
print(use(age))`)
	if len(errs) > 0 {
		t.Fatalf("an alias is the type it names inside a function type too: %v", errs)
	}
}

func TestPipedValueIsTheFirstArgument(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `fn tag(s String, n Int) String { s + toString(n) }
a := "x" |> tag(2)
f fn(String, Int) String := tag
b := "y" |> f(3)
type Labeler struct { make fn(String, Int) String }
c := "z" |> Labeler(tag).make(4)
type Counter struct { start Int }
fn plus(c Counter, a Int, b Int) Int { c.start + a + b }
d := Counter(10) |> plus(1, 2)`)
	if len(errs) > 0 {
		t.Fatalf("a piped value is the call's first argument: %v", errs)
	}
}

func TestPipedValueIsChecked(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `fn tag(s String, n Int) String { s + toString(n) }
print(1 |> tag(2))`)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "Argument 1: expected String but got Int") {
		t.Fatalf("expected the piped int to be checked against string, got %v", errs)
	}
}

func TestCommonFunctionFieldOfASumCanBeCalled(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `type Job struct { Quick(run fn(Int) Int), Slow(run fn(Int) Int, delay Int) }
fn runJob(j Job) Int { j.run(5) }
r := runJob(Quick(fn(x Int) { x + 1 }))`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if _, ok := info.VarTypes["r"].(types.IntType); !ok {
		t.Errorf("expected int, got %v", info.VarTypes["r"])
	}
	for _, tt := range []struct{ src, want string }{
		{`type Job struct { A(run fn(Int) Int), B(n Int) }
fn f(j Job) Int { j.run(1) }`, "B lacks it"},
		{`type Job struct { A(run Int), B(run Int) }
fn f(j Job) Int { j.run(1) }`, "Job.run is Int in A, not a function"},
		{`type Job struct { A(run fn(Int) Int), B(run Int) }
fn f(j Job) Int { j.run(1) }`, "Job.run is Int in B, not a function"},
		{`type Job struct { A(run fn(Int) Int), B(run fn(Int) Int) }
fn f(j Job) Int { j.run("s") }`, "Argument 1: expected Int but got String"},
	} {
		_, errs := check(t, tt.src)
		found := false
		for _, e := range errs {
			found = found || strings.Contains(e.Message, tt.want)
		}
		if !found {
			t.Errorf("expected %q, got %v", tt.want, errs)
		}
	}
}

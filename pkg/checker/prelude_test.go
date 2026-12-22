package checker_test

import (
	"strings"
	"testing"
)

func TestOptionAndResultAreDeclaredWithoutDeclaringThem(t *testing.T) {
	t.Parallel()
	info, errs := check(t, `
a Option[Int] := Some(1)
b := None
c := Ok(1)
d Result[Int, String] := Err("no")
e := head([1, 2])
f := find(["a"], fn(s) { s == "a" })
g := unwrapOr(head([1]), 0)
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	want := map[string]string{
		"a": "Option[int]", "b": "Option[any]", "c": "Result[int, any]", "d": "Result[int, string]",
		"e": "Option[int]", "f": "Option[string]", "g": "int",
	}
	for name, w := range want {
		if got := info.VarTypes[name].String(); got != w {
			t.Errorf("%s: got %s, want %s", name, got, w)
		}
	}
}

func TestOptionMatchMustBeExhaustive(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `print(match head([1]) { Some(x) => x })`)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "does not cover None") {
		t.Fatalf("got %v, want a match that misses None", errs)
	}
	if _, errs := check(t, `print(match head([1]) { Some(x) => x, None => 0 })`); len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestResultWithAnotherErrorTypeIsAnOrdinarySum(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `
fn f(r Result[Int, String]) String {
  match r { Ok(n) => "n", Err(why) => why }
}
print(f(Ok(1)))
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	_, errs = check(t, `
fn f(r Result[Int, String]) String {
  match r { Ok(n) => "n" }
}
`)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "does not cover Err(_)") {
		t.Fatalf("got %v, want a match that misses Err", errs)
	}
}

const failable = `
fn half(n Int) Result[Int, String] {
  if n % 2 != 0 { Err("odd") } else { Ok(n / 2) }
}
`

func TestOkAndErrTakeAResultApart(t *testing.T) {
	t.Parallel()
	_, errs := check(t, failable+`
print(match half(4) { Ok(v) => v + 1, Err(e) => 0 })
print(match half(4) { Ok(v) if v > 1 => 1, Ok(v) => 0, Err(_) => -1 })
print(match half(4) { Ok(v) => v, _ => 0 })
`)
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestOkAndErrBindTheTypeOfWhatTheyHold(t *testing.T) {
	t.Parallel()
	_, errs := check(t, failable+`
print(match half(4) { Ok(v) => v + "x", Err(_) => "" })
`)
	if len(errs) == 0 {
		t.Fatal("v is an int, so adding a string to it is an error")
	}
}

func TestOkAndErrMustCoverAResult(t *testing.T) {
	t.Parallel()
	pre := "fn half(n Int) Result[Int, String] { if n % 2 != 0 { Err(\"odd\") } else { Ok(n / 2) } }\n"
	for _, tt := range []struct{ name, src, want string }{
		{"no Err", `print(match half(4) { Ok(v) => v })`, "does not cover Err(_)"},
		{"no Ok", `print(match half(4) { Err(e) => 0 })`, "does not cover Ok(_)"},
		{"guarded Ok", `print(match half(4) { Ok(v) if v > 1 => v, Err(_) => 0 })`, "does not cover Ok(_)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := check(t, pre+tt.src)
			if len(errs) == 0 || !strings.Contains(errs[0].Message, tt.want) {
				t.Fatalf("got %v, want %q", errs, tt.want)
			}
		})
	}
}

func TestAProgramMayTakeOverTheNamesOfThePrelude(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, src string }{
		{"own Option", "type Option struct { Some(value), None }\nprint(match Some(1) { Some(x) => x, None => 0 })"},
		{"own generic Option", "type Option[T] struct { Some(value T), None }\no Option[Int] := Some(1)"},
		{"own Result", "type Result struct { Ok(n Int), Err(why String) }\nprint(match Ok(1) { Ok(n) => n, Err(w) => 0 })"},
		{"own Ok variant", "type Status struct { Ok, Failed }\nprint(match Ok { Ok => 1, Failed => 0 })"},
		{"own struct named Result", "type Result struct { code Int }\nprint(Result(1).code)"},
		{"head beside an own Option", "type Option struct { Just(value), Nothing }\nprint(match head([1]) { Some(x) => x, None => 0 })"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, errs := check(t, tt.src); len(errs) > 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
		})
	}
}

func TestFindChecksItsPredicate(t *testing.T) {
	t.Parallel()
	_, errs := check(t, `x := find([1, 2], fn(n) { n })`)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, "find needs a function that answers bool") {
		t.Fatalf("got %v, want find to refuse a function that does not answer bool", errs)
	}
}

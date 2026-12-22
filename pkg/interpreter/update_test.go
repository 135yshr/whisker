package interpreter

import (
	"strings"
	"testing"
)

func TestRecordUpdateCopiesAndLeavesTheOriginal(t *testing.T) {
	t.Parallel()
	const want = "20 21 21 mike tama\n"
	got, err := runErr(t, `type User struct { name String, age Int }
u := User("tama", 20)
u2 := { u | age: 21 }
u3 := { u | age: u.age + 1, name: "mike" }
print(u.age, u2.age, u3.age, u3.name, u2.name)
`)
	if err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestRecordUpdateOfAnUnknownTypeIsCheckedWhenItRuns(t *testing.T) {
	t.Parallel()
	const decl = "type User struct { name String, age Int }\nbump := fn(x) { { x | %s: 1 } }\nprint(bump(User(\"a\", 1)).age)\n"
	if got, err := runErr(t, strings.Replace(decl, "%s", "age", 1)); err != nil || got != "1\n" {
		t.Errorf("got %q, %v; want 1", got, err)
	}
	_, err := runErr(t, strings.Replace(decl, "%s", "nick", 1))
	if err == nil || !strings.Contains(err.Error(), "User has no field nick") {
		t.Errorf("err = %v, want a defect naming the missing field", err)
	}
	_, err = runErr(t, "bump := fn(x) { { x | age: 1 } }\nprint(bump(3))\n")
	if err == nil || !strings.Contains(err.Error(), "Cannot update") {
		t.Errorf("err = %v, want a defect for a base that is not a struct", err)
	}
}

func TestComposeBuildsAClosure(t *testing.T) {
	t.Parallel()
	got, err := runErr(t, `fn inc(x Int) Int { x + 1 }
fn dbl(x Int) Int { x * 2 }
h := inc >> dbl
k := inc << dbl
print(h(3), k(3), (inc >> dbl >> inc)(1))
print(map([1, 2, 3], inc >> dbl))
`)
	if want := "8 7 5\n[4, 6, 8]\n"; err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
	if got := run(t, `fn inc(x Int) Int { x + 1 }
fn dbl(x Int) Int { x * 2 }
print((inc >> dbl)(3), (inc << dbl)(3))
`); got != "8 7\n" {
		t.Errorf("applied directly: got %q", got)
	}
}

func TestComposeOfANonFunctionIsADefectWhenItRuns(t *testing.T) {
	t.Parallel()
	_, err := runErr(t, "f := fn(x) { x }\ng := 3\nh := fn(a, b) { a >> b }\nprint(h(f, g))\n")
	if err == nil || !strings.Contains(err.Error(), "Cannot compose") {
		t.Errorf("err = %v, want a defect", err)
	}
}

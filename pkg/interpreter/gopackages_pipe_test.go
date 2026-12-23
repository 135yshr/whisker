package interpreter

import (
	"strings"
	"testing"
)

// A Go function is piped into as it is called: the piped value is its first
// argument, in every form the pipe has.
func TestGoMemberPipe(t *testing.T) {
	t.Parallel()
	got := runHandTable(t, `
import go "strings"
import go "encoding/json"
effect fn show() {
  print("cat" |> strings.toUpper)
  print("cat" |> strings.repeat(2))
  print("{\"a\": 1}" |> json.unmarshal(_))
}
show()
`)
	if got != "CAT\ncatcat\nOk({a: 1})\n" {
		t.Errorf("got %q", got)
	}
}

// An import inside a function is met before the program runs, as one at the top
// is, so a package that cannot be reached refuses the whole program and not
// the part after what it has printed.
// Not parallel: asserts on the source position the runtime keeps in one process-wide variable (rt.Here), which other tests' programs overwrite.
func TestRefusalOfNestedImportComesBeforeAnyOutput(t *testing.T) {
	out, err := runGo(t, handTable(), "print(\"before\")\nfn f() Int {\n  import go \"net/http\"\n  1\n}\nprint(f())\n")
	if out != "" || err == nil {
		t.Fatalf("out %q, err %v", out, err)
	}
	if !strings.Contains(err.Error(), `import go "net/http"`) || !strings.Contains(err.Error(), "test.wsk:3:3") {
		t.Errorf("got %q", err)
	}
}

// A callback that ignores its argument must not take _ for one: the
// out-parameter is for a Go call, and a field of a struct is not one.
func TestOutParameterIsRefusedInAStructFieldCall(t *testing.T) {
	t.Parallel()
	out, err := runGo(t, handTable(), `
type Box[T] struct {
  run T
}
effect fn go[T](c T) Int {
  c.run(_)
}
b := Box(fn(x) { 7 })
print(go(b))
`)
	if err == nil || !strings.Contains(err.Error(), "_ marks a Go out-parameter, so it only goes in a call to a Go function") {
		t.Errorf("out %q, err %v", out, err)
	}
}

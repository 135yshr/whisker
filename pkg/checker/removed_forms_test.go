package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// allWskErrors parses and checks Whisker source and returns every message.
func allWskErrors(src string) string {
	prog, perrs := whisker.Parse(src, "t.wsk")
	var b strings.Builder
	for _, e := range perrs {
		b.WriteString(e.Error() + "\n")
	}
	if len(perrs) == 0 {
		_, errs := checker.NewWithDialect(dialect.Whisker).Check(prog)
		for _, e := range errs {
			b.WriteString(e.Error() + "\n")
		}
	}
	return b.String()
}

func TestTheOldFailureFormsAreCompileErrors(t *testing.T) {
	for _, tt := range []struct {
		name, wsk, want string
	}{
		{"T | error", "fn f() Int | Error {\n  1\n}\n", "write Result[T, "},
		{"error alone", "fn f() Error {\n  print(1)\n}\n", "Use a type of your own"},
		{"catch", "x := 1 catch 0\n", "is gone: use unwrapOr(x, fallback)"},
		{"err", "x := err(\"a\")\n", "is gone: write Err(\"...\") with Result[T, String]"},
	} {
		if got := allWskErrors(tt.wsk); !strings.Contains(got, tt.want) {
			t.Errorf("%s: errors = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestAProgramMayDefineItsOwnFailAndTry(t *testing.T) {
	src := "effect fn fail(msg String) String {\n  \"failed: \" + msg\n}\nprint(fail(\"x\"))\n"
	if got := allWskErrors(src); got != "" {
		t.Errorf("unexpected errors:\n%s", got)
	}
	for _, name := range []string{"fail", "try", "isError"} {
		src := "fn " + name + "(msg String) String {\n  msg\n}\nprint(" + name + "(\"x\"))\n"
		if got := allWskErrors(src); got != "" {
			t.Errorf("%s: unexpected errors:\n%s", name, got)
		}
	}
}

package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// End to end, against the real net/url: a field of a struct is typed, a method
// is checked, and an index by field name is refused with the dot to write.
func TestGoStructMembersAreCheckedAgainstTheRealPackage(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	const head = "import go \"net/url\"\n\nu := url.parseRequestURI(\"/a?b=1\")?\n"
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"index", head + "print(u[\"raw_query\"])\n", "url.URL is a Go struct, so a field is read with a dot: write u.rawQuery"},
		{"index by variable", head + "k := \"path\"\nprint(u[k])\n", "url.URL is a Go struct, which is read with a dot"},
		{"field type", head + "print(u.path + 1)\n", "Cannot add String and Int"},
		{"field matched by acronym", head + "print(u.rawQuery + 1)\n", "Cannot add String and Int"},
		{"no such field", head + "print(u.pathh)\n", "url.URL has no field or method pathh; did you mean path"},
		{"method arguments", head + "print(u.hostname(1))\n", "u.hostname expects 0 arguments but got 1"},
		{"method result", head + "print(u.hostname() + 1)\n", "Cannot add String and Int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := compileToGo(t, tt.src)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

// Started green: a method with no result of its own answers its receiver, so
// the call has the receiver's type and can be followed by another.
func TestGoMethodWithNoResultAnswersItsReceiverWhenRun(t *testing.T) {
	t.Parallel()
	src := "import go \"bytes\"\nb := bytes.newBufferString(\"abc\")\nprint(b.len())\nprint(b.reset().len())\nprint(b.writeString(\"xy\")?)\n"
	got := runBinary(t, src)
	if got.status != 0 || got.stdout != "3\n0\n2\n" {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

// Started green: what is not a struct is indexed as before, and the dot form
// the error recommends builds and runs.
func TestGoStructDotFormBuildsAndDictsAreStillIndexed(t *testing.T) {
	t.Parallel()
	src := "import go \"net/url\"\nu := url.parseRequestUri(\"/a?b=1\")?\nq := url.parseQuery(u.rawQuery)?\nprint(u.path)\nprint(q[\"b\"])\nprint(u.hostname() == \"\")\n"
	got := runBinary(t, src)
	if got.status != 0 || got.stdout != "/a\n[1]\ntrue\n" {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

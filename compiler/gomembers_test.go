package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

func compileToGo(t *testing.T, src string) (string, error) {
	t.Helper()
	c := whiskerCompiler()
	c.SetDialect(dialect.Whisker)
	return c.CompileToGo(src, "t.wsk")
}

// End to end: the spelling the issue is about builds and runs.
func TestAcronymMembersBuildAndRun(t *testing.T) {
	got := runBinary(t, "import go \"time\"\n\nprint(time.date(2026, 1, 2, 3, 4, 5, 0, time.utc).format(time.rfc3339))\n")
	if got.status != 0 || got.stdout != "2026-01-02T03:04:05Z\n" {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

// Whisker still refuses the capitalised spelling, now pointing at one that builds.
func TestWhiskerCapitalisedMemberIsRefusedAndTheFixBuilds(t *testing.T) {
	_, err := compileToGo(t, "import go \"time\"\n\nprint(time.date(2026, 1, 2, 3, 4, 5, 0, time.utc).format(time.RFC3339))\n")
	if err == nil || !strings.Contains(err.Error(), "so write rfc3339") {
		t.Fatalf("got %v, want a refusal saying so write rfc3339", err)
	}
	got := runBinary(t, "import go \"time\"\n\nprint(time.date(2026, 1, 2, 3, 4, 5, 0, time.utc).format(time.rfc3339))\n")
	if got.status != 0 || got.stdout != "2026-01-02T03:04:05Z\n" {
		t.Errorf("the suggested spelling: status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

// Starts Green: a member the package does not have is a compile error of its
// own, said before any go build.
func TestCompileToGoRefusesAMemberThePackageLacks(t *testing.T) {
	_, err := compileToGo(t, "import go \"time\"\n\nx := time.nope\n")
	if err == nil {
		t.Fatal("want an error")
	}
	for _, w := range []string{"error:", "time.nope", `"time"`} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q lacks %q", err, w)
		}
	}
}

// Starts Green: the test and fuzz entry points read the package as well.
func TestCompileTestAndFuzzReadTheStandardLibrary(t *testing.T) {
	c := whiskerCompiler()
	c.SetDialect(dialect.Whisker)
	out, err := c.CompileTestToGo("import go \"time\"\n\nlayout := test(\"layout\", fn() {\n  assertEq(time.rfc3339, \"2006-01-02T15:04:05Z07:00\")\n})\n", "t_test.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "go_time.RFC3339") {
		t.Errorf("CompileTestToGo: want go_time.RFC3339:\n%s", out)
	}

	f := whiskerCompiler()
	f.SetDialect(dialect.Whisker)
	helpers, tests, _, err := f.CompileFuzzToGo("import go \"time\"\n\nfn fuzzA(x Int) {\n  assertEq(time.rfc3339, x)\n}\n", "t.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(helpers+tests, "go_time.RFC3339") {
		t.Errorf("CompileFuzzToGo: want go_time.RFC3339:\n%s\n%s", helpers, tests)
	}
}

// A member is matched against what the real package exports, read with go
// list, so the spelling the checker suggests is the one that builds.
func TestCompileToGoReadsTheRealStandardLibrary(t *testing.T) {
	t.Run("whisker acronym value", func(t *testing.T) {
		out, err := compileToGo(t, "import go \"time\"\n\nlayout := time.rfc3339\n")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "go_time.RFC3339") {
			t.Errorf("want go_time.RFC3339:\n%s", out)
		}
	})
	t.Run("acronyms inside a name", func(t *testing.T) {
		src := "import go j \"encoding/json\"\nimport go \"net/url\"\nprint(j.htmlEscape(_, \"x\"))\nu := url.parseRequestURI(\"/a\")\n"
		out, err := compileToGo(t, src)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"go_j.HTMLEscape", "go_url.ParseRequestURI"} {
			if !strings.Contains(out, want) {
				t.Errorf("want %s:\n%s", want, out)
			}
		}
	})
}

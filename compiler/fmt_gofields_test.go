package compiler_test

import (
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/short"
)

func fmtWithGo(src string) string {
	return compiler.FormatWithGoFields(src, "t.wsk")
}

// [54] A field read with an index on a Go struct is rewritten to a dot, in the
// dialect's own spelling, and a chain of them is rewritten whole.
func TestFmtRewritesGoFieldIndexes(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"index",
			"import go \"net/url\"\n\nu := url.parseRequestURI(\"/a?b=1\")?\nprint(u[\"raw_query\"])\n",
			"import go \"net/url\"\n\nu := url.parseRequestURI(\"/a?b=1\")?\nprint(u.rawQuery)\n"},
		{"chain",
			"import go \"net/http\"\nr := http.newRequest(\"GET\", \"http://h/\", None)?\nprint(r[\"url\"][\"host\"])\n",
			"import go \"net/http\"\nr := http.newRequest(\"GET\", \"http://h/\", None)?\nprint(r.url.host)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := fmtWithGo(tt.src); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// [55] Started green: what is not a Go struct keeps its brackets, the result
// is the same when formatted again, and comments and blank lines stay.
func TestFmtLeavesOtherIndexesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	src := "import go \"net/url\"\n\n// a comment\nq := url.parseQuery(\"b=1\")?\nm := {\"name\": 1}\nprint(q[\"b\"])\nprint(m[\"name\"])\n\n\nu := url.parseRequestURI(\"/a\")?\nprint(u[\"path\"]) // tail\n"
	want := "import go \"net/url\"\n\n// a comment\nq := url.parseQuery(\"b=1\")?\nm := {\"name\": 1}\nprint(q[\"b\"])\nprint(m[\"name\"])\n\nu := url.parseRequestURI(\"/a\")?\nprint(u.path) // tail\n"
	got := fmtWithGo(src)
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if again := fmtWithGo(got); again != got {
		t.Errorf("not idempotent: %q", again)
	}
}

// [56] A refused index is still rewritten when the program has other type
// errors; when the package cannot be loaded nothing is rewritten.
func TestFmtRewritesDespiteOtherErrorsAndSkipsWhenGoCannotBeRead(t *testing.T) {
	t.Parallel()
	bad := "import go \"net/url\"\nu := url.parseRequestURI(\"/a\")?\nn := 1 + \"x\"\nprint(u[\"path\"])\n"
	if got, want := fmtWithGo(bad), "import go \"net/url\"\nu := url.parseRequestURI(\"/a\")?\nn := 1 + \"x\"\nprint(u.path)\n"; got != want {
		t.Errorf("other errors: got %q, want %q", got, want)
	}
	missing := "import go \"example.invalid/nope\"\nu := nope.make()\nprint(u[\"path\"])\n"
	if got := fmtWithGo(missing); got != missing {
		t.Errorf("unloadable package: got %q", got)
	}
}

// With no toolchain on the path, nothing is rewritten and nothing breaks.
func TestFmtWithoutToolchainRewritesNothing(t *testing.T) {
	t.Parallel()
	src := "import go \"net/url\"\nu := url.parseRequestURI(\"/a\")?\nprint(u[\"path\"])\n"
	if got := compilerIn(withEnv("PATH=")).FormatWithGoFields(src, "t.wsk"); got != src {
		t.Errorf("got %q", got)
	}
}

// A chain of indexes longer than any fixed number of passes is rewritten whole
// in one run, and a second run changes nothing.
func TestFmtRewritesLongIndexChainInOneRun(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	const links = `["response"]["request"]["response"]["request"]["response"]["request"]["response"]["request"]["response"]["request"]["url"]["host"]`
	const dots = `.response.request.response.request.response.request.response.request.response.request.url.host`
	head := "import go \"net/http\"\nr := http.newRequest(\"GET\", \"http://h/\", None)?\n"
	src := head + "print(r" + links + ")\n"
	want := head + "print(r" + dots + ")\n"
	got := compiler.RewriteGoFieldIndexes(src, "t.wsk")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if again := compiler.RewriteGoFieldIndexes(got, "t.wsk"); again != got {
		t.Errorf("second run changed it: %q", again)
	}
}

// The lexer drops a leading byte order mark before it counts columns, so an
// index on the first line is still replaced where it is, not a byte early.
func TestFmtRewritesFirstLineOfBOMFile(t *testing.T) {
	t.Parallel()
	src := "\uFEFFimport go \"net/url\"\nu := url.parseRequestURI(\"/a\")?\nprint(u[\"path\"])\n"
	if got, want := compiler.RewriteGoFieldIndexes(src, "t.wsk"), "\uFEFFimport go \"net/url\"\nu := url.parseRequestURI(\"/a\")?\nprint(u.path)\n"; got != want {
		t.Errorf("index on a later line: got %q, want %q", got, want)
	}
	// The first line holds the index, the import comes after it.
	first := "\uFEFFfn f() { print(ast.newScope(())[\"outer\"]) }\nimport go \"go/ast\"\n"
	want := "\uFEFFfn f() { print(ast.newScope(()).outer) }\nimport go \"go/ast\"\n"
	if got := compiler.RewriteGoFieldIndexes(first, "t.wsk"); got != want {
		t.Errorf("index on the first line: got %q, want %q", got, want)
	}
}

// A source in a form the formatter migrates is migrated before the indexes are
// read, so one run reaches the final form and a second run changes nothing.
func TestFmtMigratesBeforeRewritingGoFieldIndexes(t *testing.T) {
	t.Parallel()
	src := "import go \"net/url\"\n\nlet u = url.parseRequestURI(\"/a\")?\nprint(u[\"host\"])\n"
	want := "import go \"net/url\"\n\nu := url.parseRequestURI(\"/a\")?\nprint(u.host)\n"
	got := fmtWithGo(src)
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if again := fmtWithGo(got); again != got {
		t.Errorf("second run changed it: %q", again)
	}
}

// A program with no Go import does not start the Go toolchain.
func TestFmtWithoutGoImportsDoesNotNeedGo(t *testing.T) {
	t.Parallel()
	src := "m := {\"a\": 1}\nprint(m[\"a\"])\n"
	if got := compilerIn(withEnv("PATH=")).RewriteGoFieldIndexes(src, "t.wsk"); got != src {
		t.Errorf("got %q", got)
	}
}

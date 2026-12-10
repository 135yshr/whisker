package gotable_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/gotable"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/parser"
	"github.com/135yshr/whisker/pkg/whisker"
)

// run is what the playground does with a meow program: read it, check it, and
// run it on the interpreter with the real table of Go packages. It answers what
// was printed and the error the run ended with.
func run(t *testing.T, source string) (string, error) {
	t.Helper()
	prog, perrs := parser.New(lexer.New(source, "test.nyan").Tokens()).Parse()
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	ti, errs := checker.New().Check(prog)
	if len(errs) > 0 {
		t.Fatalf("checker errors: %v", errs)
	}
	var buf bytes.Buffer
	in := interpreter.New(&buf)
	in.SetTypeInfo(ti)
	in.SetDialect(dialect.Meow)
	in.SetGoPackages(gotable.Packages)
	err := in.RunSafe(prog)
	return buf.String(), err
}

// runWhisker is run for a Whisker program, as the playground page runs one.
func runWhisker(t *testing.T, source string) (string, error) {
	t.Helper()
	prog, perrs := whisker.Parse(source, "test.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	ti, errs := checker.NewWithDialect(dialect.Whisker).Check(prog)
	if len(errs) > 0 {
		t.Fatalf("checker errors: %v", errs)
	}
	var buf bytes.Buffer
	in := interpreter.New(&buf)
	in.SetTypeInfo(ti)
	in.SetDialect(dialect.Whisker)
	in.SetGoPackages(gotable.Packages)
	err := in.RunSafe(prog)
	return buf.String(), err
}

// The functions of each of the eight packages answer through the real table
// as they do compiled.
func TestRealTableAnswersForEachPackage(t *testing.T) {
	tests := []struct {
		name, imports, call, want string
	}{
		{"strings", `nab go "strings"`, `strings.to_upper("nyan")`, "NYAN"},
		{"strconv", `nab go "strconv"`, `settle(strconv.atoi("12"), -1)`, "12"},
		{"math", `nab go "math"`, `math.sqrt(16.0)`, "4"},
		{"math uint64 constant", `nab go "math"`, `math.max_uint64`, "18446744073709551615"},
		{"math uint64 constant arithmetic", `nab go "math"`, `math.max_uint64 % 1024u`, "1023"},
		{"unicode", `nab go "unicode"`, `unicode.is_upper(65)`, "true"},
		{"utf8", `nab go "unicode/utf8"`, `utf8.rune_count_in_string("nyan猫")`, "5"},
		{"regexp", `nab go "regexp"`, `regexp.match_string("[0-9]+", "a1")?`, "true"},
		{"json", `nab go "encoding/json"`, `json.unmarshal("{\"a\": 1}", _)?["a"]`, "1"},
		{"time", `nab go "time"`, `time.parse_duration("1m30s")?`, "90000000000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := run(t, tt.imports+"\nnya("+tt.call+")\n")
			if err != nil || out != tt.want+"\n" {
				t.Errorf("printed %q, %v; want %q", out, err, tt.want)
			}
		})
	}
}

// goImportsOf lists the Go packages a program imports.
func goImportsOf(t *testing.T, source string) []string {
	t.Helper()
	prog, perrs := parser.New(lexer.New(source, "x.nyan").Tokens()).Parse()
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	var paths []string
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok && f.Go {
			paths = append(paths, f.Path)
		}
	}
	return paths
}

// goImportsOfWhisker is goImportsOf for a Whisker program.
func goImportsOfWhisker(t *testing.T, source string) []string {
	t.Helper()
	prog, perrs := whisker.Parse(source, "x.wsk")
	if len(perrs) > 0 {
		t.Fatalf("parse errors: %v", perrs)
	}
	var paths []string
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok && f.Go {
			paths = append(paths, f.Path)
		}
	}
	return paths
}

func reachable(paths []string) bool {
	for _, p := range paths {
		if _, ok := gotable.Packages[p]; !ok {
			return false
		}
	}
	return true
}

// Every meow program in testdata that calls Go prints, on the interpreter, what
// the compiled program prints — when the playground can reach its packages —
// and is refused, printing nothing, when it cannot.
func TestInterpreterMatchesCompiledProgramsThatCallGo(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "*.nyan"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no programs in testdata (%v)", err)
	}
	wsk, err := filepath.Glob(filepath.Join("..", "..", "testdata", "whisker", "*.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	ran, refused := 0, 0
	for _, file := range append(files, wsk...) {
		isWhisker := strings.HasSuffix(file, ".wsk")
		if strings.HasSuffix(file, "_test.nyan") || strings.HasSuffix(file, "_test.wsk") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		run := run
		if isWhisker {
			paths = goImportsOfWhisker(t, string(src))
			run = runWhisker
		} else {
			paths = goImportsOf(t, string(src))
		}
		if len(paths) == 0 {
			continue
		}
		golden, err := os.ReadFile(strings.TrimSuffix(strings.TrimSuffix(file, ".nyan"), ".wsk") + ".golden")
		if err != nil {
			if isWhisker {
				continue // a program that cannot run here has no golden
			}
			t.Fatalf("%s has no golden file", file)
		}
		t.Run(filepath.Base(file), func(t *testing.T) {
			if !reachable(paths) {
				refused++
				out, err := run(t, string(src))
				if out != "" || err == nil || !strings.Contains(err.Error(), "not supported in the playground") {
					t.Errorf("want a refusal before any output; printed %q, error %v", out, err)
				}
				return
			}
			ran++
			out, err := run(t, string(src))
			if err != nil {
				t.Fatalf("stopped after printing\n%s\n%v", out, err)
			}
			if out != string(golden) {
				t.Errorf("the interpreter printed\n%s\nthe compiled program printed\n%s", out, golden)
			}
		})
	}
	if ran < 2 || refused == 0 {
		t.Errorf("ran %d programs and refused %d: the testdata no longer covers both", ran, refused)
	}
}

// examplesOf reads each program in examples/, the ones the site and its
// playground show, with what it prints: the .out file beside it.
func examplesOf(t *testing.T) map[string][2]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "examples", "*.wsk"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][2]string{}
	for _, f := range files {
		code, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(strings.TrimSuffix(f, ".wsk") + ".out")
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = [2]string{string(code), string(want)}
	}
	if len(out) < 8 {
		t.Fatalf("read only %d examples from examples/", len(out))
	}
	return out
}

// Every example in the playground prints what its .out file says. An example
// that ends with an error has the error's line last in that file, after what
// was printed before it; scripts/check-examples.js compares that line too, in
// the playground's own words.
func TestPlaygroundExamplesRun(t *testing.T) {
	for name, ex := range examplesOf(t) {
		t.Run(name, func(t *testing.T) {
			code, want := ex[0], ex[1]
			out, err := runWhisker(t, code)
			if before, _, failed := strings.Cut(want, "ERROR: "); failed {
				if err == nil {
					t.Fatalf("ran to the end, want an error after\n%s", before)
				}
				want = before
			} else if err != nil {
				t.Fatalf("stopped after printing\n%s\n%v", out, err)
			}
			if out != want {
				t.Errorf("printed\n%s\nwant\n%s", out, want)
			}
		})
	}
}

// A refusal with the real table lists all eight packages, sorted.
func TestRefusalListsTheEightPackages(t *testing.T) {
	out, err := run(t, "nya(\"before\")\nnab go \"net/http\"\n")
	if out != "" || err == nil {
		t.Fatalf("out %q, err %v", out, err)
	}
	want := "encoding/json, math, regexp, strconv, strings, time, unicode, unicode/utf8"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("refusal %q lacks %q", err, want)
	}
}

// A Go type written as a call converts to it on the interpreter too (#325),
// with the table holding the types that can be converted to, and what is wrong
// with a conversion is a refusal in the same words as the checker's.
func TestRealTableConvertsToGoTypes(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"prints as the number", `nya(time.Duration(5))`, "5"},
		{"has its methods", `nya(time.Duration(90000000000).string())`, "1m30s"},
		{"after arithmetic", `nya((time.Duration(90) * time.second).string())`, "1m30s"},
		{"a month", `nya(time.Month(3).string())`, "March"},
		{"another type with the same representation", `nya(time.Month(time.Duration(2)).string())`, "February"},
		{"text read as a time", `nya(time.Time("2026-01-02T03:04:05Z").year())`, "2026"},
		{"a pipe", `nya(90000000000 |=| time.Duration |=| paw(d) { d.string() })`, "1m30s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := run(t, "nab go \"time\"\n"+tt.src+"\n")
			if err != nil || out != tt.want+"\n" {
				t.Errorf("printed %q, %v; want %q", out, err, tt.want)
			}
		})
	}
}

func TestRealTableRefusesWhatCannotBeConverted(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"lowercase", `nya(time.duration(5))`, "time.duration is a Go type; write time.Duration(5)"},
		{"a float", `nya(time.Duration(1.5))`, "time.Duration"},
		{"text", `nya(time.Duration("x"))`, "time.Duration"},
		{"no argument", `nya(time.Duration())`, "time.Duration converts one value but got 0"},
		{"two arguments", `nya(time.Duration(1, 2))`, "time.Duration converts one value but got 2"},
		{"the type itself", `nya(time.Duration)`, "time.Duration is a Go type, not a value, so it cannot be used as one"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := run(t, "nab go \"time\"\n"+tt.src+"\n")
			if out != "" || err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("printed %q, error %v; want a refusal containing %q", out, err, tt.want)
			}
		})
	}
}

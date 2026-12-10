package codegen_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
)

// extractExamples reads the Output blocks of a Whisker source the way the
// compiler does.
func extractExamples(src string) codegen.CatwalkOutput {
	l := lexer.NewWithDialect(src, "test.wsk", dialect.Whisker)
	return codegen.ExtractOutputs(l.Tokens(), dialect.Whisker.Prefixes.Output, dialect.Whisker.LineComment)
}

func TestExtractExampleSingleLine(t *testing.T) {
	co := extractExamples(`fn exampleHello() {
  print("Hello, Nyantyu!")
  // Output:
  // Hello, Nyantyu!
}`)

	want := "Hello, Nyantyu!\n"
	if got, ok := co["exampleHello"]; !ok {
		t.Fatal("exampleHello not found")
	} else if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExtractExampleMultiLine(t *testing.T) {
	co := extractExamples(`fn exampleMulti() {
  print("line1")
  print("line2")
  // Output:
  // line1
  // line2
}`)

	want := "line1\nline2\n"
	if got, ok := co["exampleMulti"]; !ok {
		t.Fatal("exampleMulti not found")
	} else if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExtractExampleMultipleFunctions(t *testing.T) {
	co := extractExamples(`fn exampleA() {
  print("aaa")
  // Output:
  // aaa
}

fn exampleB() {
  print("bbb")
  // Output:
  // bbb
}`)

	if len(co) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(co))
	}
	if co["exampleA"] != "aaa\n" {
		t.Errorf("exampleA: got %q, want %q", co["exampleA"], "aaa\n")
	}
	if co["exampleB"] != "bbb\n" {
		t.Errorf("exampleB: got %q, want %q", co["exampleB"], "bbb\n")
	}
}

func TestExtractExampleNoOutput(t *testing.T) {
	co := extractExamples(`fn exampleNoOutput() {
  print("hello")
}`)

	if len(co) != 0 {
		t.Errorf("expected 0 entries, got %d: %v", len(co), co)
	}
}

func TestExtractExampleMixedWithTest(t *testing.T) {
	co := extractExamples(`testFoo := test("foo", fn() {
  assert(true)
})

fn exampleBar() {
  print("bar")
  // Output:
  // bar
}`)

	if len(co) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(co))
	}
	if co["exampleBar"] != "bar\n" {
		t.Errorf("exampleBar: got %q, want %q", co["exampleBar"], "bar\n")
	}
}

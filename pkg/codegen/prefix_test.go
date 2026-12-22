package codegen_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/whisker"
)

func parseWhisker(t *testing.T, src string) *ast.Program {
	t.Helper()
	prog, errs := whisker.Parse(src, "calc_test.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	return prog
}

func TestExtractOutputsByPrefix(t *testing.T) {
	t.Parallel()
	src := `fn exampleGreeting() {
  print("Hello, Tama!")
  // Output:
  // Hello, Tama!
}

fn catwalk_old() {
  print("old")
  // Output:
  // old
}`
	toks := lexer.New(src, "x.wsk").Tokens()
	co := codegen.ExtractOutputs(toks)
	if got := co["exampleGreeting"]; got != "Hello, Tama!\n" {
		t.Errorf("exampleGreeting: got %q", got)
	}
	if _, ok := co["catwalk_old"]; ok {
		t.Error("catwalk_old is not an output test under the example prefix")
	}
}

func TestWhiskerExampleFunctionIsAnOutputTest(t *testing.T) {
	t.Parallel()
	prog := parseWhisker(t, "fn exampleGreeting() {\n  print(\"Hello, Tama!\")\n  // Output:\n  // Hello, Tama!\n}\n")
	g := codegen.NewTest()
	g.SetExampleOutput(codegen.ExampleOutput{"exampleGreeting": "Hello, Tama!\n"})
	code, err := g.GenerateTest(prog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(code, `rt_testing.Example(rt.NewString("exampleGreeting")`) {
		t.Errorf("exampleGreeting should be run as an output test:\n%s", code)
	}
}

// Whisker keeps no migration period: a catwalk_ function must not be left
// unrun, and the error says what to rename it to in Whisker's words.
func TestWhiskerRetiredOutputPrefixIsRefusedWithARename(t *testing.T) {
	t.Parallel()
	prog := parseWhisker(t, "fn catwalk_greeting() {\n  print(\"hi\")\n  // Output:\n  // hi\n}\n")
	g := codegen.NewTest()
	_, err := g.GenerateTest(prog)
	if err == nil {
		t.Fatal("want an error for a catwalk_ function in Whisker")
	}
	msg := err.Error()
	for _, want := range []string{"catwalk_greeting", "exampleGreeting", "rename"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q should mention %q", msg, want)
		}
	}
	if strings.Contains(msg, "Hiss") || strings.Contains(msg, "nya") {
		t.Errorf("error %q should be in Whisker's voice", msg)
	}
}

func TestWhiskerExampleWithoutOutputBlockIsAnError(t *testing.T) {
	t.Parallel()
	prog := parseWhisker(t, "fn exampleSilent() {\n  print(\"hi\")\n}\n")
	g := codegen.NewTest()
	g.SetExampleOutput(codegen.ExampleOutput{})
	_, err := g.GenerateTest(prog)
	if err == nil {
		t.Fatal("want an error for an example function with no Output block")
	}
	for _, want := range []string{"exampleSilent", "// Output:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "catwalk") {
		t.Errorf("error %q must not say catwalk to a Whisker user", err)
	}
}

func TestWhiskerExampleWithParametersIsAnError(t *testing.T) {
	t.Parallel()
	prog := parseWhisker(t, "fn exampleX(a Int) {\n  print(a)\n}\n")
	g := codegen.NewTest()
	_, err := g.GenerateTest(prog)
	if err == nil || !strings.Contains(err.Error(), "exampleX") || strings.Contains(err.Error(), "catwalk") {
		t.Errorf("got %v, want an error naming exampleX and not catwalk", err)
	}
}

// The snake_case prefixes Whisker used to have are refused with the camelCase
// name, so that a test is not silently left unrun.
func TestWhiskerSnakeCaseTestPrefixesAreRefusedWithARename(t *testing.T) {
	t.Parallel()
	for old, want := range map[string]string{"test_add_one": "testAddOne", "prop_sym": "propSym", "example_hi": "exampleHi"} {
		prog := parseWhisker(t, "fn "+old+"() {\n  print(\"hi\")\n}\n")
		g := codegen.NewTest()
		g.SetExampleOutput(codegen.ExampleOutput{})
		_, err := g.GenerateTest(prog)
		if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error naming %s", old, err, want)
		}
	}
}

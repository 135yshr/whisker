package interpreter_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/interpreter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// TestWhiskerGoldensPrintTheSameUnderTheInterpreter holds the interpreter to
// what the compiled program prints, for the programs in testdata/whisker that
// the playground can run.
func TestWhiskerGoldensPrintTheSameUnderTheInterpreter(t *testing.T) {
	for _, name := range []string{
		// A failure is a value of a type the program names, and ? takes the
		// forms the function around it allows.
		"error_types",
		"question",
		// An if is an expression, and a block is worth its last expression.
		"if_expr",
		// A self tail call in the arm of a match that ends a function is a loop.
		"tail_match",
		// Result is an ordinary sum, ? binds over the rest of the block.
		"result", "try_question", "unwrap_or_forms",
		// A ? in a branch of an if or an arm of a match binds over the rest of
		// the branch.
		"try_in_branch",
		// Type parameters are checked and erased: nothing generic at run time.
		"generics",
		// Option and Result are predeclared.
		"prelude",
	} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("..", "..", "testdata", "whisker", name+".wsk"))
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "whisker", name+".golden"))
			if err != nil {
				t.Fatal(err)
			}
			prog, perrs := whisker.Parse(string(src), name+".wsk")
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
			if err := in.RunSafe(prog); err != nil {
				t.Fatalf("runtime error: %v", err)
			}
			if buf.String() != string(want) {
				t.Errorf("the interpreter prints\n%s\nthe compiled program prints\n%s", buf.String(), want)
			}
		})
	}
}

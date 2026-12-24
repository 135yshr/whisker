package interpreter

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/whisker"
)

func TestModelIsNotSupported(t *testing.T) {
	src := "import go \"example.com/app/bank\"\nmodel bank.Counter for Int\n  get = g\n"
	prog, errs := whisker.New(lexer.New(src, "main.wsk").Tokens()).Parse()
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	interp := New(&strings.Builder{})
	interp.SetGoPackages(GoPackages{"example.com/app/bank": nil})
	err := interp.RunSafe(prog)
	if err == nil || !strings.Contains(err.Error(), "model bank.Counter is not supported in the playground") {
		t.Fatalf("got %v", err)
	}
}

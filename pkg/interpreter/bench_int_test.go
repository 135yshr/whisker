package interpreter

import (
	"io"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// intOnly is a Whisker program that does nothing but int arithmetic: the path a
// sized integer must not slow down.
const intOnly = `fn fib(n Int) Int {
  if n <= 1 { n } else { fib(n - 1) + fib(n - 2) }
}

fn sumTo(n Int) Int {
  total := fold(range(0, n), 0, fn(a Int, x Int) { a + x * x % 7 })
  total
}

a := fib(18)
b := sumTo(20000)
`

// BenchmarkIntOnly runs intOnly on the interpreter.
func BenchmarkIntOnly(b *testing.B) {
	prog, errs := whisker.Parse(intOnly, "bench.wsk")
	if len(errs) > 0 {
		b.Fatal(errs)
	}
	ti, cerrs := checker.NewWithDialect(dialect.Whisker).Check(prog)
	if len(cerrs) > 0 {
		b.Fatal(cerrs)
	}
	for b.Loop() {
		in := New(io.Discard)
		in.SetTypeInfo(ti)
		in.SetDialect(dialect.Whisker)
		if err := in.RunSafe(prog); err != nil {
			b.Fatal(err)
		}
	}
}

// Package short marks the tests that go test -short leaves out.
//
// CI runs go test -short: it keeps the tests that say the language still
// works, such as the golden programs, and leaves out those that take half a
// second or more, such as the ones that read Go's standard library or run a
// deep recursion. make test runs them all, and so does every proof that needs
// z3, which CI does not install.
package short

import "testing"

// Skip skips t under go test -short. A test calls it first.
func Skip(t testing.TB) {
	t.Helper()
	if testing.Short() {
		t.Skip("slow: run without -short, as make test does")
	}
}

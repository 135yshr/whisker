package rt

import (
	"fmt"
	"os"
)

// AsFailure returns the value as *Failure, along with true, when it is an error
// value.
func AsFailure(v Value) (*Failure, bool) {
	f, ok := v.(*Failure)
	return f, ok
}

// exitWith prints message to stderr, with the position the program was at,
// and exits with code 1.
func exitWith(message string) {
	fmt.Fprintln(os.Stderr, Located(message))
	exit(1)
}

// PanicReport is what a recovered panic, r, says: a broken contract's report,
// or the panic's own message.
func PanicReport(r any) string {
	if v, ok := r.(*Violation); ok {
		return v.Report()
	}
	return fmt.Sprint(r)
}

// RunMain invokes fn (the generated __main) and surfaces anything that
// ends the program early (a failed assertion, a `?` that met an Err at the top
// level, an internal panic) as a clean stderr message + exit 1, without
// exposing Go's runtime traceback. A broken contract is not a failure of that
// kind: its report is printed and the status is 3 (see Violation).
func RunMain(fn func() Value) {
	defer func() {
		if r := recover(); r != nil {
			if v, ok := r.(*Violation); ok {
				reportAndExit(v)
				return
			}
			if a, ok := r.(AssertionFailure); ok {
				exitWith(a.Message)
				return
			}
			fmt.Fprintln(os.Stderr, Located(fmt.Sprint(r)))
			exit(1)
		}
	}()
	fn()
}

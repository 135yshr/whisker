package meowtest

import (
	"io"
	"os"
)

// ANSI colours for the status of a test: green for PASS, red for FAIL and
// yellow for SKIP, so that a run can be read at a glance.
const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
)

// colored reports whether what is written to w should carry colour: only when
// w is a terminal, and not when NO_COLOR is set (https://no-color.org) or the
// terminal says it is dumb. Output captured into a file, a pipe or a buffer
// stays plain text.
func colored(w io.Writer) bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// paint wraps s in the colour code when the output is coloured.
func paint(code, s string) string {
	if !colored(output) {
		return s
	}
	return code + s + ansiReset
}

// statusLabel is the coloured PASS or FAIL that starts a test's line.
func statusLabel(passed bool) string {
	if passed {
		return paint(ansiGreen, "PASS")
	}
	return paint(ansiRed, "FAIL")
}

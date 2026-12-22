package rttesting

import (
	"io"
	"os"
)

// ANSI colors for the status of a test: green for PASS, red for FAIL and
// yellow for SKIP, so that a run can be read at a glance.
const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
)

// colored reports whether what is written to w should carry color: only when
// w is a terminal, and not when NO_COLOR is set (https://no-color.org) or the
// terminal says it is dumb. Output captured into a file, a pipe or a buffer
// stays plain text.
func colored(w io.Writer) bool {
	return coloredIn(w, os.LookupEnv)
}

// coloredIn is colored reading the environment through lookupEnv, so that a
// test can hand it the variables rather than set them for the whole process.
func coloredIn(w io.Writer, lookupEnv func(string) (string, bool)) bool {
	if _, ok := lookupEnv("NO_COLOR"); ok {
		return false
	}
	if term, _ := lookupEnv("TERM"); term == "dumb" {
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

// paint wraps s in the color code when the output is colored.
func paint(code, s string) string {
	if !colored(output) {
		return s
	}
	return code + s + ansiReset
}

// statusLabel is the colored PASS or FAIL that starts a test's line.
func statusLabel(passed bool) string {
	if passed {
		return paint(ansiGreen, "PASS")
	}
	return paint(ansiRed, "FAIL")
}

package rttesting

import (
	"bytes"
	"os"
	"testing"
)

// env is an environment of the variables given, to hand to coloredIn in place
// of the process's own.
func env(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

// A buffer, a file or a pipe is not a terminal, so what is written there stays
// plain text.
func TestStatusIsPlainWhenNotATerminal(t *testing.T) {
	t.Parallel()
	xterm := env(map[string]string{"TERM": "xterm"})
	var buf bytes.Buffer
	if coloredIn(&buf, xterm) {
		t.Fatal("a buffer must not be colored")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if coloredIn(f, xterm) {
		t.Fatal("a regular file must not be colored")
	}
}

// A character device is what a terminal is. /dev/null stands in for one here.
func TestStatusIsColoredOnACharacterDevice(t *testing.T) {
	t.Parallel()
	dev := openDevNull(t)
	if !coloredIn(dev, env(map[string]string{"TERM": "xterm"})) {
		t.Fatal("a character device should be colored")
	}
}

// On a terminal, the status labels carry their colors.
// Not parallel: writes the package's output, and colored reads TERM and NO_COLOR from the process environment.
func TestStatusLabelsAreColoredOnACharacterDevice(t *testing.T) {
	t.Setenv("TERM", "xterm")
	unsetNoColor(t)
	dev := openDevNull(t)

	old := output
	output = dev
	defer func() { output = old }()

	cases := map[string]string{
		statusLabel(true):         ansiGreen + "PASS" + ansiReset,
		statusLabel(false):        ansiRed + "FAIL" + ansiReset,
		paint(ansiYellow, "SKIP"): ansiYellow + "SKIP" + ansiReset,
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestNoColorAndDumbTerminalTurnColorOff(t *testing.T) {
	t.Parallel()
	dev := openDevNull(t)

	for name, vars := range map[string]map[string]string{
		"NO_COLOR":  {"TERM": "xterm", "NO_COLOR": ""},
		"TERM=dumb": {"TERM": "dumb"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if coloredIn(dev, env(vars)) {
				t.Fatalf("%v must turn color off", vars)
			}
		})
	}
}

func openDevNull(t *testing.T) *os.File {
	t.Helper()
	dev, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Skip("no null device:", err)
	}
	info, err := dev.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		dev.Close()
		t.Skip("the null device is not a character device here")
	}
	t.Cleanup(func() { dev.Close() })
	return dev
}

// unsetNoColor removes NO_COLOR for the test, restoring it afterwards.
func unsetNoColor(t *testing.T) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
}

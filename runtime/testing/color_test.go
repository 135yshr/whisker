package rttesting

import (
	"bytes"
	"os"
	"testing"
)

// A buffer, a file or a pipe is not a terminal, so what is written there stays
// plain text.
func TestStatusIsPlainWhenNotATerminal(t *testing.T) {
	t.Setenv("TERM", "xterm")
	var buf bytes.Buffer
	if colored(&buf) {
		t.Fatal("a buffer must not be colored")
	}
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if colored(f) {
		t.Fatal("a regular file must not be colored")
	}
}

// A character device is what a terminal is. /dev/null stands in for one here.
func TestStatusIsColoredOnACharacterDevice(t *testing.T) {
	t.Setenv("TERM", "xterm")
	unsetNoColor(t)
	dev := openDevNull(t)
	if !colored(dev) {
		t.Fatal("a character device should be colored")
	}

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
	dev := openDevNull(t)

	t.Run("NO_COLOR", func(t *testing.T) {
		t.Setenv("TERM", "xterm")
		t.Setenv("NO_COLOR", "")
		if colored(dev) {
			t.Fatal("NO_COLOR, even empty, must turn color off")
		}
	})
	t.Run("TERM=dumb", func(t *testing.T) {
		t.Setenv("TERM", "dumb")
		if colored(dev) {
			t.Fatal("a dumb terminal must not be colored")
		}
	})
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

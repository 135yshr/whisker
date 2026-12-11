package compiler

import "testing"

func TestHasOverlayReadsGOFLAGSAsTheGoCommandDoes(t *testing.T) {
	for flags, want := range map[string]bool{
		"":                            false,
		"-mod=mod":                    false,
		"-mod=mod -overlay=/x.json":   true,
		"--overlay=/x.json":           true,
		"-overlay":                    true,
		"-trimpath   -overlay=a.json": true,
		"-overlays=/x.json":           false,
		"overlay=/x.json":             false,
		"-tags=overlay":               false,
	} {
		if got := hasOverlay(flags); got != want {
			t.Errorf("hasOverlay(%q) = %v, want %v", flags, got, want)
		}
	}
}

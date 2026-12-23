package compiler

import "testing"

func TestHasOverlayReadsGOFLAGSAsTheGoCommandDoes(t *testing.T) {
	t.Parallel()
	for flags, want := range map[string]bool{
		"":                            false,
		"-mod=mod":                    false,
		"-mod=mod -overlay=/x.json":   true,
		"-mod=mod\n-overlay=/x.json":  true,
		"--overlay=/x.json":           true,
		"-overlay":                    true,
		"-trimpath   -overlay=a.json": true,
		"-overlays=/x.json":           false,
		"overlay=/x.json":             false,
		"-tags=overlay":               false,
		// go env keeps the quotes GOFLAGS was written with, and the go
		// command takes a field wrapped in them as the flag inside.
		`"-overlay=/x.json"`:              true,
		`'-overlay=/x.json'`:              true,
		`-mod=mod "--overlay=/a b.json"`:  true,
		`'-trimpath' "-overlay"`:          true,
		`"-tags=overlay"`:                 false,
		`"-mod=mod" '-tags=a -overlay=b'`: false,
		// A quote left open: the go command refuses it, and what it holds
		// is not known.
		`-mod=mod "-trimpath`: true,
	} {
		if got := hasOverlay(flags); got != want {
			t.Errorf("hasOverlay(%q) = %v, want %v", flags, got, want)
		}
	}
}

// The build's GOEXPERIMENT is read as the go command settles it, so that the
// reader can refuse encoding/json when it is not the one the model follows.
func TestGoTargetReadsGOEXPERIMENT(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A value saved with go env -w would stand in for the empty one.
	if got := (&Compiler{env: withEnv("GOENV=off", "GOEXPERIMENT=nojsonv2")}).goTargetOf(dir).experiment; got != "nojsonv2" {
		t.Errorf("got %q", got)
	}
	if got := (&Compiler{env: withEnv("GOENV=off", "GOEXPERIMENT=")}).goTargetOf(dir); got.experiment != "" || got.version == "" {
		t.Errorf("got %+v", got)
	}
}

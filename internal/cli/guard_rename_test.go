package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/dialect"
)

func TestGuardRename(t *testing.T) {
	fn := func(name, contract string) string {
		return "fn " + name + "(x Int) Int\n" + contract + "{\n  if x < 0 { 0 } else { x }\n}\n"
	}
	ens := "  ensures result >= 0 && result >= x\n"
	removed := "a.wsk: clamp: removed, it had a contract"
	cases := []struct {
		name     string
		old, new string
		failure  string // part of the one reported line, or "" for none
		note     string // the one note, or "" for none
	}{
		{"pure rename", fn("clamp", ens), fn("clampLow", ens), "", "a.wsk: clamp: renamed to clampLow"},
		{"rename and tighten", fn("clamp", "  ensures result >= 0\n"), fn("clampLow", ens), "", "a.wsk: clamp: renamed to clampLow"},
		{"rename and loosen", fn("clamp", ens), fn("clampLow", "  ensures result >= 0\n"), "a.wsk: clamp: renamed to clampLow, and its contract was loosened", ""},
		{"two candidates", fn("clamp", ens), fn("clampLow", ens) + fn("clampHigh", ens), removed, ""},
		{"parameters differ", fn("clamp", ens), "fn clampLow(y Int) Int\n  ensures result >= 0 && result >= y\n{\n  if y < 0 { 0 } else { y }\n}\n", removed, ""},
		{"effect differs", fn("clamp", ens), "effect " + fn("clampLow", ens), removed, ""},
		{"target is not new", fn("clamp", ens) + fn("clampLow", ens), fn("clampLow", ens), removed, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lines, notes := guardProved(t, dialect.Whisker, c.old, c.new)
			if c.failure == "" && len(lines) > 0 || c.failure != "" && (len(lines) != 1 || !strings.Contains(lines[0], c.failure)) {
				t.Errorf("lines = %q, want %q", lines, c.failure)
			}
			if c.note == "" && len(notes) > 0 || c.note != "" && (len(notes) != 1 || notes[0] != c.note) {
				t.Errorf("notes = %q, want %q", notes, c.note)
			}
		})
	}
}

func TestGuardRenameMeow(t *testing.T) {
	src := func(name string) string { return "meow " + name + "(x int) int\n  vow prey >= 0\n{\n  x\n}\n" }
	lines, notes := guardProved(t, dialect.Meow, src("clamp"), src("clamp_low"))
	if len(lines) != 0 || len(notes) != 1 || notes[0] != "a.nyan: clamp: renamed to clamp_low" {
		t.Errorf("lines = %q, notes = %q", lines, notes)
	}
}

package cli

import (
	"slices"
	"testing"
)

// A requirement ID names a clause and is no part of what it promises: one that
// changed on a clause that did not is information, and a clause removed with
// its ID is a clause removed.
func TestGuardRequirementIDs(t *testing.T) {
	t.Parallel()
	fn := func(contract string) string {
		return "fn f(a Int) Int\n" + contract + "{\n  a\n}\n"
	}
	cases := []struct {
		name         string
		old, new     string
		lines, notes []string
	}{
		{"ID kept", fn("  ensures \"F-1\": result >= 0\n"), fn("  ensures \"F-1\": result >= 0\n"), nil, nil},
		{"ID changed", fn("  ensures \"F-1\": result >= 0\n"), fn("  ensures \"F-2\": result >= 0\n"),
			nil, []string{`f.wsk: f: ensures result >= 0: requirement ID changed from "F-1" to "F-2"`}},
		{"ID added", fn("  requires a > 0\n"), fn("  requires \"F-1\": a > 0\n"),
			nil, []string{`f.wsk: f: requires a > 0: requirement ID "F-1" added`}},
		{"ID taken off, the clause kept", fn("  requires \"F-1\": a > 0\n"), fn("  requires a > 0\n"),
			nil, []string{`f.wsk: f: requires a > 0: requirement ID "F-1" removed, the clause kept`}},
		{"clause removed with its ID", fn("  ensures \"F-1\": result >= 0\n  ensures result >= a\n"), fn("  ensures result >= a\n"),
			[]string{`f.wsk: f: ensures removed or changed: "F-1": result >= 0`}, nil},
		{"clause changed under its ID", fn("  ensures \"F-1\": result >= 0\n"), fn("  ensures \"F-1\": result >= 1\n"),
			[]string{`f.wsk: f: ensures removed or changed: "F-1": result >= 0`}, nil},
		{"clauses with IDs swapped", fn("  ensures \"F-1\": result >= 0\n  ensures \"F-2\": result >= a\n"),
			fn("  ensures \"F-2\": result >= a\n  ensures \"F-1\": result >= 0\n"), nil, nil},
		{"two IDs on one clause text, one renamed", fn("  requires \"F-1\": a > 0\n  requires \"F-2\": a > 0\n"),
			fn("  requires \"F-2\": a > 0\n  requires \"F-3\": a > 0\n"),
			nil, []string{`f.wsk: f: requires a > 0: requirement ID changed from "F-1" to "F-3"`}},
	}
	// A function renamed with its clauses kept says what became of their IDs
	// too, under its new name.
	renamed := func(name, contract string) string {
		return "fn " + name + "(a Int) Int\n" + contract + "{\n  a\n}\n"
	}
	cases = append(cases, struct {
		name         string
		old, new     string
		lines, notes []string
	}{"renamed, an ID changed, added and taken off",
		renamed("f", "  requires \"F-1\": a > 0\n  requires a < 9\n  ensures \"F-3\": result >= 0\n"),
		renamed("g", "  requires \"F-2\": a > 0\n  requires \"G-1\": a < 9\n  ensures result >= 0\n"),
		nil, []string{
			`f.wsk: f: renamed to g`,
			`f.wsk: g: requires a > 0: requirement ID changed from "F-1" to "F-2"`,
			`f.wsk: g: requires a < 9: requirement ID "G-1" added`,
			`f.wsk: g: ensures result >= 0: requirement ID "F-3" removed, the clause kept`,
		}})
	t.Run("through git", func(t *testing.T) {
		t.Parallel()
		dir := guardRepo(t, map[string]string{"a.wsk": fn("  ensures \"F-1\": result >= 0\n")})
		writeGuardFile(t, dir, "a.wsk", fn("  ensures \"F-2\": result >= 0\n"))
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		want := "a.wsk: f: ensures result >= 0: requirement ID changed from \"F-1\" to \"F-2\"\nNo declarations loosened since HEAD\n"
		if code != 0 || out != want || errs != "" {
			t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
		}
	})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lines, notes := guardCompareWith("f.wsk", parseGuard(t, c.old), parseGuard(t, c.new), nil)
			if !slices.Equal(lines, c.lines) || !slices.Equal(notes, c.notes) {
				t.Errorf("lines %q, notes %q\nwant lines %q, notes %q", lines, notes, c.lines, c.notes)
			}
		})
	}
}

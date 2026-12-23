package cli

import (
	"slices"
	"testing"
)

// The clauses of a type are compared as a function's requires clauses are, but
// for the direction: a type's clause is a promise about every value, so one
// removed or changed is reported, and no solver is asked whether the new one
// is as strong.
func TestGuardTypeClauses(t *testing.T) {
	t.Parallel()
	decl := func(name, clauses string) string {
		return "type " + name + " struct { lo Int, hi Int }\n" + clauses
	}
	both := "  requires \"RANGE-1\": lo <= hi\n  requires hi < 100\n"
	base := decl("Range", both)
	lost := []string{
		`f.wsk: Range: requires removed or changed: "RANGE-1": lo <= hi`,
		`f.wsk: Range: requires removed or changed: hi < 100`,
	}
	cases := []struct {
		name         string
		old, new     string
		lines, notes []string
	}{
		{"unchanged", base, base, nil, nil},
		{"reordered", base, decl("Range", "  requires hi < 100\n  requires \"RANGE-1\": lo <= hi\n"), nil, nil},
		{"added", base, decl("Range", both+"  requires lo > 0\n"), nil, nil},
		{"added to a type that had none", decl("Range", ""), base, nil, nil},
		{"all removed", base, decl("Range", ""), lost, nil},
		{"one removed", base, decl("Range", "  requires hi < 100\n"), lost[:1], nil},
		{"rewritten, stronger", base, decl("Range", "  requires \"RANGE-1\": lo <= hi\n  requires hi < 50\n"), lost[1:], nil},
		{"one of two alike removed", decl("Range", "  requires lo <= hi\n  requires lo <= hi\n"), decl("Range", "  requires lo <= hi\n"),
			[]string{`f.wsk: Range: requires removed or changed: lo <= hi`}, nil},
		{"field renamed", base, "type Range struct { low Int, hi Int }\n  requires \"RANGE-1\": low <= hi\n  requires hi < 100\n",
			lost[:1], nil},
		{"ID changed", base, decl("Range", "  requires \"RANGE-9\": lo <= hi\n  requires hi < 100\n"),
			nil, []string{`f.wsk: Range: requires lo <= hi: requirement ID changed from "RANGE-1" to "RANGE-9"`}},
		{"ID removed", base, decl("Range", "  requires lo <= hi\n  requires hi < 100\n"),
			nil, []string{`f.wsk: Range: requires lo <= hi: requirement ID "RANGE-1" removed, the clause kept`}},
		{"ID added", base, decl("Range", "  requires \"RANGE-1\": lo <= hi\n  requires \"RANGE-2\": hi < 100\n"),
			nil, []string{`f.wsk: Range: requires hi < 100: requirement ID "RANGE-2" added`}},
		{"type removed", base, "x := 1\n", []string{`f.wsk: Range: removed, it had a contract`}, nil},
		{"type without clauses removed", decl("Range", ""), "x := 1\n", nil, nil},
		{"renamed", base, decl("Span", both), nil, []string{`f.wsk: Range: renamed to Span`}},
		{"renamed, an ID changed", base, decl("Span", "  requires lo <= hi\n  requires hi < 100\n"), nil, []string{
			`f.wsk: Range: renamed to Span`,
			`f.wsk: Span: requires lo <= hi: requirement ID "RANGE-1" removed, the clause kept`,
		}},
		{"renamed and loosened", base, decl("Span", "  requires hi < 100\n"),
			[]string{`f.wsk: Range: renamed to Span, and its contract was loosened: it had a contract that the new one does not keep`}, nil},
		{"renamed, a clause added", base, decl("Span", both+"  requires lo > 0\n"), nil,
			[]string{`f.wsk: Range: renamed to Span`}},
		{"one as it was and one with a clause more", base, decl("Span", both) + decl("Other", both+"  requires lo > 0\n"), nil,
			[]string{`f.wsk: Range: renamed to Span`}},
		{"two with a clause more", base, decl("Span", both+"  requires lo > 0\n") + decl("Other", both+"  requires lo > 1\n"),
			[]string{`f.wsk: Range: removed, it had a contract`}, nil},
		{"two that could be it", base, decl("Span", both) + decl("Other", both),
			[]string{`f.wsk: Range: removed, it had a contract`}, nil},
		{"two claim one", base + decl("Old", both), decl("Span", both),
			[]string{`f.wsk: Range: removed, it had a contract`, `f.wsk: Old: removed, it had a contract`}, nil},
		{"other fields under another name", base, "type Span struct { lo Int, hi UInt }\n" + both,
			[]string{`f.wsk: Range: removed, it had a contract`}, nil},
		{"became a sum type", base, "type Range struct {\n  Closed(lo Int, hi Int)\n  Empty\n}\n", lost, nil},
		{"became an alias", base, decl("Span", both) + "type Range = Span\n", lost, nil},
		{"became a new type", base, "type Range Int\n", lost, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lines, notes := guardCompareWith("f.wsk", parseGuard(t, c.old), parseGuard(t, c.new), nil)
			if !slices.Equal(lines, c.lines) || !slices.Equal(notes, c.notes) {
				t.Errorf("lines %q, notes %q\nwant lines %q, notes %q", lines, notes, c.lines, c.notes)
			}
		})
	}
	// The command asks no solver of a type: a clause that is weaker or
	// stronger is reported alike, with z3 or without.
	t.Run("through git", func(t *testing.T) {
		t.Parallel()
		dir := guardRepo(t, map[string]string{"a.wsk": decl("Range", "  requires lo < hi\n")})
		writeGuardFile(t, dir, "a.wsk", decl("Range", "  requires lo <= hi\n"))
		out, errs, code := guardIn(t, dir, "-since", "HEAD")
		wantOut := "a.wsk: Range: requires removed or changed: lo < hi\n"
		wantErr := "error: guard found declarations that were loosened since HEAD, a person should review them\n"
		if code != 1 || out != wantOut || errs != wantErr {
			t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
		}
	})
}

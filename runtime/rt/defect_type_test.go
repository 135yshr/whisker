package rt_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

// recovered runs fn and answers with what it panicked with.
func recovered(fn func()) (r any) {
	defer func() { r = recover() }()
	fn()
	return nil
}

// A Go package written by export go lets a defect through as a panic, and a Go
// caller recovers it as a *rt.Defect: a broken contract and an operation that
// cannot be done alike.
func TestADefectIsRecoveredAsADefect(t *testing.T) {
	t.Parallel()
	r := recovered(func() { rt.Violated(rt.KindRequires, "f", "x > 0", "a.wsk:1:1", "x", rt.NewInt(-1)) })
	d, ok := r.(*rt.Defect)
	if !ok {
		t.Fatalf("a broken requires panicked with %T, not *rt.Defect", r)
	}
	if !strings.Contains(d.Error(), "f requires x > 0") || !strings.Contains(d.Error(), "x = -1") {
		t.Errorf("the defect should hold what the program would print, got %q", d.Error())
	}

	r = recovered(func() { rt.Defectf("error: division by zero") })
	if d, ok := r.(*rt.Defect); !ok || d.Msg() != "error: division by zero" {
		t.Errorf("a defect panicked with %#v", r)
	}
}

// enterFromHere calls EnterFromGo as an exported function does, one frame
// above the Go code that called it.
func enterFromHere() { rt.EnterFromGo() }

// A function of an exported package, called from Go, is at the line of Go
// that called it until the Whisker function runs: a defect raised converting
// what Go handed in, and a broken requires, name that line.
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestEnterFromGoIsWhereTheGoCallerIs(t *testing.T) {
	// Put the position back after, so the tests that run in parallel later
	// do not report this one's.
	original := rt.Where()
	t.Cleanup(func() { rt.Here(original) })
	rt.Here("elsewhere.wsk:10:1")
	enterFromHere()
	if got := rt.Where(); !strings.Contains(got, "defect_type_test.go:") {
		t.Errorf("the position should be the Go caller's file and line, got %q", got)
	}
	if got := rt.TakeSite(); !strings.Contains(got, "defect_type_test.go:") {
		t.Errorf("the site should be the Go caller's file and line, got %q", got)
	}
	r := recovered(func() { rt.Defectf("error: no variant") })
	if d, ok := r.(*rt.Defect); !ok || !strings.Contains(d.Error(), "defect_type_test.go:") {
		t.Errorf("a defect raised next should name the Go caller, got %#v", r)
	}
}

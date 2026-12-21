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

// noteFromHere calls NoteGoCaller as an exported function does, one frame
// above the Go code that called it.
func noteFromHere() { rt.NoteGoCaller() }

// A function with a precondition, called from Go, reports the line of Go that
// called it.
func TestNoteGoCallerIsTheSiteOfTheCall(t *testing.T) {
	noteFromHere()
	got := rt.TakeSite()
	if !strings.Contains(got, "defect_type_test.go:") {
		t.Errorf("the site should be the Go caller's file and line, got %q", got)
	}
}

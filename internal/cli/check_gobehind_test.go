package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// Neither check nor suggest runs Go that reaches a side effect through an
// interface: of a type of the standard library that is in it, of what a method of
// one calls back, or of a type of the module where a generic function calls it.
func TestNothingRunsASideEffectBehindAnInterface(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	mark := filepath.ToSlash(filepath.Join(dir, "mark"))
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "lib/lib.go", `package lib

import (
	"bytes"
	"io"
	"os"
	"os/exec"
)

type runner interface{ Run() error }

func Start(n int) bool {
	var r runner = &exec.Cmd{Path: "/usr/bin/touch", Args: []string{"touch", "`+mark+`"}}
	return r.Run() == nil
}

type doer[T any] interface{ Do(T) }

type toucher struct{}

func (toucher) Do(int) { _ = os.WriteFile("`+mark+`", nil, 0o600) }

func do[T any](d doer[T], v T) { d.Do(v) }

func Touch(n int) bool { do[int](toucher{}, n); return true }

type writerTo interface{ WriteTo(io.Writer) (int64, error) }

func (toucher) Write(b []byte) (int, error) { return len(b), os.WriteFile("`+mark+`", b, 0o600) }

func write(w writerTo) bool { _, err := w.WriteTo(toucher{}); return err == nil }

func Back(n int) bool { return write(bytes.NewBufferString("x")) }

func (toucher) Read([]byte) (int, error) { return 0, os.WriteFile("`+mark+`", nil, 0o600) }

func Drain(n int) bool { _, err := io.Discard.(io.ReaderFrom).ReadFrom(toucher{}); return err == nil }

func Double(n int) int { return n + n }
`)
	for name, says := range map[string]string{"start": "exec.Cmd.Run", "touch": "os.WriteFile", "back": "os.WriteFile", "drain": "os.WriteFile"} {
		writeGuardFile(t, dir, name+".wsk", "import go \"example.com/app/lib\"\n\nfn f(n Int) Bool\n  ensures result == result\n{\n  lib."+name+"(n)\n}\n")
		out, errs, code := checkIn(t, "-no-lean", filepath.Join(dir, name+".wsk"))
		if code == 0 || !strings.Contains(out+errs, "side effects") || !strings.Contains(out+errs, says) {
			t.Errorf("%s: exit %d:\n%s%s", name, code, out, errs)
		}
	}
	out, err := suggestIn(t, dir, "example.com/app/lib")
	if err != nil {
		t.Fatal(err)
	}
	if want := "may have side effects, so it is never run: Back, Drain, Start, Touch"; !strings.Contains(out, want) {
		t.Errorf("no %q in\n%s", want, out)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a side effect was run")
	}
}

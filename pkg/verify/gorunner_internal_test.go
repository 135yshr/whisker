package verify

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
)

// A comparison program that does not answer in time is stopped, and the
// comparison is an error, which leaves the proof unknown.
func TestAComparisonThatTakesTooLongIsStopped(t *testing.T) {
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	if runtime.GOOS == "windows" {
		t.Skip("the program that does not answer is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "compare")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &GoRunner{bins: map[string]string{"example.com/app/calc": bin}, timeout: 200 * time.Millisecond}
	f := &goreader.Func{Pkg: "example.com/app/calc", Name: "Max", Qualified: "calc.Max"}
	start := time.Now()
	_, err := r.Run(f, [][]rt.Value{{rt.NewInt(1)}})
	if err == nil || !strings.Contains(err.Error(), "did not answer within 200ms") {
		t.Fatalf("got %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
}

// The modules a go.mod names are those it requires and replaces, on a line
// or in a block, and a module that replaces one; a directory is not one.
func TestTheModulesAGoModNames(t *testing.T) {
	t.Parallel()
	gomod := "module example.com/app/whisker_build\n\ngo 1.27\n\n" +
		"require example.com/a v1.0.0 // indirect\n\n" +
		"require (\n\t\"example.com/b\" v1.0.0\n\texample.com/c v1.0.0\n)\n\n" +
		"replace example.com/d => ../d\n\n" +
		"replace (\n\texample.com/e v1.0.0 => example.com/f v1.1.0\n\texample.com/g => /abs/g\n)\n\n" +
		"exclude example.com/h v1.0.0\n"
	got := namedModules(gomod)
	want := []string{"example.com/a", "example.com/b", "example.com/c", "example.com/d", "example.com/e", "example.com/f", "example.com/g"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if name := freeElem("", "example.com/c", []string{"example.com/c/whiskergodiff/x", "example.com/c/whiskergodiff1"}); name != "whiskergodiff2" {
		t.Errorf("free element %s", name)
	}
}

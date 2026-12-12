package verify

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
)

// A comparison program that does not answer in time is stopped, and the
// comparison is an error, which leaves the proof unknown.
func TestAComparisonThatTakesTooLongIsStopped(t *testing.T) {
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

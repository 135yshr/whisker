package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/compare"
)

func TestCompareWritesWhatItFoundSoFar(t *testing.T) {
	t.Parallel()
	p := &partial{report: compare.Report{What: "example.com/m", Old: "v1", New: "v2"}, run: []compared{{f: compare.Func{Key: "A"}}, {f: compare.Func{Key: "B"}}}}
	var out strings.Builder
	p.write(&out, "the run was interrupted before it was reached")
	if out.Len() != 0 {
		t.Errorf("written with nothing run:\n%s", out.String())
	}
	p.add(compare.Result{Key: "A", Status: compare.Same, Compared: 3})
	p.write(&out, "the run was interrupted before it was reached")
	for _, want := range []string{"A: same on 3 inputs", "B: not compared: the run was interrupted before it was reached", "1 not compared"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
}

func TestCompareTimeout(t *testing.T) {
	t.Parallel()
	a, err := parseCompareArgs([]string{"-timeout", "90s", "example.com/m", "v1.0.0", "v1.1.0"})
	if err != nil || a.timeout.Seconds() != 90 {
		t.Errorf("got %v, %v", a.timeout, err)
	}
	if _, err := parseCompareArgs([]string{"-timeout=0", "example.com/m", "v1.0.0", "v1.1.0"}); err == nil {
		t.Error("a time of 0 was taken")
	}
}

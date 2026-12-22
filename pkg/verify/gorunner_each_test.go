package verify_test

import (
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
)

const eachLib = `package lib

func Down(n int) int {
	if n <= 0 {
		return 0
	}
	return Down(n-1) + 1
}

func Spin(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s += i % 7
	}
	return s
}
`

// RunEach gives each input a time and a stack of its own: an input that does
// not end in its time, or that runs out of stack, is answered so, and the
// inputs after it are run and answered as ever.
func TestRunEachAnswersAnInputThatHangsOrRunsOutOfStackAndGoesOn(t *testing.T) {
	// Not parallel: each input has 1s to answer, which a loaded machine can take just to start the program.
	_, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": eachLib}, "lib.Down", "lib.Spin")
	byName := map[string]*goreader.Func{}
	for _, f := range funcs {
		byName[f.Name] = f
	}
	ints := func(ns ...int64) [][]rt.Value {
		var out [][]rt.Value
		for _, n := range ns {
			out = append(out, []rt.Value{rt.NewInt(n)})
		}
		return out
	}

	got, err := run.RunEach(byName["Down"], ints(3, 1<<40, 5), 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || strings.Join(got[0].Results, " ") != "3" || !got[1].Ended || !strings.Contains(got[1].Message, "stack") ||
		strings.Join(got[2].Results, " ") != "5" {
		t.Errorf("Down: %+v", got)
	}

	start := time.Now()
	got, err = run.RunEach(byName["Spin"], ints(3, 1<<62, 4), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || strings.Join(got[0].Results, " ") != "3" || !got[1].Slow || got[1].Ended ||
		strings.Join(got[2].Results, " ") != "6" {
		t.Errorf("Spin: %+v", got)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the input that does not end was not stopped: %s", took)
	}
}

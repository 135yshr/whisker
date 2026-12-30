package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/leandiff"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// model is an exported file whose Lean model is to be held to the program it
// was written from (see compareModel).
type model struct {
	// path is the program's file, source the bytes of it the model was
	// written from, res what export lean wrote of them, and f the file read.
	path   string
	source []byte
	res    *leanexport.Result
	f      *leanprove.File
	// under are the bytes of the file that source, a test file at path, was
	// read with, and nil when it was read alone.
	under []byte
	// files are the files the program imports, as the model was written from
	// them, and prog the program, which names what they declare; each nil when
	// the program is of one file.
	files *reader
	prog  *ast.Program
	// gp are the Go packages the program was checked with, kept until the
	// comparison is done: the Go functions are built where they were read.
	gp types.GoPackages
	// leanBin is the lean program, as -lean gives it, lib the folder of
	// Whisker's Lean library built with it, and dir a folder Lean may write
	// in.
	leanBin, lib, dir string
	// settings are the seed and the number of inputs.
	settings *propSettings
	// plant changes the model before it is compared, and perInput is the
	// time Lean is given to evaluate one input (see plantLean and
	// comparePerInput).
	plant    func(string) string
	perInput time.Duration
	// goPerCall is the time a run of a function on one input is given in
	// Go before it is interrupted (verify.RunTime when 0).
	goPerCall time.Duration
}

// proveCompare holds the Lean model of an exported file to the program
// before an AI is asked for a proof, and reports true when they agree on
// every input compared. `prove -check` (#205) is to call it the same way
// before it checks the proofs it is given. A test stands in a comparison of
// its own (see runEnv).
var proveCompare = compareModel

// comparePerInput is how long Lean is given to evaluate one input of the
// comparison, and it has as long as it has to check a file to take the
// definitions before the first: nothing else bounds it, so that each input has
// its own time however many there are. plantLean changes the Lean model before
// it is compared. A test stands in a time of its own, or a model with a bug
// planted (see runEnv).
var (
	comparePerInput = leandiff.InputTimeout
	plantLean       = func(src string) string { return src }
)

// compareModel compares each definition of the model with what it was written
// from, run compiled (see leandiff), and tells stderr what it found: how many
// inputs each was compared on, or where the two differ.
func compareModel(m model, stderr io.Writer) bool {
	seed, count, err := m.settings.get()
	if err != nil {
		report(stderr, err)
		return false
	}
	lean, err := exec.LookPath(m.leanBin)
	if err == nil {
		lean, err = filepath.Abs(lean)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: lean is not installed (%s was not found): install Lean 4, or give its path with -lean\n", m.leanBin)
		return false
	}
	ask, cancel := context.WithTimeout(context.Background(), askTimeout)
	lean = leanprove.ResolveLean(ask, lean)
	cancel()
	plant, perInput := m.plant, m.perInput
	if plant == nil {
		plant = plantLean
	}
	if perInput == 0 {
		perInput = comparePerInput
	}
	f, err := leanprove.Read(plant(m.f.Source))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return false
	}
	var probe *leanprove.File
	if m.res.Probe != "" {
		if probe, err = leanprove.Read(plant(m.res.Probe)); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return false
		}
	}
	run := &modelRun{m: m}
	defer run.close()
	rep, err := leandiff.Compare(context.Background(), leandiff.Config{
		File: f, Defs: m.res.Defs, Probe: probe, Seed: seed, Count: count,
		Run: run.run, Eval: leandiff.RunEval(lean, m.dir, m.lib), PerInput: perInput, Start: leanTimeout,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: The Lean model could not be compared with Go: %s\n", m.shown(strings.TrimPrefix(err.Error(), "error: ")))
		return false
	}
	if rep.Failed() {
		fmt.Fprintln(stderr, "error: The Lean model does not do what the program does, so no proof is asked for:")
		for _, p := range rep.Problems() {
			fmt.Fprintf(stderr, "  %s\n", m.shown(p))
		}
		return false
	}
	fmt.Fprintln(stderr, m.shown(rep.Summary()))
	for _, l := range rep.LeftOut() {
		fmt.Fprintln(stderr, m.shown(l))
	}
	return true
}

// leanText is a string literal, or what is between two.
var leanText = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[^"]+`)

// shown is said, a line about the program, with its names as the file of the
// model writes them.
func (m model) shown(said string) string {
	if m.prog == nil {
		return said
	}
	return m.prog.Shown(m.path, leanText.ReplaceAllStringFunc(said, func(part string) string {
		if strings.HasPrefix(part, `"`) {
			return part // a value
		}
		for _, d := range m.res.Defs {
			if d.Func != nil && strings.HasPrefix(d.Name, "«") && strings.Contains(d.Func.Name, dialect.LabelSep) {
				part = strings.ReplaceAll(part, d.Name, d.Func.Name)
			}
		}
		for _, label := range m.prog.Labels {
			part = strings.ReplaceAll(part, label+"'", label+dialect.LabelSep) // as leanexport writes it
		}
		return part
	}))
}

// modelRun runs the definitions of a model as the program: a Go function by
// the program verify compares Go functions with, a Whisker function by one
// that calls the program's functions (see compiler.BuildCalls). Each is built
// once, when it is first needed.
type modelRun struct {
	m     model
	goRun verify.GoRun
	calls *compiler.Calls
}

// goCallTime is how long a run of a Go function on one input may take before it
// is interrupted: its steps stop it sooner (see goreader.CountSteps).
func (m model) goCallTime() time.Duration {
	if m.goPerCall != 0 {
		return m.goPerCall
	}
	return verify.RunTime
}

func (r *modelRun) close() {
	if r.calls != nil {
		r.calls.Close()
	}
}

func (r *modelRun) run(d *leanexport.Def, cases [][]rt.Value) ([]leandiff.Outcome, error) {
	if d.Go != nil {
		return r.runGo(d.Go, cases)
	}
	if r.calls == nil {
		var names []string
		for _, def := range r.m.res.Defs {
			if def.Func != nil {
				names = append(names, def.Func.Name)
			}
		}
		var calls *compiler.Calls
		var err error
		c := compiler.New(nil)
		if r.m.files != nil {
			c.SetFiles(r.m.files.file)
		}
		if r.m.under == nil {
			calls, err = c.BuildCalls(r.m.path, r.m.source, names)
		} else {
			calls, err = c.BuildTestCalls(inferSourceFile(r.m.path), r.m.under, r.m.source, names)
		}
		if err != nil {
			return nil, err
		}
		r.calls = calls
	}
	args := make([][]string, len(cases))
	for i, c := range cases {
		for _, v := range c {
			args[i] = append(args[i], rttesting.EncodeValue(v))
		}
	}
	got, err := r.calls.Run(d.Func.Name, args)
	if err != nil {
		return nil, err
	}
	out := make([]leandiff.Outcome, len(got))
	for i, o := range got {
		switch o.Status {
		case rttesting.CallOK:
			out[i] = leandiff.Outcome{Value: o.Value}
		case rttesting.CallRefused:
			out[i] = leandiff.Outcome{Skip: leandiff.SkipRefused}
		case rttesting.CallContract:
			out[i] = leandiff.Outcome{Skip: leandiff.SkipContract}
		case rttesting.CallDefect:
			out[i] = leandiff.Outcome{Stopped: true, Kind: o.Kind, Message: o.Message}
		case rttesting.CallSlow:
			out[i] = leandiff.Outcome{Skip: leandiff.SkipSlow}
		case compiler.CallStopped:
			if strings.Contains(o.Message, "stack") {
				out[i] = leandiff.Outcome{Skip: leandiff.SkipStack}
			} else {
				out[i] = leandiff.Outcome{Stopped: true, Message: o.Message}
			}
		default:
			out[i] = leandiff.Outcome{Fail: o.Message}
		}
	}
	return out, nil
}

// eachRun runs a Go function giving each input a time and a stack of its own,
// as verify.GoRunner.RunEach does.
type eachRun interface {
	RunEach(f *goreader.Func, cases [][]rt.Value, perInput time.Duration) ([]verify.GoOutcome, error)
}

// goPanicKinds are the kinds of defect a Lean model names each panic of
// verify's comparison program by; a run-time error is named by what it says.
var goPanicKinds = map[string]string{"divide": "divByZero", "shift": "shift", "panic": "panic"}

func (r *modelRun) runGo(f *goreader.Func, cases [][]rt.Value) ([]leandiff.Outcome, error) {
	if r.goRun == nil {
		var funcs []*goreader.Func
		for _, def := range r.m.res.Defs {
			if def.Go != nil {
				funcs = append(funcs, def.Go)
			}
		}
		bd, ok := r.m.gp.(buildDir)
		if !ok {
			return nil, errors.New("the Go packages were not read in a build directory")
		}
		dir, goCmd := bd.BuildDir()
		if dir == "" {
			return nil, errors.New("the Go packages were not read in a build directory")
		}
		run, err := newGoRun(verify.GoBuild{Dir: dir, Go: goCmd, Harmless: bd.StartsPlainly}, funcs)
		if err != nil {
			return nil, err
		}
		r.goRun = run
	}
	// Each input has the steps and the stack a call of a Whisker function
	// has, so that one that does not end, or recurses far deeper than any
	// test would, is left out and the rest are still compared. A run that
	// stands in for Go in a test has no such limits.
	var got []verify.GoOutcome
	var err error
	if each, ok := r.goRun.(eachRun); ok {
		got, err = each.RunEach(f, cases, r.m.goCallTime())
	} else {
		got, err = r.goRun.Run(f, cases)
	}
	if err != nil {
		return nil, err
	}
	out := make([]leandiff.Outcome, len(got))
	for i, o := range got {
		switch {
		case o.Slow:
			out[i] = leandiff.Outcome{Skip: leandiff.SkipSlow}
		case o.Ended && strings.Contains(o.Message, "stack"):
			out[i] = leandiff.Outcome{Skip: leandiff.SkipStack}
		case o.Ended:
			out[i] = leandiff.Outcome{Stopped: true, Message: o.Message}
		case o.Panic == "" && len(o.Results) == 1 && len(f.Results) == 1:
			out[i] = leandiff.Outcome{Value: o.Results[0]}
		case o.Panic == "" && len(o.Results) > 1 && len(o.Results) == len(f.Results):
			out[i] = leandiff.Outcome{Value: "(" + strings.Join(o.Results, ",") + ")"}
		case o.Panic == "":
			out[i] = leandiff.Outcome{Fail: fmt.Sprintf("it returned %d results", len(o.Results))}
		default:
			kind, ok := goPanicKinds[o.Panic]
			if !ok {
				kind = rttesting.DefectKind(o.Message, true)
			}
			out[i] = leandiff.Outcome{Stopped: true, Kind: kind, Message: o.Message}
		}
	}
	return out, nil
}

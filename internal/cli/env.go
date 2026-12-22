package cli

import (
	"io"
	"os"
	"time"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// runEnv is what a command takes from outside its arguments: the environment
// of the process, and the parts of its work that a test stands in for. The
// zero value is the process's own environment and the real work, which every
// command of Main runs with. A test gives a runEnv of its own instead of
// changing the process or the package's variables, so that tests run side by
// side.
type runEnv struct {
	// getenv reads a variable of the environment (WHISKER_PROP_COUNT,
	// WHISKER_PROP_SEED): os.Getenv when nil.
	getenv func(string) string
	// gitDir is the folder guard finds the repository from when it is given
	// no file: the working directory when "". A file it is given is read as
	// it is, relative to the working directory.
	gitDir string
	// lookLean says why check cannot run Lean: lookLean when nil.
	lookLean func() error
	// ai, lean, compare and search are the AI, the Lean, the comparison of
	// the model with Go and the search for counterexamples that prove uses:
	// proveAI, proveLean, proveCompare and proveSearch when nil.
	ai      func(command, dir string) (leanprove.AI, error)
	lean    func(bin, dir string, stderr io.Writer) (leanSetup, error)
	compare func(model, io.Writer) bool
	search  func(search, io.Writer) (searched, bool)
	// plant changes the Lean model before it is compared (plantLean when
	// nil), and perInput is the time Lean is given to evaluate one input
	// (comparePerInput when 0).
	plant    func(string) string
	perInput time.Duration
	// goPerCall is the time a run of a function on one input is given in
	// Go: leandiff.GoCallTimeout when 0.
	goPerCall time.Duration
	// solveTimeout is how long the solver is given to find the inputs of
	// one function that a trial runs first: zero for the compiler's own (see
	// useSolver).
	solveTimeout time.Duration
}

// env reads the variable name of the environment.
func (e *runEnv) env(name string) string {
	if e.getenv != nil {
		return e.getenv(name)
	}
	return os.Getenv(name)
}

// proveAI is the AI prove asks.
func (e *runEnv) proveAI() func(command, dir string) (leanprove.AI, error) {
	if e.ai != nil {
		return e.ai
	}
	return proveAI
}

// proveLean is the Lean prove runs.
func (e *runEnv) proveLean() func(bin, dir string, stderr io.Writer) (leanSetup, error) {
	if e.lean != nil {
		return e.lean
	}
	return proveLean
}

// proveCompare is the comparison of the model with Go that prove makes.
func (e *runEnv) proveCompare() func(model, io.Writer) bool {
	if e.compare != nil {
		return e.compare
	}
	return proveCompare
}

// proveSearch is the search for counterexamples that prove makes.
func (e *runEnv) proveSearch() func(search, io.Writer) (searched, bool) {
	if e.search != nil {
		return e.search
	}
	return proveSearch
}

// plantLean changes the Lean model before it is compared.
func (e *runEnv) plantLean() func(string) string {
	if e.plant != nil {
		return e.plant
	}
	return plantLean
}

// comparePerInput is the time Lean is given to evaluate one input.
func (e *runEnv) comparePerInput() time.Duration {
	if e.perInput != 0 {
		return e.perInput
	}
	return comparePerInput
}

// lookLeanFor says why check cannot run Lean.
func (e *runEnv) lookLeanFor() error {
	if e.lookLean != nil {
		return e.lookLean()
	}
	return lookLean()
}

// propSettings are the settings of the inputs Go functions are compared on,
// read from this environment, with the seed given with -seed when given is
// not nil.
func (e *runEnv) propSettings(given *uint64) *propSettings {
	return &propSettings{given: given, getenv: e.getenv, solveTimeout: e.solveTimeout}
}

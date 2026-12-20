package compiler

import (
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// How many inputs the solver is asked for, for each function whose contract
// is tried, and how long it is given for them all: a build waits no longer
// than that for one function.
const (
	solvedInputs = 10
	solveTimeout = 5 * time.Second
)

// SetSolver has the trials of contracts that BuildTest and TryContracts build
// run first the inputs the solver at z3 finds to satisfy each function's
// requires (see verify.Inputs). Without it they run generated inputs alone,
// narrowed by the bounds and orders the requires states.
func (c *Compiler) SetSolver(z3 string) {
	c.solver = z3
}

// inputSolver asks the compiler's solver for inputs of the functions of prog,
// or is nil when there is no solver. A requires the solver cannot be asked
// about gives none.
func (c *Compiler) inputSolver(prog *ast.Program) codegen.InputSolver {
	if c.solver == "" {
		return nil
	}
	return func(fn *ast.FuncStmt, info *checker.TypeInfo) [][]rt.Value {
		inputs, err := verify.Inputs(prog, info, fn, c.solver, solvedInputs, solveTimeout)
		if err != nil {
			c.logger.Debug("no inputs from the solver", "func", fn.Name, "why", err)
			return nil
		}
		return inputs
	}
}

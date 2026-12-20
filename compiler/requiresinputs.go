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
// is tried, and how long it is given for them all unless SetSolveTimeout says
// otherwise: a build waits no longer than that for one function.
const (
	solvedInputs        = 10
	defaultSolveTimeout = 5 * time.Second
)

// SetSolver has the trials of contracts that BuildTest and TryContracts build
// run first the inputs the solver at z3 finds to satisfy each function's
// requires (see verify.Inputs). Without it they run generated inputs alone,
// narrowed by the bounds and orders the requires states.
func (c *Compiler) SetSolver(z3 string) {
	c.solver = z3
}

// SetSolveTimeout sets how long the solver is given to find the inputs of one
// function, 5 seconds unless it is called. Each input is asked of a z3 of its
// own, so on a busy machine fewer are found in the same time; those not found
// are left to the generated inputs. A timeout of zero or less keeps the 5
// seconds.
func (c *Compiler) SetSolveTimeout(d time.Duration) {
	c.solveTimeout = d
}

// inputSolver asks the compiler's solver for inputs of the functions of prog,
// or is nil when there is no solver. A requires the solver cannot be asked
// about gives none.
func (c *Compiler) inputSolver(prog *ast.Program) codegen.InputSolver {
	if c.solver == "" {
		return nil
	}
	timeout := c.solveTimeout
	if timeout <= 0 {
		timeout = defaultSolveTimeout
	}
	return func(fn *ast.FuncStmt, info *checker.TypeInfo) [][]rt.Value {
		inputs, err := verify.Inputs(prog, info, fn, c.solver, solvedInputs, timeout)
		if err != nil {
			c.logger.Debug("no inputs from the solver", "func", fn.Name, "why", err)
			return nil
		}
		return inputs
	}
}

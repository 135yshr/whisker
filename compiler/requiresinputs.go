package compiler

import (
	"cmp"
	"errors"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// How many inputs the solver is asked for, for each function whose contract
// is tried, and the most steps it is given for them (see verify.Inputs): a
// build, which only looks for inputs to try, does not wait on one function for
// long.
const (
	solvedInputs = 10
	solveSteps   = 10_000_000
)

// SetSolver has the trials of contracts that BuildTest and TryContracts build
// run first the inputs the solver at z3 finds to satisfy each function's
// requires (see verify.Inputs). Without it they run generated inputs alone,
// narrowed by the bounds and orders the requires states.
func (c *Compiler) SetSolver(z3 string) {
	c.solver = z3
}

// SetSolveLimit sets what the solver is given to find the inputs of one
// function. Those not found in it are left to the generated inputs. No more
// steps are taken than are by default.
func (c *Compiler) SetSolveLimit(limit verify.Limit) {
	c.solveLimit = limit
}

// SolveStopped says, of each function of the file built last whose inputs z3
// was interrupted at, why.
func (c *Compiler) SolveStopped() map[string]string {
	return c.solveStopped
}

// inputSolver asks the compiler's solver for inputs of the functions of prog,
// or is nil when there is no solver. A requires the solver cannot be asked
// about gives none.
func (c *Compiler) inputSolver(prog *ast.Program) codegen.InputSolver {
	c.solveStopped = nil
	if c.solver == "" {
		return nil
	}
	limit := c.solveLimit
	limit.Steps = min(cmp.Or(limit.Steps, solveSteps), solveSteps)
	return func(fn *ast.FuncStmt, info *checker.TypeInfo) [][]rt.Value {
		inputs, err := verify.Inputs(prog, info, fn, c.solver, solvedInputs, limit)
		if stopped, ok := errors.AsType[*verify.Interrupted](err); ok {
			if c.solveStopped == nil {
				c.solveStopped = map[string]string{}
			}
			c.solveStopped[fn.Name] = stopped.Why
			return inputs
		}
		if err != nil {
			c.logger.Debug("no inputs from the solver", "func", fn.Name, "why", err)
			return nil
		}
		return inputs
	}
}

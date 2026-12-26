package compiler

import (
	"errors"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// solvedInputs is how many inputs the solver is asked for, for each function
// whose contract is tried.
const solvedInputs = 10

// SetSolver has the trials of contracts that BuildTest and TryContracts build
// run first the inputs the solver at z3 finds to satisfy each function's
// requires (see verify.Inputs). Without it they run generated inputs alone,
// narrowed by the bounds and orders the requires states.
func (c *Compiler) SetSolver(z3 string) {
	c.solver = z3
}

// SetSolveSteps sets how many steps the solver is given to find the inputs of
// one function (see verify.Inputs). Those not found in them are left to the generated inputs. Zero
// keeps the default.
func (c *Compiler) SetSolveSteps(n uint32) {
	c.solveSteps = n
}

// inputSolver asks the compiler's solver for inputs of the functions of prog,
// or is nil when there is no solver. A requires the solver cannot be asked
// about gives none.
func (c *Compiler) inputSolver(prog *ast.Program) codegen.InputSolver {
	if c.solver == "" {
		return nil
	}
	limit := verify.Limit{Steps: c.solveSteps}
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

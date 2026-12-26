package rt

import "github.com/135yshr/whisker/runtime/steps"

// Step counts a step of a program verify or prove built (see package steps):
// its generated code calls it as each function starts, and on each turn of a
// loop.
func Step() { steps.Step() }

// ExitAfterSteps ends the program once it has made n steps from here on.
func ExitAfterSteps(n int64) { steps.ExitAfter(n) }

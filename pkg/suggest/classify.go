package suggest

import "fmt"

// Trial is what trying a candidate came to.
type Trial struct {
	// Cases is how many inputs met the requires and were run, Broken how many
	// of them broke the claim, and Stops how many stopped on something else.
	Cases, Broken, Stops int
	// Slow is how many inputs did not end within the steps one has.
	Slow int
	// Args and Said are the first input that broke the claim, made small, and
	// what was said of it; StopArgs and StopSaid those of the first that
	// stopped.
	Args, Said         string
	StopArgs, StopSaid string
	// Not says why the claim was not tried, and Undecided that its run was
	// stopped by the limit on time.
	Not       string
	Undecided string
	// Skipped says the claim was not tried since a wider one held.
	Skipped bool
	// Examples are the smallest inputs that broke it, one of each of a few
	// shapes of the Shapes there are among the Grouped ones.
	Examples        []Example
	Grouped, Shapes int
}

// Example is an input that broke a claim.
type Example struct {
	Args string
	// Argv is Args as Whisker expressions, one for each parameter.
	Argv  []string
	Gives string
	// Of is how many of the grouped inputs have the shape of this one.
	Of int
}

// Class is what a trial says of a candidate.
type Class int

// The classes, as the design has them.
const (
	// Held is a claim no input broke or stopped, of at least MinCases.
	Held Class = iota
	// Look is one that a few broke, which a person is to judge.
	Look
	// Often is one that more than MaxBroken in a hundred broke.
	Often
	// Few is one that fewer than MinCases inputs were tried on.
	Few
	// Stopping is one no input broke, but some stopped the call.
	Stopping
	// Untried is one that was not tried, and Undecided one whose run the
	// limit on time stopped.
	Untried
	Undecided
	// Implied is one a wider claim that held says already.
	Implied
)

const (
	// MinCases is the fewest inputs a claim says anything of.
	MinCases = 100
	// MaxBroken is how many inputs in a hundred may break a claim for it
	// still to be shown.
	MaxBroken = 5
)

// Counts are the inputs a claim was tried on and how many of them broke it.
// For the claim that the call does not stop, a stop is what breaks it, and
// for the others an input the call stops on is not one of those tried.
func Counts(c Candidate, t Trial) (cases, broken int) {
	if c.Stops {
		return t.Cases, t.Broken + t.Stops
	}
	return t.Cases - t.Stops, t.Broken
}

// Classify is the class of the candidate c, tried as t says.
func Classify(c Candidate, t Trial) Class {
	cases, broken := Counts(c, t)
	switch {
	case t.Skipped:
		return Implied
	case t.Undecided != "":
		return Undecided
	case t.Not != "":
		return Untried
	case cases < MinCases:
		return Few
	case broken > 0 && (c.Stops || broken*100 <= cases*MaxBroken):
		// A call that stops is shown however often it does.
		return Look
	case broken > 0:
		return Often
	case !c.Stops && t.Stops > 0:
		return Stopping
	}
	return Held
}

// Rate writes broken of cases as a share in a hundred.
func Rate(broken, cases int) string {
	if cases == 0 {
		return "0%"
	}
	p := float64(broken) * 100 / float64(cases)
	if p < 0.01 && broken > 0 {
		return "under 0.01%"
	}
	return fmt.Sprintf("%.2f%%", p)
}

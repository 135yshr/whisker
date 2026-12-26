package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

// timing times each case with two whiskers in turn on this machine, so that
// how fast the machine is does not matter, and reports one that is slower than
// the other by more than the noise of a shared runner.
type timing struct {
	out          io.Writer
	whisker, ref string
	refDir       string // where ref runs, with the same files
	reps         int
	prove        bool
}

// limit is how much slower than before a time may be: it is slower when it
// is so both by the ratio and by the time added.
type limit struct {
	ratio float64
	added time.Duration
}

func (l limit) exceeded(before, now time.Duration) bool {
	return now-before > l.added && float64(now) > float64(before)*l.ratio
}

var (
	oneCaseLimit = limit{ratio: 1.5, added: 700 * time.Millisecond}
	totalLimit   = limit{ratio: 1.2, added: 2 * time.Second}
)

func (t timing) run() error {
	if t.ref == "" {
		return errors.New("-ref names the whisker to compare with")
	}
	if t.reps < 1 {
		return errors.New("-reps must be 1 or more")
	}
	all, err := cases(t.prove)
	if err != nil {
		return err
	}
	// The first run of each builds what Go and Lean keep: it is not timed.
	for _, c := range all {
		if _, err = ask(t.ref, t.refDir, c); err != nil {
			return err
		}
		if _, err = ask(t.whisker, "", c); err != nil {
			return err
		}
	}
	// The least time of a case is the one least disturbed by other work.
	before, now := make([]time.Duration, len(all)), make([]time.Duration, len(all))
	differs := make([]bool, len(all))
	asks := make([]bool, len(all))
	for rep := range t.reps {
		for i, c := range all {
			var a, b answer
			order := []struct {
				bin, dir string
				to       *answer
			}{{t.ref, t.refDir, &a}, {t.whisker, "", &b}}
			// Which goes first changes, so that neither always has the other's
			// leavings.
			if rep%2 == 1 {
				slices.Reverse(order)
			}
			for _, o := range order {
				if *o.to, err = ask(o.bin, o.dir, c); err != nil {
					return err
				}
			}
			differs[i] = differs[i] || !slices.Equal(a.verdict, b.verdict)
			asks[i] = asks[i] || len(a.verdict) > 1
			if rep == 0 || a.took < before[i] {
				before[i] = a.took
			}
			if rep == 0 || b.took < now[i] {
				now[i] = b.took
			}
		}
		fmt.Fprintf(t.out, "timed run %d of %d: %d cases\n", rep+1, t.reps, len(all))
	}

	var sumBefore, sumNow time.Duration
	slower, apart := 0, 0
	// Most cases have nothing to prove, so the ones that do are counted by
	// themselves: they are where the prover's time goes.
	proofs, proofsApart := 0, 0
	for i, c := range all {
		if asks[i] {
			proofs++
			if differs[i] {
				proofsApart++
			}
		}
		// A case the two answer differently does other work: its times say
		// nothing of speed. The verdicts command says what changed.
		if differs[i] {
			apart++
			fmt.Fprintf(t.out, "not compared %s: the two answer differently (now %s)\n", c.name, round(now[i]))
			continue
		}
		sumBefore += before[i]
		sumNow += now[i]
		if oneCaseLimit.exceeded(before[i], now[i]) {
			slower++
			fmt.Fprintf(t.out, "SLOWER %s: %s, was %s\n", c.name, round(now[i]), round(before[i]))
		}
	}
	fmt.Fprintf(t.out, "total of %d cases: %s, was %s; %d not compared\n", len(all)-apart, round(sumNow), round(sumBefore), apart)
	if apart > len(all)/4 || proofsApart > proofs/4 {
		slower++
		fmt.Fprintln(t.out, "SLOWER cannot be told: more than a quarter of the cases, or of those with a verdict, are not compared, so record a newer reference (see docs/verification-watch.md)")
	}
	if totalLimit.exceeded(sumBefore, sumNow) {
		slower++
		fmt.Fprintf(t.out, "SLOWER in total: %s, was %s\n", round(sumNow), round(sumBefore))
	}
	if slower > 0 {
		return errChanged
	}
	return nil
}

func round(d time.Duration) time.Duration { return d.Round(time.Millisecond) }

package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/verify"
)

func runCheckCommand(args []string) {
	os.Exit(runCheck(&runEnv{}, args, outOut, errOut))
}

// runCheck is the one gate to put in CI or an agent hook. It runs verify -strict
// on the files, with -since guard -since on the same files, and prove -check on
// the proof file of each file that has one beside it (see checkLean), unless
// -no-lean is given. Each always runs, so the person sees every problem and not
// only the first. It answers 1 when one failed, and 0 when all passed; the last
// line then says how many contracts are not proved: those checked only when they
// run, and those of functions that call Go that is not read, which were tried. With no
// files at all it refuses, once, unless -allow-empty is given: then it passes
// with a note.
func runCheck(e *runEnv, args []string, stdout, stderr io.Writer) int {
	since, hasSince := "", false
	// A bad -steps or -timeout is a usage error: nothing runs. Each is given to
	// verify and guard as it was written.
	var limit verify.Limit
	var limitArgs []string
	verifyArgs := []string{"-strict"}
	allowEmpty, noTry, noLean := false, false, false
	var patterns []string
	for i := 0; i < len(args); i++ {
		if n, err := limitFlag(&limit, args, i); err != nil {
			report(stderr, err)
			return 1
		} else if n > 0 {
			verifyArgs = append(verifyArgs, args[i:i+n]...)
			limitArgs = append(limitArgs, args[i:i+n]...)
			i += n - 1
			continue
		}
		switch {
		case args[i] == "-allow-empty":
			allowEmpty = true
		case args[i] == "-no-try":
			noTry = true
		case args[i] == "-no-lean":
			noLean = true
		case args[i] == "-since":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: -since needs a revision\n")
				return 1
			}
			i++
			since, hasSince = args[i], true
		case strings.HasPrefix(args[i], "-since="):
			since, hasSince = strings.TrimPrefix(args[i], "-since="), true
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for check: %s\n", args[i])
			return 1
		default:
			patterns = append(patterns, args[i])
		}
	}

	if noTry {
		verifyArgs = append(verifyArgs, "-no-try")
	}
	verifyArgs = append(verifyArgs, patterns...)

	// No files is reported here, once, instead of by each step. With no
	// arguments verify reads ./..., so that is what is looked in.
	look := patterns
	if len(look) == 0 {
		look = []string{"./..."}
	}
	files, err := resolveLintPaths(look)
	if err != nil {
		report(stderr, err)
		return 1
	}
	if len(files) == 0 {
		if allowEmpty {
			// All there was may have been removed since.
			if hasSince {
				gone, err := goneTargets(look, since)
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\nerror: check refused this change\n", err)
					return 1
				}
				if len(gone) > 0 && runGuard(e, slices.Concat([]string{"-since", since}, look), stdout, stderr) != 0 {
					fmt.Fprintf(stderr, "error: check refused this change\n")
					return 1
				}
			}
			fmt.Fprintln(stdout, "No .wsk files found; nothing to check")
			return 0
		}
		fmt.Fprintln(stderr, "error: No .wsk files found")
		fmt.Fprintf(stderr, "error: check refused this change\n")
		return 1
	}

	status, left := runVerifyCounting(e, verifyArgs, stdout, stderr)
	if hasSince {
		guardArgs := slices.Concat([]string{"-since", since}, limitArgs, patterns)
		if runGuard(e, guardArgs, stdout, stderr) != 0 {
			status = 1
		}
	}
	if checkLean(e, withImported(files), since, noLean, stdout, stderr) != 0 {
		status = 1
	}

	if status != 0 {
		fmt.Fprintf(stderr, "error: check refused this change\n")
		return 1
	}
	fmt.Fprintln(stdout, passed(left))
	return 0
}

// passed is the last line of a check that passed, which counts the contracts
// that are not proved.
func passed(left notProved) string {
	n := left.atRun + left.tried
	many := fmt.Sprintf("All checks passed, but %d contracts are not proved: ", n)
	switch {
	case n == 0:
		return "All checks passed"
	case n == 1 && left.tried == 1:
		return "All checks passed, but 1 contract is not proved: it was only tried on generated inputs (named above)"
	case n == 1:
		return "All checks passed, but 1 contract is not proved: it is checked only when it runs (named above)"
	case left.tried == 0:
		return many + "they are checked only when they run (named above)"
	case left.atRun == 0:
		return many + "they were only tried on generated inputs (named above)"
	}
	return many + fmt.Sprintf("%d only tried on generated inputs, and %d checked only when run (named above)", left.tried, left.atRun)
}

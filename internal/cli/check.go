package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func runCheckCommand(args []string) {
	os.Exit(runCheck(&runEnv{}, args, outOut, errOut))
}

// runCheck is the one gate to put in CI or an agent hook. It runs verify -strict
// on the files, with -since guard -since on the same files, and prove -check on
// the proof file of each file that has one beside it (see checkLean), unless
// -no-lean is given. Each always runs, so the person sees every problem and not
// only the first. It answers 1 when one failed, and 0 when all passed; the last
// line then says how many contracts are checked only when they run. With no
// files at all it refuses, once, unless -allow-empty is given: then it passes
// with a note.
func runCheck(e *runEnv, args []string, stdout, stderr io.Writer) int {
	since, hasSince := "", false
	timeout, hasTimeout := "", false
	allowEmpty, noTry, noLean := false, false, false
	var patterns []string
	for i := 0; i < len(args); i++ {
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
		case args[i] == "-timeout":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "error: -timeout needs a value\n")
				return 1
			}
			i++
			timeout, hasTimeout = args[i], true
		case strings.HasPrefix(args[i], "-timeout="):
			timeout, hasTimeout = strings.TrimPrefix(args[i], "-timeout="), true
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for check: %s\n", args[i])
			return 1
		default:
			patterns = append(patterns, args[i])
		}
	}

	// A bad -timeout is a usage error: nothing runs.
	verifyArgs := []string{"-strict"}
	if hasTimeout {
		if _, err := parseTimeout(timeout); err != nil {
			report(stderr, err)
			return 1
		}
		verifyArgs = append(verifyArgs, "-timeout", timeout)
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
				if len(gone) > 0 && runGuard(e, append([]string{"-since", since}, look...), stdout, stderr) != 0 {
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

	status, atRun := runVerifyCounting(e, verifyArgs, stdout, stderr)
	if hasSince {
		guardArgs := append([]string{"-since", since}, patterns...)
		if runGuard(e, guardArgs, stdout, stderr) != 0 {
			status = 1
		}
	}
	if checkLean(e, files, since, noLean, stdout, stderr) != 0 {
		status = 1
	}

	if status != 0 {
		fmt.Fprintf(stderr, "error: check refused this change\n")
		return 1
	}
	switch atRun {
	case 0:
		fmt.Fprintln(stdout, "All checks passed")
	case 1:
		fmt.Fprintln(stdout, "All checks passed, but 1 contract is not proved: it is checked only when it runs (named above)")
	default:
		fmt.Fprintf(stdout, "All checks passed, but %d contracts are not proved: they are checked only when they run (named above)\n", atRun)
	}
	return 0
}

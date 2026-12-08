package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func runCheckCommand(args []string) {
	os.Exit(runCheck(args, outOut, errOut))
}

// runCheck is the one gate to put in CI or an agent hook. It runs verify -strict
// on the files and, with -since, guard -since on the same files. Both always
// run, so the person sees every problem and not only the first. It answers 1 when
// either one failed, and 0 when both passed. With no files at all it refuses,
// once, unless -allow-empty is given: then it passes with a note.
func runCheck(args []string, stdout, stderr io.Writer) int {
	since, hasSince := "", false
	timeout, hasTimeout := "", false
	allowEmpty := false
	var patterns []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-allow-empty":
			allowEmpty = true
		case args[i] == "-since":
			if i+1 >= len(args) {
				sayf(stderr, "Hiss! -since needs a revision, nya~\n")
				return 1
			}
			i++
			since, hasSince = args[i], true
		case strings.HasPrefix(args[i], "-since="):
			since, hasSince = strings.TrimPrefix(args[i], "-since="), true
		case args[i] == "-timeout":
			if i+1 >= len(args) {
				sayf(stderr, "Hiss! -timeout needs a value, nya~\n")
				return 1
			}
			i++
			timeout, hasTimeout = args[i], true
		case strings.HasPrefix(args[i], "-timeout="):
			timeout, hasTimeout = strings.TrimPrefix(args[i], "-timeout="), true
		case strings.HasPrefix(args[i], "-"):
			sayf(stderr, "Hiss! Unknown flag for check: %s, nya~\n", args[i])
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
			fmt.Fprintln(stdout, say("No .nyan files found; nothing to check, nya~"))
			return 0
		}
		fmt.Fprintln(stderr, say("Hiss! No .nyan files found, nya~"))
		sayf(stderr, "Hiss! check refused this change, nya~\n")
		return 1
	}

	status := runVerify(verifyArgs, stdout, stderr)
	if hasSince {
		guardArgs := append([]string{"-since", since}, patterns...)
		if runGuard(guardArgs, stdout, stderr) != 0 {
			status = 1
		}
	}

	if status != 0 {
		sayf(stderr, "Hiss! check refused this change, nya~\n")
		return 1
	}
	sayf(stdout, "All checks passed, nya~\n")
	return 0
}

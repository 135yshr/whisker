package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/leanprove"
)

const (
	// defaultAI is the command prove asks when -ai is not given: Claude Code,
	// answering once and leaving.
	defaultAI = "claude -p"
	// defaultTries is how many times the AI is asked when -tries is not given.
	defaultTries = 5
	// aiTimeout and leanTimeout bound one answer of the AI and one check of
	// Lean's, so that a command that hangs does not hold prove for ever.
	aiTimeout   = 15 * time.Minute
	leanTimeout = 10 * time.Minute
)

// The AI and Lean that prove uses; a test puts its own in their place.
var (
	proveAI = func(command string) (leanprove.AI, error) {
		ai, err := leanprove.RunCommand(command)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, prompt string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, aiTimeout)
			defer cancel()
			return ai(ctx, prompt)
		}, nil
	}
	proveLean = func(bin, dir string) (leanprove.Lean, string, error) {
		path, err := exec.LookPath(bin)
		if err != nil {
			return nil, "", fmt.Errorf("lean is not installed (%s was not found): install Lean 4, or give its path with -lean", bin)
		}
		// Lean runs in dir, where a path relative to here would lead nowhere.
		if path, err = filepath.Abs(path); err != nil {
			return nil, "", err
		}
		lean := leanprove.RunLean(path, dir)
		return func(ctx context.Context, src string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, leanTimeout)
			defer cancel()
			return lean(ctx, src)
		}, leanprove.LeanVersion(context.Background(), path), nil
	}
)

func runProveCommand(args []string) {
	os.Exit(runProve(args, os.Stdout, errOut))
}

// runProve exports a file as Lean, asks an AI for the proofs of its theorems,
// and writes the file once Lean has taken every one. It answers the exit
// status.
func runProve(args []string, stdout, stderr io.Writer) int {
	var file, out string
	aiCommand, leanBin, tries := defaultAI, "lean", defaultTries
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, value, hasValue := strings.Cut(a, "=")
		switch flag {
		case "-o", "-ai", "-lean", "-tries":
			if !hasValue {
				if i+1 >= len(args) {
					fmt.Fprintf(stderr, "error: %s needs a value\n", flag)
					return 1
				}
				i++
				value = args[i]
			}
			switch flag {
			case "-o":
				out = value
			case "-ai":
				aiCommand = value
			case "-lean":
				leanBin = value
			case "-tries":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 {
					fmt.Fprintf(stderr, "error: -tries must be 1 or more, got %q\n", value)
					return 1
				}
				tries = n
			}
			continue
		}
		switch {
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for prove: %s\n", a)
			return 1
		case file != "":
			fmt.Fprintln(stderr, "error: prove takes one file")
			return 1
		default:
			file = a
		}
	}
	if file == "" {
		fmt.Fprintln(stderr, "error: Please specify a .wsk file")
		return 1
	}

	res, ok := exportLean(file, stderr)
	if !ok {
		return 1
	}
	f, err := leanprove.Read(res.Source)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(f.Theorems) == 0 {
		fmt.Fprintln(stderr, "error: No theorems to prove: a function needs an ensures clause that Lean can say")
		return 1
	}
	dir, err := os.MkdirTemp("", "whisker-prove-")
	if err != nil {
		fmt.Fprintf(stderr, "error: Cannot make a folder for Lean: %v\n", err)
		return 1
	}
	defer os.RemoveAll(dir)
	lean, version, err := proveLean(leanBin, dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ai, err := proveAI(aiCommand)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	outcome, err := leanprove.Prove(context.Background(), f, ai, lean, leanprove.Options{
		Tries:       tries,
		LeanVersion: version,
		Log:         stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !outcome.Proved {
		fmt.Fprintf(stderr, "error: Lean did not take the proofs after %d tries:\n", outcome.Tries)
		const most = 20
		for i, p := range outcome.Last {
			if i == most {
				fmt.Fprintf(stderr, "  ... and %d more\n", len(outcome.Last)-most)
				break
			}
			fmt.Fprintf(stderr, "  %s\n", p)
		}
		return 1
	}
	fmt.Fprintf(stderr, "proved: %s\n", strings.Join(f.Theorems, ", "))
	if out != "" {
		if err := os.WriteFile(out, []byte(outcome.Source), 0o644); err != nil {
			fmt.Fprintf(stderr, "error: Cannot write %s: %v\n", out, err)
			return 1
		}
		return 0
	}
	if _, err := fmt.Fprint(stdout, outcome.Source); err != nil {
		fmt.Fprintf(stderr, "error: Cannot write the Lean file: %v\n", err)
		return 1
	}
	return 0
}

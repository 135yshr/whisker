package leanprove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// waitDelay bounds how long a command's output is waited for once the
// command has ended or been stopped: a child it left behind holding the
// output open must not hold prove with it.
const waitDelay = 10 * time.Second

// RunLean checks a file with the lean program at bin, writing it into dir,
// with the library built at lib (see BuildLibrary), when it is not "", on
// Lean's path. Each call has a file of its own there, removed once Lean is
// done with it.
func RunLean(bin, dir, lib string) Lean {
	return func(ctx context.Context, source string) (Run, error) {
		f, err := os.CreateTemp(dir, "Proof*.lean")
		if err != nil {
			return Run{}, err
		}
		defer os.Remove(f.Name())
		_, err = f.WriteString(source)
		if err != nil {
			f.Close()
			return Run{}, err
		}
		err = f.Close()
		if err != nil {
			return Run{}, err
		}
		cmd := exec.CommandContext(ctx, bin, filepath.Base(f.Name()))
		cmd.Dir = dir
		cmd.Env = LeanEnv(lib)
		cmd.WaitDelay = waitDelay
		out, err := cmd.CombinedOutput()
		// A Lean that was stopped did not finish its check, whatever it printed.
		if ctx.Err() != nil {
			return Run{}, fmt.Errorf("lean did not finish: %w", ctx.Err())
		}
		// A status other than 0 is an answer, which the output explains.
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return Run{Output: string(out), Status: exit.ExitCode()}, nil
		}
		if err != nil {
			return Run{}, err
		}
		return Run{Output: string(out)}, nil
	}
}

// ResolveLean answers the lean program that bin stands for here. Under elan,
// bin is a proxy that picks a toolchain by the folder it runs in, and Lean is
// run in a temporary folder, where the project's lean-toolchain file is not:
// the toolchain is asked for its own lean here, first. When it cannot say,
// bin is answered as it is.
func ResolveLean(ctx context.Context, bin string) string {
	out, err := ask(ctx, bin, "--print-prefix")
	if err != nil {
		return bin
	}
	name := "lean"
	if runtime.GOOS == "windows" {
		name = "lean.exe"
	}
	path := filepath.Join(strings.TrimSpace(string(out)), "bin", name)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return bin
	}
	return path
}

// ask runs bin with one argument and answers what it printed. Like every
// command here, it does not wait long for a child that keeps the output open
// once ctx is done.
func ask(ctx context.Context, bin, arg string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, arg)
	cmd.WaitDelay = waitDelay
	return cmd.Output()
}

// LeanVersion answers what `lean --version` says, or "" when it says nothing.
func LeanVersion(ctx context.Context, bin string) string {
	out, err := ask(ctx, bin, "--version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// RunCommand asks an AI through a command, run in dir: the prompt goes to its
// standard input, and its standard output is the reply. The command line is
// split at spaces; the first word is the program.
func RunCommand(command, dir string) (AI, error) {
	words := strings.Fields(command)
	if len(words) == 0 {
		return nil, fmt.Errorf("the AI command is empty")
	}
	// The program is found from here, before the command is moved to dir,
	// where a path relative to here would lead nowhere.
	prog, err := exec.LookPath(words[0])
	if err != nil {
		return nil, fmt.Errorf("the AI command %s was not found: install it, or name another with -ai", words[0])
	}
	if prog, err = filepath.Abs(prog); err != nil {
		return nil, err
	}
	return func(ctx context.Context, prompt string) (string, error) {
		cmd := exec.CommandContext(ctx, prog, words[1:]...)
		cmd.Dir = dir
		cmd.WaitDelay = waitDelay
		cmd.Stdin = strings.NewReader(prompt)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return "", fmt.Errorf("%s: %w: %s", words[0], err, msg)
			}
			return "", fmt.Errorf("%s: %w", words[0], err)
		}
		return stdout.String(), nil
	}, nil
}

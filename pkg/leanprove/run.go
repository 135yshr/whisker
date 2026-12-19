package leanprove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// RunLean checks a file with the lean program at bin, writing it into dir.
func RunLean(bin, dir string) Lean {
	return func(ctx context.Context, source string) (string, error) {
		path := filepath.Join(dir, "Proof.lean")
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			return "", err
		}
		cmd := exec.CommandContext(ctx, bin, "Proof.lean")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		// Lean ends with a status other than 0 when the file has an error;
		// that is an answer, which the output holds.
		if _, ok := errors.AsType[*exec.ExitError](err); ok {
			return string(out), nil
		}
		return string(out), err
	}
}

// LeanVersion answers what `lean --version` says, or "" when it says nothing.
func LeanVersion(ctx context.Context, bin string) string {
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// RunCommand asks an AI through a command: the prompt goes to its standard
// input, and its standard output is the reply. The command line is split at
// spaces; the first word is the program.
func RunCommand(command string) (AI, error) {
	words := strings.Fields(command)
	if len(words) == 0 {
		return nil, fmt.Errorf("the AI command is empty")
	}
	return func(ctx context.Context, prompt string) (string, error) {
		cmd := exec.CommandContext(ctx, words[0], words[1:]...)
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

package leanprove

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// waitDelay bounds how long a command's output is waited for once the
// command has ended or been stopped: a child it left behind holding the
// output open must not hold prove with it.
const waitDelay = 10 * time.Second

// parseLean is the program of Lean's that reads a file and runs nothing in it.
//
//go:embed parse.lean
var parseLean string

// RunLean checks a file with the lean program at bin, writing it into dir,
// with the library built at lib (see BuildLibrary), when it is not "", on
// Lean's path. Each call has files of its own there, removed once Lean is
// done with them. Lean checks no file that it cannot parse whole, or that
// differs from the one whisker wrote in more than its proofs (see readable).
func RunLean(bin, dir, lib string) Lean {
	return func(ctx context.Context, source, exported string) (Run, error) {
		file, err := writeTemp(dir, "Proof*.lean", source)
		if err != nil {
			return Run{}, err
		}
		defer os.Remove(file)
		parser, err := writeTemp(dir, "Parse*.lean", parseLean)
		if err != nil {
			return Run{}, err
		}
		defer os.Remove(parser)
		wrote, err := writeTemp(dir, "Exported*.lean", "")
		if err != nil {
			return Run{}, err
		}
		defer os.Remove(wrote)
		// What Lean says of the files is told with names that are the same in
		// every run. The files keep theirs, which no proof can know: one that
		// read its own file would find the marks below in it.
		names := strings.NewReplacer(filepath.Base(file), "Proof.lean", filepath.Base(parser), "Parse.lean", filepath.Base(wrote), "Exported.lean")
		lean := func(args ...string) (Run, error) {
			run, lerr := runLean(ctx, bin, dir, lib, args...)
			run.Output = names.Replace(run.Output)
			return run, lerr
		}
		// Lean prints a line ahead of what it says of the axioms, and one as
		// the last of a file it checked to its end. The text of a proof was
		// written before marks was, and cannot print either.
		marks := newMarks()
		source = marks.put(source)
		err = os.WriteFile(wrote, []byte(marks.put(exported)), 0o600)
		if err != nil {
			return Run{}, err
		}
		unread, err := readable(source, func(src string) (Run, error) {
			if werr := os.WriteFile(file, []byte(src), 0o600); werr != nil {
				return Run{}, werr
			}
			return lean("--run", filepath.Base(parser), "--exported", filepath.Base(wrote), filepath.Base(file))
		})
		if err != nil || unread.whole {
			return unread.Run, err
		}
		// A definition of the export's may bind a variable it does not read,
		// which no proof can change: warned of each, the errors are hidden.
		run, err := lean("-Dlinter.unusedVariables=false", filepath.Base(file))
		if err != nil {
			return Run{}, err
		}
		run = marks.cut(run)
		run.Output = unread.Output + run.Output
		if run.Status == 0 {
			run.Status = unread.Status
		}
		return run, nil
	}
}

// marks are the lines Lean prints between the parts of its output.
type marks struct{ axioms, end string }

func newMarks() marks {
	return marks{axioms: "axioms " + rand.Text(), end: "end " + rand.Text()}
}

// put has source print the marks, with every line of it where it was.
func (m marks) put(source string) string {
	if i := strings.Index("\n"+source, "\n#print axioms "); i >= 0 {
		source = source[:i] + "#print \"\\n" + m.axioms + "\" " + source[i:]
	}
	return source + "\n#print \"" + m.end + "\"\n"
}

// cut parts the output of run at the marks.
func (m marks) cut(run Run) Run {
	out, _, finished := strings.Cut(run.Output, m.end+"\n")
	run.Unfinished = !finished
	run.Output, run.Axioms, _ = strings.Cut(out, m.axioms+"\n")
	return run
}

func writeTemp(dir, pattern, text string) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// runLean runs Lean in dir and answers what it did.
func runLean(ctx context.Context, bin, dir, lib string, args ...string) (Run, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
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

// unread is what Lean could not parse of a file, and whole says that the rest
// of the file cannot be checked without it.
type unread struct {
	Run
	whole bool
}

// maxUnread is how often a file is read again without what Lean could not
// parse of it: an error can hide another.
const maxUnread = 4

// readable has Lean parse source, until what parse was last given is a file
// that it parses whole and finds to be the one whisker wrote, but for the
// proofs (see parse.lean), with a sorry in place of each proof that it could not.
// Lean must not check another: after an error it goes on at the next place
// where a command may start, even inside a word or a comment, and runs what
// it reads there (xaxiom, where a tactic belongs, is the command axiom).
func readable(source string, parse func(string) (Run, error)) (unread, error) {
	var said unread
	lines := strings.Split(source, "\n")
	for range maxUnread {
		run, err := parse(strings.Join(lines, "\n"))
		if err != nil || run.Status == 0 {
			return said, err
		}
		said.Output += run.Output
		said.Status = run.Status
		if !holdUnread(lines, run.Output) {
			break
		}
	}
	said.whole, said.Unfinished = true, true
	return said, nil
}

// holdUnread puts a sorry in place of each proof of lines that has an error in
// it, or right after it, with as many lines, and says whether every error was
// of a proof's.
func holdUnread(lines []string, output string) bool {
	var held int
	for _, m := range messageAt.FindAllStringSubmatch(output, -1) {
		at, err := strconv.Atoi(m[2])
		if err != nil || at < 1 || at > len(lines) {
			return false
		}
		// The proof is the one whose marker is the last before the error, with
		// nothing but its end, comments and blank lines after it.
		start := at - 1
		for start >= 0 && !strings.HasPrefix(strings.TrimSpace(lines[start]), markProof) {
			start--
		}
		if start < 0 {
			return false
		}
		end := slices.IndexFunc(lines[start:], func(l string) bool { return strings.TrimSpace(l) == markEnd })
		if end < 0 {
			return false
		}
		end += start
		for i := end + 1; i < at-1; i++ {
			if l := strings.TrimSpace(lines[i]); l != "" && !strings.HasPrefix(l, "--") {
				return false
			}
		}
		if end == start+1 {
			return false
		}
		clear(lines[start+1 : end])
		lines[start+1] = "  sorry"
		held++
	}
	return held > 0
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

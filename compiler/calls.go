package compiler

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/goreader"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// CallTimeout is how long one call of a program of BuildCalls may take.
const CallTimeout = 30 * time.Second

// Calls is a program of BuildCalls: built once, it calls the functions it was
// built for on the inputs it is given, as many times as asked.
type Calls struct {
	// NotServed says, of each function asked for that the program cannot
	// call, why.
	NotServed map[string]string
	// Timeout is how long one call may take: CallTimeout when it is zero.
	Timeout  time.Duration
	dir, bin string
}

// CallOutcome is what one call came to: Status is one of the answers of
// rttesting.ServeCalls (rttesting.CallOK, ...), CallStopped for a call that
// ended the program, or CallTimedOut for one that did not end in time. Value
// is the value a call that returned gave, as a token; Kind the kind of a
// defect; Message what a call that did not return said.
type CallOutcome struct {
	Status, Value, Kind, Message string
}

// The outcomes of a call that ServeCalls cannot answer itself.
const (
	// CallStopped is a call that ended the program, as a stack that
	// overflows does.
	CallStopped = "stopped"
	// CallTimedOut is a call that did not end within the time a call has.
	CallTimedOut = "timeout"
)

// BuildCalls builds source, the program of the file at srcPath as it was
// read, as one that does nothing but call fns, pure functions of it, on the
// inputs it reads (see rttesting.ServeCalls): `prove` runs them so, to hold
// the Lean model of each to the program, and gives the bytes the model was
// written from, so that both are of one program though the file changes. It
// is built as TryContracts builds its program, from the program's
// declarations alone, beside srcPath, and run as RunCall runs one, in an
// empty directory with nothing of the environment but what a program needs.
// Close removes it.
func (c *Compiler) BuildCalls(srcPath string, source []byte, fns []string) (*Calls, error) {
	return c.BuildTestCalls(srcPath, source, nil, fns)
}

// BuildTestCalls is BuildCalls of source and test, its test file (nil when
// there is none), joined: of the functions the test runner calls, only those
// in fns are part of the program.
func (c *Compiler) BuildTestCalls(srcPath string, source, test []byte, fns []string) (*Calls, error) {
	name := filepath.Base(srcPath)
	prog, err := c.parse(string(source), name)
	if err != nil {
		return nil, err
	}
	if test != nil {
		testName := strings.TrimSuffix(name, dialect.Whisker.Ext) + "_test" + dialect.Whisker.Ext
		tests, terr := c.parse(string(test), testName)
		if terr != nil {
			return nil, terr
		}
		prog.Stmts = JoinTest(prog.Stmts, tests.Stmts)
	}
	prog.Stmts = declarationsOf(prog)
	if test != nil {
		p := dialect.Whisker.Prefixes
		prog.Stmts = slices.DeleteFunc(prog.Stmts, func(s ast.Stmt) bool {
			f, ok := s.(*ast.FuncStmt)
			return ok && !slices.Contains(fns, f.Name) && slices.ContainsFunc([]string{p.Test, p.Prop, p.Fuzz, p.Output},
				func(prefix string) bool { return dialect.HasPrefix(f.Name, prefix) })
		})
	}

	site, err := newBuildSite("whisker-calls-*", srcPath)
	if err != nil {
		return nil, err
	}
	calls := &Calls{dir: site.dir}
	goCode, err := c.compileProgWith(prog, name, site, func(g *codegen.Generator, p *ast.Program) (string, error) {
		code, notServed, genErr := g.GenerateCalls(p, fns)
		calls.NotServed = notServed
		return code, genErr
	})
	if err != nil {
		calls.Close()
		return nil, err
	}
	if !slices.ContainsFunc(fns, func(fn string) bool { return calls.NotServed[fn] == "" }) {
		return calls, nil
	}
	calls.bin, err = c.buildDeclarations(site, goCode, "calls")
	if err != nil {
		calls.Close()
		return nil, err
	}
	return calls, nil
}

// Close removes the program.
func (cs *Calls) Close() {
	os.RemoveAll(cs.dir)
}

// callsPerRun is how many calls a run of the program is given at least, and
// maxRuns how many runs are made at once: the calls are shared among them.
const (
	callsPerRun = 16
	maxRuns     = 4
)

// Run calls fn on each of args, the arguments of a call written as tokens
// (see rttesting.EncodeValue), and answers what each call came to. A call
// that ends the program, or does not end in time, is answered so, and the
// calls after it are made by the program started again. Many calls are shared
// among a few runs of the program at once. The error is a program that could
// not be run, or that answered what it was not asked or what cannot be read.
func (cs *Calls) Run(fn string, args [][]string) ([]CallOutcome, error) {
	if why, ok := cs.NotServed[fn]; ok {
		return nil, fmt.Errorf("error: %s cannot be called: %s", fn, why)
	}
	if cs.bin == "" {
		return nil, fmt.Errorf("error: no program was built to call %s", fn)
	}
	runs := min(max(runtime.NumCPU(), 1), maxRuns, (len(args)+callsPerRun-1)/callsPerRun)
	if runs <= 1 {
		return cs.runAll(fn, args)
	}
	outs := make([][]CallOutcome, runs)
	errs := make([]error, runs)
	size := (len(args) + runs - 1) / runs
	var wg sync.WaitGroup
	for i := range runs {
		part := args[min(i*size, len(args)):min((i+1)*size, len(args))]
		wg.Go(func() { outs[i], errs[i] = cs.runAll(fn, part) })
	}
	wg.Wait()
	var out []CallOutcome
	for i := range runs {
		if errs[i] != nil {
			return nil, errs[i]
		}
		out = append(out, outs[i]...)
	}
	return out, nil
}

// runAll makes the calls of args in turn, the program started again after
// each call that ends it.
func (cs *Calls) runAll(fn string, args [][]string) ([]CallOutcome, error) {
	var out []CallOutcome
	for len(out) < len(args) {
		got, err := cs.runFrom(fn, args[len(out):])
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// runFrom runs the program once on the calls of args, and answers the
// outcomes up to and with the first that ended the program or did not end in
// time, or of all of them.
func (cs *Calls) runFrom(fn string, args [][]string) ([]CallOutcome, error) {
	var in strings.Builder
	for _, a := range args {
		in.WriteString(fn)
		for _, tok := range a {
			in.WriteString("\t" + tok)
		}
		in.WriteString("\n")
	}
	home, err := os.MkdirTemp("", "whisker-calls-run-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create a directory to run in: %w", err)
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, cs.bin)
	cmd.Dir, cmd.Env = home, goreader.RunEnv(home)
	cmd.Stdin = strings.NewReader(in.String())
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("error: the program that calls %s could not start: %w", fn, err)
	}
	lines := make(chan string)
	// readErr is what stopped the reading of a line, once lines is closed:
	// an answer longer than maxAnswer. lines is closed as soon as reading
	// stops, before what is left is drained, so that the error is not held
	// up by a call after it that does not end.
	var readErr error
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), maxAnswer)
		for sc.Scan() {
			if text, ok := strings.CutPrefix(sc.Text(), rttesting.CallMark+"\t"); ok {
				lines <- text
			}
		}
		readErr = sc.Err()
		close(lines)
		// What is left unread would hold the program up.
		_, _ = io.Copy(io.Discard, stdout)
	}()
	timeout := cs.Timeout
	if timeout == 0 {
		timeout = CallTimeout
	}
	var out []CallOutcome
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for len(out) < len(args) {
		select {
		case line, ok := <-lines:
			if !ok {
				if readErr != nil {
					// The program may still be running a call: it is
					// stopped, not waited for.
					cancel()
					_ = cmd.Wait()
					return nil, fmt.Errorf("error: the program that calls %s answered what cannot be read: %w", fn, readErr)
				}
				_ = cmd.Wait()
				said := firstLineOf(strings.TrimSpace(stderr.String()))
				if said == "" {
					said = "the program ended"
				}
				return append(out, CallOutcome{Status: CallStopped, Message: said}), nil
			}
			o, err := readCallOutcome(line)
			if err != nil {
				return nil, fmt.Errorf("error: the program that calls %s answered what it was not asked: %w", fn, err)
			}
			out = append(out, o)
			timer.Reset(timeout)
		case <-timer.C:
			cancel()
			_ = cmd.Wait()
			return append(out, CallOutcome{Status: CallTimedOut, Message: fmt.Sprintf("the call did not end within %s", timeout)}), nil
		}
	}
	cancel()
	_ = cmd.Wait()
	return out, nil
}

// maxAnswer is the longest line of the program that is read: a longer answer
// is a program that cannot be compared, not an outcome of the call.
const maxAnswer = 1 << 24

// readCallOutcome reads an answer of rttesting.ServeCalls.
func readCallOutcome(line string) (CallOutcome, error) {
	parts := strings.Split(line, "\t")
	o := CallOutcome{Status: parts[0]}
	unquote := func(s string) string {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s
	}
	switch {
	case o.Status == rttesting.CallOK && len(parts) == 2:
		o.Value = parts[1]
	case o.Status == rttesting.CallRefused && len(parts) == 1:
	case o.Status == rttesting.CallDefect && len(parts) == 3:
		o.Kind, o.Message = parts[1], unquote(parts[2])
	case (o.Status == rttesting.CallContract || o.Status == rttesting.CallError) && len(parts) == 2:
		o.Message = unquote(parts[1])
	default:
		return o, fmt.Errorf("%q", line)
	}
	return o, nil
}

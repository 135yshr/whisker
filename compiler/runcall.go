package compiler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
)

// RunCallTimeout is how long a run of RunCall may take.
const RunCallTimeout = 30 * time.Second

// RunCall builds the program in srcPath as one that does nothing but call fn
// on args, each a Whisker expression, and runs it: verify asks it whether a
// counterexample the solver found breaks the function in Go too.
//
// The program's declarations are kept, and its top-level statements that only
// do something are left out: an expression, and a binding to _. The run is
// the build `whisker run` makes, contracts checked. When it stops on a defect,
// a broken contract, a division by zero or a Go function that panicked, what
// it wrote to its error stream is answered; when it returns, "". An error is a
// program that could not be built or run, or a run that took longer than
// RunCallTimeout.
func (c *Compiler) RunCall(srcPath, fn string, args []string) (string, error) {
	source, err := os.ReadFile(srcPath)
	if err != nil {
		return "", &ReadError{Path: srcPath, Err: err}
	}
	name := filepath.Base(srcPath)
	prog, err := c.parse(string(source), name)
	if err != nil {
		return "", err
	}
	call, err := c.parse(fmt.Sprintf("_ := %s(%s)\n", fn, strings.Join(args, ", ")), name)
	if err != nil {
		return "", err
	}
	var kept []ast.Stmt
	for _, s := range prog.Stmts {
		switch s := s.(type) {
		case *ast.ExprStmt:
			continue
		case *ast.VarStmt:
			if s.Name == "_" {
				continue
			}
		}
		kept = append(kept, s)
	}
	kept = append(kept, call.Stmts...)
	prog.Stmts = kept

	site, err := newBuildSite("whisker-confirm-*", srcPath)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(site.dir)
	goCode, err := c.compileProgToGo(prog, name, site)
	if err != nil {
		return "", err
	}
	err = c.finishBuildDir(site, buildFile{"main.go", goCode})
	if err != nil {
		return "", err
	}
	bin := filepath.Join(site.dir, "confirm")
	build := c.goCommand(site.dir, "build", "-o", bin, ".")
	var buildOut bytes.Buffer
	build.Stderr = &buildOut
	err = build.Run()
	if err != nil {
		return "", site.withGoWorkNote(fmt.Errorf("error: go build failed: %w\n%s", err, strings.TrimSpace(buildOut.String())))
	}

	ctx, cancel := context.WithTimeout(context.Background(), RunCallTimeout)
	defer cancel()
	run := exec.CommandContext(ctx, bin)
	run.Dir = filepath.Dir(srcPath)
	var stderr bytes.Buffer
	run.Stdout, run.Stderr = new(bytes.Buffer), &stderr
	err = run.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("error: the run did not end within %s", RunCallTimeout)
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if text := strings.TrimSpace(stderr.String()); text != "" {
			return text, nil
		}
		return fmt.Sprintf("it exited with status %d", exit.ExitCode()), nil
	}
	if err != nil {
		return "", fmt.Errorf("error: the run could not start: %w", err)
	}
	return "", nil
}

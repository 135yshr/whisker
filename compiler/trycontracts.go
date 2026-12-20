package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/goreader"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// TrialTimeout is how long the run of TryContracts may take, for every
// function it tries.
const TrialTimeout = 2 * time.Minute

// ContractTrials is what TryContracts came to: the trial of each function
// tried, and why each of the others asked for could not be.
type ContractTrials struct {
	Trials   map[string]rttesting.ContractTrial
	NotTried map[string]string
}

// TryContracts builds the program in srcPath as one that does nothing but try
// the contracts of fns, pure functions of it, on generated inputs (see
// rttesting.TrialContract), count inputs each from seed, and runs it: verify
// asks it about a function it did not prove.
//
// The program is built and run as RunCall builds and runs it: its
// declarations alone (see declarationsOf), never a program that links a
// package with initialization code, in an empty directory of its own with
// nothing of the environment but what a program needs. A function that cannot
// be tried is answered in NotTried, and when none can be, nothing is built.
func (c *Compiler) TryContracts(srcPath string, fns []string, seed uint64, count int) (*ContractTrials, error) {
	source, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, &ReadError{Path: srcPath, Err: err}
	}
	name := filepath.Base(srcPath)
	prog, err := c.parse(string(source), name)
	if err != nil {
		return nil, err
	}
	prog.Stmts = declarationsOf(prog)

	site, err := newBuildSite("whisker-trial-*", srcPath)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(site.dir)
	out := &ContractTrials{Trials: map[string]rttesting.ContractTrial{}}
	goCode, err := c.compileProgWith(prog, name, site, func(g *codegen.Generator, p *ast.Program) (string, error) {
		code, notTried, err := g.GenerateTrial(p, fns)
		out.NotTried = notTried
		return code, err
	})
	if err != nil {
		return nil, err
	}
	var tried []string
	for _, stmt := range prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok && contains(fns, fn.Name) && out.NotTried[fn.Name] == "" {
			tried = append(tried, fn.Name)
		}
	}
	if len(tried) == 0 {
		return out, nil
	}

	if err = c.finishBuildDir(site, buildFile{"main.go", goCode}); err != nil {
		return nil, err
	}
	gomod, err := os.ReadFile(filepath.Join(site.dir, "go.mod"))
	if err != nil {
		return nil, fmt.Errorf("error: Cannot read the build module: %w", err)
	}
	trusted := []goreader.Trusted{{Path: modulePath(string(gomod))}}
	if site.userPath != whiskerModulePath {
		trusted = append(trusted, goreader.Trusted{Path: whiskerModulePath, Dir: c.findModuleRoot()})
	}
	found, err := goreader.FindInitCode(c.goCommand, site.dir, []string{"."}, trusted)
	if err != nil {
		return nil, err
	}
	if found != nil {
		return nil, found
	}
	bin := filepath.Join(site.dir, "trial")
	build := c.goCommand(site.dir, "build", "-o", bin, ".")
	var buildOut bytes.Buffer
	build.Stderr = &buildOut
	if err = build.Run(); err != nil {
		return nil, site.withGoWorkNote(fmt.Errorf("error: go build failed: %w\n%s", err, strings.TrimSpace(buildOut.String())))
	}

	ctx, cancel := context.WithTimeout(context.Background(), TrialTimeout)
	defer cancel()
	home, err := os.MkdirTemp("", "whisker-trial-run-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create a directory to run in: %w", err)
	}
	defer os.RemoveAll(home)
	run := exec.CommandContext(ctx, bin)
	run.Dir = home
	run.Env = append(goreader.RunEnv(home),
		rttesting.EnvPropSeed+"="+strconv.FormatUint(seed, 10),
		rttesting.EnvPropCount+"="+strconv.Itoa(count))
	var stdout, stderr bytes.Buffer
	run.Stdout, run.Stderr = &stdout, &stderr
	err = run.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("error: the trial did not end within %s", TrialTimeout)
	}
	if _, ok := errors.AsType[*exec.ExitError](err); !ok && err != nil {
		return nil, fmt.Errorf("error: the trial could not start: %w", err)
	}
	for line := range strings.Lines(stdout.String()) {
		text, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), rttesting.TrialMark)
		if !ok {
			continue
		}
		var trial rttesting.ContractTrial
		if err := json.Unmarshal([]byte(text), &trial); err != nil {
			return nil, fmt.Errorf("error: Cannot read a trial: %w", err)
		}
		out.Trials[trial.Func] = trial
	}
	for _, fn := range tried {
		if _, ok := out.Trials[fn]; !ok {
			said := strings.TrimSpace(stderr.String())
			if said == "" {
				said = "it said nothing of " + fn
			}
			return nil, fmt.Errorf("error: the trial stopped before it tried %s: %s", fn, firstLineOf(said))
		}
	}
	return out, nil
}

// contains reports whether names holds name.
func contains(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// firstLineOf is the first line of s.
func firstLineOf(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

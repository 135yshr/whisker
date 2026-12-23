package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
)

// RunProperty builds the property fn alone, of source, the program of the file
// at srcPath, and test, its test file (nil when the property is in source), and
// runs it once on args, each a Whisker expression: verify asks it whether an
// input the solver found falsifies the property as `whisker test` would. raw
// and runes are as for RunCall, and so is how the program is built and run.
//
// It answers what `whisker test` says of the failure, or "" when the property
// holds on args. An error is a program that could not be built or run, one that
// stopped before the property was run, or a run that took longer than
// RunCallTimeout.
func (c *Compiler) RunProperty(srcPath string, source, test []byte, fn string, args []string, raw map[string]string, runes map[rune]rune) (string, error) {
	name := filepath.Base(srcPath)
	prog, err := c.parse(string(source), name)
	if err != nil {
		return "", err
	}
	if test != nil {
		testName := strings.TrimSuffix(name, dialect.Whisker.Ext) + "_test" + dialect.Whisker.Ext
		tests, terr := c.parse(string(test), testName)
		if terr != nil {
			return "", terr
		}
		prog.Stmts = JoinTest(prog.Stmts, tests.Stmts)
	}
	// The other functions the test runner calls are not part of this run.
	prefixes := dialect.Whisker.Prefixes
	prog.Stmts = slices.DeleteFunc(declarationsOf(prog), func(s ast.Stmt) bool {
		f, ok := s.(*ast.FuncStmt)
		return ok && f.Name != fn && slices.ContainsFunc(
			[]string{prefixes.Test, prefixes.Prop, prefixes.Fuzz, prefixes.Output},
			func(prefix string) bool { return dialect.HasPrefix(f.Name, prefix) })
	})
	// The arguments are checked as those of a call, which gives them their
	// types; the call itself is taken out again before the program is made.
	call, err := c.parse(fmt.Sprintf("_ := %s(%s)\n", fn, strings.Join(args, ", ")), name)
	if err != nil {
		return "", err
	}
	err = putRawBytes(call.Stmts, raw, runes)
	if err != nil {
		return "", err
	}
	values, ok := callArgs(call.Stmts)
	if !ok {
		return "", errors.New("error: Cannot write the call of the property")
	}
	added := &ast.ExprStmt{Expr: call.Stmts[0].(*ast.VarStmt).Value}
	prog.Stmts = append(prog.Stmts, added)

	site, err := newBuildSite("whisker-confirm-*", srcPath)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(site.dir)
	typeInfo, goSrc, err := c.check(prog, site, checker.WithTestFile())
	if err != nil {
		return "", err
	}
	// The checker adds declarations of its own, so the call is found again
	// rather than cut off by where it was.
	prog.Stmts = slices.DeleteFunc(prog.Stmts, func(s ast.Stmt) bool { return s == ast.Stmt(added) })
	gen := codegen.NewTest()
	gen.SetTypeInfo(typeInfo)
	gen.SetGoPackages(goSrc.src)
	goCode, err := gen.GenerateProperty(prog, fn, values)
	if err != nil {
		return "", err
	}
	bin, err := c.buildDeclarations(site, goCode, "confirm")
	if err != nil {
		return "", err
	}
	var stdout, stderr bytes.Buffer
	err = runAlone(bin, nil, RunCallTimeout, &stdout, &stderr)
	if errors.Is(err, errRunTimedOut) {
		return "", fmt.Errorf("error: the run did not end within %s", RunCallTimeout)
	}
	if none, ok := errors.AsType[*noRunDir](err); ok {
		return "", none.error
	}
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return "", fmt.Errorf("error: the run could not start: %w", err)
	}
	out := stdout.String()
	if _, said, ok := strings.Cut(out, "FAIL: "+fn+" - "); ok {
		return strings.TrimSpace(said), nil
	}
	if strings.Contains(out, "PASS: "+fn+"\n") && err == nil {
		return "", nil
	}
	said := strings.TrimSpace(stderr.String())
	if said == "" {
		said = "it said nothing of the property"
	}
	return "", fmt.Errorf("error: the run of %s did not end with its result: %s", fn, said)
}

// callArgs are the arguments of the call that stmts, one binding, binds.
func callArgs(stmts []ast.Stmt) ([]ast.Expr, bool) {
	if len(stmts) != 1 {
		return nil, false
	}
	bind, ok := stmts[0].(*ast.VarStmt)
	if !ok {
		return nil, false
	}
	call, ok := bind.Value.(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	return call.Args, true
}

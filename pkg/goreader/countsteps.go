package goreader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// CountSteps writes, into dir, the files of the user's Go that the packages
// roots link, each function and loop of them made to call Step of the package
// stepsPath as it starts and as it turns, and answers which file each is to be
// built in the place of, for the overlay of a build. The user's own files are
// left as they are.
//
// goCmd and in are as for FindInitCode. The Go of a published module is not
// counted, since the go command takes no overlay of its cache, nor is the
// standard library's: what a run does there has only a time to stop it.
func CountSteps(goCmd func(dir string, args ...string) *exec.Cmd, in string, roots []string, stepsPath, dir string) (map[string]string, error) {
	cmd := goCmd(in, append([]string{"list", "-deps", "-json=ImportPath,Dir,Module,GoFiles,Standard"}, roots...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("error: go list failed while looking for the Go to count the steps of: %w\n%s", err, strings.TrimSpace(errs.String()))
	}
	overlay := map[string]string{}
	for dec := json.NewDecoder(&out); ; {
		var p struct {
			ImportPath, Dir string
			Module          *struct {
				Path    string
				Replace *struct{ Version string }
			}
			GoFiles  []string
			Standard bool
		}
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return overlay, nil
		} else if err != nil {
			return nil, fmt.Errorf("error: go list gave what is not a package while looking for the Go to count the steps of: %w", err)
		}
		// The user's module, and any other in a directory of its own, takes
		// the place of the one the build requires; the build's own packages
		// are the program, which counts its steps itself.
		if p.Standard || p.Module == nil || p.Module.Replace == nil || p.Module.Replace.Version != "" || p.ImportPath == stepsPath ||
			p.Module.Path == runtimeModule {
			continue
		}
		// The name of the import is one no file of the package has, since what
		// one declares they all see.
		srcs, name := make([][]byte, len(p.GoFiles)), "whiskerSteps"
		for i, base := range p.GoFiles {
			var err error
			if srcs[i], err = os.ReadFile(filepath.Join(p.Dir, base)); err != nil {
				return nil, fmt.Errorf("error: %w", err)
			}
		}
		for slices.ContainsFunc(srcs, func(src []byte) bool { return bytes.Contains(src, []byte(name)) }) {
			name += "X"
		}
		for i, src := range srcs {
			file := filepath.Join(p.Dir, p.GoFiles[i])
			counted, err := countSteps(file, src, name, stepsPath)
			if err != nil {
				return nil, fmt.Errorf("error: %w", err)
			}
			if counted == nil {
				continue
			}
			to := filepath.Join(dir, fmt.Sprintf("counted%d.go.txt", len(overlay)))
			if err := os.WriteFile(to, counted, 0o644); err != nil {
				return nil, fmt.Errorf("error: %w", err)
			}
			overlay[file] = to
		}
	}
}

// runtimeModule is the module of Whisker's runtime, whose steps are those of
// the program that calls it.
const runtimeModule = "github.com/135yshr/whisker"

// countSteps is src, a Go file, with the calls of Step in it, of the package
// stepsPath imported as name, or nil when it has no function to count. Every line stays the line it was.
func countSteps(file string, src []byte, name, stepsPath string) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	offset := func(p token.Pos) int { return fset.PositionFor(p, false).Offset }
	var at []int
	body := func(b *ast.BlockStmt) {
		if b != nil {
			at = append(at, offset(b.Lbrace)+1)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			body(n.Body)
		case *ast.FuncLit:
			body(n.Body)
		case *ast.ForStmt:
			body(n.Body)
		case *ast.RangeStmt:
			body(n.Body)
		case *ast.BranchStmt:
			// A loop made with goto.
			if n.Tok == token.GOTO {
				at = append(at, offset(n.Pos()))
			}
		}
		return true
	})
	if len(at) == 0 {
		return nil, nil
	}
	slices.Sort(at)
	var out bytes.Buffer
	from := offset(f.Name.End())
	out.Write(src[:from])
	out.WriteString("; import " + name + " " + strconv.Quote(stepsPath))
	for _, i := range at {
		out.Write(src[from:i])
		out.WriteString(" " + name + ".Step();")
		from = i
	}
	out.Write(src[from:])
	return out.Bytes(), nil
}

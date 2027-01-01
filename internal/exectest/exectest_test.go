package exectest_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/135yshr/whisker/internal/exectest"
)

// Programs written and run by many goroutines at once are never busy.
func TestAProgramWrittenIsRunAtOnce(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the program is a shell script")
	}
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			for j := range 20 {
				path := filepath.Join(dir, strconv.Itoa(i)+"-"+strconv.Itoa(j))
				exectest.Write(t, path, "#!/bin/sh\nexit 0\n")
				if err := exec.Command(path).Run(); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}

// A test that writes a program with os.WriteFile fails now and then, when a
// parallel test happens to fork at that moment, so no test may.
func TestEveryTestWritesItsProgramsWithWrite(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "exectest") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		checked++
		script, helped := token.NoPos, false
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if s, err := strconv.Unquote(n.Value); n.Kind == token.STRING && err == nil && strings.HasPrefix(s, "#!/") {
					script = n.Pos()
				}
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && x.Name == "exectest" && n.Sel.Name == "Write" {
					helped = true
				}
			case *ast.CallExpr:
				if writesAProgram(n) {
					t.Errorf("%s: write a program a test runs with exectest.Write", fset.Position(n.Pos()))
				}
			}
			return true
		})
		if script.IsValid() && !helped {
			t.Errorf("%s: this script is not written with exectest.Write", fset.Position(script))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 100 {
		t.Fatalf("only %d test files were read under %s", checked, root)
	}
}

// writesAProgram says whether call is os.WriteFile with an executable mode.
func writesAProgram(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "WriteFile" || len(call.Args) != 3 {
		return false
	}
	lit, ok := call.Args[2].(*ast.BasicLit)
	if !ok {
		return false
	}
	mode, err := strconv.ParseUint(lit.Value, 0, 32)
	return err == nil && mode&0o111 != 0
}

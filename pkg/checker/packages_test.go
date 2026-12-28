package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/token"
)

func fetch(path string, isGo bool) *ast.FetchStmt {
	return &ast.FetchStmt{Token: token.Token{Pos: token.Position{Line: 1, Column: 1}}, Path: path, Go: isGo}
}

// Whisker reaches Go's packages directly and has no packages of its own:
// importing one by a bare name is refused with what to write instead.
func TestWhiskerHasNoPackagesOfItsOwn(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"file":    `use import go "os"`,
		"http":    `use import go "net/http"`,
		"env":     `use import go "os"`,
		"clock":   `use import go "time"`,
		"random":  `use import go "math/rand/v2"`,
		"json":    `use import go "encoding/json"`,
		"testing": "use assert, assertEq and assertNot",
	} {
		_, errs := checker.New().Check(&ast.Program{Stmts: []ast.Stmt{fetch(path, false)}})
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), `"`+path+`" is not a Whisker package`) || !strings.Contains(errs[0].Error(), want) {
			t.Errorf("import %q: errors %v, want one saying %q", path, errs, want)
		}
	}
	// Any other name is that of a file, which pkg/link reads.
	_, errs := checker.New().Check(&ast.Program{Stmts: []ast.Stmt{fetch("nope", false)}})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), `import "nope" names another file`) || !strings.Contains(errs[0].Error(), "a Go package is imported by its path") {
		t.Errorf(`import "nope": errors %v, want one that says it names a file`, errs)
	}
	// A Go package is fine.
	if _, errs := checker.New().Check(&ast.Program{Stmts: []ast.Stmt{fetch("os", true)}}); len(errs) > 0 {
		t.Errorf("import go \"os\": %v", errs)
	}
}

package goreader_test

import (
	"errors"
	"fmt"
	"go/constant"
	"go/importer"
	"go/token"
	"go/types"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A rejection reached through more than one call shows the path the reader
// took, in order, not as if the first function called the last one directly.
func TestARejectionReachedThroughSeveralCallsShowsThePath(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"bad/bad.go":       "package bad\n\nfunc Loop(n int) int {\n\tfor i := 0; ; i++ {\n\t\tif i >= n {\n\t\t\treturn i\n\t\t}\n\t}\n}\n",
		"viabad/viabad.go": "package viabad\n\nimport \"example.com/m/bad\"\n\nfunc H(n int) int { return bad.Loop(n) }\n",
		"top/top.go":       "package top\n\nimport \"example.com/m/viabad\"\n\nfunc K(n int) int { return viabad.H(n) }\n",
	})
	_, rej := r.Read(module+"/viabad", "H")
	if rej == nil || !strings.HasSuffix(rej.Error(), "(in bad.Loop, which viabad.H calls)") {
		t.Errorf("one call: got %v", rej)
	}
	_, rej = r.Read(module+"/top", "K")
	if rej == nil || !strings.HasSuffix(rej.Error(), "(in bad.Loop, reached by top.K → viabad.H → bad.Loop)") {
		t.Errorf("two calls: got %v", rej)
	}
}

// An untyped constant shift count is a uint, as Go converts it: 1 << 63 fits
// in it, and would not in int.
func TestAnUntypedShiftCountIsAUint(t *testing.T) {
	t.Parallel()
	count := func(f *goreader.Func, i int) goreader.Expr {
		t.Helper()
		var e goreader.Expr
		switch s := f.Body[i].(type) {
		case *goreader.Return:
			e = s.Values[0]
		case *goreader.Assign:
			e = s.Values[0]
		}
		b, ok := e.(*goreader.Binary)
		if !ok {
			t.Fatalf("not a shift: %#v", f.Body[i])
		}
		return b.Y
	}
	want := new(big.Int).Lsh(big.NewInt(1), 63)
	for _, name := range []string{"F", "G"} {
		fn := mustRead(t, lib(t, "func F(x int) int { return x >> (1 << 63) }\n\nfunc G(x int) int { x <<= 1 << 63; return x }"), name)
		lit, ok := count(fn, 0).(*goreader.Lit)
		if !ok || lit.Int.Cmp(want) != 0 || lit.T.Signed || lit.T.Kind != goreader.UInt || lit.T.Bits != 64 {
			t.Errorf("%s: the count is %#v", name, count(fn, 0))
		}
	}
	h := mustRead(t, lib(t, "func H(x int, n int8) int { return x << n }"), "H")
	if c := count(h, 0).Type(); c.Kind != goreader.Int || c.Bits != 8 || !c.Signed {
		t.Errorf("a typed count keeps its type: %+v", c)
	}
	on386 := newReaderArch(t, map[string]string{"lib/lib.go": "package lib\n\nfunc F(x int) int { return x >> (1 << 31) }\n"}, "386")
	f386, rej := on386.Read(libPath, "F")
	if rej != nil {
		t.Fatal(rej)
	}
	if c := count(f386, 0).Type(); c.Bits != 32 || c.Signed {
		t.Errorf("on 386 the count is a 32-bit uint: %+v", c)
	}
}

// Import may be called while Read is reading the same package.
func TestImportAndReadMayRunAtOnce(t *testing.T) {
	t.Parallel()
	r := lib(t, "func F(a int) int { return a + 1 }")
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := range 32 {
		wg.Go(func() {
			if i%2 == 0 {
				if _, rej := r.Read(libPath, "F"); rej != nil {
					errs <- rej
				}
				return
			}
			p, err := r.Import(libPath)
			if p == nil && err == nil {
				errs <- errors.New("Import gave neither a package nor an error")
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// A package whose path is under the module's but which is a module of its own
// is type checked from what Import gives, so a function of the module that
// uses its constant is read; its own functions are not.
func TestAPackageOfAnotherModuleUnderTheModulesPathIsOnlyImported(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("lib/lib.go", "package lib\n\nimport \"example.com/m/sub\"\n\nfunc F(n int) int {\n\tif n > sub.Limit {\n\t\treturn sub.Limit\n\t}\n\treturn n\n}\n\nfunc G(n int) int { return sub.Double(n) }\n")
	sub := types.NewPackage(module+"/sub", "sub")
	sub.Scope().Insert(types.NewConst(token.NoPos, sub, "Limit", types.Typ[types.Int], constant.MakeInt64(10)))
	sig := types.NewSignatureType(nil, nil, nil,
		types.NewTuple(types.NewParam(token.NoPos, sub, "n", types.Typ[types.Int])),
		types.NewTuple(types.NewParam(token.NoPos, sub, "", types.Typ[types.Int])), false)
	sub.Scope().Insert(types.NewFunc(token.NoPos, sub, "Double", sig))
	sub.MarkComplete()
	std := importer.ForCompiler(token.NewFileSet(), "source", nil)
	r := goreader.New(goreader.Config{
		Module: module,
		GOARCH: "amd64",
		Locate: func(importPath string) (goreader.Files, error) {
			if importPath == module+"/sub" {
				return goreader.Files{}, fmt.Errorf("%w: %s is in the module %q", goreader.ErrOtherModule, importPath, importPath)
			}
			return goreader.Files{Dir: filepath.Join(root, "lib"), Names: []string{"lib.go"}}, nil
		},
		Import: func(p string) (*types.Package, error) {
			if p == module+"/sub" {
				return sub, nil
			}
			return std.Import(p)
		},
	})
	if _, rej := r.Read(libPath, "F"); rej != nil {
		t.Errorf("lib.F only uses a constant of the other module: %v", rej)
	}
	if _, rej := r.Read(libPath, "G"); rej == nil || !strings.Contains(rej.Error(), "another module") {
		t.Errorf("a call into the other module is not read: %v", rej)
	}
	if _, rej := r.Read(module+"/sub", "Double"); rej == nil || !strings.Contains(rej.Error(), "another module") {
		t.Errorf("the other module is not read: %v", rej)
	}
}

// A package with a file that uses cgo is not read at all. go/types alone
// cannot know what C declares, so even a constant may come out wrong: here N is
// 4 with cgo, as C.int is, but go/types would give 8 if it took C as known. So
// no function of the package is read, one that does not use cgo included.
func TestAPackageThatUsesCgoIsNotRead(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"lib/lib.go": "package lib\n\nfunc F(a int) int { return a + 1 }\n",
		"lib/c.go":   "package lib\n\nimport \"C\"\nimport \"unsafe\"\n\ntype S struct{ x C.int }\n\nconst N = unsafe.Sizeof(S{})\n\nfunc G() uint64 { return uint64(N) }\n\nfunc H(a C.int) int { return 1 }\n",
	})
	for _, name := range []string{"F", "G", "H"} {
		f, rej := r.Read(libPath, name)
		if rej == nil || !strings.HasPrefix(rej.Error(), "lib/c.go:3: the package uses cgo, which is not read") {
			t.Errorf("lib.%s: got %v, %v", name, f, rej)
		}
	}
}

// A package of the module that imports one that uses cgo is not read either:
// the constants and types it takes from there are not known.
func TestAPackageThatImportsOneThatUsesCgoIsNotRead(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"b/b.go":     "package b\n\n// #include <stdlib.h>\nimport \"C\"\n\nconst K = 7\n",
		"lib/lib.go": "package lib\n\nimport \"example.com/m/b\"\n\nfunc F(a int) int { return a + b.K }\n",
	})
	f, rej := r.Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "the package uses cgo, which is not read") {
		t.Errorf("got %v, %v", f, rej)
	}
}

// Blocks inside blocks are flattened into the function's body, in order.
func TestDeeplyNestedBlocksAreFlattened(t *testing.T) {
	t.Parallel()
	const depth = 1000
	var b strings.Builder
	b.WriteString("func F(x int) int {\n")
	for range depth {
		b.WriteString("{ x++\n")
	}
	for range depth {
		b.WriteString("}\n")
	}
	b.WriteString("return x }")
	f := mustRead(t, lib(t, b.String()), "F")
	if len(f.Body) != depth+1 {
		t.Errorf("body has %d statements, want %d", len(f.Body), depth+1)
	}
}

package compiler

import (
	"archive/zip"
	"bytes"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/cleanup"
	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/types"
)

// memPackage type-checks src as the package at path, with no files on disk.
func memPackage(t *testing.T, path, src string) *gotypes.Package {
	t.Helper()
	fset := token.NewFileSet()
	var f *ast.File
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg := gotypes.Config{Importer: importer.Default()}
	pkg, err := cfg.Check(path, fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

// memSource answers with the exported names of in-memory packages.
type memSource map[string]*gotypes.Package

func (m memSource) Package(path string) (gopkg.Package, error) {
	p, ok := m[path]
	if !ok {
		return gopkg.Package{}, errors.New("no such package " + path)
	}
	var names []string
	for _, n := range p.Scope().Names() {
		if token.IsExported(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return gopkg.Package{Info: gopkg.Info{ImportPath: path}, Exports: names}, nil
}

func (m memSource) load(path string) (*gotypes.Package, error) {
	if p, ok := m[path]; ok {
		return p, nil
	}
	return nil, errors.New("no such package " + path)
}

const memGo = `package p

func ParseURL(s string) string { return s }
var Pi = 3.14
const MaxSize = 10
type Client struct{ Name string }
func FOO() {}
func FoO() {}
`

func memGoPackages(t *testing.T) types.GoPackages {
	t.Helper()
	m := memSource{"example.com/p": memPackage(t, "example.com/p", memGo)}
	return newGoPackages(m, m.load)
}

func TestGoPackagesMemberMatchesByKindAndSpelling(t *testing.T) {
	t.Parallel()
	gp := memGoPackages(t)
	for _, tc := range []struct {
		written string
		name    string
		kind    types.GoMemberKind
	}{
		{"parse_url", "ParseURL", types.GoFuncMember}, // underscores dropped, case differs
		{"parseurl", "ParseURL", types.GoFuncMember},
		{"ParseURL", "ParseURL", types.GoFuncMember}, // Go's own spelling
		{"pi", "Pi", types.GoVarMember},
		{"max_size", "MaxSize", types.GoConstMember},
		{"client", "Client", types.GoTypeMember},
	} {
		m, err := gp.Member("example.com/p", tc.written)
		if err != nil {
			t.Errorf("%s: %v", tc.written, err)
			continue
		}
		if m.Name != tc.name || m.Kind != tc.kind || m.Path != "example.com/p" {
			t.Errorf("%s: got %+v, want %s of kind %d", tc.written, m, tc.name, tc.kind)
		}
	}
}

func TestGoPackagesMemberPrefersTheExactName(t *testing.T) {
	t.Parallel()
	// FOO and FoO differ in case alone, but written as FOO it is the exact one.
	m, err := memGoPackages(t).Member("example.com/p", "FOO")
	if err != nil || m.Name != "FOO" {
		t.Errorf("got %+v, %v; want FOO", m, err)
	}
}

func TestGoPackagesMemberCarriesTheTypeOfAVarConstAndType(t *testing.T) {
	t.Parallel()
	gp := memGoPackages(t)
	for written, want := range map[string]string{
		"pi":       "float",
		"max_size": "int",
		"client":   "p.Client",
	} {
		m, err := gp.Member("example.com/p", written)
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == nil || m.Type.String() != want {
			t.Errorf("%s has type %v, want %s", written, m.Type, want)
		}
	}
	m, err := gp.Member("example.com/p", "parse_url")
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != nil {
		t.Errorf("a function has no type until signatures are read, got %v", m.Type)
	}
}

func TestGoPackagesMemberSeveralCandidates(t *testing.T) {
	t.Parallel()
	_, err := memGoPackages(t).Member("example.com/p", "foo")
	var me *types.GoMemberError
	if !errors.As(err, &me) {
		t.Fatalf("got %v, want a *GoMemberError", err)
	}
	if !slices.Equal(me.Candidates, []string{"FOO", "FoO"}) {
		t.Errorf("candidates %v, want FOO and FoO", me.Candidates)
	}
}

func TestTypesLoaderReadsStandardLibraryTypes(t *testing.T) {
	t.Parallel()
	load := newTypesLoader(gopkg.GoList(""), hostTarget)

	strs, err := load("strings")
	if err != nil {
		t.Fatal(err)
	}
	fn, ok := strs.Scope().Lookup("ToUpper").(*gotypes.Func)
	if !ok {
		t.Fatalf("strings.ToUpper is %T, want a func", strs.Scope().Lookup("ToUpper"))
	}
	if got := fn.Type().String(); got != "func(s string) string" {
		t.Errorf("strings.ToUpper has type %s", got)
	}

	u, err := load("net/url")
	if err != nil {
		t.Fatal(err)
	}
	tn, ok := u.Scope().Lookup("URL").(*gotypes.TypeName)
	if !ok {
		t.Fatalf("url.URL is %T, want a type name", u.Scope().Lookup("URL"))
	}
	if _, isStruct := tn.Type().Underlying().(*gotypes.Struct); !isStruct {
		t.Errorf("url.URL is %s, want a struct", tn.Type().Underlying())
	}
	obj, _, _ := gotypes.LookupFieldOrMethod(gotypes.NewPointer(tn.Type()), true, u, "Hostname")
	m, ok := obj.(*gotypes.Func)
	if !ok {
		t.Fatalf("(*url.URL).Hostname is %v, want a method", obj)
	}
	if got := m.Type().(*gotypes.Signature).Results().At(0).Type().String(); got != "string" {
		t.Errorf("Hostname returns %s, want string", got)
	}
}

// started Green: the cache was built with GoPackages itself.
func TestGoPackagesReadsAPackageOnce(t *testing.T) {
	t.Parallel()
	list := gopkg.GoList("")
	typeLists := 0
	counting := func(paths ...string) ([]byte, error) {
		if slices.Contains(paths, "-export") {
			typeLists++
		}
		return list(paths...)
	}
	gp := newGoPackages(gopkg.NewSource(list, "strings"), newTypesLoader(counting, hostTarget))
	for _, member := range []string{"to_upper", "to_lower", "ToUpper", "contains"} {
		if _, err := gp.Member("strings", member); err != nil {
			t.Fatal(err)
		}
	}
	if typeLists != 1 {
		t.Errorf("the types of strings were listed %d times, want once", typeLists)
	}
}

// unsafe has no export file, and the importer knows it without one, so its
// members resolve like any package's.
func TestGoPackagesReadsUnsafe(t *testing.T) {
	t.Parallel()
	gp := newGoPackages(gopkg.NewSource(gopkg.GoList(""), "unsafe"), newTypesLoader(gopkg.GoList(""), hostTarget))
	if _, err := gp.Member("unsafe", "pointer"); err != nil {
		t.Errorf("unsafe.Pointer: %v", err)
	}
}

// started Green: a package that cannot be read is Dynamic from the start.
func TestGoPackagesUnreadablePackageIsUnavailable(t *testing.T) {
	t.Parallel()
	// Nothing to list: the names cannot be read.
	gp := newGoPackages(gopkg.NewSource(gopkg.GoList(""), "example.invalid/nope"), newTypesLoader(gopkg.GoList(""), hostTarget))
	if _, err := gp.Member("example.invalid/nope", "thing"); !errors.Is(err, types.ErrGoUnavailable) {
		t.Errorf("unlisted package: got %v, want ErrGoUnavailable", err)
	}
	// Names are there, types are not.
	m := memSource{"example.com/p": memPackage(t, "example.com/p", memGo)}
	failing := func(string) (*gotypes.Package, error) { return nil, errors.New("offline") }
	if _, err := newGoPackages(m, failing).Member("example.com/p", "pi"); !errors.Is(err, types.ErrGoUnavailable) {
		t.Errorf("types failing to load: got %v, want ErrGoUnavailable", err)
	}
}

// started Green: the standard library needs no go.mod, so it reads from where
// no module is.
func TestGoPackagesStandardLibraryNeedsNoModule(t *testing.T) {
	t.Parallel()
	nowhere := t.TempDir()
	gp := newGoPackages(gopkg.NewSource(gopkg.GoList(nowhere), "net/url"), newTypesLoader(gopkg.GoList(nowhere), hostTarget))
	m, err := gp.Member("net/url", "parse")
	if err != nil || m.Name != "Parse" || m.Kind != types.GoFuncMember {
		t.Errorf("got %+v, %v; want func Parse", m, err)
	}
}

// fakeProxy serves module example.com/fakemod at v1.0.0 from a directory, as a
// file: GOPROXY, so a pinned third-party package can be fetched with no network.
func fakeProxy(t *testing.T) string {
	t.Helper()
	return fakeModuleProxy(t, "fakemod", "package fakemod\n\n// Greet says hello.\nfunc Greet(name string) string { return \"hello \" + name }\n")
}

// fakeModuleProxy serves module example.com/<name> at v1.0.0, whose one file
// holds src, in the same way.
func fakeModuleProxy(t *testing.T, name, src string) string {
	t.Helper()
	root := t.TempDir()
	v := filepath.Join(root, "example.com", name, "@v")
	if err := os.MkdirAll(v, 0o755); err != nil {
		t.Fatal(err)
	}
	gomod := "module example.com/" + name + "\n\ngo 1.21\n"
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	for file, body := range map[string]string{"go.mod": gomod, name + ".go": src} {
		w, err := zw.Create("example.com/" + name + "@v1.0.0/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	for f, body := range map[string][]byte{
		"v1.0.0.zip":  zbuf.Bytes(),
		"v1.0.0.mod":  []byte(gomod),
		"v1.0.0.info": []byte(`{"Version":"v1.0.0","Time":"2024-01-01T00:00:00Z"}`),
		"list":        []byte("v1.0.0\n"),
	} {
		if err := os.WriteFile(filepath.Join(v, f), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A file URL has a path with forward slashes that starts with one, so a
	// Windows directory C:\x is file:///C:/x, not file://C:\x.
	p := filepath.ToSlash(root)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// moduleFiles is the text of the go.mod and go.sum of the module the tests run in.
func moduleFiles(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, f := range []string{"../go.mod", "../go.sum"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
	}
	return b.String()
}

// A pinned package that has to be fetched is there to read when the program is
// checked: the build directory is made a module and the pin fetched first.
func TestPinnedPackageTypesAreReadableBeforeTheCheck(t *testing.T) {
	t.Parallel()
	fetching := withEnv("GOPROXY="+fakeProxy(t), "GOSUMDB=off", "GOFLAGS=-mod=mod -modcacherw", "GOMODCACHE="+t.TempDir())
	// Reading types must happen in the build directory: the module this test
	// runs in must come out as it went in.
	before := moduleFiles(t)
	t.Cleanup(func() {
		if after := moduleFiles(t); after != before {
			t.Errorf("reading Go types changed the compiler's own go.mod or go.sum:\n%s\n---\n%s", before, after)
		}
	})
	c := whiskerCompiler()
	c.SetEnv(fetching)
	prog, err := c.parse("import go fakemod \"example.com/fakemod@v1.0.0\"\nprint(fakemod.greet(\"x\"))\n", "p.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.recordGoPins(prog); err != nil {
		t.Fatal(err)
	}
	site, err := newBuildSite("whisker-order-*", "")
	if err != nil {
		t.Fatal(err)
	}
	defer site.remove()
	env, err := c.goEnv(prog, site)
	if err != nil {
		t.Fatal(err)
	}
	m, err := env.pkgs.Member("example.com/fakemod", "greet")
	if err != nil || m.Name != "Greet" || m.Kind != types.GoFuncMember {
		t.Errorf("got %+v, %v; want func Greet", m, err)
	}
}

// seen records the checkers a compiler made.
func seen(c *Compiler) *[]*checker.Checker {
	var got []*checker.Checker
	c.onCheck = func(ch *checker.Checker) { got = append(got, ch) }
	return &got
}

// checkedWithGoPackages asserts that the one checker made was handed Go
// packages, and that they read the names from src when one is given.
func checkedWithGoPackages(t *testing.T, got []*checker.Checker, src gopkg.Source) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("%d checkers were made, want 1", len(got))
	}
	gp, ok := got[0].GoPackages().(*goPackages)
	if !ok {
		t.Fatalf("the checker was given %T, want the compiler's GoPackages", got[0].GoPackages())
	}
	if src != nil && gp.src != src {
		t.Error("the checker's Go packages read names from a different source than the generator's")
	}
}

const goProg = "import go \"time\"\nprint(time.now())\n"
const goProgFuzz = "import go \"time\"\nfn fuzzA(x Int) {\n  assertEq(x, x)\n}\n"

// Every way of compiling a program with `import go` gives the checker the Go
// packages, read through the build directory where there is one.
func TestEveryEntryPointGivesTheCheckerGoPackages(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	t.Run("CompileToGo", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		got := seen(c)
		if _, err := c.CompileToGo(goProg, "p.wsk"); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, nil)
	})
	t.Run("CompileTestToGo", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		got := seen(c)
		if _, err := c.CompileTestToGo("import go \"time\"\ntestA := test(\"test_a\", fn() {\n  assertEq(1, 1)\n})\n", "p_test.wsk"); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, nil)
	})
	t.Run("CompileFuzzToGo", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		got := seen(c)
		if _, _, _, err := c.CompileFuzzToGo(goProgFuzz, "p.wsk"); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, nil)
	})
	t.Run("Build", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		stub := inject(c)
		got := seen(c)
		if err := c.Build(writeProgram(t, "p.wsk", goProg), filepath.Join(t.TempDir(), "p")); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, stub)
	})
	t.Run("BuildTest", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		stub := inject(c)
		got := seen(c)
		path := writeProgram(t, "p_test.wsk", "import go \"time\"\ntestA := test(\"test_a\", fn() {\n  assertEq(1, 1)\n})\n")
		if err := c.BuildTest(path, filepath.Join(t.TempDir(), "p")); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, stub)
	})
	t.Run("RunFuzz", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		stub := inject(c)
		got := seen(c)
		if err := c.RunFuzz(writeProgram(t, "p.wsk", goProgFuzz), "1x"); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, stub)
	})
	t.Run("RunMutationTest", func(t *testing.T) {
		t.Parallel()
		c := whiskerCompiler()
		stub := inject(c)
		got := seen(c)
		src := writeProgram(t, "m.wsk", "import go \"time\"\nfn twice(x Int) Int {\n  x * 2\n}\n")
		test := writeProgram(t, "m_test.wsk", "testTwice := test(\"test_twice\", fn() {\n  assertEq(twice(2), 4)\n})\n")
		if err := c.RunMutationTest(src, []string{test}); err != nil {
			t.Fatal(err)
		}
		checkedWithGoPackages(t, *got, stub)
	})
}

// A program that imports no Go is checked with none, as it always was.
func TestNoGoImportMeansTheCheckerGetsNoGoPackages(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()
	got := seen(c)
	if _, err := c.CompileToGo("print(1)\n", "p.wsk"); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || (*got)[0].GoPackages() != nil {
		t.Errorf("want one checker with no Go packages, got %v", *got)
	}
}

// started Green: with the checker given the packages, a program importing one
// that cannot be fetched still ends in the build's own error.
func TestUnfetchablePackageEndsInTheBuildError(t *testing.T) {
	t.Parallel()
	c := whiskerCompiler()
	c.SetEnv(withEnv("GOPROXY=off", "GOFLAGS=-mod=mod"))
	path := writeProgram(t, "p.wsk", "import go \"example.invalid/nope\"\n\nprint(nope.thing())\n")
	err := c.Build(path, filepath.Join(t.TempDir(), "p"))
	if err == nil || !strings.Contains(err.Error(), "go mod tidy failed") {
		t.Errorf("got %v, want the go mod tidy error", err)
	}
}

func TestGoPackagesMemberNone(t *testing.T) {
	t.Parallel()
	_, err := memGoPackages(t).Member("example.com/p", "nope")
	var me *types.GoMemberError
	if !errors.As(err, &me) {
		t.Fatalf("got %v, want a *GoMemberError", err)
	}
	if len(me.Candidates) != 0 || me.Written != "nope" || me.Path != "example.com/p" {
		t.Errorf("got %+v, want no candidates for nope", me)
	}
}

// A build directory that is removed is no longer one an interrupt removes.
func TestABuildDirectoryRemovedLeavesNothingToUndo(t *testing.T) {
	before := cleanup.Held()
	site, err := newBuildSite("whisker-site-*", "")
	if err != nil {
		t.Fatal(err)
	}
	site.remove()
	c := whiskerCompiler()
	prog, err := c.parse("import go \"strings\"\n", "p.wsk")
	if err != nil {
		t.Fatal(err)
	}
	_, done, err := c.GoPackages(prog, "p.wsk")
	if err != nil {
		t.Fatal(err)
	}
	done()
	if left := cleanup.Held() - before; left != 0 {
		t.Errorf("%d removals are still held", left)
	}
}

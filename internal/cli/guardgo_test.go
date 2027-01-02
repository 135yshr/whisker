package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// goGuardRepo is a repository with a module whose Go a theorem reads, the
// first version committed: Double is pure and reaches no other package.
func goGuardRepo(t *testing.T) string {
	t.Helper()
	return guardRepo(t, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return n * 2 }\n",
		"main.wsk":     "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n",
	})
}

// commitGo writes the Go file and commits it.
func commitGo(t *testing.T, dir, src string) {
	t.Helper()
	writeGuardFile(t, dir, "calc/calc.go", src)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "change the Go")
}

// A commit that makes a Go function a theorem reads impure is reported, with
// why, though no .wsk file changed: the file is compared because its module's
// Go did.
func TestGuardReportsAGoFunctionThatIsNoLongerPure(t *testing.T) {
	// Not parallel: names a file relative to the working directory, which is the whole process's.
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nvar calls int\n\n// Double is twice n, and counts its calls.\nfunc Double(n int) int {\n\tcalls++\n\treturn n * 2\n}\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	for _, w := range []string{
		"main.wsk: Go calc.Double, which the proofs read, was pure at HEAD~1 and is not now: ",
		"main.wsk: compared because the Go of its module changed since HEAD~1 (calc/calc.go)",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
		}
	}
	if code != 1 || !strings.Contains(errs, "loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	// Named, the file is compared the same way.
	if out, errs, code := guardInWorkingDir(t, dir, "-since", "HEAD~1", "main.wsk"); code != 1 || !strings.Contains(out, "was pure at HEAD~1 and is not now") {
		t.Errorf("named: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A commit after which a Go function a theorem reads depends on a Go package
// it did not is reported as an import go added would be.
func TestGuardReportsAGoFunctionThatDependsOnANewPackage(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nimport \"strings\"\n\n// Double is twice n.\nfunc Double(n int) int { return n*2 + strings.Count(\"\", \"x\") }\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	want := "main.wsk: Go calc.Double, which the proofs read, depends on the Go package \"strings\" now, and did not at HEAD~1 (as a Go import added)"
	if code != 1 || !strings.Contains(out, want) {
		t.Errorf("missing %q; code %d\nstdout:\n%s\nstderr:\n%s", want, code, out, errs)
	}
}

// A change of the Go that keeps it pure, and reaching no other package, is
// left to verify: guard passes.
func TestGuardPassesAGoChangeThatKeepsItPure(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return n + n }\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") || strings.Contains(out, "is not now") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A commit that changes only a .go file a theorem reads makes check -since
// prove the theorem again, against the Go as it is: here it no longer holds.
func TestCheckSinceProvesATheoremAgainWhenOnlyItsGoChanged(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	dir := goGuardRepo(t)
	main := filepath.Join(dir, "main.wsk")
	if out, errs, code := checkIn(t, "-since", "HEAD", main); code != 0 || !strings.Contains(out, "proved: twice") {
		t.Fatalf("before: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	commitGo(t, dir, "package calc\n\n// Double is three times n.\nfunc Double(n int) int { return n * 3 }\n")
	out, errs, code := checkIn(t, "-since", "HEAD~1", main)
	for _, w := range []string{"counterexample: twice", "  confirmed by a run: "} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\nstdout:\n%s\nstderr:\n%s", w, out, errs)
		}
	}
	if code != 1 || strings.Contains(out, "proved: twice") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A Go file whose name is not plain ASCII, which git prints quoted unless
// asked not to, is a change of the module's Go like any other.
func TestGuardReadsAGoFileWhoseNameIsNotASCII(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return twice(n) }\n",
		"calc/日本.go":   "package calc\n\nfunc twice(n int) int { return n * 2 }\n",
		"main.wsk":     "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n",
	})
	writeGuardFile(t, dir, "calc/日本.go", "package calc\n\nvar calls int\n\nfunc twice(n int) int {\n\tcalls++\n\treturn n * 2\n}\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "change the Go")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	want := "main.wsk: Go calc.Double, which the proofs read, was pure at HEAD~1 and is not now: "
	if code != 1 || !strings.Contains(out, want) || !strings.Contains(out, "(calc/日本.go)") {
		t.Errorf("missing %q; code %d\nstdout:\n%s\nstderr:\n%s", want, code, out, errs)
	}
}

// The revision's Go is read whole: a file an export-ignore attribute names,
// which git archive would leave out, is read all the same.
func TestGuardReadsGoThatIsExportIgnored(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		".gitattributes": "calc/calc.go export-ignore\n",
		"go.mod":         "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go":   "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return n * 2 }\n",
		"main.wsk":       "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n",
	})
	commitGo(t, dir, "package calc\n\n// Double is twice n.\nfunc Double(n int) int { return n + n }\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A constant of another package is read as its value, named directly or
// through a constant of the function's own package: nothing of that package
// runs, so it is no dependency.
func TestGuardDoesNotCountAConstantAsADependency(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	for _, src := range []string{
		"package calc\n\nimport \"unicode/utf8\"\n\nconst limit = utf8.RuneSelf\n\n// Double is twice n.\nfunc Double(n int) int { return n*2 + limit - 128 }\n",
		"package calc\n\nimport \"unicode/utf8\"\n\n// Double is twice n.\nfunc Double(n int) int { return n*2 + utf8.RuneSelf - 128 }\n",
	} {
		dir := goGuardRepo(t)
		commitGo(t, dir, src)
		out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
		if code != 0 || strings.Contains(out, "depends on the Go package") {
			t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
		}
	}
}

// A program named through a symbolic link to the repository is in the module
// git names by the link's target: its Go is compared all the same.
func TestGuardComparesTheGoOfAProgramNamedThroughALink(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nvar calls int\n\n// Double is twice n, and counts its calls.\nfunc Double(n int) int {\n\tcalls++\n\treturn n * 2\n}\n")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no symbolic links:", err)
	}
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1", filepath.Join(link, "main.wsk"))
	if code != 1 || !strings.Contains(out, "was pure at HEAD~1 and is not now") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A go.mod that is gone since the revision leaves the Go the proofs read
// then unread now: that is no comparison, and fails rather than passes.
func TestGuardFailsWhereTheModuleIsGone(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := goGuardRepo(t)
	gitRun(t, dir, "rm", "-q", "go.mod")
	gitRun(t, dir, "commit", "-q", "-m", "drop the module")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code == 0 || !strings.Contains(out+errs, "cannot read the Go of main.wsk") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A replace by a path that leaves the repository is read where that path is
// from the repository, though the revision's tree is written elsewhere.
func TestGuardReadsAReplaceOutsideTheRepository(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	root := t.TempDir()
	writeGuardFile(t, root, "lib/go.mod", "module example.com/lib\n\ngo 1.27\n")
	writeGuardFile(t, root, "lib/lib.go", "package lib\n\n// Twice is twice n.\nfunc Twice(n int) int { return n * 2 }\n")
	dir := filepath.Join(root, "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	needGit(t)
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "config", "user.email", "guard@example.com")
	gitRun(t, dir, "config", "user.name", "guard")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../lib\n")
	writeGuardFile(t, dir, "calc/calc.go", "package calc\n\nimport \"example.com/lib\"\n\n// Double is twice n.\nfunc Double(n int) int { return lib.Twice(n) }\n")
	writeGuardFile(t, dir, "main.wsk", "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "first")
	commitGo(t, dir, "package calc\n\nimport \"example.com/lib\"\n\n// Double is twice n.\nfunc Double(n int) int { return lib.Twice(n) + 0 }\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// guardRepoWithReplace is a repository in root/app whose go.mod replaces a
// module outside it, with extra written before the first commit, and the
// Go of the second commit changed but no looser.
func guardRepoWithReplace(t *testing.T, root string, extra func(dir string)) string {
	t.Helper()
	writeGuardFile(t, root, "lib/go.mod", "module example.com/lib\n\ngo 1.27\n")
	writeGuardFile(t, root, "lib/lib.go", "package lib\n\n// Twice is twice n.\nfunc Twice(n int) int { return n * 2 }\n")
	dir := filepath.Join(root, "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	needGit(t)
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "config", "user.email", "guard@example.com")
	gitRun(t, dir, "config", "user.name", "guard")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../lib\n")
	writeGuardFile(t, dir, "calc/calc.go", "package calc\n\nimport \"example.com/lib\"\n\n// Double is twice n.\nfunc Double(n int) int { return lib.Twice(n) }\n")
	writeGuardFile(t, dir, "main.wsk", "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n")
	extra(dir)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "first")
	commitGo(t, dir, "package calc\n\nimport \"example.com/lib\"\n\n// Double is twice n.\nfunc Double(n int) int { return lib.Twice(n) + 0 }\n")
	return dir
}

func TestGuardIgnoresAGoModThatBuildsNothing(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := guardRepoWithReplace(t, t.TempDir(), func(dir string) {
		writeGuardFile(t, dir, "calc/testdata/broken/go.mod", "this is not a go.mod\n")
		writeGuardFile(t, dir, "_old/go.mod", "module\n")
	})
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestGuardDoesNotEditAGoModThroughALink(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	root := t.TempDir()
	shared := "module example.com/tools\n\ngo 1.27\n\nreplace example.com/x => ../../../x\n"
	writeGuardFile(t, root, "shared/go.mod", shared)
	dir := guardRepoWithReplace(t, root, func(dir string) {
		if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "shared", "go.mod"), filepath.Join(dir, "tools", "go.mod")); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	})
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	got, err := os.ReadFile(filepath.Join(root, "shared", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != shared {
		t.Errorf("the go.mod a link names was changed:\n%s", got)
	}
}

// A type alias names the package of the type it stands for: a function that
// comes to use one depends on that package, though it names it nowhere.
func TestGuardCountsThePackageAnAliasStandsFor(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nimport \"time\"\n\ntype span = time.Duration\n\n// Double is twice n.\nfunc Double(n int) int {\n\tvar s span = span(n)\n\treturn int(s) * 2\n}\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 1 || !strings.Contains(out, `depends on the Go package "time" now`) {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// An alias of a type built from another package's, a slice of it here,
// names that package too.
func TestGuardCountsThePackageOfACompositeAlias(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := goGuardRepo(t)
	commitGo(t, dir, "package calc\n\nimport \"time\"\n\ntype spans = []time.Duration\n\n// Double is twice n.\nfunc Double(n int) int {\n\tvar s spans\n\treturn n*2 + len(s)\n}\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 1 || !strings.Contains(out, `depends on the Go package "time" now`) {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A program's module may be in a directory the go command's patterns skip,
// such as _app: a replace of its go.mod that leaves the repository is read
// from where it is all the same.
func TestGuardReadsAReplaceOfAModuleInAnUnderscoreDirectory(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	root := t.TempDir()
	writeGuardFile(t, root, "lib/go.mod", "module example.com/lib\n\ngo 1.27\n")
	writeGuardFile(t, root, "lib/lib.go", "package lib\n\n// Twice is twice n.\nfunc Twice(n int) int { return n * 2 }\n")
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	needGit(t)
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "config", "user.email", "guard@example.com")
	gitRun(t, repo, "config", "user.name", "guard")
	gitRun(t, repo, "config", "commit.gpgsign", "false")
	dir := filepath.Join(repo, "_app")
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/lib v0.0.0\n\nreplace example.com/lib => ../../lib\n")
	writeGuardFile(t, dir, "calc/calc.go", "package calc\n\nimport \"example.com/lib\"\n\n// Double is twice n.\nfunc Double(n int) int { return lib.Twice(n) }\n")
	writeGuardFile(t, dir, "main.wsk", "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n * 2\n{\n  calc.double(n)\n}\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "first")
	writeGuardFile(t, dir, "calc/calc.go", "package calc\n\nimport \"example.com/lib\"\n\n// Double is twice n.\nfunc Double(n int) int { return lib.Twice(n) + 0 }\n")
	gitRun(t, repo, "commit", "-q", "-am", "second")
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 0 || !strings.Contains(out, "No declarations loosened since HEAD~1") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// An error of the module that becomes the name of another error of the
// standard library is another error: a theorem that names it is reported.
func TestGuardReportsAnErrorThatNamesAnotherOne(t *testing.T) {
	// Not parallel: offlineGo sets the environment, which is the whole process's.
	offlineGo(t)
	lib := func(decl string) string {
		return "package calc\n\nimport (\n\t\"io\"\n\t\"path\"\n)\n\nvar (\n\t_ = io.EOF\n\t_ = path.ErrBadPattern\n)\n\n" + decl + "\n\n" +
			"// Check refuses a negative n.\nfunc Check(n int) (int, error) {\n\tif n < 0 {\n\t\treturn 0, ErrNegative\n\t}\n\treturn n, nil\n}\n"
	}
	dir := guardRepo(t, map[string]string{
		"go.mod":       "module example.com/app\n\ngo 1.27\n",
		"calc/calc.go": lib("var ErrNegative = path.ErrBadPattern"),
		"main.wsk": "import go \"example.com/app/calc\"\n\nfn check(n Int) Result[Int, error]\n  requires n < 0\n  ensures result == Err(calc.errNegative)\n" +
			"{\n  calc.check(n)\n}\n",
	})
	commitGo(t, dir, lib("var ErrNegative = io.EOF"))
	out, errs, code := guardIn(t, dir, "-since", "HEAD~1")
	if code != 1 || !strings.Contains(out, "calc.ErrNegative changed") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// A revision whose copy of a library had no go.mod is read as the module the
// go.mod written since names: check -since does not refuse the old side, and
// does not name the directory it reads it in.
func TestGuardReadsARevisionOfACopyThatHadNoGoMod(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		"dep.go":   "package dep\n\nfunc Scale(n int) int { return n * 2 }\n",
		"main.wsk": "import go \"example.com/dep\"\n\nfn scaled(n Int) Int\n  ensures result == dep.scale(n)\n{\n  dep.scale(n)\n}\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/dep\n\ngo 1.27\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD", filepath.Join(dir, "main.wsk"))
	if code != 0 || strings.Contains(errs, "whisker-guard-") || !strings.Contains(out, "No declarations loosened") {
		t.Errorf("code %d\n%s%s", code, out, errs)
	}
}

// A go.mod written since the revision says nothing of how the revision read a
// package of another module: it is read as it was, and a version that the new
// go.mod changes is reported.
func TestGuardSeesAVersionChangedByANewGoMod(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	needZ3(t)
	versioned := func(n string) map[string]string {
		return map[string]string{
			"go.mod": "module example.com/dep\n\ngo 1.21\n",
			"dep.go": "package dep\n\nfunc Scale(n int) int { return n * " + n + " }\n",
		}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/dep@v1.0.0": versioned("2"),
		"example.com/dep@v1.2.0": versioned("3"),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := guardRepo(t, map[string]string{
		"main.wsk": "import go \"example.com/dep\"\n\nfn scaled(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == dep.scale(n)\n{\n  dep.scale(n)\n}\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v1.0.0\n")
	out, errs, code := guardIn(t, dir, "-since", "HEAD", filepath.Join(dir, "main.wsk"))
	if code != 1 || !strings.Contains(out+errs, "Go dep.Scale changed since HEAD") {
		t.Errorf("code %d\n%s%s", code, out, errs)
	}
}

// What check says of the Lean proofs since a revision reads that revision as
// guard does: a copy that had no go.mod is the copy, so nothing has changed.
func TestCheckSinceReadsTheDefinitionsOfACopyThatHadNoGoMod(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := guardRepo(t, map[string]string{
		"dep.go":   "package dep\n\nfunc Scale(n int) int { return n * 2 }\n",
		"main.wsk": "import go \"example.com/dep\"\n\nfn scaled(n Int) Int\n  ensures result == dep.scale(n)\n{\n  dep.scale(n)\n}\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/dep\n\ngo 1.27\n")
	s := &leanSince{since: "HEAD", at: map[string]*goSince{}}
	defer s.release()
	var out, errs bytes.Buffer
	if !s.report(filepath.Join(dir, "main.wsk"), &out, &errs) || out.Len() > 0 {
		t.Errorf("%s%s", out.String(), errs.String())
	}
}

// copyRepo is a copy of the library example.com/dep that had no go.mod when it
// was committed, and has one since.
func copyRepo(t *testing.T) string {
	t.Helper()
	dir := guardRepo(t, map[string]string{
		"dep.go":   "package dep\n\nfunc Scale(n int) int { return n * 2 }\n",
		"main.wsk": "import go \"example.com/dep\"\n\nfn scaled(n Int) Int\n  ensures result == dep.scale(n)\n{\n  dep.scale(n)\n}\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/dep\n\ngo 1.27\n")
	return dir
}

// The packages of a copy read at a revision are read further by what checks
// against them, after they are answered.
func TestGuardKeepsTheLentGoModWhileThePackagesAreRead(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := copyRepo(t)
	g, err := newGoSince(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { g.release() }()
	defer g.letGo()
	path := filepath.Join(dir, "main.wsk")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prog, errs := whisker.Parse(string(src), "main.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	gp, err := g.goSides("main.wsk", path)(prog, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, terrs := checker.New(checker.WithGoPackages(gp), checker.WithGoMemberErrors()).Check(prog); len(terrs) > 0 {
		t.Errorf("errors %v", terrs)
	}
}

// What a revision holds as a symbolic link is not written through: it may lead
// out of the tree.
func TestGuardWritesNoGoModThroughALinkOfTheRevision(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	outside := filepath.Join(t.TempDir(), "written")
	dir := guardRepo(t, map[string]string{"dep.go": "package dep\n"})
	if err := os.Symlink(outside, filepath.Join(dir, "go.mod")); err != nil {
		t.Skip("no symbolic link: ", err)
	}
	gitRun(t, dir, "add", "go.mod")
	gitRun(t, dir, "commit", "-q", "-m", "a link")
	if err := os.Remove(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, dir, "go.mod", "module example.com/dep\n\ngo 1.27\n")
	g, err := newGoSince(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { g.release() }()
	_, err = g.lendGoMod("main.wsk", filepath.Join(dir, "main.wsk"), []string{"example.com/dep"})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("error %v", err)
	}
	if _, err := os.Lstat(outside); !os.IsNotExist(err) {
		t.Errorf("a file was written outside the tree: %v", err)
	}
}

// pinnedFrom is what reading the old side of a program that imports a pinned
// module says, where dir's revision had no go.mod and now has one with mod.
func pinnedFrom(t *testing.T, dir, mod string) error {
	t.Helper()
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{"example.com/app/sub@v1.0.0": {
		"go.mod": "module example.com/app/sub\n\ngo 1.21\n\nrequire example.com/out v1.0.0\n",
		"s.go":   "package sub\n\nimport \"example.com/out\"\n\nfunc One() int { return out.One() }\n",
	}, "example.com/out@v1.0.0": {
		"go.mod": "module example.com/out\n\ngo 1.21\n",
		"o.go":   "package out\n\nfunc One() int { return 1 }\n",
	}}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n"+mod)
	g, err := newGoSince(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { g.release() }()
	_, err = g.lendGoMod("main.wsk", filepath.Join(dir, "main.wsk"), []string{"example.com/app/calc", "example.com/app/sub@v1.0.0"})
	return err
}

// What is fetched for a go.mod lent is not written to a go.sum that the
// revision holds as a symbolic link: it may lead out of the tree.
func TestGuardWritesNoGoSumThroughALinkOfTheRevision(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	outside := t.TempDir()
	writeGuardFile(t, outside, "sums", "")
	dir := guardRepo(t, map[string]string{"calc/c.go": "package calc\n"})
	if err := os.Symlink(filepath.Join(outside, "sums"), filepath.Join(dir, "go.sum")); err != nil {
		t.Skip("no symbolic link: ", err)
	}
	gitRun(t, dir, "add", "go.sum")
	gitRun(t, dir, "commit", "-q", "-m", "a link")
	err := pinnedFrom(t, dir, "\nrequire example.com/app/sub v1.0.0\n")
	if err == nil || !strings.Contains(err.Error(), "go.sum is a symbolic link") {
		t.Errorf("error %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(outside, "sums")); err != nil || len(got) > 0 {
		t.Errorf("written outside the tree: %q, %v", got, err)
	}
}

// A replace by a directory outside the repository is found while the version of
// a pinned module is asked for, not only after.
func TestGuardFetchesAPinnedModuleBesideAReplaceOutside(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	dir := guardRepo(t, map[string]string{"calc/c.go": "package calc\n"})
	out := filepath.Join(filepath.Dir(dir), "out")
	writeGuardFile(t, out, "go.mod", "module example.com/out\n\ngo 1.21\n")
	writeGuardFile(t, out, "o.go", "package out\n\nfunc One() int { return 2 }\n")
	if err := pinnedFrom(t, dir, "\nrequire example.com/app/sub v1.0.0\n\nreplace example.com/out => ../out\n"); err != nil {
		t.Error(err)
	}
}

// A module below the go.mod's own, required by it, is not the copy: a revision
// that had no go.mod read its latest version, and still does, with a go.mod
// lent for the copy or without.
func TestGuardLendsNoModuleBelowTheOwnOne(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	sub := map[string]string{
		"go.mod": "module example.com/app/sub\n\ngo 1.21\n",
		"s.go":   "package sub\n\nfunc One() int { return 1 }\n",
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/app/sub@v1.0.0": sub,
		"example.com/app/sub@v1.2.0": sub,
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := guardRepo(t, map[string]string{
		"calc/c.go": "package calc\n\nfunc Two() int { return 2 }\n",
		"main.wsk":  "print(1)\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v1.0.0\n")
	for name, imports := range map[string]string{
		"alone":         "import go \"example.com/app/sub\"\n\nprint(sub.one())\n",
		"with the copy": "import go \"example.com/app/sub\"\nimport go \"example.com/app/calc\"\n\nprint(sub.one() + calc.two())\n",
	} {
		t.Run(name, func(t *testing.T) {
			g, err := newGoSince(dir, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { g.release() }()
			defer g.letGo()
			prog, errs := whisker.Parse(imports, "main.wsk")
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			gp, err := g.goSides("main.wsk", filepath.Join(dir, "main.wsk"))(prog, true)
			if err != nil {
				t.Fatal(err)
			}
			var said []string
			for _, m := range compiler.GoModulesRead(gp) {
				said = append(said, m.Path+" "+m.Version)
			}
			if want := "example.com/app/sub v1.2.0"; !slices.Contains(said, want) {
				t.Errorf("read %q, want %q", said, want)
			}
		})
	}
}

// A package that the revision has a copy of is read from the copy, though the
// go.mod there is now requires it as a module of its own.
func TestGuardReadsTheCopyOfAModuleBelowTheOwnOne(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/app/sub@v1.0.0": {
			"go.mod": "module example.com/app/sub\n\ngo 1.21\n",
			"s.go":   "package sub\n\nfunc One() int { return 1 }\n",
		},
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := guardRepo(t, map[string]string{
		"calc/c.go": "package calc\n\nfunc Two() int { return 2 }\n",
		"sub/s.go":  "package sub\n\nfunc One() int { return 11 }\n",
		"main.wsk":  "print(1)\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v1.0.0\n")
	for name, imports := range map[string]string{
		"alone":        "import go \"example.com/app/sub\"\n\nprint(sub.one())\n",
		"with another": "import go \"example.com/app/sub\"\nimport go \"example.com/app/calc\"\n\nprint(sub.one() + calc.two())\n",
	} {
		t.Run(name, func(t *testing.T) {
			g, err := newGoSince(dir, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { g.release() }()
			defer g.letGo()
			prog, errs := whisker.Parse(imports, "main.wsk")
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			gp, err := g.goSides("main.wsk", filepath.Join(dir, "main.wsk"))(prog, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range compiler.GoModulesRead(gp) {
				if m.Path == "example.com/app/sub" {
					t.Errorf("read the published %s %s, not the copy", m.Path, m.Version)
				}
			}
		})
	}
}

// The module of a package is the longest that matches, so one with a directory is
// lent with it, though the module around it is published.
func TestGuardLendsTheDirectoryOfTheLongestModule(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/app/sub@v1.0.0": {
			"go.mod": "module example.com/app/sub\n\ngo 1.21\n",
			"s.go":   "package sub\n\nfunc One() int { return 1 }\n",
		},
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := guardRepo(t, map[string]string{
		"private/go.mod": "module example.com/app/sub/lib\n\ngo 1.21\n",
		"private/l.go":   "package lib\n\nfunc Two() int { return 2 }\n",
		"main.wsk":       "print(1)\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire (\n\texample.com/app/sub v1.0.0\n\texample.com/app/sub/lib v0.0.0\n)\n\nreplace example.com/app/sub/lib => ./private\n")
	g, err := newGoSince(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { g.release() }()
	defer g.letGo()
	prog, errs := whisker.Parse("import go \"example.com/app/sub/lib\"\n\nprint(lib.two())\n", "main.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, err := g.goSides("main.wsk", filepath.Join(dir, "main.wsk"))(prog, true); err != nil {
		t.Errorf("the revision was not read with the directory: %v", err)
	}
}

// Packages of one module below the go.mod's own, one of which names a version
// with an @, are read at that version from a revision that had no go.mod: the
// latest is not required beside it.
func TestGuardRequiresOneVersionOfAModuleBelowTheOwnOne(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	sub := map[string]string{
		"go.mod":     "module example.com/app/sub\n\ngo 1.21\n",
		"alpha/a.go": "package alpha\n\nfunc One() int { return 1 }\n",
		"beta/b.go":  "package beta\n\nfunc Two() int { return 2 }\n",
	}
	readAt(t, map[string]map[string]string{
		"example.com/app/sub@v1.0.0": sub,
		"example.com/app/sub@v1.2.0": sub,
	}, "example.com/app/sub v1.0.0",
		"import go \"example.com/app/sub/alpha@<v1.2.0\"\nimport go \"example.com/app/sub/beta\"\nimport go \"example.com/app/calc\"\n\nprint(alpha.one() + beta.two() + calc.two())\n",
		"example.com/app/sub v1.0.0")
}

// A package that names a version is found in the module that has it, which may
// be a longer one than the go.mod there is now requires.
func TestGuardFindsThePinnedPackageInItsOwnModule(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	readAt(t, map[string]map[string]string{
		"example.com/app/sub@v1.0.0": {
			"go.mod": "module example.com/app/sub\n\ngo 1.21\n",
			"s.go":   "package sub\n\nfunc One() int { return 1 }\n",
		},
		"example.com/app/sub/lib@v1.2.0": {
			"go.mod": "module example.com/app/sub/lib\n\ngo 1.21\n",
			"l.go":   "package lib\n\nfunc Two() int { return 2 }\n",
		},
	}, "example.com/app/sub v1.0.0",
		"import go \"example.com/app/sub/lib@v1.2.0\"\nimport go \"example.com/app/calc\"\n\nprint(lib.two() + calc.two())\n",
		"example.com/app/sub/lib v1.2.0")
}

// A package that names a version is read at it, though it is of a module below
// the go.mod's own.
func TestGuardReadsAPinnedModuleBelowTheOwnOne(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	sub := map[string]string{
		"go.mod": "module example.com/app/sub\n\ngo 1.21\n",
		"s.go":   "package sub\n\nfunc One() int { return 1 }\n",
	}
	readAt(t, map[string]map[string]string{
		"example.com/app/sub@v1.0.0": sub,
		"example.com/app/sub@v1.2.0": sub,
	}, "example.com/app/sub v1.2.0",
		"import go \"example.com/app/sub@v1.0.0\"\nimport go \"example.com/app/calc\"\n\nprint(sub.one() + calc.two())\n",
		"example.com/app/sub v1.0.0")
}

// readAt reads the old side of a program of imports from a revision that had no
// go.mod, where the one there is now requires required, and looks for want
// among the modules read.
func readAt(t *testing.T, modules map[string]map[string]string, required, imports, want string) {
	t.Helper()
	t.Setenv("GOPROXY", goproxytest.Serve(t, modules))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	dir := guardRepo(t, map[string]string{
		"calc/c.go": "package calc\n\nfunc Two() int { return 2 }\n",
		"main.wsk":  "print(1)\n",
	})
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n\nrequire "+required+"\n")
	g, err := newGoSince(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { g.release() }()
	defer g.letGo()
	prog, errs := whisker.Parse(imports, "main.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	gp, err := g.goSides("main.wsk", filepath.Join(dir, "main.wsk"))(prog, true)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, m := range compiler.GoModulesRead(gp) {
		said = append(said, m.Path+" "+m.Version)
	}
	if !slices.Contains(said, want) {
		t.Errorf("read %q, want %q", said, want)
	}
}

// A function that is run may do another thing though its own source is as it
// was: a type it makes a value of gains a method, or its file names another
// version of Go. guard reports each.
func TestGuardReportsAGoFunctionWhoseMethodSetOrGoVersionChanged(t *testing.T) {
	needZ3(t)
	const assertM = "package lib\n\ntype T struct{ N int }\n\nfunc AssertM(n int) bool { var v any = T{n}; _, ok := v.(interface{ Foo() }); return ok }\n"
	const loopVar = "package lib\n\nfunc LoopVar(n int) int {\n\tvar fs []func() int\n\tfor i := 0; i < 3; i++ {\n\t\tfs = append(fs, func() int { return i })\n\t}\n\ts := n\n\tfor _, f := range fs {\n\t\ts += f()\n\t}\n\treturn s\n}\n"
	for name, c := range map[string]struct{ was, now, contract, want string }{
		"a method added": {
			assertM, assertM + "\nfunc (T) Foo() {}\n",
			"fn found(n Int) Bool\n  ensures result == lib.assertM(n)\n{\n  lib.assertM(n)\n}\n", "Go lib.AssertM changed since HEAD",
		},
		"a file's Go version": {
			loopVar, "//go:build go1.22\n\n" + loopVar,
			"fn sum(n Int) Int\n  ensures result == lib.loopVar(n)\n{\n  lib.loopVar(n)\n}\n", "Go lib.LoopVar changed since HEAD",
		},
	} {
		t.Run(name, func(t *testing.T) {
			offlineGo(t)
			dir := guardRepo(t, map[string]string{
				"go.mod":     "module example.com/app\n\ngo 1.21\n",
				"lib/lib.go": c.was,
				"main.wsk":   "import go \"example.com/app/lib\"\n\n" + c.contract,
			})
			writeGuardFile(t, dir, "lib/lib.go", c.now)
			out, errs, code := guardIn(t, dir, "-since", "HEAD", filepath.Join(dir, "main.wsk"))
			if code != 1 || !strings.Contains(out+errs, c.want) {
				t.Errorf("code %d\n%s%s", code, out, errs)
			}
		})
	}
}

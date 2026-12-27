package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// offlineGo skips a test that runs Go commands when go is not installed. Its
// Go commands are off the network: TestMain sets GOPROXY=off for every test,
// and not each test for itself, which a parallel test cannot.
func offlineGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	if p := os.Getenv("GOPROXY"); p != "off" {
		t.Fatalf("GOPROXY is %q: TestMain keeps the Go commands of the tests off the network", p)
	}
}

// goApp is a module example.com/app with one package and the given main.wsk.
func goApp(t *testing.T, mainWsk string) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "password/password.go", "package password\n\nfunc Double(n int) int { return n * 2 }\n")
	writeGuardFile(t, dir, "main.wsk", mainWsk)
	return filepath.Join(dir, "main.wsk")
}

const (
	goAppOK       = "import go \"example.com/app/password\"\n\nprint(password.double(21))\n"
	goAppNoMember = "import go \"example.com/app/password\"\n\nprint(password.nosuch(21))\n"
	goAppBadArg   = "import go \"example.com/app/password\"\n\nprint(password.double(\"x\"))\n"
	stdNoMember   = "import go \"strings\"\n\nprint(strings.nosuch(\"a\"))\n"
)

func TestCheckReadsTheUsersOwnModule(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, goAppOK)
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

func TestCheckRefusesWhatTheGoPackageLacks(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for name, src := range map[string]string{
		"missing member of the user's package":   goAppNoMember,
		"wrong argument type":                    goAppBadArg,
		"missing member of the standard library": stdNoMember,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := goApp(t, src)
			out, errs, code := checkIn(t, path)
			if code != 1 || !strings.Contains(errs, "check refused") {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
			if strings.Contains(out, "All checks passed") {
				t.Errorf("must not pass:\n%s", out)
			}
		})
	}
}

func TestVerifyRefusesWhatTheGoPackageLacks(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, goAppNoMember)
	var out, errs strings.Builder
	if code := runVerify(envOf(t), []string{path}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "nosuch") {
		t.Errorf("code %d\nstderr:\n%s", code, errs.String())
	}
}

// [決定] When the Go packages cannot be read, check does not go on without
// them: it fails and says why.
func TestCheckFailsAndSaysWhyWhenGoPackagesCannotBeRead(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/nowhere/pkg\"\n\nprint(1)\n")
	out, errs, code := checkIn(t, path)
	if code != 1 {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	if !strings.Contains(errs, "example.com/nowhere/pkg") {
		t.Errorf("stderr should say which package could not be read:\n%s", errs)
	}
}

// A program with no `import go` does not start the Go toolchain: a go that
// leaves a mark when it is run is never run.
func TestCheckWithoutGoImportsRunsNoGoCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the go that stands in is a shell script")
	}
	// Not parallel: puts a go of its own first on PATH, which the Go commands of every test read.
	needZ3(t)
	bin := t.TempDir()
	mark := filepath.Join(bin, "go-was-run")
	writeGuardFile(t, bin, "go", "#!/bin/sh\ntouch "+mark+"\nexit 1\n")
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	path := filepath.Join(t.TempDir(), "f.wsk")
	writeGuardFile(t, filepath.Dir(path), "f.wsk", absWhisker)
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the go command was run")
	}
}

// [C] A package that does not compile cannot be read, and check does not pass
// what it could not look at.
func TestCheckFailsWhenTheUsersPackageDoesNotCompile(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, goAppOK)
	writeGuardFile(t, filepath.Dir(path), "password/password.go", "package password\n\nfunc Double(n int) int { return \"x\" }\n")
	out, errs, code := checkIn(t, path)
	if code != 1 || strings.Contains(out, "All checks passed") || strings.Count(errs, "could not be read") != 1 {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// [A] A stdlib-only program under a go.mod that is not its own, with a go line
// from the future, is checked as it is anywhere else.
func TestCheckStdlibProgramUnderAnUnrelatedGoMod(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for name, gomod := range map[string]string{
		"newer go":          "module example.com/other\n\ngo 1.99\n",
		"unknown directive": "module example.com/other\n\ngarbage\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := goApp(t, "import go \"strings\"\n\nprint(strings.toUpper(\"a\"))\n")
			writeGuardFile(t, filepath.Dir(path), "go.mod", gomod)
			out, errs, code := checkIn(t, path)
			if code != 0 || !strings.Contains(out, "All checks passed") {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// [D] An import path that is a flag is refused before any go command runs.
func TestCheckRefusesAnImportPathThatIsAFlag(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go m \"-modfile=/abs/y@z.mod\"\n\nprint(m.x)\n")
	out, errs, code := checkIn(t, path)
	if code != 1 || !strings.Contains(errs, "-modfile=/abs/y") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// [F7] check reads an internal package of the user's module, as a build does.
func TestCheckReadsAnInternalPackageOfTheUsersModule(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/internal/calc\"\n\nprint(calc.double(21))\n")
	writeGuardFile(t, filepath.Dir(path), "internal/calc/calc.go", "package calc\n\nfunc Double(n int) int { return n * 2 }\n")
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// brokenGoApp is goApp with a package broken that does not compile.
func brokenGoApp(t *testing.T, mainWsk string) string {
	t.Helper()
	path := goApp(t, mainWsk)
	writeGuardFile(t, filepath.Dir(path), "broken/broken.go", "package broken\n\nvar X int = \"bad\"\n\ntype T struct{ N int }\n")
	return path
}

// [F6] An imported package that does not compile fails check, even when the
// program uses none of its members or only names one of its types.
func TestCheckFailsWhenAnImportedPackageDoesNotCompile(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for name, src := range map[string]string{
		"no member used":  "import go \"example.com/app/broken\"\n\nprint(1)\n",
		"only a type":     "import go \"example.com/app/broken\"\n\nfn f(t broken.T) Int {\n  1\n}\n\nprint(2)\n",
		"stdlib and user": "import go \"strings\"\nimport go \"example.com/app/broken\"\n\nprint(strings.toUpper(\"a\"))\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := brokenGoApp(t, src)
			out, errs, code := checkIn(t, path)
			if code != 1 || strings.Contains(out, "All checks passed") || !strings.Contains(errs, "example.com/app/broken") {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
			// [R4] The package is named once, and the reason follows.
			if !strings.Contains(errs, "error: Go package \"example.com/app/broken\" could not be read: # example.com/app/broken\n") ||
				strings.Contains(errs, "cannot read the types of") {
				t.Errorf("wording:\n%s", errs)
			}
		})
	}
}

func TestVerifyFailsWhenAnImportedPackageDoesNotCompile(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := brokenGoApp(t, "import go \"example.com/app/broken\"\n\nprint(1)\n")
	var out, errs strings.Builder
	if code := runVerify(envOf(t), []string{path}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "example.com/app/broken") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out.String(), errs.String())
	}
}

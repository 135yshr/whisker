package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// verify and check say which modules they read the Go from, once each, on the
// error stream: the module of the program and one replaced by a directory.
func TestVerifySaysTheGoModulesItReads(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	dir := writeTree(t, map[string]string{
		"app/go.mod":       "module example.com/app\n\ngo 1.27\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"app/calc/calc.go": "package calc\n\nfunc Abs(n int) int {\n\tif n < 0 {\n\t\treturn -n\n\t}\n\treturn n\n}\n",
		"dep/go.mod":       "module example.com/dep\n\ngo 1.27\n",
		"dep/dep.go":       "package dep\n\nfunc One() int { return 1 }\n",
		"app/main.wsk":     "import go \"example.com/app/calc\"\nimport go \"example.com/dep\"\n\nfn keep(n Int) Int\n  ensures result == n\n{\n  n\n}\n\neffect fn main() {\n  print(calc.abs(dep.one()))\n}\n",
		"app/other.wsk":    "import go \"example.com/app/calc\"\n\nfn same(n Int) Int\n  ensures result == n\n{\n  n\n}\n\neffect fn main() {\n  print(calc.abs(1))\n}\n",
	})
	out, errs, code := verifyIn(t, filepath.Join(dir, "app", "main.wsk"), filepath.Join(dir, "app", "other.wsk"))
	if code != 0 {
		t.Fatalf("code %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{
		"Go module example.com/app: this program's own module, read from ",
		"Go module example.com/dep: replaced by ",
	} {
		if strings.Count(errs, want) != 1 {
			t.Errorf("want %q once on the error stream:\n%s", want, errs)
		}
	}
	if strings.Contains(out, "Go module") {
		t.Errorf("the report names a module:\n%s", out)
	}
}

// writeTree writes files, named with slashes, under a directory it answers.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// What is proved is what is built. A file another imports is verified with the
// Go its own imports give, so one whose program reads another version of a
// package, by an @ or by a dependency of another import, is refused.
func TestAFileProvedWithOtherGoThanItsProgramIsRefused(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	needZ3(t)
	mod := func(path, rest string) string { return "module " + path + "\n\ngo 1.21\n" + rest }
	lim := func(n string) map[string]string {
		return map[string]string{
			"go.mod": mod("example.com/lim", ""),
			"lim.go": "package lim\n\nconst Max = " + n + "\n\nfunc Clamp(n int) int {\n\tif n > Max {\n\t\treturn Max\n\t}\n\treturn n\n}\n",
		}
	}
	proxy := goproxytest.Serve(t, map[string]map[string]string{
		"example.com/lim@v1.0.0": lim("10"),
		"example.com/lim@v1.2.0": lim("30"),
		"example.com/ulim@v1.0.0": {
			"go.mod": mod("example.com/ulim", "\nrequire example.com/lim v1.2.0\n"),
			"u.go":   "package ulim\n\nimport \"example.com/lim\"\n\nfunc Top() int { return lim.Max }\n",
		},
	})
	t.Setenv("GOPROXY", proxy)
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	const lib = "import go \"example.com/lim\"\n\nfn clamp(n Int) Int\n  ensures result <= 10\n{\n  lim.clamp(n)\n}\n"
	for name, main := range map[string]string{
		"an @":         "import \"lib\"\nimport go \"example.com/lim@v1.2.0\"\n\nprint(lib.clamp(500))\nprint(lim.max)\n",
		"a dependency": "import \"lib\"\nimport go \"example.com/ulim\"\n\nprint(lib.clamp(500))\nprint(ulim.top())\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, map[string]string{
				"go.mod":   "module example.com/app\n\ngo 1.27\n\nrequire example.com/lim v1.0.0\n",
				"lib.wsk":  lib,
				"main.wsk": main,
			})
			file := filepath.Join(dir, "main.wsk")
			const want = "the package example.com/lim is from example.com/lim v1.0.0 for "
			for command, run := range map[string]func() (string, string, int){
				"check":  func() (string, string, int) { return checkIn(t, file) },
				"verify": func() (string, string, int) { return verifyIn(t, file) },
				"export": func() (string, string, int) {
					var o, e strings.Builder
					code := runExport([]string{"lean", file}, &o, &e)
					return o.String(), e.String(), code
				},
			} {
				out, errs, code := run()
				if code == 0 || !strings.Contains(errs, want) {
					t.Errorf("%s: code %d, want a refusal saying %q\n%s%s", command, code, want, out, errs)
				}
			}
			if name == "a dependency" {
				_, errs, _ := checkIn(t, file)
				if want := "Go module example.com/lim v1.2.0: "; !strings.Contains(errs, want) {
					t.Errorf("want %q, a dependency read at another version than go.mod requires:\n%s", want, errs)
				}
			}
		})
	}
}

// A file of which nothing is proved, tried or named says nothing that another
// build could make false, so the Go it has alone does not refuse the program
// that imports it. A file with only a requires does say something.
func TestOnlyAFileThatPromisesIsHeldToTheProgramsGo(t *testing.T) {
	// Not parallel: it sets the environment the Go commands run with.
	needZ3(t)
	mod := func(path, rest string) string { return "module " + path + "\n\ngo 1.21\n" + rest }
	lim := func(n string) map[string]string {
		return map[string]string{
			"go.mod": mod("example.com/lim", ""),
			"lim.go": "package lim\n\nfunc Max() int { return " + n + " }\n",
		}
	}
	user := func(name, requires string) map[string]string {
		return map[string]string{
			"go.mod": mod("example.com/"+name, "\nrequire example.com/lim "+requires+"\n"),
			"u.go":   "package " + name + "\n\nimport \"example.com/lim\"\n\nfunc Top() int { return lim.Max() }\n",
		}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/lim@v1.0.0":   lim("10"),
		"example.com/lim@v1.2.0":   lim("30"),
		"example.com/up@v1.0.0":    user("up", "v1.0.0"),
		"example.com/newer@v1.0.0": user("newer", "v1.2.0"),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	const main = "import \"lib\"\nimport go \"example.com/newer\"\n\nfn one() Int\n  ensures result == 1\n{\n  1\n}\n\nprint(newer.top())\nlib.say()\n"
	for name, tc := range map[string]struct {
		lib     string
		refused bool
		// strict is that check refuses all the same: it proves every
		// pure function, so one with no contract is reported.
		strict bool
	}{
		"nothing promised": {"import go \"example.com/up\"\n\neffect fn say() {\n  print(up.top())\n}\n", false, false},
		// shape.wsk declares a type with requires, which only the second makes.
		"a type unused": {"import \"shape\"\nimport go \"example.com/up\"\n\nfn same(n Int) Int {\n  n\n}\n\neffect fn say() {\n  print(up.top() + same(1))\n}\n", false, true},
		"a type made":   {"import \"shape\"\nimport go \"example.com/up\"\n\nfn size(n Int) Int {\n  shape.Positive(n * n + 1).n\n}\n\neffect fn say() {\n  print(up.top() + size(1))\n}\n", true, false},
		"a requires":    {"import go \"example.com/up\"\n\nfn pos(n Int) Int\n  requires n > 0\n{\n  n\n}\n\neffect fn say() {\n  print(up.top() + pos(1))\n}\n", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, map[string]string{"lib.wsk": tc.lib, "main.wsk": main, "shape.wsk": "type Positive struct {\n  n Int\n} requires n > 0\n"})
			file := filepath.Join(dir, "main.wsk")
			for command, run := range map[string]func() (string, string, int){
				"check":  func() (string, string, int) { return checkIn(t, file) },
				"verify": func() (string, string, int) { return verifyIn(t, file) },
				"export": func() (string, string, int) {
					var o, e strings.Builder
					code := runExport([]string{"lean", file}, &o, &e)
					return o.String(), e.String(), code
				},
			} {
				out, errs, code := run()
				refuse := tc.refused || tc.strict && command == "check"
				if refused := strings.Contains(errs, "proved with other Go"); refused != refuse || (code != 0) != refuse {
					t.Errorf("%s: code %d, want refused %v\n%s%s", command, code, refuse, out, errs)
				}
				if said := "not proved for " + file + ": " + filepath.ToSlash(filepath.Join(dir, "lib.wsk")) + " (other Go)"; command != "export" && strings.Contains(out, said) != refuse {
					t.Errorf("%s: want %v of %q on stdout:\n%s", command, refuse, said, out)
				}
			}
		})
	}
}

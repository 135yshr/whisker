package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// [R1] check reads a nested module the user's go.mod requires and replaces,
// inside the module's directory or beside it, as a build does.
func TestCheckReadsANestedModuleTheUsersGoModProvides(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for name, files := range map[string]map[string]string{
		"inside": {
			"app/go.mod":       "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ./sub\n",
			"app/sub/go.mod":   "module example.com/app/sub\n\ngo 1.27\n",
			"app/sub/pkg/p.go": "package pkg\n\nfunc One() int { return 1 }\n",
		},
		"outside": {
			"app/go.mod":     "module example.com/app\n\ngo 1.27\n\nrequire example.com/app/sub v0.0.0\n\nreplace example.com/app/sub => ../n2sub\n",
			"n2sub/go.mod":   "module example.com/app/sub\n\ngo 1.27\n",
			"n2sub/pkg/p.go": "package pkg\n\nfunc One() int { return 1 }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for file, text := range files {
				writeGuardFile(t, root, file, text)
			}
			writeGuardFile(t, root, "app/main.wsk", "import go \"example.com/app/sub/pkg\"\n\nprint(pkg.one())\n")
			out, errs, code := checkIn(t, filepath.Join(root, "app", "main.wsk"))
			if code != 0 || !strings.Contains(out, "All checks passed") {
				t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// [C1] check refuses an import Go would refuse to build, an internal package
// outside the tree the .wsk is in, as the build does; the same import from
// inside that tree passes.
func TestCheckRefusesAnInternalImportTheBuildRefuses(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	root := t.TempDir()
	writeGuardFile(t, root, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, root, "private/internal/calc/calc.go", "package calc\n\nfunc One() int { return 1 }\n")
	src := "import go \"example.com/app/private/internal/calc\"\n\nprint(calc.one())\n"
	writeGuardFile(t, root, "main.wsk", src)
	writeGuardFile(t, root, "private/main.wsk", src)
	out, errs, code := checkIn(t, filepath.Join(root, "main.wsk"))
	if code == 0 || !strings.Contains(out+errs, "use of internal package example.com/app/private/internal/calc not allowed") {
		t.Errorf("from the module's root: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	out, errs, code = checkIn(t, filepath.Join(root, "private", "main.wsk"))
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Errorf("from private: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

package goreader_test

import (
	"strings"
	"testing"
)

// A package variable that is another name of an error of the standard library
// is that error.
func TestAnotherNameOfAStandardErrorIsThatError(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"e/e.go": "package e\n\nimport (\n\t\"io\"\n\t\"io/fs\"\n\t\"os\"\n\t\"path\"\n\t\"path/filepath\"\n)\n\n" +
			"var ErrA = path.ErrBadPattern\nvar ErrB error = path.ErrBadPattern\nvar ErrF = filepath.ErrBadPattern\n" +
			"var ErrNot = os.ErrNotExist\nvar ErrIO = io.EOF\nvar ErrSkip = fs.SkipDir\n",
		"lib/lib.go": "package lib\n\nimport (\n\t\"path\"\n\n\t\"example.com/m/e\"\n)\n\n" +
			"func F(n int) error {\n\tif n > 0 {\n\t\treturn e.ErrA\n\t}\n\treturn path.ErrBadPattern\n}\n",
	})
	get := func(name string) int {
		t.Helper()
		s, rej := r.Sentinel(module+"/e", name)
		if rej != nil {
			t.Fatal(rej)
		}
		return s.ID
	}
	a, b, f, io, skip := get("ErrA"), get("ErrB"), get("ErrF"), get("ErrIO"), get("ErrSkip")
	if a != b || a == f || a == io || io == skip {
		t.Errorf("IDs %d %d %d %d %d", a, b, f, io, skip)
	}
	fn := mustRead(t, r, "F")
	if len(fn.Sentinels) != 1 || fn.Sentinels[0].ID != a || fn.Sentinels[0].Message != "syntax error in pattern" || !fn.HardToProve() {
		t.Errorf("%+v", fn.Sentinels)
	}
	if _, rej := r.Sentinel(module+"/e", "ErrNot"); rej == nil || !strings.Contains(rej.Error(), "os.ErrNotExist is not declared as errors.New") {
		t.Errorf("ErrNot: %v", rej)
	}
}

// A write to the standard library's variable, anywhere in the module, or its
// address taken, or a write to the module's other name of it, refuses it.
func TestAStandardErrorThatIsAssignedIsNotRead(t *testing.T) {
	t.Parallel()
	const e = "package e\n\nimport \"path\"\n\nvar ErrX = path.ErrBadPattern\n"
	const uses = "package lib\n\nimport (\n\t\"path\"\n\n\t\"example.com/m/e\"\n)\n\n" +
		"func F() error { return e.ErrX }\n\nfunc G() error { return path.ErrBadPattern }\n"
	for name, c := range map[string]struct{ other, f, g string }{
		"assigned":        {"package other\n\nimport \"path\"\n\nfunc Set() { path.ErrBadPattern = nil }\n", "path.ErrBadPattern is assigned at other/other.go:5", "path.ErrBadPattern is assigned at other/other.go:5"},
		"in an init":      {"package other\n\nimport p \"path\"\n\nfunc init() { p.ErrBadPattern = nil }\n", "is assigned at other/other.go:5", "is assigned at other/other.go:5"},
		"dot imported":    {"package other\n\nimport . \"path\"\n\nfunc init() { ErrBadPattern = nil }\n", "is assigned at other/other.go:5", "is assigned at other/other.go:5"},
		"address taken":   {"package other\n\nimport \"path\"\n\nfunc P() *error { return &path.ErrBadPattern }\n", "is assigned at other/other.go:5", "is assigned at other/other.go:5"},
		"the other name":  {"package other\n\nimport \"example.com/m/e\"\n\nfunc Set() { e.ErrX = nil }\n", "ErrX is assigned at other/other.go:5", ""},
		"another's write": {"package other\n\nimport \"path/filepath\"\n\nfunc Set() { filepath.ErrBadPattern = nil }\n", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReader(t, map[string]string{"e/e.go": e, "lib/lib.go": uses, "other/other.go": c.other})
			for fn, want := range map[string]string{"F": c.f, "G": c.g} {
				_, rej := r.Read(libPath, fn)
				if want == "" && rej != nil || want != "" && (rej == nil || !strings.Contains(rej.Error(), want)) {
					t.Errorf("%s: got %v, want %q", fn, rej, want)
				}
			}
		})
	}
}

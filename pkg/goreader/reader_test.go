package goreader_test

import (
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

const module = "example.com/m"

// newReader makes a Reader over a module written into a temporary directory.
// files are named from the module's root; go.mod is added.
func newReader(t *testing.T, files map[string]string) *goreader.Reader {
	t.Helper()
	return newReaderArch(t, files, "amd64")
}

// newReaderArch is newReader for a target architecture.
func newReaderArch(t *testing.T, files map[string]string, arch string) *goreader.Reader {
	t.Helper()
	return newReaderAt(t, files, arch, runtime.Version())
}

// newReaderAt is newReader for a target architecture and a Go version.
func newReaderAt(t *testing.T, files map[string]string, arch, version string) *goreader.Reader {
	t.Helper()
	return newReaderEnv(t, files, arch, version, "")
}

// newReaderEnv is newReaderAt for a build with the GOEXPERIMENT experiment.
func newReaderEnv(t *testing.T, files map[string]string, arch, version, experiment string) *goreader.Reader {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module " + module + "\n\ngo 1.27\n"
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	std := importer.ForCompiler(token.NewFileSet(), "source", nil)
	return goreader.New(goreader.Config{
		Module:       module,
		GOARCH:       arch,
		GoVersion:    version,
		GOEXPERIMENT: experiment,
		Locate: func(importPath string) (goreader.Files, error) {
			rel := strings.TrimPrefix(strings.TrimPrefix(importPath, module), "/")
			dir := filepath.Join(root, filepath.FromSlash(rel))
			entries, err := os.ReadDir(dir)
			if err != nil {
				return goreader.Files{}, err
			}
			var names []string
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
					names = append(names, e.Name())
				}
			}
			sort.Strings(names)
			return goreader.Files{Dir: dir, Names: names}, nil
		},
		Import: func(p string) (*types.Package, error) { return std.Import(p) },
		Packages: func() ([]string, error) {
			var paths []string
			err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
					return err
				}
				rel, _ := filepath.Rel(root, filepath.Dir(p))
				path := module
				if rel != "." {
					path += "/" + filepath.ToSlash(rel)
				}
				if len(paths) == 0 || paths[len(paths)-1] != path {
					paths = append(paths, path)
				}
				return nil
			})
			return paths, err
		},
	})
}

// lib is one package, lib/lib.go, at the module's path plus /lib.
func lib(t *testing.T, src string) *goreader.Reader {
	t.Helper()
	return newReader(t, map[string]string{"lib/lib.go": "package lib\n\n" + src})
}

const libPath = module + "/lib"

func mustRead(t *testing.T, r *goreader.Reader, name string) *goreader.Func {
	t.Helper()
	f, rej := r.Read(libPath, name)
	if rej != nil {
		t.Fatalf("%s should be read, but: %v", name, rej)
	}
	return f
}

// Each accepted construct, in one small function.
func TestAcceptedConstructsAreRead(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"integer widths":        "func F(a int8, b int16, c int32, d int64, e uint8, f uint16, g uint32) int { return int(a) }",
		"unsigned":              "func F(a uint, b uint64) uint64 { return uint64(a) + b }",
		"bool":                  "func F(a bool) bool { return !a }",
		"maps":                  "type M map[string]int\n\nfunc F(m map[string]int, k string) (int, bool) {\n\tn := make(map[string]int)\n\tn[k] = len(m)\n\tn[k] += 2\n\tn[\"x\"]++\n\tdelete(n, \"y\")\n\tif m == nil || n != nil {\n\t\tn = map[string]int{\"a\": 1, k: 2}\n\t}\n\tvar o M\n\tv, ok := m[k]\n\treturn v + n[k] + len(o), ok\n}",
		"named type":            "type Level int\n\nfunc F(l Level) Level { return l + 1 }",
		"several results":       "func F(a int) (int, bool) { return a, a > 0 }",
		"named results":         "func F(a int) (q, r int) { q = a / 2; r = a % 2; return }",
		"if else":               "func F(a int) int { if a > 0 { return 1 } else if a < 0 { return -1 } else { return 0 } }",
		"if with init":          "func F(a int) int { if b := a * 2; b > 3 { return b }; return 0 }",
		"value switch":          "func F(a int) int { switch a { case 1, 2: return 10; case 3: return 30; default: return 0 } }",
		"switch with init":      "func F(a int) int { switch b := a + 1; b { case 2: return 1 }; return 0 }",
		"tagless switch":        "func F(a int) int { switch { case a < 0: return -1; case a > 0: return 1 }; return 0 }",
		"short declaration":     "func F(a int) int { b := a + 1; c, d := b, b * 2; return c + d }",
		"var declaration":       "func F(a int) int { var b int; var c, d = 1, 2; var e int64 = 5; b = a; return b + c + d + int(e) }",
		"compound assignment":   "func F(a int) int { a += 1; a -= 2; a *= 3; a /= 1; a %= 100; a &= 255; a |= 1; a ^= 2; a <<= 1; a >>= 1; a &^= 4; return a }",
		"increment":             "func F(a int) int { a++; a--; return a }",
		"block":                 "func F(a int) int { { b := a; a = b + 1 }; return a }",
		"shadowing":             "func F(a int) int { if a > 0 { a := a + 1; _ = a }; return a }",
		"const and iota":        "const (\n\tA = iota\n\tB\n\tC\n)\n\nfunc F(a int) int { const k = C * 10; return a + k + B }",
		"untyped constant":      "const Big = 1 << 40\n\nfunc F(a int64) int64 { return a + Big }",
		"operators":             "func F(a, b int) int { return a + b - a*b/2%3&b | a ^ b &^ 1 << 2 >> 1 }",
		"unary":                 "func F(a int) int { return -a + ^a }",
		"comparisons":           "func F(a, b int) bool { return a == b || a != b && a < b || a <= b || a > b || a >= b }",
		"conversion":            "func F(a int) uint8 { return uint8(a) }",
		"shift by unsigned":     "func F(a int, n uint) int { return a << n }",
		"panic with a constant": "func F(a int) int { if a < 0 { panic(\"negative\") }; return a }",
		"blank assignment":      "func F(a int) int { _ = a; return a }",
		"search loop":           "func F(a int) int {\n\tfor i := 0; i < a; i++ {\n\t\tif i*i > a {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}",
		"range over an integer": "func F(a int) int {\n\tfor i := range a {\n\t\tif i == 3 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn 0\n}",
		"slice":                 "func F(p []int) int { if len(p) > 0 { return p[0] }; return 0 }",
		"struct with a slice":   "type S struct{ X []int }\n\nfunc F(s S) int { return len(s.X) }",
		"slice written out":     "type S struct{ X int }\n\nfunc F(a int) int { p := []S{{X: a}, {X: 1}}; var q []int; return p[0].X + len(q) }",
		"range over a slice":    "func F(p []int, want int) int {\n\tfor i, x := range p {\n\t\tif x == want {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}",
		"range for the index":   "func F(p []int) int {\n\tfor i := range p {\n\t\tif p[i] == 0 {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}",
		"loop that sums":        "func F(a int) int {\n\ttotal := 0\n\tfor i := 0; i < a; i++ {\n\t\ttotal += i\n\t}\n\treturn total\n}",
		"range that sums":       "func F(p []int) int {\n\ttotal, n := 0, 0\n\tfor _, x := range p {\n\t\tif x > 0 {\n\t\t\ttotal += x\n\t\t\tn++\n\t\t}\n\t}\n\treturn total + n\n}",
		"range for the element": "func F(p [][]int) bool {\n\tfor _, q := range p {\n\t\tif len(q) == 0 {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}",
		"string":                "func F(s string) string { if len(s) > 2 && s[0] == 0x61 { return s[1:] }; return \"\" }",
		"struct":                "type S struct{ X int; T string }\n\nfunc F(s S) S { return S{X: s.X + 1, T: s.T} }",
		"pointer to a struct":   "type S struct{ X int }\n\nfunc F(p *S) int { q := &S{X: 1}; return p.X + q.X + (*p).X }",
		"method":                "type S struct{ X int }\n\nfunc (s S) M() int { return s.X }\n\nfunc (s *S) N() int { return s.M() }\n\nfunc F(s S) int { return s.N() }",
		"error result":          "func F(a int) (int, error) { return a, nil }",
		"slicing a slice":       "func F(p []int) int {\n\tq := p[1:]\n\treturn len(q) + len(p[:1]) + len(p[1:2])\n}",
		"slice made":            "func F(n int) int {\n\txs := make([]int, n)\n\txs[0] = 1\n\treturn len(xs)\n}",
		"slice written to":      "func F(a int) int {\n\txs := []int{1, 2}\n\txs[0] = a\n\txs[1] += a\n\txs[0]++\n\treturn xs[0] + len(xs)\n}",
		"slice appended to":     "func F(p []int) int {\n\tvar out []int\n\tfor _, x := range p {\n\t\tout = append(out, x, x)\n\t}\n\tout = nil\n\treturn len(out)\n}",
		"parameter appended to": "func F(p []int) int {\n\tp = append(p, 1)\n\tn := p[0]\n\tfor len(p) > 0 {\n\t\tp = p[1:]\n\t}\n\treturn len(p) + n\n}",
		"context handed on":     "import \"context\"\n\ntype S struct{ X int }\n\nfunc G(ctx context.Context, p []int) int { return len(p) }\n\nfunc (s S) M(_ context.Context, n int) int { return n + s.X }\n\nfunc F(ctx context.Context, s S, n int) int {\n\treturn G(ctx, nil) + G(context.Background(), []int{n}) + s.M(ctx, n)\n}",
		"slice cut":             "func F(p []int) []int {\n\txs := []int{1, 2}\n\txs = append(xs, len(p))\n\txs = xs[len(p):]\n\treturn xs\n}",
		"made for an append":    "func G(p []int) int {\n\tp = append(p, 1)\n\treturn len(p)\n}\n\nfunc F(p []int) int {\n\txs := []int{}\n\txs = append(xs, len(p))\n\treturn G(xs) + G([]int{1}) + G(nil) + G(make([]int, 2))\n}",
		"parameter handed on":   "func G(p []int) int {\n\tp = append(p, 1)\n\treturn len(p)\n}\n\nfunc F(p []int) int {\n\tp = append(p, 2)\n\treturn G(p)\n}",
		"written slice passed":  "func Sum(p []int) int { return len(p) }\n\nfunc F(a int) int {\n\txs := []int{}\n\txs = append(xs, a)\n\treturn Sum(xs)\n}",
		"written slice ranged":  "func F(a int) []int {\n\txs := []int{a}\n\tys := []int{}\n\tfor _, x := range xs {\n\t\tys = append(ys, x)\n\t}\n\txs[0] = 1\n\treturn ys\n}",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, rej := lib(t, src).Read(libPath, "F")
			if rej != nil {
				t.Fatalf("not read: %v", rej)
			}
			if f.At.File != "lib/lib.go" || f.At.Line == 0 {
				t.Errorf("position %v", f.At)
			}
		})
	}
}

// Each rejected construct, with the file, the line and the reason.
func TestRejectedConstructsAreRefusedWithAReason(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, src, line, reason string }{
		{"loop whose body changes its bound", "func F(x int) int {\n\tc, lim := 0, 3\n\tfor i := 0; i < lim; i++ {\n\t\tc++\n\t\tif x == 5 {\n\t\t\tlim = 1\n\t\t}\n\t}\n\treturn c\n}", "5", "a loop whose bound reads lim, which its body assigns, is not read"},
		{"loop whose body lowers its bound", "func F(n int) int {\n\tfor i := 0; i < n; i++ {\n\t\tn--\n\t}\n\treturn n\n}", "4", "a loop whose bound reads n, which its body assigns, is not read"},
		{"loop assigning its index", "func F(a int) int {\n\tfor i := 0; i < a; i++ {\n\t\ti = a\n\t}\n\treturn a\n}", "5", "a loop that assigns i, which the loop declares, is not read"},
		{"range assigning its index", "func F(p []int) int {\n\tfor i := range p {\n\t\ti = p[i]\n\t}\n\treturn 0\n}", "5", "a loop that assigns i, which the loop declares, is not read"},
		{"range assigning its element", "func F(p []int) int {\n\tfor _, x := range p {\n\t\tx = p[x]\n\t}\n\treturn 0\n}", "5", "a loop that assigns x, which the loop declares, is not read"},
		{"range loop", "func F(s string) int {\n\tfor i := range s {\n\t\treturn i\n\t}\n\treturn 0\n}", "4", "the byte offset a range over a string gives is not read"},
		{"loop without a condition", "func F(a int) int {\n\tfor i := 0; ; i++ {\n\t\tif i == a {\n\t\t\treturn i\n\t\t}\n\t}\n}", "4", "a loop without a condition is not read"},
		{"switch on a pointer", "type S struct{ X int }\n\nfunc F(n int) bool {\n\tp := &S{X: n}\n\tq := &S{X: n}\n\tswitch p {\n\tcase q:\n\t\treturn true\n\t}\n\treturn false\n}", "8", "comparing structs, arrays or pointers is not read"},
		{"switch on a struct", "type S struct{ X int }\n\nfunc F(n int) bool {\n\tswitch (S{X: n}) {\n\tcase S{X: 1}:\n\t\treturn true\n\t}\n\treturn false\n}", "6", "comparing structs, arrays or pointers is not read"},
		{"loop in a loop assigning the outer index", "func F(a int) int {\n\tfor i := 0; i < a; i++ {\n\t\tfor j := 0; j < a; j++ {\n\t\t\ti = j\n\t\t}\n\t}\n\treturn a\n}", "6", "a loop that assigns i, which the loop declares, is not read"},
		{"range in a loop assigning the outer element", "func F(xs []int) int {\n\tfor _, x := range xs {\n\t\tfor j := range x {\n\t\t\tx = j\n\t\t}\n\t}\n\treturn 0\n}", "6", "a loop that assigns x, which the loop declares, is not read"},
		{"slice of bytes", "func F(p []byte) int { return 0 }", "3", "a slice of bytes is not read"},
		{"slice of errors", "func F(p []error) int { return 0 }", "3", "a slice of errors is not read"},
		{"slice with methods", "type Ints []int\n\nfunc (p Ints) Set(i, v int) { p[i] = v }\n\nfunc F(p Ints) int { return 0 }", "7", "lib.Ints has methods and holds a slice, which is not read"},
		{"slice with pointer methods", "type Ints []int\n\nfunc (p *Ints) Grow() { *p = append(*p, 0) }\n\nfunc F(p Ints) int { return 0 }", "7", "lib.Ints has methods and holds a slice, which is not read"},
		{"slice of slices with methods", "type Ints []int\n\nfunc (p Ints) Set(i, v int) { p[i] = v }\n\nfunc F(p []Ints) int { return 0 }", "7", "lib.Ints has methods and holds a slice, which is not read"},
		{"struct with methods holding a slice", "type S struct{ X []int }\n\nfunc (s S) Set(v int) { s.X[0] = v }\n\nfunc F(s S) int { return 0 }", "7", "lib.S has methods and holds a slice, which is not read"},
		{"promoted methods and a slice", "type M struct{ N int }\n\nfunc (m M) Get() int { return m.N }\n\nfunc F(s struct {\n\tM\n\tX []int\n}) int { return 0 }", "7", "struct{lib.M; X []int} has methods and holds a slice, which is not read"},
		{"slice that holds itself", "type L []L\n\nfunc F(x L) int { return len(x) }", "5", "a slice that holds itself is not read"},
		{"append to a result", "func F(n int) (p []int) {\n\tp = append(p, n)\n\treturn p\n}", "4", "p is a parameter or a result, so it is only read: a slice that is written to"},
		{"write to a parameter appended to", "func F(p []int) int {\n\tp = append(p, 1)\n\tp[0] = 1\n\treturn p[0]\n}", "5", "p is a parameter or a result, so it is only read"},
		{"appended parameter shared", "func F(p []int) int {\n\tq := p\n\tp = append(p, 1)\n\treturn len(q)\n}", "4", "p is written to, and here it could share its elements"},
		{"appended parameter cut short", "func F(p []int) int {\n\tp = append(p, 1)\n\tp = p[:1]\n\treturn len(p)\n}", "5", "p is written to, and here it could share its elements"},
		{"appended parameter cut into another", "func F(p []int) int {\n\tp = append(p, 1)\n\tq := p[1:]\n\treturn len(q)\n}", "5", "p is written to, and here it could share its elements"},
		{"appended parameter ranged while appended", "func F(p []int) int {\n\tfor _, x := range p {\n\t\tp = append(p, x)\n\t}\n\treturn len(p)\n}", "4", "p is written to, and here it could share its elements"},
		{"written slice appended to a slice of slices", "func F(n int) int {\n\tall := [][]int{}\n\txs := []int{1}\n\txs[0] = n\n\tall = append(all, xs)\n\treturn len(all)\n}", "7", "xs is written to, and here it could share its elements"},
		{"part of a slice handed to an append", "func G(p []int) int {\n\tp = append(p, 1)\n\treturn len(p)\n}\n\nfunc F(p []int) int { return G(p[:1]) + p[1] }", "8", "lib.G appends to its parameter p, and this slice could share its elements"},
		{"parameter handed to an append", "func G(p []int) int {\n\tp = append(p, 1)\n\treturn len(p)\n}\n\nfunc F(p []int) int { return G(p) }", "8", "lib.G appends to its parameter p, and this slice could share its elements"},
		{"slice handed to two appends", "func G(p, q []int) int {\n\tp = append(p, 1)\n\tq = append(q, 2)\n\treturn p[len(p)-1]\n}\n\nfunc F(n int) int {\n\txs := []int{}\n\txs = append(xs, n)\n\treturn G(xs, xs)\n}", "12", "lib.G appends to its parameter p, and this slice could share its elements"},
		{"handed to an append by a method", "type S struct{ X int }\n\nfunc (s S) G(n int, p []int) int {\n\tp = append(p, n)\n\treturn len(p)\n}\n\nfunc F(s S, p []int) int { return s.G(1, p) }", "10", "lib.S.G appends to its parameter p, and this slice could share its elements"},
		{"handed to itself, appended", "func F(p, q []int) int {\n\tp = append(p, 1)\n\tif len(p) > 3 {\n\t\treturn 0\n\t}\n\treturn F(q, p)\n}", "8", "lib.F appends to its parameter p, and this slice could share its elements"},
		{"write to a parameter", "func F(p []int) int {\n\tp[0] = 1\n\treturn p[0]\n}", "4", "p is a parameter or a result, so it is only read"},
		{"append to another slice", "func F(a int) int {\n\txs := []int{1}\n\tys := append(xs, a)\n\treturn len(ys)\n}", "5", "append is read only as xs = append(xs, a, ...)"},
		{"append of a slice", "func F(a int) int {\n\txs := []int{1}\n\txs = append(xs, xs...)\n\treturn len(xs)\n}", "5", "append is read only as xs = append(xs, a, ...)"},
		{"append as an argument", "func G(p []int) int { return len(p) }\n\nfunc F(a int) int {\n\txs := []int{1}\n\treturn G(append(xs, a))\n}", "7", "append is read only as xs = append(xs, a, ...)"},
		{"written slice copied", "func F(a int) int {\n\txs := []int{1}\n\tys := xs\n\txs[0] = a\n\treturn ys[0]\n}", "5", "xs is written to, and here it could share its elements"},
		{"written slice from a copy", "func F(a int) int {\n\txs := []int{1}\n\tys := xs\n\tys[0] = a\n\treturn xs[0]\n}", "5", "ys is written to, and here it could share its elements"},
		{"written slice given back", "func Id(p []int) []int { return p }\n\nfunc F(a int) int {\n\txs := []int{1}\n\tys := Id(xs)\n\txs[0] = a\n\treturn ys[0]\n}", "7", "xs is written to, and here it could share its elements"},
		{"written slice in a struct", "type S struct{ X []int }\n\nfunc F(a int) int {\n\txs := []int{1}\n\ts := S{X: xs}\n\txs[0] = a\n\treturn s.X[0]\n}", "7", "xs is written to, and here it could share its elements"},
		{"written slice sliced", "func F(a int) int {\n\txs := []int{1, 2}\n\tys := xs[1:]\n\txs[1] = a\n\treturn ys[0]\n}", "5", "xs is written to, and here it could share its elements"},
		{"written while ranged", "func F(a int) int {\n\txs := []int{1, 2}\n\tfor i, x := range xs {\n\t\txs[1] = x + i\n\t}\n\treturn xs[1]\n}", "5", "xs is written to, and here it could share its elements"},
		{"slice compared with nil", "func F() bool {\n\treturn []int{} == nil\n}", "4", "comparing a slice with nil is not read"},
		{"nil compared with a slice", "func F(p []int) bool {\n\treturn nil != p\n}", "4", "comparing a slice with nil is not read"},
		{"make with a capacity", "func F(n int) int {\n\txs := make([]int, n, 2*n)\n\treturn len(xs)\n}", "4", "make is read only as make([]T, n), of a slice without a capacity"},
		{"swap", "func F(a int) int {\n\txs := []int{1, 2}\n\txs[0], xs[1] = xs[1], xs[0]\n\treturn xs[0]\n}", "5", "an assignment of several values that writes an element of a slice is not read"},
		{"element with an operator at a sum", "func F(i int) int {\n\txs := []int{1, 2}\n\txs[i+1] += 3\n\treturn xs[0]\n}", "5", "an element of a slice written with an operator is read only at an index that is a variable or a constant"},
		{"write to a map of int keys", "func F(a int) int {\n\tvar m map[int]int\n\tm[a] = 1\n\treturn a\n}", "4", "a map whose keys are not strings is not read"},
		{"range assigning outside", "func F(p []int) int {\n\tvar x int\n\tfor _, x = range p {\n\t}\n\treturn x\n}", "5", "a range that assigns variables declared outside it is not read"},
		{"method", "type S int\n\nfunc (s S) M() int { return 0 }\n\nfunc F(a int) int { return a }\n\nfunc G(a S) int { return a.M() }", "5", "a method of anything but a struct is not read"},
		{"pointer to a slice", "func F(p *[]int) int { return 0 }", "3", "a pointer to anything but a struct, an integer, a bool or a string is not read"},
		{"address of a variable", "func F(a int) int {\n\tp := &a\n\treturn *p\n}", "4", "taking the address of anything but a struct written out is not read: the pointer would share the variable"},
		{"pointers compared", "type S struct{ X int }\n\nfunc F(n int) bool {\n\tp := &S{X: n}\n\treturn p == &S{X: n}\n}", "7", "comparing pointers is read only with nil"},
		{"write through a pointer", "type S struct{ X int }\n\nfunc F(p *S) int {\n\tp.X = 1\n\treturn 0\n}", "6", "an assignment to anything but a variable is not read"},
		{"map with int keys", "func F(p map[int]int) int { return 0 }", "3", "a map whose keys are not strings is not read"},
		{"map of slices", "func F(p map[string][]int) int { return 0 }", "3", "a map of slices is not read"},
		{"map of errors", "func F(p map[string]error) int { return 0 }", "3", "a map of errors is not read"},
		{"map key with methods", "type K string\n\nfunc (k K) MarshalText() ([]byte, error) { return nil, nil }\n\nfunc F(p map[K]int) int { return 0 }", "7", "a map whose key type has methods is not read"},
		{"map with methods", "type M map[string]int\n\nfunc (m M) Get() int { return m[\"a\"] }\n\nfunc F(p M) int { return 0 }", "7", "lib.M has methods, and a map of a type with methods is not read"},
		{"struct with methods holding a map", "type S struct{ M map[string]int }\n\nfunc (s S) Get() int { return s.M[\"a\"] }\n\nfunc F(s S) int { return 0 }", "7", "lib.S has methods and holds a map, which is not read"},
		{"a constant map key after one that is not", "func F(a string) int {\n\tm := map[string]int{a: 1, \"z\": 3}\n\treturn m[\"z\"]\n}", "4", "a map literal with a constant key after one that is not a constant is not read: Go puts the constant entries in first"},
		{"the address of a variable given back", "type In struct{ X int }\n\nfunc (i *In) Self() *In { return i }\n\nfunc F(n int) int {\n\tvar v In\n\tp := v.Self()\n\tv = In{X: n}\n\treturn p.X\n}", "9", "a call of lib.In.Self, whose receiver is a pointer, on a variable or a field is not read when it gives a pointer: the pointer could be the variable's address"},
		{"range over a map", "func F(m map[string]int) int {\n\tn := 0\n\tfor _, v := range m {\n\t\tn += v\n\t}\n\treturn n\n}", "5", "a range over a map is not read: Go visits its keys in an order of its own"},
		{"write to a map parameter", "func F(m map[string]int) int {\n\tm[\"a\"] = 1\n\treturn 0\n}", "4", "m is a parameter or a result, so it is only read: a map that is written to"},
		{"delete from a map parameter", "func F(m map[string]int) int {\n\tdelete(m, \"a\")\n\treturn 0\n}", "4", "m is a parameter or a result, so it is only read: a map that is written to"},
		{"write to a map shared", "func F(n int) int {\n\tm := map[string]int{}\n\tk := m\n\tm[\"a\"] = n\n\treturn k[\"a\"]\n}", "5", "m is written to, and here it could be shared"},
		{"write to a map read from another", "func F(n int) int {\n\tm := map[string]map[string]int{\"a\": {}}\n\tk := m[\"a\"]\n\tk[\"b\"] = n\n\treturn m[\"a\"][\"b\"]\n}", "5", "k is written to, and here it could be shared"},
		{"write to a map in a struct", "type S struct{ M map[string]int }\n\nfunc F(n int) int {\n\tm := map[string]int{}\n\ts := S{M: m}\n\tm[\"a\"] = n\n\treturn s.M[\"a\"]\n}", "7", "m is written to, and here it could be shared"},
		{"write to a field's map", "type S struct{ M map[string]int }\n\nfunc F(s S) int {\n\ts.M[\"a\"] = 1\n\treturn 0\n}", "6", "an assignment to an element of anything but a slice or a map variable of the function is not read"},
		{"make of a map with a size", "func F(n int) int {\n\tm := make(map[string]int, n)\n\treturn len(m)\n}", "4", "make of a map is read only as make(map[string]T) or with a constant size"},
		{"clear", "func F(n int) int {\n\tm := map[string]int{\"a\": n}\n\tclear(m)\n\treturn len(m)\n}", "5", "clear is not read"},
		{"pointer to a map", "func F(p *map[string]int) int { return 0 }", "3", "a pointer to anything but a struct"},
		{"error first", "func F(a int) (error, int) { return nil, a }", "3", "an error is read only as the last result"},
		{"context asked", "import \"context\"\n\nfunc F(ctx context.Context) bool { return ctx.Err() == nil }", "5", "a call through an interface is not read"},
		{"context kept", "import \"context\"\n\nfunc F(ctx context.Context) int {\n\tc := ctx\n\t_ = c\n\treturn 1\n}", "6", "a context is read only where it is handed on as the first argument of a call"},
		{"context dropped", "import \"context\"\n\nfunc F(ctx context.Context) int {\n\t_ = ctx\n\treturn 1\n}", "6", "a context is read only where it is handed on as the first argument of a call"},
		{"context made from another", "import \"context\"\n\nfunc G(ctx context.Context) int { return 1 }\n\nfunc F(ctx context.Context) int { return G(context.WithValue(ctx, 1, 2)) }", "7", "a context handed to a call is read only as the context the function is given"},
		{"context not first", "import \"context\"\n\nfunc F(n int, ctx context.Context) int { return n }", "5", "interfaces are not read"},
		{"handed to an append after a context", "import \"context\"\n\nfunc G(ctx context.Context, p []int) int {\n\tp = append(p, 1)\n\treturn len(p)\n}\n\nfunc F(ctx context.Context, p []int) int { return G(ctx, p) }", "10", "lib.G appends to its parameter p, and this slice could share its elements"},
		{"error parameter", "func F(e error) int { return 0 }", "3", "a parameter of type error is not read"},
		{"recursion with a loop", "func F(a int) int {\n\tfor i := 0; i < a; i++ {\n\t}\n\tif a == 0 {\n\t\treturn 0\n\t}\n\treturn F(a - 1)\n}", "3", "a function that calls itself, directly or through others, is not read when it has a loop"},
		{"recursion in a loop", "func G(a int) int {\n\tif a == 0 {\n\t\treturn 0\n\t}\n\treturn G(a - 1)\n}\n\nfunc F(xs []int) int {\n\tt := 0\n\tfor _, x := range xs {\n\t\tt += G(x)\n\t}\n\treturn t\n}", "13", "a call, in a loop, of lib.G, which calls itself, is not read"},
		{"floating point", "func F(a float64) int { return 0 }", "3", "floating point is not read"},
		{"goroutine", "func F(a int) int {\n\tgo func() {}()\n\treturn a\n}", "4", "a go statement is not read"},
		{"channel", "func F(c chan int) int { return 0 }", "3", "channels are not read"},
		{"select", "func F(a int) int {\n\tselect {}\n}", "4", "select is not read"},
		{"defer", "func F(a int) int {\n\tdefer func() {}()\n\treturn a\n}", "4", "defer is not read"},
		{"recover", "func F(a int) int {\n\tx := recover()\n\t_ = x\n\treturn a\n}", "4", "recover is not read"},
		{"closure", "func F(a int) int {\n\tf := func() int { return a }\n\treturn f()\n}", "4", "a function value (a closure) is not read"},
		{"function value", "func F(f func() int) int { return 0 }", "3", "function values are not read"},
		{"type switch", "func F(a any) int {\n\tswitch a.(type) {\n\t}\n\treturn 0\n}", "3", "interfaces are not read"},
		{"fallthrough", "func F(a int) int {\n\tswitch a {\n\tcase 1:\n\t\tfallthrough\n\tdefault:\n\t}\n\treturn a\n}", "6", "fallthrough is not read"},
		{"goto", "func F(a int) int {\n\tgoto end\nend:\n\treturn a\n}", "4", "goto is not read"},
		{"label", "func F(a int) int {\nend:\n\ta++\n\tif a < 3 {\n\t\tgoto end\n\t}\n\treturn a\n}", "4", "a label is not read"},
		{"interface call", "type I interface{ M() int }\n\nfunc F(i I) int { return i.M() }", "5", "interfaces are not read"},
		{"generics", "func F[T any](a T) T { return a }", "3", "a generic function is not read"},
		{"package variable", "var v = 1\n\nfunc Set() { v = 2 }\n\nfunc F(a int) int { return a + v }", "7", "a package variable is not read"},
		{"standard library call", "import \"math/bits\"\n\nfunc F(a uint) int { return bits.Len(a) }", "5", "a call of bits.Len, which is outside the module, is not read"},
		{"no result", "func F(a int) {}", "3", "a function that returns nothing is not read"},
		{"variadic", "func F(a ...int) int { return 0 }", "3", "a variadic function is not read"},
		{"panic with a value", "func F(a int) int {\n\tpanic(a)\n}", "4", "panic with a value that is not a constant is not read"},
		{"break", "func F(a int) int {\n\tswitch a {\n\tcase 1:\n\t\tbreak\n\t}\n\treturn a\n}", "6", "break in a switch is not read"},
		{"break with a label", "func F(a int) int {\nouter:\n\tfor i := 0; i < a; i++ {\n\t\tfor j := 0; j < a; j++ {\n\t\t\tif j > i {\n\t\t\t\tbreak outer\n\t\t\t}\n\t\t}\n\t}\n\treturn a\n}", "4", "a label is not read"},
		{"break in a switch in a loop", "func F(a int) int {\n\tfor i := 0; i < a; i++ {\n\t\tswitch i {\n\t\tcase 1:\n\t\t\tbreak\n\t\t}\n\t}\n\treturn a\n}", "7", "break in a switch is not read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, c.src).Read(libPath, "F")
			if c.name == "method" {
				_, rej = lib(t, c.src).Read(libPath, "G")
			}
			if rej == nil {
				t.Fatal("should be refused")
			}
			want := "lib/lib.go:" + c.line + ": " + c.reason
			if !strings.HasPrefix(rej.Error(), want) {
				t.Errorf("got %q, want it to start with %q", rej.Error(), want)
			}
		})
	}
}

func TestConstantsAreFoldedToTheValueGoComputed(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "const (\n\tA = 1 << iota\n\tB\n\tC\n)\n\nfunc F() int { return C * 10 }"), "F")
	ret := f.Body[0].(*goreader.Return)
	lit, ok := ret.Values[0].(*goreader.Lit)
	if !ok || lit.Int.Int64() != 40 {
		t.Fatalf("got %#v", ret.Values[0])
	}
}

func TestTypesKeepTheirWidthAndSignedness(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "type Level uint16\n\nfunc F(a int8, b Level, c uint, d bool) int64 { return 0 }"), "F")
	var got []string
	for _, p := range f.Params {
		got = append(got, fmt.Sprintf("%s:%d:%d:%v", p.Name, p.Type.Kind, p.Type.Bits, p.Type.Signed))
	}
	want := []string{"a:1:8:true", "b:1:16:false", "c:2:64:false", "d:3:0:false"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %v, want %v", got, want)
	}
	if f.Results[0].Type.Bits != 64 || !f.Results[0].Type.Signed {
		t.Errorf("result %v", f.Results[0].Type)
	}
}

func TestShadowedVariablesGetDistinctNames(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(a int) int { if a > 0 { a := a + 1; _ = a }; return a }"), "F")
	var names []string
	var walk func([]goreader.Stmt)
	walk = func(list []goreader.Stmt) {
		for _, s := range list {
			switch s := s.(type) {
			case *goreader.Assign:
				names = append(names, s.Targets...)
			case *goreader.If:
				walk(s.Then)
				walk(s.Else)
			}
		}
	}
	walk(f.Body)
	if len(names) != 2 || names[0] != "a#2" || names[1] != "_" {
		t.Errorf("got %v", names)
	}
}

func TestSwitchBecomesAnIfChainWithTheDefaultLast(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(a int) int { switch a { default: return 0; case 1, 2: return 1 } }"), "F")
	if len(f.Body) != 2 {
		t.Fatalf("body %d", len(f.Body))
	}
	if _, ok := f.Body[0].(*goreader.Assign); !ok {
		t.Errorf("the tag is held in a variable first: %#v", f.Body[0])
	}
	st := f.Body[1].(*goreader.If)
	if _, ok := st.Cond.(*goreader.Binary); !ok || len(st.Else) != 1 {
		t.Errorf("got %#v", st)
	}
}

func TestBareReturnNamesTheResultsAndNamedResultsStartAtZero(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "func F(a int) (q, r int) { q = a; return }"), "F")
	if len(f.Body) != 4 {
		t.Fatalf("body %d: %#v", len(f.Body), f.Body)
	}
	// Both results start at zero, before the body.
	for i, name := range []string{"q", "r"} {
		st, ok := f.Body[i].(*goreader.Assign)
		if !ok || len(st.Targets) != 1 || st.Targets[0] != name || len(st.Values) != 1 {
			t.Fatalf("statement %d: %#v", i, f.Body[i])
		}
		if lit, ok := st.Values[0].(*goreader.Lit); !ok || lit.Int == nil || lit.Int.Sign() != 0 || lit.T.Kind != goreader.Int {
			t.Errorf("%s starts at %#v", name, st.Values[0])
		}
	}
	if st, ok := f.Body[2].(*goreader.Assign); !ok || st.Targets[0] != "q" || st.Values[0].(*goreader.Var).Name != "a" {
		t.Errorf("then q = a: %#v", f.Body[2])
	}
	ret := f.Body[len(f.Body)-1].(*goreader.Return)
	if len(ret.Values) != 2 || ret.Values[0].(*goreader.Var).Name != "q" || ret.Values[1].(*goreader.Var).Name != "r" {
		t.Errorf("got %#v", ret.Values)
	}
}

// [決定] A call is followed into another package of the same module.
func TestCallsAreFollowedIntoOtherPackagesOfTheModule(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"calc/calc.go":     "package calc\n\nfunc Double(n int) int { return n * 2 }\n",
		"lib/lib.go":       "package lib\n\nimport \"example.com/m/calc\"\n\nfunc F(n int) int { return calc.Double(n) + 1 }\n",
		"deep/deep.go":     "package deep\n\nimport \"example.com/m/lib\"\n\nfunc G(n int) int { return lib.F(n) }\n",
		"bad/bad.go":       "package bad\n\nfunc Loop(n int) int {\n\tfor i := 0; ; i++ {\n\t\tif i >= n {\n\t\t\treturn i\n\t\t}\n\t}\n}\n",
		"viabad/viabad.go": "package viabad\n\nimport \"example.com/m/bad\"\n\nfunc H(n int) int { return bad.Loop(n) }\n",
		"viastd/viastd.go": "package viastd\n\nimport \"math/bits\"\n\nfunc S(n int) int { return bits.Len(7) }\n",
	})
	g, rej := r.Read(module+"/deep", "G")
	if rej != nil {
		t.Fatal(rej)
	}
	var reached []string
	for _, f := range g.Reached() {
		reached = append(reached, f.Qualified)
	}
	if strings.Join(reached, ",") != "lib.F,calc.Double" {
		t.Errorf("reached %v", reached)
	}

	_, rej = r.Read(module+"/viabad", "H")
	if rej == nil {
		t.Fatal("a function calling a rejected one is rejected")
	}
	if !strings.HasPrefix(rej.Error(), "bad/bad.go:4: a loop without a condition is not read") || !strings.Contains(rej.Error(), "bad.Loop") || !strings.Contains(rej.Error(), "viabad.H") {
		t.Errorf("the reason points into the inner function: %q", rej.Error())
	}

	_, rej = r.Read(module+"/viastd", "S")
	if rej == nil || !strings.Contains(rej.Error(), "bits.Len, which is outside the module") {
		t.Errorf("got %v", rej)
	}
}

// A function that calls itself is read: the call is of the function itself,
// and every function in the cycle is Recursive. One that only calls them is
// not.
func TestRecursionIsRead(t *testing.T) {
	t.Parallel()
	r := lib(t, "func F(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\treturn F(n-1) + 1\n}\n\n"+
		"func A(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\treturn C(n)\n}\n\nfunc C(n int) int { return A(n-1) }\n\n"+
		"func D(n int) int { return C(n) }\n\nfunc E(n int) int { return D(n) + F(n) }")
	f, rej := r.Read(libPath, "F")
	if rej != nil || !f.Recursive || len(f.Calls) != 1 || f.Calls[0] != f {
		t.Fatalf("F: %v %+v", rej, f)
	}
	a, rej := r.Read(libPath, "A")
	if rej != nil || !a.Recursive || len(a.Calls) != 1 || !a.Calls[0].Recursive || a.Calls[0].Calls[0] != a {
		t.Fatalf("A: %v %+v", rej, a)
	}
	c, rej := r.Read(libPath, "C")
	if rej != nil || c != a.Calls[0] {
		t.Fatalf("C is read once: %v", rej)
	}
	// D and E come after A's read: what C reached was read then, and they
	// are in no cycle.
	e, rej := r.Read(libPath, "E")
	if rej != nil || e.Recursive || e.Calls[0].Recursive {
		t.Fatalf("E: %v %+v", rej, e)
	}
}

// A function that was read while a function it calls back was still being
// read is rejected with that one, which is not read.
func TestACycleWithAFunctionNotReadIsNotRead(t *testing.T) {
	t.Parallel()
	r := lib(t, "func P(n int) int {\n\tm := Q(n)\n\tvar f float64\n\t_ = f\n\treturn m\n}\n\n"+
		"func Q(n int) int {\n\tif n == 0 {\n\t\treturn 0\n\t}\n\treturn P(n - 1)\n}")
	if _, rej := r.Read(libPath, "P"); rej == nil || !strings.Contains(rej.Error(), "floating point is not read") {
		t.Fatalf("P: %v", rej)
	}
	_, rej := r.Read(libPath, "Q")
	if rej == nil || !strings.Contains(rej.Error(), "floating point is not read") || len(rej.Via) != 2 || rej.Via[0] != "lib.Q" {
		t.Fatalf("Q: %v", rej)
	}
}

// The functions of strings that take or give a []string are read, called
// from the module and from Whisker.
func TestTheStringsFunctionsOfSlicesOfStringsAreRead(t *testing.T) {
	t.Parallel()
	r := lib(t, "import (\n\t\"strings\"\n\t\"unicode\"\n)\n\n"+
		"func F(s string) string {\n"+
		"\tparts := strings.Split(s, \",\")\n"+
		"\tn := len(strings.SplitN(s, \",\", 2)) + len(strings.SplitAfter(s, \",\")) + len(strings.SplitAfterN(s, \",\", 2))\n"+
		"\tn += len(strings.Fields(s)) + len(strings.FieldsFunc(s, unicode.IsSpace))\n"+
		"\tif n > 0 {\n\t\treturn strings.Join(parts, \";\")\n\t}\n"+
		"\treturn strings.Join([]string{s, s}, \"\")\n}\n")
	mustRead(t, r, "F")
	for _, name := range []string{"Split", "SplitN", "SplitAfter", "SplitAfterN", "Fields", "Join"} {
		if _, rej := r.Read("strings", name); rej != nil {
			t.Errorf("strings.%s from Whisker: %v", name, rej)
		}
	}
}

func TestOnlyTheModuleIsRead(t *testing.T) {
	t.Parallel()
	r := lib(t, "func F(a int) int { return a }")
	if _, rej := r.Read("strconv", "Itoa"); rej == nil {
		t.Error("the standard library is not read")
	}
	if _, rej := r.Read("example.com/other", "F"); rej == nil {
		t.Error("another module is not read")
	}
}

func TestAPackageThatDoesNotTypeCheckIsNotRead(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, "func F(a int) int { return b }").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "cannot be read") {
		t.Errorf("got %v", rej)
	}
}

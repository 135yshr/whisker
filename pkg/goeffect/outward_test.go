package goeffect_test

import (
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goeffect"
)

// What compare gives the program it runs, or takes of it, a function may use: the
// answer says where it reads the clock or a random number, and that it prints.
func TestReachTellsOfWhatVaries(t *testing.T) {
	for name, tt := range map[string]struct {
		src            string
		varies, seeded string
		prints         bool
	}{
		"the environment":                       {"import \"os\"\nfunc F(s string) string { os.Setenv(s, \"x\"); h, _ := os.UserHomeDir(); return h + os.Getenv(s) + os.ExpandEnv(\"$X\") }", "", "", false},
		"the environment as the program starts": {"import \"os\"\nvar on bool\nfunc init() { on = os.Getenv(\"X\") == \"1\" }\nfunc F() bool { return on }", "", "", false},
		"standard output":                       {"import \"fmt\"\nfunc F(s string) { fmt.Println(s) }", "", "", true},
		"standard error through a variable, beside what reads": {`import ("fmt"; "io"; "os")
var Out io.Writer = os.Stderr
func Get(r io.Reader, b []byte) { r.Read(b) }
func F(s string) { fmt.Fprintln(Out, s); Get(nil, nil) }`, "", "", true},
		"a file in a field":     {"import \"os\"\ntype T struct{ f *os.File }\nfunc F(s string) { t := T{os.Stdout}; t.f.WriteString(s) }", "", "", true},
		"a builtin that prints": {"func F(s string) { println(s) }", "", "", true},
		"the clock":             {"import \"time\"\nfunc F() int64 { return time.Now().Unix() }", "F uses time.Now", "", false},
		"the clock of a callee": {"import \"time\"\nfunc g() bool { return time.Since(time.Unix(0, 0)) > 0 }\nfunc F() bool { return g() }", "g uses time.Since", "", false},
		"a log":                 {"import \"log\"\nfunc F(s string) { log.Printf(\"%s\", s) }", "F uses log.Printf", "", true},
		"a log of its own": {`import ("log"; "strings")
func F(s string) string { var b strings.Builder; log.New(&b, "", 0).Print(s); return b.String() }`, "F uses log.", "", false},
		"a random number":                     {"import \"math/rand\"\nfunc F() int { return rand.Int() }", "F uses rand.Int", "", false},
		"a random number of the other source": {"import \"math/rand/v2\"\nfunc F() int { return rand.N(10) }", "F uses rand.N", "", false},
		"a random reader":                     {"import (\"crypto/rand\"; \"io\")\nvar r = rand.Reader\nfunc F(b []byte) { io.ReadFull(r, b) }", "rand.Reader", "rand.Reader", false},
		"a seed that is written":              {"import \"math/rand\"\nfunc F() int { return rand.New(rand.NewSource(1)).Int() }", "", "", false},
		"a seed of the clock":                 {"import (\"math/rand\"; \"time\")\nvar r *rand.Rand\nfunc init() { r = rand.New(rand.NewSource(time.Now().Unix())) }\nfunc F() int { return r.Int() }", "", "the start of p uses time.Now", false},
		"a start that reads the clock":        {"import \"time\"\nvar began = time.Now()\nfunc F(n int) int { return n + 1 }", "", "the start of p uses time.Now", false},
		"a function tied to the clock": {`import _ "unsafe"
//go:linkname nanotime runtime.nanotime
func nanotime() int64
func F() int64 { return nanotime() }`, "nanotime is runtime.nanotime", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			a := analyzer(t, map[string]string{"p": tt.src})
			extent, j, effect := a.Reach("m/p", "m/p", "F")
			if extent == goeffect.Outside {
				t.Fatal(effect)
			}
			for _, x := range []struct {
				got  *goeffect.Effect
				want string
			}{{j.Varies, tt.varies}, {j.Seeded, tt.seeded}} {
				if (x.got == nil) != (x.want == "") || x.got != nil && !strings.Contains(x.got.Error(), x.want) {
					t.Errorf("got %v, want %q", x.got, x.want)
				}
			}
			if j.Prints != tt.prints {
				t.Errorf("it prints: %v", j.Prints)
			}
			if effect := a.StartReach("m/p", "m/p"); effect != nil {
				t.Errorf("the start: %v", effect)
			}
			if name != "a start that reads the clock" {
				if _, effect := a.Func("m/p", "F"); effect == nil && a.Init("m/p") == nil {
					t.Error("Func answers for it")
				}
			}
		})
	}
}

// assembled is an Analyzer of the package m/p of the Go src and the assembly in
// files, for arch, which m/q imports.
func assembled(t *testing.T, arch, src string, files map[string]string) *goeffect.Analyzer {
	t.Helper()
	dir := t.TempDir()
	p := goeffect.Package{Dir: dir, Files: []string{"f.go"}, Shown: "p"}
	q := goeffect.Package{Dir: dir, Files: []string{"q.go"}, Shown: "q"}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("f.go", "package p\n"+src)
	write("q.go", "package q\nimport \"m/p\"\nfunc F(n int) int { return p.F(n) }\nfunc Alone(n int) int { return n }\n")
	for name, text := range files {
		write(name, text)
		if strings.HasSuffix(name, ".h") {
			p.Headers = append(p.Headers, name)
		} else {
			p.Assembly = append(p.Assembly, name)
		}
	}
	return goeffect.New(goeffect.Config{
		Packages: func() (map[string]goeffect.Package, error) {
			return map[string]goeffect.Package{"m/p": p, "m/q": q}, nil
		},
		Import: func(path string) (*types.Package, error) { return std.Import(path) },
		GOARCH: arch,
	})
}

const addTwo = `#include "textflag.h"
// SYSCALL in a comment, /* and
#define N AX
/* RDTSC over
   some lines */
DATA two<>+0(SB)/8, $2
GLOBL two<>(SB), RODATA, $8

TEXT ·add(SB), NOSPLIT, $0-16
	MOVQ n+0(FP), N
	CMPQ N, $0
	JEQ  done; ADDQ two<>+0(SB), N
	JMP  done
done:
	MOVQ N, ret+8(FP)
	RET
`

func TestAssembly(t *testing.T) {
	const src = "func add(n int) int\nfunc F(n int) int { return add(n) }\nvar table [4]int\nfunc goes(n int) int { return n }\nfunc prints() { println(1) }\n"
	with := func(line string) map[string]string {
		return map[string]string{"f_amd64.s": strings.Replace(addTwo, "\tRET\n", "\t"+line+"\n\tRET\n", 1)}
	}
	for name, tt := range map[string]struct {
		arch  string
		files map[string]string
		says  string
	}{
		"what computes":                     {"amd64", with(""), ""},
		"on 386":                            {"386", with(""), ""},
		"another function of the assembly":  {"amd64", with("CALL more<>(SB)\n\tRET\nTEXT more<>(SB), NOSPLIT, $0"), ""},
		"a copy of memory":                  {"amd64", with("CALL runtime·memmove(SB)"), ""},
		"a jump over instructions":          {"amd64", with("JMP 2(PC)"), ""},
		"a variable of the package":         {"amd64", with("MOVQ ·table(SB), AX"), ""},
		"a function of the package":         {"amd64", with("CALL ·goes(SB)"), ""},
		"an instruction in numbers":         {"amd64", with("LONG $0xC07C0FF2"), ""},
		"a macro of an instruction":         {"amd64", with("\n#define HADDPS LONG $0xC07C0FF2\n\tHADDPS"), ""},
		"a header of its own":               {"amd64", map[string]string{"f.s": "#include \"mine.h\"\n" + addTwo, "mine.h": "#define ONE $1\n"}, ""},
		"a call of the system":              {"amd64", with("SYSCALL"), "p/f_amd64.s:16: the assembly has the instruction SYSCALL"},
		"one beside another":                {"amd64", with("NOP; SYSCALL"), "SYSCALL"},
		"one in a macro":                    {"amd64", with("\n#define GO \\\n\tSYSCALL\n\tGO"), "SYSCALL"},
		"one in a header":                   {"amd64", map[string]string{"f.s": "#include \"mine.h\"\n" + addTwo, "mine.h": "#define GO SYSCALL\n"}, "p/mine.h:1"},
		"an interrupt":                      {"386", with("INT $0x80"), "INT"},
		"the clock":                         {"amd64", with("RDTSC"), "RDTSC"},
		"a random number":                   {"amd64", with("RDRANDQ AX"), "RDRANDQ"},
		"what is of the thread":             {"amd64", with("MOVQ (TLS), AX"), "TLS"},
		"a call of what a register holds":   {"amd64", with("CALL AX"), "goes to AX"},
		"a jump to what memory holds":       {"amd64", with("JMP (AX)(BX*8)"), "goes to (AX)(BX*8)"},
		"a call of a macro":                 {"amd64", with("CALL N"), "goes to N"},
		"a jump through a table":            {"amd64", with("JMP two<>(SB)(AX*8)"), "goes to two<>(SB)(AX*8)"},
		"a function of another package":     {"amd64", with("CALL syscall·Syscall(SB)"), "names syscall.Syscall"},
		"the address of one":                {"amd64", with("LEAQ os·Exit(SB), AX"), "names os.Exit"},
		"one of a longer path":              {"amd64", with("CALL internal∕runtime∕syscall·Syscall6(SB)"), "names internal/runtime/syscall.Syscall6"},
		"what is defined nowhere":           {"amd64", with("CALL ·gone(SB)"), "names gone"},
		"a call of the system in numbers":   {"amd64", with("BYTE $0x0F; BYTE $0x05"), "numbers"},
		"one over lines":                    {"amd64", with("BYTE $0x0F\n\tBYTE $0x05"), "numbers"},
		"one inside a longer number":        {"amd64", with("LONG $0x90050F90"), "numbers"},
		"a macro of one":                    {"amd64", with("\n#define GO WORD $0x050F\n\tGO"), "numbers"},
		"one after a label":                 {"amd64", with("here: BYTE $0x0F; BYTE $0x05"), "numbers"},
		"a macro of one, with a tab":        {"amd64", with("\n#define GO\tWORD $0x050F\n\tGO"), "numbers"},
		"a call after a label":              {"amd64", with("here:CALL AX"), "goes to AX"},
		"a call in numbers":                 {"amd64", with("BYTE $0xFF; BYTE $0xD0"), "numbers"},
		"numbers that are worked out":       {"amd64", with("BYTE $(0x0E+1)"), "worked out"},
		"a header that is not there":        {"amd64", with("\n#include \"../other/f.h\""), "includes ../other/f.h"},
		"an architecture that is not known": {"mips", with(""), "assembly of mips"},
		"no code for it":                    {"amd64", map[string]string{"f.s": "\n"}, "add is not written in Go"},
		"no file":                           {"amd64", nil, "add is not written in Go"},
		"an include with a space":           {"amd64", with("\n# include \"../other/f.h\""), "includes ../other/f.h"},
		"a directive that is not known":     {"amd64", with("\n#line 3"), "#line"},
		"a comment that starts in a text":   {"amd64", with("\nDATA two<>+0(SB)/8, $\"a/*bcdef\"\n\tSYSCALL\nDATA two<>+0(SB)/8, $\"a*/bcdef\""), "text that is not plainly read"},
		"a text in quotes":                  {"amd64", with("\nDATA two<>+0(SB)/8, $\"abcdefgh\""), ""},
		"a quote in quotes":                 {"amd64", with("MOVB $'\"', AX\n\tSYSCALL // \""), "text that is not plainly read"},
		"a macro that is a call":            {"amd64", with("\n#define GO CALL\n\tGO AX"), "a call or a jump where"},
		"a macro that is given a call":      {"amd64", with("\n#define GO(x, y) x y\n\tGO(CALL, AX)"), "a call or a jump where"},
		"a call with no space":              {"amd64", with("CALL(AX)"), "a call or a jump where"},
		"a macro of the program's names":    {"amd64", with("\n#define S SB\n\tLEAQ os·Exit(S), AX"), "a name of the program where"},
		"a macro of numbers":                {"amd64", with("\n#define RAW BYTE\n\tRAW $0x0F; RAW $0x05"), "worked out"},
		"numbers around a label":            {"amd64", with("BYTE $0x0F; here: BYTE $0x05"), "numbers"},
		"numbers with a label between":      {"amd64", with("BYTE $0x0F\nhere:\n\tBYTE $0x05"), "numbers"},
		"numbers with no space":             {"amd64", with("BYTE$0x0F; BYTE$0x05"), "numbers"},
		"a whole one that ends as a start":  {"amd64", with("BYTE $0xF3; BYTE $0x0F; BYTE $0x12; BYTE $0xFF"), ""},
		"an AVX one that ends as a start":   {"amd64", with("BYTE $0xC4; BYTE $0xC1; BYTE $0x41; BYTE $0x6D; BYTE $0xFF"), ""},
		"AVX ones of memory":                {"amd64", with("BYTE $0xC5; BYTE $0x7A; BYTE $0x7E; BYTE $0x6E; BYTE $0x28; BYTE $0xC4; BYTE $0xC1; BYTE $0x41; BYTE $0x6D; BYTE $0xFF"), ""},
		"what follows an AVX one":           {"amd64", with("BYTE $0xC4; BYTE $0xC1; BYTE $0x41; BYTE $0x6D; BYTE $0xFF; BYTE $0xFF"), "numbers"},
		"an AVX one that is cut":            {"amd64", with("BYTE $0xC5; BYTE $0x7A; BYTE $0x7E; BYTE $0x6E; BYTE $0xC5; BYTE $0x7A; BYTE $0x7E; BYTE $0x8E; BYTE $0xFF"), "numbers"},
		"what is no AVX one on 386":         {"386", with("BYTE $0xC4; BYTE $0xC1; BYTE $0x41; BYTE $0x6D; BYTE $0xFF"), "numbers"},
		"the start of one in numbers":       {"amd64", with("\n#define A BYTE $0x0F\n#define C BYTE $0x05\n\tA\n\tC"), "numbers"},
		"arm64, a macro that is a jump":     {"arm64", map[string]string{"f.s": "#define GO B\nTEXT ·add(SB), $0-16\n\tGO (R0)\n\tRET\n"}, "a jump where"},
		"arm64, a macro named B":            {"arm64", map[string]string{"f.s": "#define B R1\nTEXT ·add(SB), $0-16\n\tADD B, R0\n\tRET\n"}, ""},
		"arm64, a macro given a register":   {"arm64", map[string]string{"f.s": "#define GO(x, y) x y\nTEXT ·add(SB), $0-16\n\tGO(MRS, CNTVCT_EL0)\n\tRET\n"}, "a register of the system where"},
		"arm64":                             {"arm64", map[string]string{"f.s": "TEXT ·add(SB), $0-16\n\tMOVD n+0(FP), R0\n\tCBZ R0, done\n\tVMOV V1.B[0], R1\n\tMRS ID_AA64PFR0_EL1, R1\n\tWORD $0x4e20d400\n\tB done\ndone:\n\tMOVD R0, ret+8(FP)\n\tRET\n"}, ""},
		"arm64, a call of the system":       {"arm64", map[string]string{"f.s": "TEXT ·add(SB), $0-16\n\tSVC\n\tRET\n"}, "SVC"},
		"arm64, one in numbers":             {"arm64", map[string]string{"f.s": "TEXT ·add(SB), $0-16\n\tWORD $0xd4000001\n\tRET\n"}, "numbers"},
		"arm64, a call in numbers":          {"arm64", map[string]string{"f.s": "TEXT ·add(SB), $0-16\n\tWORD $0xd63f0000\n\tRET\n"}, "numbers"},
		"arm64, the clock":                  {"arm64", map[string]string{"f.s": "TEXT ·add(SB), $0-16\n\tMRS CNTVCT_EL0, R0\n\tRET\n"}, "CNTVCT_EL0"},
		"arm64, a call of a register":       {"arm64", map[string]string{"f.s": "TEXT ·add(SB), $0-16\n\tBL (R0)\n\tRET\n"}, "goes to (R0)"},
	} {
		t.Run(name, func(t *testing.T) {
			a := assembled(t, tt.arch, src, tt.files)
			extent, j, effect := a.Reach("m/p", "m/p", "F")
			switch {
			case tt.says == "" && (extent != goeffect.MemoryOnly || j.Unsafe == nil || !strings.Contains(j.Unsafe.Error(), "add is written in assembly")):
				t.Errorf("got %v, %v", effect, j)
			case tt.says != "" && (extent != goeffect.Outside || !strings.Contains(effect.Error(), tt.says)):
				t.Errorf("got %v", effect)
			}
			if _, effect := a.Func("m/p", "F"); effect == nil || !strings.Contains(effect.Error(), "add is not written in Go") {
				t.Errorf("Func: %v", effect)
			}
		})
	}
	// What a function that the assembly calls does is asked too.
	if _, _, effect := assembled(t, "amd64", "import \"os\"\nfunc add(n int) int\nfunc F(n int) int { return add(n) }\nfunc goes() { os.Exit(1) }\n", with("CALL ·goes(SB)")).Reach("m/p", "m/p", "F"); effect == nil || !strings.Contains(effect.Error(), "goes uses os.Exit") {
		t.Errorf("a function that leaves: %v", effect)
	}
}

// A linkname is followed by Reach alone, to what is known.
func TestLinkname(t *testing.T) {
	for name, tt := range map[string]struct{ src, says string }{
		"a known function":             {"//go:linkname add runtime.procPin\nfunc add() int\nfunc F(n int) int { return add() }", ""},
		"one that is let be tied":      {"//go:linkname add\nfunc add(n int) int { return n }\nfunc F(n int) int { return add(n) }", ""},
		"an unknown one, not used":     {"//go:linkname exit os.runtime_beforeExit\nfunc exit(int)\nfunc F(n int) int { return n }", ""},
		"an unknown one":               {"//go:linkname exit os.runtime_beforeExit\nfunc exit(int)\nfunc F(n int) int { exit(n); return n }", "exit is tied by go:linkname to os.runtime_beforeExit"},
		"a call of the system":         {"//go:linkname call syscall.syscall\nfunc call(a uintptr) uintptr\nfunc F(n int) int { return int(call(1)) }", "syscall.syscall"},
		"a variable":                   {"//go:linkname args os.Args\nvar args []string\nfunc F(n int) int { return len(args) }", "uses args, tied by go:linkname to os.Args"},
		"what another package's is":    {"//go:linkname mine runtime.printlock\nfunc mine() {}\nfunc F(n int) int { return n }", "ties it to code that is not read"},
		"what is not there":            {"//go:linkname gone runtime.nanotime\nfunc F(n int) int { return n }", "ties it to code that is not read"},
		"one that is not of a package": {"//go:linkname add C.add\nfunc add(int) int\nfunc F(n int) int { return add(n) }", "C.add"},
	} {
		t.Run(name, func(t *testing.T) {
			a := assembled(t, "amd64", "import _ \"unsafe\"\n"+tt.src, map[string]string{"f.s": ""})
			for _, path := range []string{"m/p", "m/q"} {
				extent, _, effect := a.Reach(path, path, "F")
				if (extent == goeffect.Outside) != (tt.says != "") || extent == goeffect.Outside && !strings.Contains(effect.Error(), tt.says) {
					t.Errorf("%s: got %v, %v", path, extent, effect)
				}
				for _, fn := range []string{"F", "Alone"} {
					if _, effect := a.Func(path, fn); (path == "m/q" || fn == "F") && (effect == nil || !strings.Contains(effect.Error(), "a //go:linkname ties it to code that is not read")) {
						t.Errorf("Func of %s.%s: %v", path, fn, effect)
					}
				}
				if a.Init(path) == nil {
					t.Error("Init answers for it")
				}
			}
		})
	}
}

// Of the error a function gives it is asked what it is and what is in it, whatever
// module its type is of.
func TestReachAsksWhatIsAskedOfAnError(t *testing.T) {
	for _, method := range []string{"Is(error) bool { os.Remove(\"x\"); return false }", "As(any) bool { os.Remove(\"x\"); return false }", "Unwrap() error { os.Remove(\"x\"); return nil }"} {
		a := analyzer(t, map[string]string{
			"dep": "import \"os\"\ntype E struct{}\nfunc (E) Error() string { return \"e\" }\nfunc (E) " + method + "\nfunc Do() error { return E{} }",
			"p":   "import \"m/dep\"\nfunc F() error { return dep.Do() }",
		})
		if extent, _, effect := a.Reach("m/p", "m/p", "F"); extent != goeffect.Outside || !strings.Contains(effect.Error(), "os.Remove") {
			t.Errorf("%s: %v, %v", method, extent, effect)
		}
	}
}

// Where a program was built is told to no function.
func TestReachRefusesWhereAProgramWasBuilt(t *testing.T) {
	a := analyzer(t, map[string]string{"p": "import \"runtime/debug\"\nfunc F() string { i, _ := debug.ReadBuildInfo(); return i.String() }"})
	if extent, _, _ := a.Reach("m/p", "m/p", "F"); extent != goeffect.Outside {
		t.Errorf("got %v", extent)
	}
}

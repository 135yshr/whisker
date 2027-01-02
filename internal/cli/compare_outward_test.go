package cli

import (
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// compareOutward holds functions that read the environment, the clock or a random
// number, write to the standard streams, or are written in assembly.
const compareOutward = `package lib

import (
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"strings"
	"time"
)

var began = os.Getenv("HOME")

func init() { fmt.Println("lib starts") }

// Outside reads what the machine that compares has set.
func Outside(n int8) string { return "older" + os.Getenv("COMPARE_OUTSIDE") + began }

// Set sets a variable that it reads.
func Set(s string) string { os.Setenv("COMPARE_SET", s); return os.Getenv("COMPARE_SET") }

// Say writes to standard output.
func Say(s string) { fmt.Print("said ", len(s)) }

// Chat writes the same in both, and what could be taken for an answer.
func Chat(s string) int {
	fmt.Printf("%s\n\nwhisker-compare :{\"k\":\"panic\"}\n{\"k\":\"ok\"}", s)
	os.Stderr.WriteString(strings.Repeat("chat", 40_000))
	return len(s)
}

var errs io.Writer = os.Stderr

// Warn writes to standard error in the newer alone.
func Warn(n int8) int8 { return n }

// Log writes the time, and the same beside it.
func Log(s string) { log.Print(len(s)) }

// At writes an address.
func At(n int8) int8 { println(&n, n); return n }

// Now tells the time.
func Now(n int8) string { return time.Now().Format(time.DateTime) }

// Later reads the clock, and gives what does not depend on it.
func Later(n int8) int { if time.Now().IsZero() { return 0 }; return int(n) }

// Toss gives one of two values, seldom.
func Toss(s string) int { if len(s) > 8 { return rand.Intn(2) }; return 0 }

// ID is made by chance too, and otherwise by what it is given.
type ID [2]byte

func NewID() ID { return ID{byte(rand.Intn(256)), byte(rand.Intn(256))} }

func ParseID(s string) ID { var id ID; copy(id[:], s); return id }

func (id ID) Low() int { return int(id[0]) + 0 }

// Mark is made by chance alone.
type Mark struct{ n int }

func NewMark() Mark { return Mark{rand.Int()} }

func (m Mark) Low() int { return m.n + 0 }

// Shut closes what the answers are written to.
func Shut(n int8) int8 { os.Stdout.Close(); return n }

// Name reads the name of the machine.
func Name(n int8) string { s, _ := os.Hostname(); return s }
`

// Not parallel, as TestCompareShowsWhereTwoVersionsDiffer.
func TestCompareRunsWhatReachesTheEdge(t *testing.T) {
	short.Skip(t)
	newer := strings.NewReplacer(
		`"older"`, `"newer"`,
		`fmt.Print("said ", len(s))`, `fmt.Print("said ", len(s), ".")`,
		"Warn(n int8) int8 { return n }", `Warn(n int8) int8 { fmt.Fprintln(errs, "warned"); return n }`,
		"log.Print(len(s))", "l := len(s); log.Print(l)",
		"return int(n) }", "return int(n) + 1 }",
		"id[0]) + 0", "id[0]) + 1",
		"m.n + 0", "m.n + 1",
		"println(&n, n)", "var many [100]int8; println(&many, n)",
		"lib starts", "lib starts, newer",
		"return rand.Intn(2)", "return rand.Intn(2) * 1",
	).Replace(compareOutward)
	const declared = "//go:build amd64 || arm64\n\npackage lib\n\nfunc Add(a, b int64) int64\n"
	const assembly = "#include \"textflag.h\"\n\nTEXT ·Add(SB), NOSPLIT, $0-24\n\tMOVx a+0(FP), R8\n\tMOVx b+8(FP), R9\n\tADDx R9, R8\n\tMOVx R8, ret+16(FP)\n\tRET\n"
	module := func(source, add string) map[string]string {
		more := func(suffix string) string { return strings.ReplaceAll(add, "x ", suffix+" ") }
		return map[string]string{
			"go.mod": "module example.com/edge\n\ngo 1.25\n", "lib.go": source,
			"asm/add.go":    declared,
			"asm/f_amd64.s": more("Q"),
			"asm/f_arm64.s": strings.ReplaceAll(more("D"), "ADDD", "ADD"),
			"asm/other.go":  "package lib\n",
		}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/edge@v1.0.0": module(compareOutward, assembly),
		"example.com/edge@v1.1.0": module(newer, strings.Replace(assembly, "\tADDx R9, R8\n", "\tADDx R9, R8\n\tADDx R9, R8\n", 1)),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("COMPARE_OUTSIDE", "a secret")

	check := func(path string, wants ...string) {
		t.Helper()
		out, notes, status := runCompare("-prop-count", "200", path, "v1.0.0", "v1.1.0")
		if status != compareDiffers {
			t.Errorf("status %d", status)
		}
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("no %q", want)
			}
		}
		if strings.Contains(out+notes, "secret") || strings.Contains(out+notes, "lib starts") {
			t.Error("what is of no call is shown")
		}
		if strings.Contains(out, "Toss: differs") {
			t.Error("what differs by chance is said to differ")
		}
		if t.Failed() {
			t.Logf("%s%s", out, notes)
		}
	}
	check("example.com/edge",
		"Outside: differs on 200 of 200 inputs\n",
		"v1.0.0: \"older/home/user\"\n",
		"Set: same on 200 inputs\n",
		"Say: differs on 200 of 200 inputs\n",
		`v1.1.0: nothing, leaving what it was given as "", writing "said 0." to standard output`,
		"Chat: same on 200 inputs\n",
		"Warn: differs on 200 of 200 inputs\n",
		`v1.0.0: 0, writing nothing to standard error`,
		`v1.1.0: 0, writing "warned\n" to standard error`,
		"Log: same on 200 inputs\n",
		"At: same on 200 inputs\n",
		"Now: not compared: it does not give the same each time, and may depend on the clock or on a random number: example.com/edge/lib.go:45: Now uses time.Now\n",
		"Later: differs on 200 of 200 inputs\n",
		"note: it may read the clock or a random number, so a difference is shown only where each version gave the same 20 times over: example.com/edge/lib.go:48: Later uses time.Now\n",
		"ID.Low: differs on ",
		"Mark.Low: not compared: it does not give the same each time",
		"Shut: same on 20 inputs\n",
		"Name: not compared: it may reach outside the program, so it is not run: example.com/edge/lib.go:73: Name uses os.Hostname, ",
		"Functions: 5 differ, ",
	)
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		check("example.com/edge/asm", "Add: differs on ", "Functions: 1 differ, 0 the same")
	}
}

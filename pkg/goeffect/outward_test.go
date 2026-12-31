package goeffect_test

import (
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

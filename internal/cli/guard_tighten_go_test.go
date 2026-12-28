package cli

import (
	"strings"
	"testing"
)

const tightenedNote = "inc: contract tightened: "

// incContract is a file that imports Go, whose inc has the contract written.
func incContract(contract string) string {
	return "import go \"example.com/app/calc\"\n\nfn twice(n Int) Int { calc.double(n) }\n\nfn inc(n Int) Int\n" + contract + "{ n + 1 }\n"
}

// A contract tightened in a file that imports Go is shown to be, each program
// read with the Go of its side; a loosened one is not, nor one of which what a
// clause says is the Go's to say, nor one whose Go cannot be read.
func TestGuardTighteningWithGo(t *testing.T) {
	t.Parallel()
	const (
		gomod = "module example.com/app\n\ngo 1.27\n"
		calc  = "package calc\n\n// Max is a bound.\nconst Max = 10\n\n// Point is a point.\ntype Point struct{ X int }\n\n// Double is twice n.\nfunc Double(n int) int { return n * 2 }\n"
	)
	narrow := incContract("  requires n >= 0 && n < 100\n  ensures result > n\n")
	wide := incContract("  requires n >= 0 && n < 1000\n  ensures result > n\n")
	point := func(bound string) string {
		return "import go \"example.com/app/calc\"\n\nfn inc(p calc.Point) Int\n  requires p.x < " + bound + "\n{ 1 }\n"
	}
	cases := []struct {
		name         string
		old, new     string
		oldGo, newGo string
		tightened    bool
		want         string // in what is said, when not tightened
	}{
		{"tightened", narrow, wide, calc, calc, true, ""},
		{"tightened as the Go changed", narrow, wide, calc, strings.Replace(calc, "n * 2", "n + n", 1), true, ""},
		{"loosened", wide, narrow, calc, calc, false, "inc: requires removed or changed"},
		{"ensures loosened", incContract("  ensures result > n\n"), incContract("  ensures result >= n\n"), calc, calc, false, "inc: ensures removed or changed"},
		{
			"a clause names a Go constant that changed",
			incContract("  requires n < 100\n  ensures result <= calc.max\n"),
			incContract("  requires n < 1000\n  ensures result <= calc.max\n"),
			calc,
			strings.Replace(calc, "Max = 10", "Max = 1000", 1), false, "inc: requires removed or changed",
		},
		{
			"a clause names a Go function that changed",
			incContract("  ensures result == calc.double(n)\n"),
			incContract("  ensures result == calc.double(n) && result > n\n"),
			calc,
			strings.Replace(calc, "n * 2", "n * 3", 1), false, "inc: ensures removed or changed",
		},
		{"a parameter of a Go type", point("10"), point("100"), calc, strings.Replace(calc, "X int", "X int8", 1), false, "inc: requires removed or changed"},
		{
			"a Go alias now stands for a signed type",
			incContract("  requires n < 100\n") + "fn size() calc.Size\n  ensures result >= 1u\n{ 200u }\n",
			incContract("  requires n < 100\n") + "fn size() calc.Size\n  ensures result != 0\n{ -1 }\n",
			calc + "\ntype Size = uint\n", calc + "\ntype Size = int\n", false, "size: ensures removed or changed",
		},
		{
			"a field of a Go alias that now stands for a signed type",
			incContract("") + "type Box struct { v calc.Size }\nfn box() Box\n  ensures result.v >= 1u\n{ Box(200u) }\n",
			incContract("") + "type Box struct { v calc.Size }\nfn box() Box\n  ensures result.v != 0\n{ Box(-1) }\n",
			calc + "\ntype Size = uint\n", calc + "\ntype Size = int\n", false, "box: ensures removed or changed",
		},
		{"the Go as it was cannot be read", narrow, wide, calc + "func broken( {\n", calc, false, "the Go as it was cannot be read"},
		{"the Go cannot be read", narrow, wide, calc, calc + "func broken( {\n", false, "the Go cannot be read"},
		{
			"the Go is no longer pure",
			narrow, wide, calc,
			strings.Replace(calc, "func Double(n int) int { return n * 2 }", "var calls int\n\nfunc Double(n int) int { calls++; return n * 2 }", 1),
			false, "inc: requires removed or changed",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			needZ3(t)
			offlineGo(t)
			dir := guardRepo(t, map[string]string{"go.mod": gomod, "calc/calc.go": c.oldGo, "main.wsk": c.old})
			writeGuardFile(t, dir, "calc/calc.go", c.newGo)
			writeGuardFile(t, dir, "main.wsk", c.new)
			out, errs, code := guardIn(t, dir, "-since", "HEAD")
			if got := strings.Contains(out, tightenedNote); got != c.tightened {
				t.Errorf("tightened = %v, want %v\ncode %d\nstdout:\n%s\nstderr:\n%s", got, c.tightened, code, out, errs)
			}
			if c.tightened && code != 0 || !c.tightened && (code != 1 || !strings.Contains(out+errs, c.want)) {
				t.Errorf("code %d, want %q\nstdout:\n%s\nstderr:\n%s", code, c.want, out, errs)
			}
		})
	}
}

// So it is where the file is read with the ones it imports.
func TestGuardTighteningWithGoAcrossFiles(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	util := "import go \"strings\"\n\nfn up(a String) String { strings.toUpper(a) }\n"
	main := func(bound string) string {
		return "import \"util\"\n\nfn inc(n Int) Int\n  requires n >= 0 && n < " + bound + "\n  ensures result > n\n{ n + 1 }\n\nfn shout(a String) String { util.up(a) }\n"
	}
	dir := guardRepo(t, map[string]string{"util.wsk": util, "main.wsk": main("100")})
	writeGuardFile(t, dir, "main.wsk", main("1000"))
	if out, errs, code := guardIn(t, dir, "-since", "HEAD"); code != 0 || !strings.Contains(out, tightenedNote) {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	writeGuardFile(t, dir, "main.wsk", main("10"))
	if out, errs, code := guardIn(t, dir, "-since", "HEAD"); code != 1 || !strings.Contains(out, "inc: requires removed or changed") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

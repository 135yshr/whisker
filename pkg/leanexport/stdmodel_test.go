package leanexport_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/leanexport"
)

// [AC1] A call of a function of strings, unicode or unicode/utf8 is a call of
// its Lean model, named as Go names it. [#240] The models are the library's:
// the file imports them and defines none, and Lean takes it.
func TestACallOfAStdFunctionIsACallOfTheLibrarysModel(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"import (\n\t\"strings\"\n\t\"unicode\"\n\t\"unicode/utf8\"\n)\n\n"+
			"func Shout(s string) string { return strings.ToUpper(s) + strings.ToUpper(\"!\") }\n\n"+
			"func Find(s, sub string) int { return strings.Index(s, sub) }\n\n"+
			"func Upper(n int) bool { return unicode.IsUpper(rune(n)) }\n\n"+
			"func Width(n int) int { return utf8.RuneLen(rune(n)) }\n\n"+
			"func Halves(s string) (string, string, bool) { return strings.Cut(s, \",\") }\n",
		"import go \"strings\"\n\n"+
			"fn shout(s String) String { lib.shout(s) }\n\n"+
			"fn find(s String, sub String) Int { lib.find(s, sub) }\n\n"+
			"fn upper(n Int) Bool { lib.upper(n) }\n\n"+
			"fn width(n Int) Int { lib.width(n) }\n\n"+
			"fn first(s String) String {\n  (a, _, _) := lib.halves(s)\n  a\n}\n\n"+
			"fn has(s String, sub String) Bool { strings.contains(s, sub) }\n")
	wants(t, r,
		"def lib.Shout (s : Whisker.Bytes) : Whisker.Bytes := strings.ToUpper s ++ strings.ToUpper ([33] : Whisker.Bytes)\n",
		"def lib.Find (s : Whisker.Bytes) (sub : Whisker.Bytes) : Int64 := strings.Index s sub\n",
		"unicode.IsUpper (Int32.ofInt n.toInt)",
		"utf8.RuneLen (Int32.ofInt n.toInt)",
		"strings.Cut s ([44] : Whisker.Bytes)",
		"def has (s : Whisker.Bytes) (sub : Whisker.Bytes) : Bool := strings.Contains s sub\n",
	)
	wants(t, r, "\nimport Whisker\nimport Whisker.Std\n\nnamespace Whisker\n")
	for _, own := range []string{"\ndef strings.", "\ndef unicode.", "\ndef utf8.", "\ndef rt.", "\ntheorem strings."} {
		if strings.Contains(r.Source, own) {
			t.Errorf("the file defines a model itself (%q):\n%s", own, r.Source)
		}
	}
}

// [#240] A file that calls no model does not import them.
func TestAFileThatCallsNoModelDoesNotImportThem(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(n Int, d Int) Int { n / d }\n")
	if strings.Contains(r.Source, "Whisker.Std") {
		t.Errorf("got:\n%s", r.Source)
	}
}

// [#240] A file that declares a name of the library cannot import it, and so
// has no models: a function that calls one is left out, with the reason.
func TestAFileThatCannotImportTheLibraryCallsNoModel(t *testing.T) {
	t.Parallel()
	r := export(t, "type Bytes struct { n Int }\n\nfn f(b Bytes, s String) Int { b.n + len(upper(s)) }\n", withTheorems)
	if why := skippedFor(r, "f"); !strings.Contains(why, "which the file cannot import") {
		t.Errorf("f: %q\n%v\n%s", why, r.Skipped, r.Source)
	}
	if strings.Contains(r.Source, "import Whisker") || strings.Contains(r.Source, "strings.ToUpper") {
		t.Errorf("got:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

// [AC1] A function, or a table, handed to a function of strings or unicode is
// handed to its model where Go hands it: unicode.IsSpace by its model, a
// function of the module by its definition, and a table by its runs.
func TestAFunctionOrATableHandedToAModelIsHandedOn(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"import (\n\t\"strings\"\n\t\"unicode\"\n)\n\n"+
			"func vowel(r rune) bool { return r == 'a' || r == 'e' }\n\n"+
			"func Strip(s string) string { return strings.TrimFunc(strings.TrimFunc(s, unicode.IsSpace), vowel) }\n\n"+
			"func Up(s string) string { return strings.Map(unicode.ToUpper, s) }\n\n"+
			"func Han(n int) bool { return unicode.Is(unicode.Han, rune(n)) || unicode.In(rune(n), unicode.Latin, unicode.Greek) }\n",
		"fn strip(s String) String { lib.strip(s) }\n\nfn up(s String) String { lib.up(s) }\n\nfn han(n Int) Bool { lib.han(n) }\n")
	wants(t, r,
		"strings.TrimFunc (strings.TrimFunc s unicode.IsSpace) lib.vowel",
		"def lib.Up (s : Whisker.Bytes) : Whisker.Bytes := strings.Map unicode.ToUpper s\n",
		"unicode.Is unicode.Han (Int32.ofInt n.toInt) || unicode.In (Int32.ofInt n.toInt) [unicode.Latin, unicode.Greek]",
		"def lib.vowel (r : Int32) : Bool := r == 97 || r == 101\n",
	)
}

// [AC1] A function handed to a function of strings that can panic is refused,
// as verify refuses it: what it does wrong would be done at some rune of the
// string. So is a model where the target's int is narrower than the 64 bits
// the models are written for.
func TestAModelThatCannotBeWrittenSkipsItsCallers(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"import \"strings\"\n\nfunc odd(r rune) bool { return 10/int(r) > 1 }\n\n"+
			"func Odd(s string) int { return strings.IndexFunc(s, odd) }\n",
		"fn odd(s String) Int { lib.odd(s) }\n")
	if why := skippedFor(r, "odd"); !strings.Contains(why, "lib.Odd") {
		t.Errorf("odd: %q\n%v", why, r.Skipped)
	}
	if !slices.ContainsFunc(r.Skipped, func(s leanexport.Skipped) bool {
		return strings.Contains(s.Reason, "lib.odd given to strings.IndexFunc may panic")
	}) {
		t.Errorf("no reason names the function that may panic: %v", r.Skipped)
	}

	r = exportGoIn(t, append(os.Environ(), "GOOS=linux", "GOARCH=386"), "import \"strings\"\n\nfunc Find(s, sub string) int { return strings.Index(s, sub) }\n",
		"fn find(s String, sub String) Int { lib.find(s, sub) }\n")
	if why := skippedFor(r, "strings.Index"); !strings.Contains(why, "modeled for an int of 64 bits") {
		t.Errorf("strings.Index: %q\n%v", why, r.Skipped)
	}
	if strings.Contains(r.Source, "def strings.Index") {
		t.Errorf("the model is written:\n%s", r.Source)
	}
}

// [AC5] A call of regexp, encoding/json or time skips the function, with a
// reason that names what is not written and says it is left to an issue of
// its own.
func TestRegexpJSONAndTimeSkipTheFunctionWithAReason(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"import (\n\t\"encoding/json\"\n\t\"regexp\"\n\t\"time\"\n)\n\n"+
			"func Digits(s string) bool { return regexp.MustCompile(`^[0-9]+$`).MatchString(s) }\n\n"+
			"func Valid(s string) bool { return json.Valid([]byte(s)) }\n\n"+
			"func Day(n int) int { return int(time.Duration(n).Milliseconds()) }\n",
		"fn digits(s String) Bool { lib.digits(s) }\n\nfn valid(s String) Bool { lib.valid(s) }\n\nfn day(n Int) Int { lib.day(n) }\n")
	for _, fn := range []string{"digits", "valid", "day"} {
		if skippedFor(r, fn) == "" {
			t.Errorf("%s is not skipped: %v\n%s", fn, r.Skipped, r.Source)
		}
	}
	said := regexp.MustCompile(`^(regexp|encoding/json|json|time)\.`)
	n := 0
	for _, s := range r.Skipped {
		if said.MatchString(s.Func) || strings.Contains(s.Reason, "regexp.") || strings.Contains(s.Reason, "json.") || strings.Contains(s.Reason, "time.") {
			if strings.Contains(s.Reason, "left to an issue of its own") {
				n++
			}
		}
	}
	if n == 0 {
		t.Errorf("no reason says the model is left to an issue of its own: %v", r.Skipped)
	}
}

// [AC3] The string builtins are the models of the functions the runtime
// calls: upper is strings.ToUpper, trim strings.TrimSpace, split
// strings.Split, and so on, and what the runtime counts in runes (indexOf,
// slice, pad) the models of its own functions count in runes. replace with an
// empty string to search for, and pad wider than 2^20 either way, give
// .error .panic, as the program stops there.
func TestTheStringBuiltinsAreTheModelsOfWhatTheRuntimeCalls(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t,
		"fn up(s String) String { upper(s) }\n\n"+
			"fn low(s String) String { lower(s) }\n\n"+
			"fn bare(s String) String { trim(s) }\n\n"+
			"fn has(s String, sub String) Bool { contains(s, sub) }\n\n"+
			"fn parts(s String, sep String) List[String] { split(s, sep) }\n\n"+
			"fn glue(xs List[String], sep String) String { join(xs, sep) }\n\n"+
			"fn swap(s String, old String, new String) String { replace(s, old, new) }\n\n"+
			"fn pos(s String, sub String) Int { indexOf(s, sub) }\n\n"+
			"fn cut(s String, i Int, j Int) String { slice(s, i, j) }\n\n"+
			"fn wide(s String, n Int) String { pad(s, n) }\n",
		"def up (s : Whisker.Bytes) : Whisker.Bytes := strings.ToUpper s\n",
		"def low (s : Whisker.Bytes) : Whisker.Bytes := strings.ToLower s\n",
		"def bare (s : Whisker.Bytes) : Whisker.Bytes := strings.TrimSpace s\n",
		"def has (s : Whisker.Bytes) (sub : Whisker.Bytes) : Bool := strings.Contains s sub\n",
		"def parts (s : Whisker.Bytes) (sep : Whisker.Bytes) : List Whisker.Bytes := strings.Split s sep\n",
		"def glue (xs : List Whisker.Bytes) (sep : Whisker.Bytes) : Whisker.Bytes := strings.Join xs sep\n",
		"def swap (s : Whisker.Bytes) (old : Whisker.Bytes) (new : Whisker.Bytes) : Except Whisker.Defect Whisker.Bytes := do\n  if old = [] then .error .panic\n  pure (strings.ReplaceAll s old new)\n",
		"def pos (s : Whisker.Bytes) (sub : Whisker.Bytes) : Int := rt.IndexOf s sub\n",
		"def cut (s : Whisker.Bytes) (i : Int) (j : Int) : Whisker.Bytes := rt.Slice s i j\n",
		"def wide (s : Whisker.Bytes) (n : Int) : Except Whisker.Defect Whisker.Bytes := do\n  if n < -2 ^ 20 || n > 2 ^ 20 then .error .panic\n  pure (rt.Pad s n)\n",
	)
	leanEvals(t, r.Source,
		[2]string{"up [97, 0xc3, 0xa9, 0xff]", "[65, 195, 137, 239, 191, 189]"},
		[2]string{"bare [0xe3, 0x80, 0x80, 97, 32]", "[97]"},
		[2]string{"parts [] []", "[]"},
		[2]string{"parts [97, 97, 97] [97, 97]", "[[], [97]]"},
		[2]string{"swap [97] [] [98]", "Except.error (Whisker.Defect.panic)"},
		[2]string{"swap [97, 97, 97] [97, 97] [98]", "Except.ok [98, 97]"},
		[2]string{"pos [0xe6, 0x97, 0xa5, 0xff, 97] [97]", "2"},
		[2]string{"pos [97] [98]", "-1"},
		[2]string{"cut [0xe6, 0x97, 0xa5, 0xff, 97] 1 (-1)", "[239, 191, 189]"},
		[2]string{"wide [0xe6, 0x97, 0xa5] (-3)", "Except.ok [32, 32, 230, 151, 165]"},
		[2]string{"wide [97] (2 ^ 20 + 1)", "Except.error (Whisker.Defect.panic)"},
	)
}

// [AC4] join(split(s, sep), sep) == s, stated as a theorem, has a proof with
// the core lemmas and the lemma of the library's models, strings.Join_Split, which Lean takes resting on its own axioms alone.
func TestJoinOfSplitIsProvedWithTheModelsLemmas(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn roundTrip(s String, sep String) String\n  ensures result == s\n{\n  join(split(s, sep), sep)\n}\n",
		"theorem roundTrip_ensures_1 (s : Whisker.Bytes) (sep : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) (sep_lt : sep.length < 2 ^ 63) : roundTrip s sep == s := by sorry\n",
		"\nimport Whisker.Std\n",
	)
	proved := strings.Replace(r.Source, ":= by sorry\n", ":= by\n  simp [roundTrip, strings.Join_Split]\n", 1)
	leanTakesWhole(t, proved)
	leanAxioms(t, proved, "Whisker.roundTrip_ensures_1")
}

// leanAxioms has Lean print the axioms the declaration name of src rests on,
// when lean is on the PATH, and fails the test unless they are Lean's own.
func leanAxioms(t *testing.T, src, name string) {
	t.Helper()
	lean, err := leantest.LookLean()
	if err != nil {
		return
	}
	path := filepath.Join(t.TempDir(), "Axioms.lean")
	if err = os.WriteFile(path, []byte(src+"\n#print axioms "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(lean, path).CombinedOutput()
	m := regexp.MustCompile(`'` + regexp.QuoteMeta(name) + `' depends on axioms: \[([^\]]*)\]`).FindSubmatch(out)
	if err != nil || m == nil {
		t.Fatalf("lean does not say what %s rests on: %v\n%s", name, err, out)
	}
	for ax := range strings.SplitSeq(string(m[1]), ",") {
		if ax = strings.TrimSpace(ax); ax != "propext" && ax != "Classical.choice" && ax != "Quot.sound" {
			t.Errorf("%s rests on %s", name, ax)
		}
	}
}

// Go panics on a Repeat longer than maxAlloc of the target, which takes no
// memory to ask for, so the model stops there too.
func TestARepeatStopsWhereGoMayNotAllocateIt(t *testing.T) {
	t.Parallel()
	const lib = "import \"strings\"\n\nfunc Long(n int) int { return len(strings.Repeat(\"ab\", n)) }\n"
	const src = "fn long(n Int) Int { lib.long(n) }\n\nfn direct(s String, n Int) String { strings.repeat(s, n) }\n"
	const stops = "Except.error (Whisker.Defect.panic)"
	r := exportGo(t, lib, "import go \"strings\"\n\n"+src)
	wants(t, r, "def long ", "def direct ")
	leanEvals(t, r.Source,
		[2]string{"long 2", "Except.ok 4"},
		[2]string{"long 140737488355329", stops},
		[2]string{"long 562949953421312", stops},
		[2]string{"direct [97] 281474976710657", stops},
		[2]string{"direct [] 281474976710657", "Except.ok []"},
	)
	r = exportGoIn(t, append(os.Environ(), "GOOS=ios", "GOARCH=arm64", "CGO_ENABLED=1"), lib, "import go \"strings\"\n\n"+src)
	wants(t, r, "strings.RepeatWithin 1099511627776 ")
	leanEvals(t, r.Source,
		[2]string{"long 2", "Except.ok 4"},
		[2]string{"long 549755813889", stops},
		[2]string{"direct [97] 1099511627777", stops},
	)
}

// On WebAssembly the model stops a Repeat at 2^31 - 1 bytes, where Go goes on
// to 2^32, so a requires that reaches one is not written, as of a make.
func TestARequiresThatReachesARepeatOnWasmIsNotWritten(t *testing.T) {
	t.Parallel()
	const lib = "import \"strings\"\n\nfunc Long(n int) int { return len(strings.Repeat(\"a\", n)) }\n"
	const src = "import go \"strings\"\n\nfn viaGo(n Int) Int\n  requires lib.long(n) > 0\n  ensures true\n{ n }\n\n" +
		"fn direct(n Int) Int\n  requires strings.repeat(\"a\", n) == \"a\"\n  ensures true\n{ n }\n"
	for target, skipped := range map[[2]string]bool{{"js", "wasm"}: true, {"ios", "arm64"}: false, {"linux", "amd64"}: false} {
		r := exportGoIn(t, append(os.Environ(), "GOOS="+target[0], "GOARCH="+target[1], "CGO_ENABLED=1"), lib, src)
		why := fmt.Sprint(r.Skipped)
		if skipped && strings.Count(why, "its requires reach") != 2 || !skipped && len(r.Skipped) > 0 {
			t.Errorf("%s/%s: %s", target[0], target[1], why)
		}
	}
}

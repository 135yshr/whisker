package leanexport

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/internal/leantest"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/verify"
)

// stdInputs are the strings each model is compared with Go on, as verify
// compares its own: empty ones, ones that are not valid UTF-8 (a byte that
// starts nothing, an encoding cut short, an overlong one, a surrogate, one
// past U+10FFFF), a U+FFFD that is valid, spaces of every kind, runes whose
// case folds three ways, and matches that overlap.
var stdInputs = []string{
	"", "a", "abc", "aaa", "aa", " a b ", "\t\n x \u00a0", "\u2000x\u3000", "  ", "a,b,,c", ",",
	"ab\xffcd", "\xe2\x82", "\xe2\x82\xac", "é", "日本語", "\xed\xa0\x80", "\xf4\x90\x80\x80", "a\xc3",
	"\xc0\xaf", "\x80\x80", "\xf0\x9f\x98\x80x", "x\xf0\x9f\x98", "\ufffd", "x\ufffdy\xff", "Hello, World",
	"ǅǆǄ", "ΣΑΣ σας", "K\u212ak", "İıI", "ﬀ", "aXbXXc", "\u0085a\u0085", "a\xe2\x80\x80", "\xe2\x80\x80\xff",
	"🙂 ok", "ab", "b", "X", "XX", "@", "a@b", "@@", " A@B.c ", "\xe2\x80\x80\xe2", "a\x80\x80\x80\x80\x80b",
}

// stdSeps are what is looked for, cut at or trimmed in them: empty, a byte,
// two that overlap, runes of several bytes, a byte that is not valid UTF-8.
var stdSeps = []string{"", "a", "aa", ",", " ", "X", "é", "\xff", "\ufffd", "ab", "日", "@", " \t", "aé\xff", "\x80"}

// stdRunes are the runes given to the models of a rune: ASCII, several
// bytes, U+FFFD, and ones that are no code point.
var stdRunes = []rune{'a', 'X', ',', 'é', '日', 0xFFFD, -1, 0xD800, 0xDFFF, 0x10FFFF, 0x110000, 0, 0x1FFFFF, 0x200000, 0x7fffffff, -0x80000000, 'ǅ', 'K', '\u212a'}

// leanShow writes a Go value as Lean's Repr writes the model's: a string as
// the list of its bytes.
func leanShow(v any) string {
	switch v := v.(type) {
	case string:
		parts := make([]string, len(v))
		for i := range len(v) {
			parts[i] = strconv.Itoa(int(v[i]))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []string:
		parts := make([]string, len(v))
		for i, s := range v {
			parts[i] = leanShow(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(v))
		for i, s := range v {
			parts[i] = leanShow(s)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case runeList:
		parts := make([]string, len(v))
		for i, r := range v {
			parts[i] = leanShow(r)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case byte:
		return strconv.Itoa(int(v))
	case goPanic:
		return "panic"
	}
	return fmt.Sprint(v)
}

// runeList is a list of runes, which Lean shows in brackets.
type runeList []any

// goPanic is what a function that panics gives.
type goPanic struct{}

// leanList writes values as Lean list literals of the type typ, of a few
// hundred each: Lean's code generator gives up on a longer one.
func leanList[T any](typ string, vs []T) []string {
	var out []string
	for chunk := range slices.Chunk(vs, 300) {
		parts := make([]string, len(chunk))
		for i, v := range chunk {
			parts[i] = leanShow(v)
		}
		out = append(out, "(["+strings.Join(parts, ", ")+"] : List ("+typ+"))")
	}
	return out
}

// stdCheck is one expression of the models evaluated over inputs, and what
// Go gives on each, in order.
type stdCheck struct {
	name string
	// lean is a Lean function of the input, whose type is typ; inputs are
	// the inputs, as Lean list literals.
	lean   string
	inputs []string
	want   []string
}

// stdChecks are the comparisons of each model with Go.
func stdChecks() []stdCheck {
	var cs []stdCheck
	addOn := func(inputs []string, name, lean string, f func(s string) any) {
		c := stdCheck{name: name, lean: lean, inputs: leanList("Whisker.Bytes", inputs)}
		for _, s := range inputs {
			c.want = append(c.want, leanShow(f(s)))
		}
		cs = append(cs, c)
	}
	add := func(name, lean string, f func(s string) any) { addOn(stdInputs, name, lean, f) }
	tuple := func(vs ...any) any { return vs }
	add("TrimSpace", "strings.TrimSpace", func(s string) any { return strings.TrimSpace(s) })
	add("ToUpper", "strings.ToUpper", func(s string) any { return strings.ToUpper(s) })
	add("ToLower", "strings.ToLower", func(s string) any { return strings.ToLower(s) })
	add("ToTitle", "strings.ToTitle", func(s string) any { return strings.ToTitle(s) })
	add("Fields", "strings.Fields", func(s string) any { return strings.Fields(s) })
	add("Clone", "strings.Clone", func(s string) any { return strings.Clone(s) })
	add("ValidString", "utf8.ValidString", func(s string) any { return utf8.ValidString(s) })
	add("runes", "utf8.runes", func(s string) any {
		rs := []rune(s)
		out := []any{}
		for _, r := range rs { //nolint:staticcheck // []rune(s) itself is what the model is compared with
			out = append(out, r)
		}
		return runeList(out)
	})
	add("RuneCountInString", "utf8.RuneCountInString", func(s string) any { return utf8.RuneCountInString(s) })
	add("FullRuneInString", "utf8.FullRuneInString", func(s string) any { return utf8.FullRuneInString(s) })
	add("DecodeRuneInString", "utf8.DecodeRuneInString", func(s string) any {
		r, n := utf8.DecodeRuneInString(s)
		return tuple(r, n)
	})
	add("DecodeLastRuneInString", "utf8.DecodeLastRuneInString", func(s string) any {
		r, n := utf8.DecodeLastRuneInString(s)
		return tuple(r, n)
	})
	preds := map[string]func(rune) bool{"IsSpace": unicode.IsSpace, "IsLetter": unicode.IsLetter, "IsUpper": unicode.IsUpper}
	for _, p := range []string{"IsSpace", "IsLetter", "IsUpper"} {
		f, u := preds[p], "unicode."+p
		add("IndexFunc "+p, "fun s => strings.IndexFunc s "+u, func(s string) any { return strings.IndexFunc(s, f) })
		add("LastIndexFunc "+p, "fun s => strings.LastIndexFunc s "+u, func(s string) any { return strings.LastIndexFunc(s, f) })
		add("ContainsFunc "+p, "fun s => strings.ContainsFunc s "+u, func(s string) any { return strings.ContainsFunc(s, f) })
		add("TrimFunc "+p, "fun s => strings.TrimFunc s "+u, func(s string) any { return strings.TrimFunc(s, f) })
		add("TrimLeftFunc "+p, "fun s => strings.TrimLeftFunc s "+u, func(s string) any { return strings.TrimLeftFunc(s, f) })
		add("TrimRightFunc "+p, "fun s => strings.TrimRightFunc s "+u, func(s string) any { return strings.TrimRightFunc(s, f) })
		add("FieldsFunc "+p, "fun s => strings.FieldsFunc s "+u, func(s string) any { return strings.FieldsFunc(s, f) })
	}
	add("Map ToUpper", "strings.Map unicode.ToUpper", func(s string) any { return strings.Map(unicode.ToUpper, s) })
	add("Map SimpleFold", "strings.Map unicode.SimpleFold", func(s string) any { return strings.Map(unicode.SimpleFold, s) })
	add("Map drop", "strings.Map (fun r => if r = 97 then -1 else r)", func(s string) any {
		return strings.Map(func(r rune) rune {
			if r == 'a' {
				return -1
			}
			return r
		}, s)
	})
	repeat := func(k int) func(string) any {
		return func(s string) (out any) {
			defer func() {
				if recover() != nil {
					out = goPanic{}
				}
			}()
			return strings.Repeat(s, k)
		}
	}
	repeatLean := "fun s => match strings.Repeat s (%d) with | .ok v => (repr v).pretty 1000000 | .error _ => \"panic\""
	for _, k := range []int{0, 1, 3, -1} {
		add(fmt.Sprintf("Repeat %d", k), fmt.Sprintf(repeatLean, k), repeat(k))
	}
	// A length past what an int holds panics; one short of it is not
	// made here, by Go or by Lean.
	addOn([]string{"", "ab", "abc", "日本語"}, "Repeat big", fmt.Sprintf(repeatLean, 1<<62), repeat(1<<62))
	{
		c := stdCheck{name: "encode", lean: "utf8.encode", inputs: leanList("Int32", stdRunes)}
		d := stdCheck{name: "encodeRunes", lean: "fun r => utf8.encodeRunes [r, r]", inputs: leanList("Int32", stdRunes)}
		e := stdCheck{name: "IntToRune", lean: "fun (r : Int32) => rt.IntToRune r.toInt", inputs: leanList("Int32", stdRunes)}
		for _, r := range stdRunes {
			c.want = append(c.want, leanShow(string(r)))
			d.want = append(d.want, leanShow(string([]rune{r, r})))
			made := "none"
			if utf8.ValidRune(r) {
				made = fmt.Sprintf("some %d", r)
			}
			e.want = append(e.want, made)
		}
		cs = append(cs, c, d, e)
	}
	for _, r := range stdRunes {
		add(fmt.Sprintf("IndexRune %d", r), fmt.Sprintf("fun s => strings.IndexRune s (%d)", r), func(s string) any { return strings.IndexRune(s, r) })
		add(fmt.Sprintf("ContainsRune %d", r), fmt.Sprintf("fun s => strings.ContainsRune s (%d)", r), func(s string) any { return strings.ContainsRune(s, r) })
	}
	for _, b := range []byte{'a', ',', 0xff, 0xc3, 0x80} {
		add(fmt.Sprintf("IndexByte %d", b), fmt.Sprintf("fun s => strings.IndexByte s %d", b), func(s string) any { return strings.IndexByte(s, b) })
		add(fmt.Sprintf("LastIndexByte %d", b), fmt.Sprintf("fun s => strings.LastIndexByte s %d", b), func(s string) any { return strings.LastIndexByte(s, b) })
	}
	for _, sep := range stdSeps {
		q := leanShow(sep)
		add2 := func(name, lean string, f func(s string) any) {
			add(name+" "+strconv.Quote(sep), strings.ReplaceAll(lean, "SEP", "("+q+" : Whisker.Bytes)"), f)
		}
		add2("Contains", "fun s => strings.Contains s SEP", func(s string) any { return strings.Contains(s, sep) })
		add2("ContainsAny", "fun s => strings.ContainsAny s SEP", func(s string) any { return strings.ContainsAny(s, sep) })
		add2("HasPrefix", "fun s => strings.HasPrefix s SEP", func(s string) any { return strings.HasPrefix(s, sep) })
		add2("HasSuffix", "fun s => strings.HasSuffix s SEP", func(s string) any { return strings.HasSuffix(s, sep) })
		add2("Index", "fun s => strings.Index s SEP", func(s string) any { return strings.Index(s, sep) })
		add2("IndexAny", "fun s => strings.IndexAny s SEP", func(s string) any { return strings.IndexAny(s, sep) })
		add2("LastIndex", "fun s => strings.LastIndex s SEP", func(s string) any { return strings.LastIndex(s, sep) })
		add2("LastIndexAny", "fun s => strings.LastIndexAny s SEP", func(s string) any { return strings.LastIndexAny(s, sep) })
		add2("Count", "fun s => strings.Count s SEP", func(s string) any { return strings.Count(s, sep) })
		add2("Compare", "fun s => strings.Compare s SEP", func(s string) any { return strings.Compare(s, sep) })
		add2("Compare swapped", "fun s => strings.Compare SEP s", func(s string) any { return strings.Compare(sep, s) })
		add2("EqualFold", "fun s => strings.EqualFold s SEP", func(s string) any { return strings.EqualFold(s, sep) })
		add2("EqualFold upper", "fun s => strings.EqualFold s (strings.ToUpper s)", func(s string) any { return strings.EqualFold(s, strings.ToUpper(s)) })
		add2("Cut", "fun s => strings.Cut s SEP", func(s string) any {
			before, after, found := strings.Cut(s, sep)
			return tuple(before, after, found)
		})
		add2("CutPrefix", "fun s => strings.CutPrefix s SEP", func(s string) any {
			rest, ok := strings.CutPrefix(s, sep)
			return tuple(rest, ok)
		})
		add2("CutSuffix", "fun s => strings.CutSuffix s SEP", func(s string) any {
			rest, ok := strings.CutSuffix(s, sep)
			return tuple(rest, ok)
		})
		add2("TrimPrefix", "fun s => strings.TrimPrefix s SEP", func(s string) any { return strings.TrimPrefix(s, sep) })
		add2("TrimSuffix", "fun s => strings.TrimSuffix s SEP", func(s string) any { return strings.TrimSuffix(s, sep) })
		add2("Trim", "fun s => strings.Trim s SEP", func(s string) any { return strings.Trim(s, sep) })
		add2("TrimLeft", "fun s => strings.TrimLeft s SEP", func(s string) any { return strings.TrimLeft(s, sep) })
		add2("TrimRight", "fun s => strings.TrimRight s SEP", func(s string) any { return strings.TrimRight(s, sep) })
		add2("Split", "fun s => strings.Split s SEP", func(s string) any { return strings.Split(s, sep) })
		add2("SplitAfter", "fun s => strings.SplitAfter s SEP", func(s string) any { return strings.SplitAfter(s, sep) })
		add2("ReplaceAll", "fun s => strings.ReplaceAll s SEP [60, 62]", func(s string) any { return strings.ReplaceAll(s, sep, "<>") })
		add2("ToValidUTF8", "fun s => strings.ToValidUTF8 s SEP", func(s string) any { return strings.ToValidUTF8(s, sep) })
		add2("Join", "fun s => strings.Join (strings.Split s [44]) SEP", func(s string) any { return strings.Join(strings.Split(s, ","), sep) })
		for _, n := range []int{-1, 0, 1, 2, 3} {
			add2(fmt.Sprintf("SplitN %d", n), fmt.Sprintf("fun s => strings.SplitN s SEP (%d)", n), func(s string) any { return strings.SplitN(s, sep, n) })
			add2(fmt.Sprintf("SplitAfterN %d", n), fmt.Sprintf("fun s => strings.SplitAfterN s SEP (%d)", n), func(s string) any { return strings.SplitAfterN(s, sep, n) })
			add2(fmt.Sprintf("Replace %d", n), fmt.Sprintf("fun s => strings.Replace s SEP [195, 169] (%d)", n), func(s string) any { return strings.Replace(s, sep, "é", n) })
		}
	}
	return cs
}

// runeChecks compare the models of the unicode package, and those of
// unicode/utf8 of a rune, with Go, at the edges of each run the model is made
// of, where a model that is off by one would differ, and at runes that are
// no code point.
func runeChecks(t *testing.T) []stdCheck {
	var cs []stdCheck
	add := func(name, lean string, runes []rune, f func(r rune) any) {
		c := stdCheck{name: name, lean: lean, inputs: leanList("Int32", runes)}
		for _, r := range runes {
			c.want = append(c.want, leanShow(f(r)))
		}
		cs = append(cs, c)
	}
	edges := func(runs []int64) []rune {
		out := append([]rune{}, stdRunes...)
		for _, n := range runs {
			out = append(out, rune(n-1), rune(n), rune(n+1))
		}
		return out
	}
	classes := map[string]func(rune) bool{
		"IsControl": unicode.IsControl, "IsDigit": unicode.IsDigit, "IsGraphic": unicode.IsGraphic,
		"IsLetter": unicode.IsLetter, "IsLower": unicode.IsLower, "IsMark": unicode.IsMark,
		"IsNumber": unicode.IsNumber, "IsPrint": unicode.IsPrint, "IsPunct": unicode.IsPunct,
		"IsSpace": unicode.IsSpace, "IsSymbol": unicode.IsSymbol, "IsTitle": unicode.IsTitle,
		"IsUpper": unicode.IsUpper,
	}
	for _, name := range goreader.StdNames("unicode") {
		f, ok := classes[name]
		if !ok {
			continue
		}
		runs, ok := verify.UnicodeRuns(name)
		if !ok {
			t.Fatalf("verify has no runs of %s", name)
		}
		var ns []int64
		for _, r := range runs {
			ns = append(ns, int64(r))
		}
		add(name, "unicode."+name, edges(ns), func(r rune) any { return f(r) })
	}
	mappings := map[string]func(rune) rune{
		"SimpleFold": unicode.SimpleFold, "ToLower": unicode.ToLower, "ToTitle": unicode.ToTitle, "ToUpper": unicode.ToUpper,
	}
	for name, f := range mappings {
		segs, ok := verify.UnicodeCaseRuns(name)
		if !ok {
			t.Fatalf("verify has no runs of %s", name)
		}
		var ns []int64
		for i := 0; i < len(segs); i += 4 {
			ns = append(ns, int64(segs[i]), int64(segs[i+1]))
		}
		add(name, "unicode."+name, edges(ns), func(r rune) any { return f(r) })
	}
	for _, c := range []int{-1, 0, 1, 2, 3} {
		add(fmt.Sprintf("To %d", c), fmt.Sprintf("unicode.To (%d)", c), stdRunes, func(r rune) any { return unicode.To(c, r) })
	}
	tables := map[string]*unicode.RangeTable{"Han": unicode.Han, "Latin": unicode.Latin, "Greek": unicode.Greek, "L": unicode.L, "Letter": unicode.Letter}
	for name, tab := range tables {
		runs, ok := verify.UnicodeRuns("table " + name)
		if !ok {
			t.Fatalf("verify has no runs of the table %s", name)
		}
		var ns []int64
		for _, r := range runs {
			ns = append(ns, int64(r))
		}
		add("Is "+name, "unicode.Is unicode."+name, edges(ns), func(r rune) any { return unicode.Is(tab, r) })
	}
	add("In Latin Greek", "fun r => unicode.In r [unicode.Latin, unicode.Greek]", stdRunes, func(r rune) any { return unicode.In(r, unicode.Latin, unicode.Greek) })
	add("In", "fun r => unicode.In r []", stdRunes, func(r rune) any { return unicode.In(r) })
	add("IsOneOf", "unicode.IsOneOf [unicode.Han, unicode.Greek]", stdRunes, func(r rune) any { return unicode.IsOneOf([]*unicode.RangeTable{unicode.Han, unicode.Greek}, r) })
	add("RuneLen", "utf8.RuneLen", stdRunes, func(r rune) any { return utf8.RuneLen(r) })
	add("ValidRune", "utf8.ValidRune", stdRunes, func(r rune) any { return utf8.ValidRune(r) })
	var bytes []byte
	for b := range 256 {
		bytes = append(bytes, byte(b))
	}
	c := stdCheck{name: "RuneStart", lean: "utf8.RuneStart", inputs: leanList("UInt8", bytes)}
	for _, b := range bytes {
		c.want = append(c.want, leanShow(utf8.RuneStart(b)))
	}
	cs = append(cs, c)
	return cs
}

// [AC2] Each model gives what Go gives, on strings that are not valid UTF-8,
// empty strings and separators, and matches that overlap, and the models of
// a rune at the edges of each run of the unicode package's tables: Lean
// evaluates every model on every input, in one file, and each line it
// prints is held to Go's.
func TestTheModelsAreGos(t *testing.T) {
	t.Parallel()
	lean, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	checks := stdChecks()
	ofStrings := len(checks)
	checks = append(checks, runeChecks(t)...)
	checks = append(checks, convChecks()...)
	// Every function of strings, unicode and unicode/utf8 that verify
	// models, and that takes no slice of bytes, is compared.
	compared := map[string]bool{}
	for _, c := range checks {
		name, _, _ := strings.Cut(c.name, " ")
		compared[name] = true
	}
	for _, pkg := range []string{"strings", "unicode", "unicode/utf8"} {
		for _, name := range goreader.StdNames(pkg) {
			if _, ok := stdModels[stdPkgName(pkg)+"."+name]; !ok {
				if !bytesOnly(pkg, name) {
					t.Errorf("%s.%s is modeled by verify and has no Lean model", pkg, name)
				}
				continue
			}
			if !compared[name] {
				t.Errorf("%s.%s has a Lean model that is not compared with Go", pkg, name)
			}
		}
	}
	// The checks are shared between two files, each evaluated by a Lean of
	// its own, at once: those of strings and those of runes.
	parts := [][]int{nil, nil}
	for i := range checks {
		k := 0
		if i >= ofStrings {
			k = 1
		}
		parts[k] = append(parts[k], i)
	}
	srcs := make([]string, len(parts))
	for k, part := range parts {
		srcs[k] = modelsSource(checks, part)
	}
	if !slices.ContainsFunc(srcs, func(src string) bool { return strings.Contains(src, "(fun v => v) ((fun s => match strings.Repeat") }) {
		t.Fatal("the evaluations of strings.Repeat are not written as strings")
	}
	for k, src := range srcs {
		t.Run(fmt.Sprintf("file %d", k+1), func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "Models.lean")
			if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(lean, path).CombinedOutput()
			if err != nil || strings.Contains(string(out), "error") {
				t.Fatalf("lean refuses the models: %v\n%s", err, errorLines(string(out)))
			}
			got := map[int][]string{}
			sc := bufio.NewScanner(strings.NewReader(string(out)))
			sc.Buffer(make([]byte, 1<<20), 1<<24)
			for sc.Scan() {
				n, rest, ok := strings.Cut(sc.Text(), " ")
				i, err := strconv.Atoi(n)
				if !ok || err != nil {
					continue
				}
				got[i] = append(got[i], rest)
			}
			for _, i := range parts[k] {
				c := checks[i]
				if len(got[i]) != len(c.want) {
					t.Errorf("%s: Lean gave %d values for %d inputs", c.name, len(got[i]), len(c.want))
					continue
				}
				for j, w := range c.want {
					if got[i][j] != w {
						t.Errorf("%s on input %d: Go gives %s, the model %s", c.name, j, w, got[i][j])
						break
					}
				}
			}
		})
	}
}

// modelsSource is a Lean file that evaluates the checks of the indexes part
// on every input, with the library's models: it prints each value on a line
// of its own, after the index of its check.
func modelsSource(checks []stdCheck, part []int) string {
	// The models are the library's, on Lean's path (see TestMain).
	var b strings.Builder
	b.WriteString("import Whisker.Std\n\nnamespace Whisker\n")
	// Each list of inputs is defined once, and named where it is evaluated
	// on: most are the strings, which every model of a string is evaluated
	// on.
	inputName := map[string]string{}
	for _, i := range part {
		for _, in := range checks[i].inputs {
			if _, ok := inputName[in]; !ok {
				inputName[in] = fmt.Sprintf("input%d", len(inputName))
				fmt.Fprintf(&b, "\ndef %s := %s\n", inputName[in], in)
			}
		}
	}
	// An evaluation is compiled before it runs, which takes longer than
	// running it: so one evaluates many models.
	var loops []string
	for _, i := range part {
		for _, in := range checks[i].inputs {
			loops = append(loops, fmt.Sprintf("  for x in %s do\n    IO.println (\"%d \" ++ (fun v => (repr v).pretty 1000000) ((%s) x))\n", inputName[in], i, checks[i].lean))
		}
	}
	for chunk := range slices.Chunk(loops, 40) {
		b.WriteString("\n#eval show IO Unit from do\n" + strings.Join(chunk, ""))
	}
	b.WriteString("\nend Whisker\n")
	return strings.ReplaceAll(b.String(), "(repr v).pretty 1000000) ((fun s => match", "v) ((fun s => match")
}

// bytesOnly reports whether the function of unicode/utf8 takes or gives a
// slice of bytes, which goreader reads with no model, as verify has none.
func bytesOnly(pkg, name string) bool {
	if pkg != "unicode/utf8" {
		return false
	}
	switch name {
	case "DecodeRune", "DecodeLastRune", "RuneCount", "Valid", "FullRune", "AppendRune", "EncodeRune":
		return true
	}
	return false
}

// errorLines answers the lines of what Lean says that are not a value
// evaluated, the errors among them.
func errorLines(s string) string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		n, _, _ := strings.Cut(line, " ")
		if _, err := strconv.Atoi(n); err != nil {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

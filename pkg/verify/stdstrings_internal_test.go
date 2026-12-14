package verify

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
)

// stdInputs are the strings each model is compared with Go on: empty ones,
// ones that are not valid UTF-8 (a byte that starts nothing, an encoding cut
// short, an overlong one, a surrogate, one past U+10FFFF), a U+FFFD that is
// valid, spaces of every kind, runes whose case folds three ways, and
// matches that overlap.
var stdInputs = []string{
	"", "a", "abc", "aaa", "aa", " a b ", "\t\n x \u00a0", "\u2000x\u3000", "  ", "a,b,,c", ",",
	"ab\xffcd", "\xe2\x82", "\xe2\x82\xac", "é", "日本語", "\xed\xa0\x80", "\xf4\x90\x80\x80", "a\xc3",
	"\xc0\xaf", "\x80\x80", "\xf0\x9f\x98\x80x", "x\xf0\x9f\x98", "\ufffd", "x\ufffdy\xff", "Hello, World",
	"ǅǆǄ", "ΣΑΣ σας", "K\u212ak", "İıI", "ﬀ", "aXbXXc", "\u0085a\u0085", "a\xe2\x80\x80", "\xe2\x80\x80\xff",
	"🙂 ok", "ab", "b", "X", "XX", "@", "a@b", "@@", " A@B.c ",
}

// stdSeps are what is looked for, cut at or trimmed in them: empty, a byte,
// two that overlap, runes of several bytes, a byte that is not valid UTF-8.
var stdSeps = []string{"", "a", "aa", ",", " ", "X", "é", "\xff", "\ufffd", "ab", "日", "@", " \t", "aé\xff"}

type stdCase struct {
	args []any
	want []any
}

// stdFuncs are the functions of strings and unicode/utf8 compared, each run
// by Go on its arguments.
func stdCases() map[string][]stdCase {
	m := map[string][]stdCase{}
	add := func(name string, args []any, want ...any) { m[name] = append(m[name], stdCase{args, want}) }
	for _, s := range stdInputs {
		add("TrimSpace", []any{s}, strings.TrimSpace(s))
		add("ToUpper", []any{s}, strings.ToUpper(s))
		add("ToLower", []any{s}, strings.ToLower(s))
		add("ToTitle", []any{s}, strings.ToTitle(s))
		add("Fields", []any{s}, strings.Fields(s))
		add("Clone", []any{s}, strings.Clone(s))
		add("ValidString", []any{s}, utf8.ValidString(s))
		add("RuneCountInString", []any{s}, utf8.RuneCountInString(s))
		add("FullRuneInString", []any{s}, utf8.FullRuneInString(s))
		r, n := utf8.DecodeRuneInString(s)
		add("DecodeRuneInString", []any{s}, r, n)
		r, n = utf8.DecodeLastRuneInString(s)
		add("DecodeLastRuneInString", []any{s}, r, n)
		for _, f := range []string{"IsSpace", "IsLetter", "IsUpper"} {
			p := map[string]func(rune) bool{"IsSpace": unicode.IsSpace, "IsLetter": unicode.IsLetter, "IsUpper": unicode.IsUpper}[f]
			fa := []any{s, goreader.StdFunc{Unicode: f}}
			add("IndexFunc", fa, strings.IndexFunc(s, p))
			add("LastIndexFunc", fa, strings.LastIndexFunc(s, p))
			add("ContainsFunc", fa, strings.ContainsFunc(s, p))
			add("TrimFunc", fa, strings.TrimFunc(s, p))
			add("TrimLeftFunc", fa, strings.TrimLeftFunc(s, p))
			add("TrimRightFunc", fa, strings.TrimRightFunc(s, p))
			add("FieldsFunc", fa, strings.FieldsFunc(s, p))
		}
		for _, f := range []string{"ToUpper", "SimpleFold"} {
			p := map[string]func(rune) rune{"ToUpper": unicode.ToUpper, "SimpleFold": unicode.SimpleFold}[f]
			add("Map", []any{s, goreader.StdFunc{Unicode: f}}, strings.Map(p, s))
		}
		for _, k := range []int{0, 1, 3} {
			add("Repeat", []any{s, k}, strings.Repeat(s, k))
		}
		for _, r := range []rune{'a', 'X', ',', 'é', '日', 0xFFFD, -1, 0xD800, 0x110000, 0} {
			add("IndexRune", []any{s, r}, strings.IndexRune(s, r))
			add("ContainsRune", []any{s, r}, strings.ContainsRune(s, r))
		}
		for _, b := range []byte{'a', ',', 0xff, 0xc3} {
			add("IndexByte", []any{s, b}, strings.IndexByte(s, b))
			add("LastIndexByte", []any{s, b}, strings.LastIndexByte(s, b))
		}
		for _, sep := range stdSeps {
			p := []any{s, sep}
			add("Contains", p, strings.Contains(s, sep))
			add("ContainsAny", p, strings.ContainsAny(s, sep))
			add("HasPrefix", p, strings.HasPrefix(s, sep))
			add("HasSuffix", p, strings.HasSuffix(s, sep))
			add("Index", p, strings.Index(s, sep))
			add("IndexAny", p, strings.IndexAny(s, sep))
			add("LastIndex", p, strings.LastIndex(s, sep))
			add("LastIndexAny", p, strings.LastIndexAny(s, sep))
			add("Count", p, strings.Count(s, sep))
			add("Compare", p, strings.Compare(s, sep))
			add("EqualFold", p, strings.EqualFold(s, sep))
			before, after, found := strings.Cut(s, sep)
			add("Cut", p, before, after, found)
			rest, ok := strings.CutPrefix(s, sep)
			add("CutPrefix", p, rest, ok)
			rest, ok = strings.CutSuffix(s, sep)
			add("CutSuffix", p, rest, ok)
			add("TrimPrefix", p, strings.TrimPrefix(s, sep))
			add("TrimSuffix", p, strings.TrimSuffix(s, sep))
			add("Trim", p, strings.Trim(s, sep))
			add("TrimLeft", p, strings.TrimLeft(s, sep))
			add("TrimRight", p, strings.TrimRight(s, sep))
			add("Split", p, strings.Split(s, sep))
			add("SplitAfter", p, strings.SplitAfter(s, sep))
			add("ReplaceAll", []any{s, sep, "<>"}, strings.ReplaceAll(s, sep, "<>"))
			add("ToValidUTF8", p, strings.ToValidUTF8(s, sep))
			for _, n := range []int{-1, 0, 1, 2} {
				add("SplitN", []any{s, sep, n}, strings.SplitN(s, sep, n))
				add("SplitAfterN", []any{s, sep, n}, strings.SplitAfterN(s, sep, n))
				add("Replace", []any{s, sep, "é", n}, strings.Replace(s, sep, "é", n))
			}
			add("Join", []any{strings.Split(s, ","), sep}, strings.Join(strings.Split(s, ","), sep))
		}
	}
	return m
}

// The model of each function of strings and unicode/utf8 gives what the
// function does, on every input of stdCases.
func TestTheStdModelsAreGos(t *testing.T) {
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	cases := stdCases()
	pkgOf := func(name string) string {
		if goreader.IsStd("unicode/utf8", name) {
			return "unicode/utf8"
		}
		return "strings"
	}
	names := slices.Sorted(func(yield func(string) bool) {
		for k := range cases {
			if !yield(k) {
				return
			}
		}
	})
	for _, name := range goreader.StdNames("strings") {
		if _, ok := cases[name]; !ok {
			t.Errorf("strings.%s is modeled and not compared with Go", name)
		}
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for _, name := range names {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			compareStd(t, z3, pkgOf(name), name, cases[name])
		})
	}
	wg.Wait()
}

// compareStd evaluates the model of pkg.name on every case, in one script,
// and compares each with what Go gives.
func compareStd(t *testing.T, z3, pkg, name string, cases []stdCase) {
	tr := &translator{
		bodies: map[string]int{}, measure: -1, goMeasure: -1,
		prog: map[string]*ast.FuncStmt{}, pc: "true", assume: -1,
		names: map[string]int{}, applied: map[string]string{},
		used: map[string]bool{"result": true}, active: map[string]bool{},
		declared: map[string]bool{}, constVals: map[string]*val{},
		reading: map[string]bool{},
	}
	fr := &goFrame{f: &goreader.Func{Qualified: "test"}}
	var terms []string
	var results [][]sort
	for _, c := range cases {
		e := &goreader.Std{Pkg: pkg, Name: name}
		var args []val
		for _, a := range c.args {
			switch a := a.(type) {
			case string:
				tr.usesStrings = true
				args = append(args, val{term: stringLit(a), sort: stringSort})
			case int:
				args = append(args, val{term: bvLit(int64(a), goInt), sort: goInt})
			case rune:
				args = append(args, val{term: bvLit(int64(a), goRune), sort: goRune})
			case byte:
				args = append(args, val{term: bvLit(int64(a), goByte), sort: goByte})
			case []string:
				tr.need(stringList)
				l := nilOf(stringList)
				for i := len(a) - 1; i >= 0; i-- {
					l = fmt.Sprintf("(cons_%s %s %s)", stringList.smt(), stringLit(a[i]), l)
				}
				args = append(args, val{term: l, sort: stringList})
			case goreader.StdFunc:
				e.Funcs = append(e.Funcs, a)
			}
		}
		var res []sort
		for _, w := range c.want {
			res = append(res, map[string]sort{"string": stringSort, "int": goInt, "int32": goRune, "bool": boolSort, "[]string": stringList}[fmt.Sprintf("%T", w)])
		}
		var got []string
		var err error
		if pkg == "strings" {
			got, err = tr.stdStrings(fr, e, args, res)
		} else {
			got, err = tr.stdUTF8(e, args, res)
		}
		if err != nil {
			t.Errorf("%s.%s: %v", pkg, name, err)
			return
		}
		terms = append(terms, got...)
		results = append(results, res)
	}
	head := tr.head(name, "compared with Go", nil, nil)
	head = strings.Replace(head, byteAtDecl, byteAtDef, 1)
	script := head + "(check-sat)\n(get-value (" + strings.Join(terms, " ") + "))\n"
	if dump := os.Getenv("STD_DUMP"); dump != "" && dump == name {
		_ = os.WriteFile("/tmp/claude-0/s/181640467721/scratchpad/dbg/std_"+name+".smt2", []byte(script), 0o644)
	}
	out, err := exec.Command(z3, "-in", "-T:60").CombinedOutput()
	_ = out
	cmd := exec.Command(z3, "-in", "-T:60")
	cmd.Stdin = strings.NewReader(script)
	out, err = cmd.CombinedOutput()
	answers := readSexps(string(out))
	if err != nil || len(answers) != 2 || answers[0].atom != "sat" || len(answers[1].list) != len(terms) {
		t.Errorf("%s.%s: z3 answered %v:\n%s", pkg, name, err, firstLines(string(out), 5))
		return
	}
	k := 0
	for i, c := range cases {
		for j, w := range c.want {
			v := answers[1].list[k].list[1]
			k++
			got, ok := stdValue(v, results[i][j])
			if !ok || !stdEqual(got, w) {
				t.Errorf("%s.%s(%s) result %d: Go gives %#v, the model %#v (%v)", pkg, name, showArgs(c.args), j+1, w, got, v)
			}
		}
	}
}

func showArgs(args []any) string {
	var parts []string
	for _, a := range args {
		parts = append(parts, fmt.Sprintf("%#v", a))
	}
	return strings.Join(parts, ", ")
}

// stdValue reads a value the solver gives, of the sort s.
func stdValue(v sexp, s sort) (any, bool) {
	v = unlet(v, nil)
	switch {
	case s.isStr:
		return stringValue(v)
	case s.isBool:
		return v.atom == "true", v.isAtom() && (v.atom == "true" || v.atom == "false")
	case s.isList():
		var out []string
		for !v.isAtom() && len(v.list) == 3 {
			e, ok := stringValue(v.list[1])
			if !ok {
				return nil, false
			}
			out = append(out, e)
			v = v.list[2]
		}
		return out, v.isAtom() && strings.HasPrefix(v.atom, "nil_")
	}
	n, ok := bvValue(v)
	if !ok {
		return nil, false
	}
	if s.bits == 32 {
		return rune(int32(uint32(n))), true
	}
	return int(int64(n)), true
}

// bvValue reads a bit vector the solver gives, #x… or #b….
func bvValue(v sexp) (uint64, bool) {
	var n uint64
	switch {
	case strings.HasPrefix(v.atom, "#x"):
		_, err := fmt.Sscanf(v.atom[2:], "%x", &n)
		return n, err == nil
	case strings.HasPrefix(v.atom, "#b"):
		for _, c := range v.atom[2:] {
			n = n<<1 | uint64(c-'0')
		}
		return n, true
	}
	return 0, false
}

func stdEqual(got, want any) bool {
	switch w := want.(type) {
	case []string:
		g, ok := got.([]string)
		return ok && slices.Equal(g, w)
	}
	return got == want
}

// unlet replaces the names a let binds in v by what they are bound to.
func unlet(v sexp, env map[string]sexp) sexp {
	if v.isAtom() {
		if b, ok := env[v.atom]; ok {
			return b
		}
		return v
	}
	if len(v.list) == 3 && v.list[0].atom == "let" {
		inner := map[string]sexp{}
		for k, b := range env {
			inner[k] = b
		}
		for _, b := range v.list[1].list {
			inner[b.list[0].atom] = unlet(b.list[1], env)
		}
		return unlet(v.list[2], inner)
	}
	out := sexp{list: make([]sexp, len(v.list))}
	for i, e := range v.list {
		out.list[i] = unlet(e, env)
	}
	return out
}

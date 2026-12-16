package verify

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A match of a regular expression of the regexp package with a constant
// pattern (see goreader/regexp.go) is translated from the pattern as
// regexp/syntax parses it, the way regexp.Compile does, in one of three ways,
// each of them what Go's matching does, exactly:
//
//   - A pattern whose classes and literals hold only ASCII, and whose only
//     assertions are ^ (\A) at the start of an alternative and $ (\z) at its
//     end, is a regular expression of the solver's over the bytes of the
//     string (str.in_re), which the solver decides quickly. Go matches the
//     runes it decodes, but an ASCII byte is always a rune of its own, and a
//     byte above it never decodes to an ASCII rune, so the two match the
//     same strings; an alternative not anchored at an end may begin, or end,
//     anywhere, re.all on that side.
//   - A pattern that is ^C+$ or ^C*$, of one class C, is said of the runes of
//     the string as Go decodes them (a byte that is not UTF-8 is U+FFFD of one
//     byte): every rune is in C, and with + there is one. The quantifier is
//     over the index of the runes, as a search loop's is (see goloop.go), so
//     the solver compares it with a loop over the string.
//   - Any other pattern is its program, as syntax.Compile makes it, run over
//     the runes of the string as a set of states, by a function defined by
//     recursion over them (rx_N): at each position the states the program
//     can be in, closed over the instructions that consume nothing under
//     what holds there (the start or end of the text or of a line, a word
//     boundary, as Go's EmptyOpContext says), and the start state added at
//     every position, since a match may begin at any. The match is found
//     when the closure holds the instruction Match.
//
// The classes are worked out by regexp/syntax from the unicode package of
// this binary: where one holds a rune above ASCII, or a literal folds case,
// the proof rests on the Unicode tables, and is refused when they are not
// the tables of the models of the unicode package (unicodeVersion).
//
// A pattern anchored at both ends, whose classes do not hold U+FFFD, matches
// only valid UTF-8 whose every rune is in a class. When each of those runes is
// left as it is by a case mapping of strings (strings.ToUpper and its kin),
// the mapping of a string that matches is the string itself: said of each
// string matched, where the script maps strings (see regexpMapInstances).

// maxRegexpInsts is the most instructions a program run as states is
// translated for.
const maxRegexpInsts = 128

// regexpSamplesTried is how many strings made from a pattern are tried as
// inputs for a counterexample: two at random, one of the fewest repetitions
// and one of the most.
const regexpSamplesTried = 4

// regexpMatched is a string matched with a pattern: x, the match m, and the
// case mappings (u_ToUpper and its kin) that leave each string the pattern
// matches as it is.
type regexpMatched struct {
	x, m  string
	fixed []string
}

// stdRegexp translates MatchString or Match, of a Regexp or of the package.
func (t *translator) stdRegexp(e *goreader.Std, args []val, res []sort) ([]string, error) {
	if e.Name != "MatchString" && e.Name != "Match" || len(args) != 1 {
		return nil, unsup("%s: regexp.%s is not modeled", e.At, e.Name)
	}
	x := args[0]
	switch {
	case e.Name == "MatchString" && x.sort.isStr:
	case e.Name == "Match" && x.sort.isList() && x.sort.elem.bits == 8 && !x.sort.elem.signed:
		x = t.bytesString(x)
	default:
		return nil, unsup("%s: regexp.%s is given a value of an unexpected sort", e.At, e.Name)
	}
	m, err := t.regexpMatch(e, x)
	if err != nil {
		return nil, err
	}
	terms := []string{m}
	if len(res) == 2 {
		// regexp.MatchString(pattern, s): the pattern compiles (the reader
		// saw to it), so the error is nil.
		if !res[1].equal(errorSort) {
			return nil, unsup("%s: regexp.%s gives an unexpected result", e.At, e.Name)
		}
		t.need(errorSort)
		terms = append(terms, nilError)
	}
	return terms, nil
}

// bytesString is the string of the bytes of the list x.
func (t *translator) bytesString(x val) val {
	name := "str_of_" + x.sort.smt()
	if !t.declared[name] {
		t.declared[name] = true
		t.usesStrings = true
		t.funs = append(t.funs, fmt.Sprintf(
			"(define-fun-rec %s ((l %s)) String (ite %s \"\" (str.++ (str.from_code (bv2nat %s)) (%s %s))))",
			name, x.sort.smt(), isNil(x.sort, "l"), hd(x.sort, "l"), name, tl(x.sort, "l")))
	}
	return val{term: fmt.Sprintf("(%s %s)", name, x.term), sort: stringSort}
}

// regexpMatch is whether the pattern of e matches the string x.
func (t *translator) regexpMatch(e *goreader.Std, x val) (string, error) {
	re, err := syntax.Parse(e.Pattern, syntax.Perl)
	if err != nil {
		return "", unsup("%s: the pattern %q does not compile: %v", e.At, e.Pattern, err)
	}
	re = re.Simplify()
	prog, err := syntax.Compile(re)
	if err != nil {
		return "", unsup("%s: the pattern %q does not compile: %v", e.At, e.Pattern, err)
	}
	if regexpTables(re) {
		if unicode.Version != unicodeVersion {
			return "", unsup("%s: the classes of the pattern %q are of Unicode %s, and the models of the unicode package of Unicode %s", e.At, e.Pattern, unicode.Version, unicodeVersion)
		}
		t.unicode = true
	}
	var m string
	if b, ok := regexpBytes(re); ok {
		m = fmt.Sprintf("(str.in_re %s %s)", x.term, b)
		// What the solver finds slowly of a regular expression, where the
		// string is also taken apart as bytes, is said of it as numbers.
		if f := regexpFacts(re, x.term); f != "" {
			t.assumptions = append(t.assumptions, fmt.Sprintf("(=> %s %s)", m, f))
		}
	} else if c, plus, ok := regexpRunsOf(re); ok {
		m = t.regexpAll(x, c, plus)
	} else {
		m, err = t.regexpProg(e, prog, x)
		if err != nil {
			return "", err
		}
	}
	// A few strings the pattern matches are inputs tried for a
	// counterexample (see candidateStrings).
	seed := sha256.Sum256([]byte(e.Pattern))
	rng := rand.New(rand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), 120))
	for i := range regexpSamplesTried {
		if c, ok := regexpSampleOf(re, rng, i-2); ok && !slices.Contains(t.regexpSamples, c) {
			t.regexpSamples = append(t.regexpSamples, c)
		}
	}
	if regexpAnchored(re) {
		set := regexpUnion(re)
		if !set.has(utf8.RuneError) {
			var fixed []string
			for g := range caseMaps {
				if set.fixedBy(strings.TrimPrefix(g, "u_")) {
					fixed = append(fixed, g)
				}
			}
			slices.Sort(fixed)
			if len(fixed) > 0 {
				t.regexpMatched = append(t.regexpMatched, regexpMatched{x: x.term, m: m, fixed: fixed})
			}
		}
	}
	return m, nil
}

// regexpMapInstances says, of each string matched with a pattern anchored at
// both ends, that a case mapping of strings the script uses, which leaves
// every rune of its classes as it is, leaves the string as it is where it
// matches.
func (t *translator) regexpMapInstances() []string {
	var out []string
	for _, r := range t.regexpMatched {
		for _, g := range r.fixed {
			if t.declared["strings_by "+g] {
				out = append(out, fmt.Sprintf("(=> %s (= (s_map_%s %s (_ bv0 64)) %s))", r.m, g, r.x, r.x))
			}
		}
	}
	return out
}

// runeSet is a set of runes, as ranges lo, hi, lo, hi ... in order, which do
// not touch.
type runeSet []rune

// setOf is the set of runes the rune instruction or the node of a pattern
// matches: a class, any rune, or a literal rune and, where it folds case, the
// runes it folds to.
func setOf(op syntax.Op, runes []rune, fold bool) runeSet {
	switch op {
	case syntax.OpAnyChar:
		return runeSet{0, unicode.MaxRune}
	case syntax.OpAnyCharNotNL:
		return runeSet{0, '\n' - 1, '\n' + 1, unicode.MaxRune}
	case syntax.OpCharClass:
		return normalize(runes)
	case syntax.OpLiteral:
		var rs []rune
		for _, r := range runes {
			rs = append(rs, r, r)
			if fold {
				for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
					rs = append(rs, f, f)
				}
			}
		}
		return normalize(rs)
	}
	return nil
}

// normalize sorts the ranges rs and joins those that touch.
func normalize(rs []rune) runeSet {
	type rng struct{ lo, hi rune }
	var ranges []rng
	for i := 0; i+1 < len(rs); i += 2 {
		ranges = append(ranges, rng{rs[i], rs[i+1]})
	}
	slices.SortFunc(ranges, func(a, b rng) int { return int(a.lo) - int(b.lo) })
	var out runeSet
	for _, r := range ranges {
		if n := len(out); n > 0 && r.lo <= out[n-1]+1 {
			out[n-1] = max(out[n-1], r.hi)
			continue
		}
		out = append(out, r.lo, r.hi)
	}
	return out
}

func (s runeSet) has(r rune) bool {
	for i := 0; i < len(s); i += 2 {
		if s[i] <= r && r <= s[i+1] {
			return true
		}
	}
	return false
}

// ascii reports whether every rune of s is ASCII.
func (s runeSet) ascii() bool {
	return len(s) == 0 || s[len(s)-1] < utf8.RuneSelf
}

// fixedBy reports whether the case mapping name (ToUpper, say), as the models
// have it, leaves every rune of s as it is.
func (s runeSet) fixedBy(name string) bool {
	for i := 0; i < len(s); i += 2 {
		for r := s[i]; r <= s[i+1]; r++ {
			if unicodeMaps(name, r) != r {
				return false
			}
		}
	}
	return true
}

// setPred is whether the rune r, a 32-bit vector, is in s: a few
// comparisons, or for many a function of the solver's, defined once, that asks
// a decision diagram over the bits of r (see inRuns).
func (t *translator) setPred(s runeSet, r string) string {
	if len(s) == 0 {
		return "false"
	}
	if name, ok := unicodeClassOf(s); ok {
		// The class is one of the unicode package's, \pL say: it is the
		// function of the model of that classification, so that a proof can
		// compare it with a call of unicode.IsLetter.
		if fun, err := t.unicodeClassFun(name); err == nil {
			return fmt.Sprintf("(%s %s)", fun, r)
		}
	}
	if len(s) > 16 {
		runs := make([]uint32, len(s))
		for i, x := range s {
			runs[i] = uint32(x)
		}
		h := sha256.New()
		for _, x := range runs {
			fmt.Fprintf(h, "%d,", x)
		}
		name := "rx_set_" + hex.EncodeToString(h.Sum(nil)[:6])
		if !t.declared[name] {
			t.declared[name] = true
			t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((r (_ BitVec 32))) Bool %s)", name, inRuns(runs)))
		}
		return fmt.Sprintf("(%s %s)", name, r)
	}
	var cs []string
	for i := 0; i < len(s); i += 2 {
		if s[i] == s[i+1] {
			cs = append(cs, fmt.Sprintf("(= %s %s)", r, runeLit(s[i])))
			continue
		}
		cs = append(cs, fmt.Sprintf("(and (bvsle %s %s) (bvsle %s %s))", runeLit(s[i]), r, r, runeLit(s[i+1])))
	}
	if len(cs) == 1 {
		return cs[0]
	}
	return "(or " + strings.Join(cs, " ") + ")"
}

// unicodeClassOf answers the classification of the unicode package (IsLetter),
// or failing that the table ("table Greek"), whose runes are the runes of s,
// if there is one.
func unicodeClassOf(s runeSet) (string, bool) {
	same := func(runs []uint32) bool {
		if len(runs) != len(s) {
			return false
		}
		for i, r := range runs {
			if rune(r) != s[i] {
				return false
			}
		}
		return true
	}
	var names []string
	for name, runs := range unicodeClasses {
		if same(runs) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		for name, key := range unicodeTableOf {
			if same(unicodeTables[key]) {
				names = append(names, "table "+name)
			}
		}
	}
	if len(names) == 0 {
		return "", false
	}
	slices.Sort(names)
	return names[0], true
}

// regexpTables reports whether the pattern re rests on the Unicode tables: a
// class that holds a rune above ASCII, or a literal that folds case.
func regexpTables(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpCharClass:
		if !runeSet(normalize(re.Rune)).ascii() {
			return true
		}
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return true
		}
	}
	return slices.ContainsFunc(re.Sub, regexpTables)
}

// regexpUnion is the set of every rune the pattern re can consume.
func regexpUnion(re *syntax.Regexp) runeSet {
	var all []rune
	var walk func(*syntax.Regexp)
	walk = func(re *syntax.Regexp) {
		all = append(all, setOf(re.Op, re.Rune, re.Flags&syntax.FoldCase != 0)...)
		for _, s := range re.Sub {
			walk(s)
		}
	}
	walk(re)
	return normalize(all)
}

// uncapture is re without the groups around it.
func uncapture(re *syntax.Regexp) *syntax.Regexp {
	for re.Op == syntax.OpCapture {
		re = re.Sub[0]
	}
	return re
}

// regexpAnchored reports whether every match of re is anchored at both ends
// of the text: each of its alternatives begins with \A and ends with \z.
func regexpAnchored(re *syntax.Regexp) bool {
	re = uncapture(re)
	switch re.Op {
	case syntax.OpAlternate:
		for _, s := range re.Sub {
			if !regexpAnchored(s) {
				return false
			}
		}
		return len(re.Sub) > 0
	case syntax.OpConcat:
		n := len(re.Sub)
		return n >= 2 && uncapture(re.Sub[0]).Op == syntax.OpBeginText && uncapture(re.Sub[n-1]).Op == syntax.OpEndText
	}
	return false
}

// regexpBytes is re as a regular expression of the solver's over bytes, when
// its classes and literals hold ASCII alone and it asserts only \A and \z at
// the ends of its alternatives.
func regexpBytes(re *syntax.Regexp) (string, bool) {
	re = uncapture(re)
	alts := []*syntax.Regexp{re}
	if re.Op == syntax.OpAlternate {
		alts = re.Sub
	}
	var out []string
	for _, a := range alts {
		begin, end, parts := regexpEnds(a)
		seq := []string{}
		if !begin {
			seq = append(seq, "re.all")
		}
		for _, p := range parts {
			b, ok := bytesOf(p)
			if !ok {
				return "", false
			}
			seq = append(seq, b)
		}
		if !end {
			seq = append(seq, "re.all")
		}
		switch len(seq) {
		case 0:
			out = append(out, `(str.to_re "")`)
		case 1:
			out = append(out, seq[0])
		default:
			out = append(out, "(re.++ "+strings.Join(seq, " ")+")")
		}
	}
	if len(out) == 1 {
		return out[0], true
	}
	return "(re.union " + strings.Join(out, " ") + ")", true
}

// bytesOf is the node re, which asserts nothing, over bytes, when its runes
// are ASCII.
func bytesOf(re *syntax.Regexp) (string, bool) {
	switch re.Op {
	case syntax.OpNoMatch:
		return "re.none", true
	case syntax.OpEmptyMatch:
		return `(str.to_re "")`, true
	case syntax.OpLiteral:
		var parts []string
		for _, r := range re.Rune {
			s := setOf(syntax.OpLiteral, []rune{r}, re.Flags&syntax.FoldCase != 0)
			b, ok := bytesOfSet(s)
			if !ok {
				return "", false
			}
			parts = append(parts, b)
		}
		return concatRe(parts), true
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return bytesOfSet(setOf(re.Op, re.Rune, false))
	case syntax.OpCapture:
		return bytesOf(re.Sub[0])
	case syntax.OpConcat:
		var parts []string
		for _, s := range re.Sub {
			b, ok := bytesOf(s)
			if !ok {
				return "", false
			}
			parts = append(parts, b)
		}
		return concatRe(parts), true
	case syntax.OpAlternate:
		var parts []string
		for _, s := range re.Sub {
			b, ok := bytesOf(s)
			if !ok {
				return "", false
			}
			parts = append(parts, b)
		}
		if len(parts) == 1 {
			return parts[0], true
		}
		return "(re.union " + strings.Join(parts, " ") + ")", true
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest:
		b, ok := bytesOf(re.Sub[0])
		if !ok {
			return "", false
		}
		op := map[syntax.Op]string{syntax.OpStar: "re.*", syntax.OpPlus: "re.+", syntax.OpQuest: "re.opt"}[re.Op]
		return fmt.Sprintf("(%s %s)", op, b), true
	case syntax.OpRepeat:
		b, ok := bytesOf(re.Sub[0])
		if !ok {
			return "", false
		}
		if re.Max < 0 {
			return fmt.Sprintf("(re.++ ((_ re.loop %d %d) %s) (re.* %s))", re.Min, re.Min, b, b), true
		}
		return fmt.Sprintf("((_ re.loop %d %d) %s)", re.Min, re.Max, b), true
	}
	return "", false
}

func concatRe(parts []string) string {
	switch len(parts) {
	case 0:
		return `(str.to_re "")`
	case 1:
		return parts[0]
	}
	return "(re.++ " + strings.Join(parts, " ") + ")"
}

// bytesOfSet is the set s of ASCII runes as a set of bytes.
func bytesOfSet(s runeSet) (string, bool) {
	if !s.ascii() {
		return "", false
	}
	if len(s) == 0 {
		return "re.none", true
	}
	var parts []string
	for i := 0; i < len(s); i += 2 {
		lo, hi := stringLit(string(rune(s[i]))), stringLit(string(rune(s[i+1])))
		if s[i] == s[i+1] {
			parts = append(parts, fmt.Sprintf("(str.to_re %s)", lo))
			continue
		}
		parts = append(parts, fmt.Sprintf("(re.range %s %s)", lo, hi))
	}
	if len(parts) == 1 {
		return parts[0], true
	}
	return "(re.union " + strings.Join(parts, " ") + ")", true
}

// regexpFacts is what every string x that the pattern re, a regular
// expression over bytes (see regexpBytes), matches is: as long as the
// shortest string an alternative matches, as long as the longest at most
// where each alternative is anchored at both ends, and, where each is
// anchored at its start, a byte of a class at each place up to the first
// that is not at a fixed distance from the start.
func regexpFacts(re *syntax.Regexp, x string) string {
	re = uncapture(re)
	alts := []*syntax.Regexp{re}
	if re.Op == syntax.OpAlternate {
		alts = re.Sub
	}
	minLen, maxLen := -1, 0
	var places []runeSet
	for i, a := range alts {
		begin, end, parts := regexpEnds(a)
		lo, hi := 0, 0
		var at []runeSet
		fixed := true
		for _, p := range parts {
			plo, phi := byteLens(p)
			lo += plo
			if phi < 0 || hi < 0 {
				hi = -1
			} else {
				hi += phi
			}
			if fixed {
				ps, pfixed := bytePlaces(p)
				at = append(at, ps...)
				fixed = pfixed
			}
		}
		if !begin || !end {
			hi = -1
		}
		if minLen < 0 || lo < minLen {
			minLen = lo
		}
		if hi < 0 || maxLen < 0 {
			maxLen = -1
		} else {
			maxLen = max(maxLen, hi)
		}
		if !begin {
			at = nil
		}
		if i == 0 {
			places = at
			continue
		}
		// A place of every alternative holds what one of them holds there.
		n := min(len(places), len(at))
		for k := range n {
			places[k] = normalize(append(slices.Clone(places[k]), at[k]...))
		}
		places = places[:n]
	}
	var fs []string
	if minLen > 0 {
		fs = append(fs, fmt.Sprintf("(<= %d (str.len %s))", minLen, x))
	}
	if maxLen >= 0 {
		fs = append(fs, fmt.Sprintf("(<= (str.len %s) %d)", x, maxLen))
	}
	for k, set := range places {
		c := fmt.Sprintf("(str.to_code (str.at %s %d))", x, k)
		var in []string
		for i := 0; i < len(set); i += 2 {
			if set[i] == set[i+1] {
				in = append(in, fmt.Sprintf("(= %s %d)", c, set[i]))
				continue
			}
			in = append(in, fmt.Sprintf("(and (<= %d %s) (<= %s %d))", set[i], c, c, set[i+1]))
		}
		switch len(in) {
		case 0:
			fs = append(fs, "false")
		case 1:
			fs = append(fs, in[0])
		default:
			fs = append(fs, "(or "+strings.Join(in, " ")+")")
		}
	}
	switch len(fs) {
	case 0:
		return ""
	case 1:
		return fs[0]
	}
	return "(and " + strings.Join(fs, " ") + ")"
}

// regexpEnds takes the alternative a apart: whether it begins with \A, and
// ends with \z, and the nodes between.
func regexpEnds(a *syntax.Regexp) (begin, end bool, parts []*syntax.Regexp) {
	a = uncapture(a)
	parts = []*syntax.Regexp{a}
	if a.Op == syntax.OpConcat {
		parts = a.Sub
	}
	for len(parts) > 0 && uncapture(parts[0]).Op == syntax.OpBeginText {
		begin, parts = true, parts[1:]
	}
	for len(parts) > 0 && uncapture(parts[len(parts)-1]).Op == syntax.OpEndText {
		end, parts = true, parts[:len(parts)-1]
	}
	return begin, end, parts
}

// byteLens are the fewest and the most bytes a string the node re, over
// ASCII (see bytesOf), matches has: -1 for no most.
func byteLens(re *syntax.Regexp) (lo, hi int) {
	switch re.Op {
	case syntax.OpLiteral:
		return len(re.Rune), len(re.Rune)
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return 1, 1
	case syntax.OpCapture:
		return byteLens(re.Sub[0])
	case syntax.OpConcat:
		for _, s := range re.Sub {
			l, h := byteLens(s)
			lo += l
			if h < 0 || hi < 0 {
				hi = -1
			} else {
				hi += h
			}
		}
		return lo, hi
	case syntax.OpAlternate:
		lo = -1
		for _, s := range re.Sub {
			l, h := byteLens(s)
			if lo < 0 || l < lo {
				lo = l
			}
			if h < 0 || hi < 0 {
				hi = -1
			} else {
				hi = max(hi, h)
			}
		}
		return max(lo, 0), hi
	case syntax.OpStar:
		return 0, -1
	case syntax.OpPlus:
		l, _ := byteLens(re.Sub[0])
		return l, -1
	case syntax.OpQuest:
		_, h := byteLens(re.Sub[0])
		return 0, h
	case syntax.OpRepeat:
		l, h := byteLens(re.Sub[0])
		if re.Max < 0 || h < 0 {
			return l * re.Min, -1
		}
		return l * re.Min, h * re.Max
	}
	// No match, or an empty one.
	return 0, 0
}

// bytePlaces are the classes of the bytes the strings the node re, over
// ASCII, matches have at each place from their start, as far as each place
// is at the same distance from the start in every one of them; and whether
// that is all of them, every string the node matches being that long.
func bytePlaces(re *syntax.Regexp) ([]runeSet, bool) {
	switch re.Op {
	case syntax.OpLiteral:
		var out []runeSet
		for _, r := range re.Rune {
			out = append(out, setOf(syntax.OpLiteral, []rune{r}, re.Flags&syntax.FoldCase != 0))
		}
		return out, true
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return []runeSet{setOf(re.Op, re.Rune, false)}, true
	case syntax.OpCapture:
		return bytePlaces(re.Sub[0])
	case syntax.OpEmptyMatch:
		return nil, true
	case syntax.OpConcat:
		var out []runeSet
		for _, s := range re.Sub {
			ps, fixed := bytePlaces(s)
			out = append(out, ps...)
			if !fixed {
				return out, false
			}
		}
		return out, true
	case syntax.OpRepeat:
		if re.Min == re.Max {
			ps, fixed := bytePlaces(re.Sub[0])
			if !fixed {
				if re.Min == 0 {
					return nil, true
				}
				return ps, false
			}
			var out []runeSet
			for range re.Min {
				out = append(out, ps...)
			}
			return out, true
		}
		if re.Min > 0 {
			ps, _ := bytePlaces(re.Sub[0])
			return ps, false
		}
	case syntax.OpPlus:
		ps, _ := bytePlaces(re.Sub[0])
		return ps, false
	}
	// An alternation, a star, an optional part, or no match: nothing is
	// said of its places.
	return nil, false
}

// regexpRunsOf answers the class C of the pattern re when it is ^C+$, with
// plus true, or ^C*$.
func regexpRunsOf(re *syntax.Regexp) (runeSet, bool, bool) {
	re = uncapture(re)
	if re.Op != syntax.OpConcat || len(re.Sub) != 3 {
		return nil, false, false
	}
	if uncapture(re.Sub[0]).Op != syntax.OpBeginText || uncapture(re.Sub[2]).Op != syntax.OpEndText {
		return nil, false, false
	}
	rep := uncapture(re.Sub[1])
	if rep.Op != syntax.OpPlus && rep.Op != syntax.OpStar {
		return nil, false, false
	}
	c := uncapture(rep.Sub[0])
	switch c.Op {
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
	case syntax.OpLiteral:
		if len(c.Rune) != 1 {
			return nil, false, false
		}
	default:
		return nil, false, false
	}
	return setOf(c.Op, c.Rune, c.Flags&syntax.FoldCase != 0), rep.Op == syntax.OpPlus, true
}

// regexpAll is whether every rune of the string x is in c, and with plus that
// it has one: a function of the solver's over the list of the runes,
// rx_all_N, defined by recursion, so that it has a value on a string a run
// is given; and of these runes, said with a quantifier over their index as a
// filter of them is (see listBuiltin), that it holds exactly when the rune at
// each index is in c, true of every list by induction on it.
func (t *translator) regexpAll(x val, c runeSet, plus bool) string {
	runes := t.utf8Decode(x, runeSort)
	n := t.lengthOf(runes).term
	nth := t.nthFun(runes.sort)
	l := runes.sort
	h := sha256.New()
	for _, r := range c {
		fmt.Fprintf(h, "%d,", r)
	}
	name := "rx_all_" + hex.EncodeToString(h.Sum(nil)[:6])
	if !t.declared[name] {
		t.declared[name] = true
		// With the lemmas, the function is left undefined (see opaqueMark):
		// what the proof needs of it is the lemma below, and the solver,
		// given its definition, unfolds it on a list it does not know.
		t.funs = append(t.funs,
			// An ite, not an or: z3 works out a function defined by
			// recursion on a value only when its body branches so.
			fmt.Sprintf("(define-fun-rec %s ((l %s)) Bool (ite %s true (and %s (%s %s))))%s",
				name, l.smt(), isNil(l, "l"), t.setPred(c, hd(l, "l")), name, tl(l, "l"), definitionMark),
			fmt.Sprintf("(declare-fun %s (%s) Bool)%s", name, l.smt(), opaqueMark))
	}
	all := fmt.Sprintf("(%s %s)", name, runes.term)
	t.lemmas = append(t.lemmas, fmt.Sprintf(
		"(= %s (forall ((k (_ BitVec 64))) (=> (and (bvsge k (_ bv0 64)) (bvslt k %s)) %s)))",
		all, n, t.setPred(c, fmt.Sprintf("(%s %s k)", nth, runes.term))))
	// A string has no runes exactly when it is empty: true of every string,
	// which the solver finds only by working out its first rune.
	t.assumptions = append(t.assumptions, fmt.Sprintf("(= (= (str.len %s) 0) (= %s (_ bv0 64)))", x.term, n))
	if plus {
		return fmt.Sprintf("(and (bvsgt %s (_ bv0 64)) %s)", n, all)
	}
	return all
}

// The flags of the context of a position, as syntax.EmptyOp has them.
var regexpFlags = []struct {
	op   syntax.EmptyOp
	name string
}{
	{syntax.EmptyBeginLine, "bl"}, {syntax.EmptyEndLine, "el"},
	{syntax.EmptyBeginText, "bt"}, {syntax.EmptyEndText, "et"},
	{syntax.EmptyWordBoundary, "wb"}, {syntax.EmptyNoWordBoundary, "nwb"},
}

// regexpProg is whether the program prog of the pattern of e matches the
// string x, run over its runes as a set of states (see the top of the file).
func (t *translator) regexpProg(e *goreader.Std, prog *syntax.Prog, x val) (string, error) {
	n := len(prog.Inst)
	if n > maxRegexpInsts {
		return "", unsup("%s: the pattern %q compiles to %d instructions, and a match is modeled for at most %d", e.At, e.Pattern, n, maxRegexpInsts)
	}
	sum := sha256.Sum256([]byte(e.Pattern))
	name := "rx_" + hex.EncodeToString(sum[:6])
	runes := t.utf8Decode(x, runeSort)
	l := runes.sort
	if !t.declared[name] {
		t.declared[name] = true
		t.funs = append(t.funs, regexpProgFun(name, prog, l, t.setPred))
	}
	return fmt.Sprintf("(%s %s %s %s)", name, runes.term, runeLit(-1), bvLit(0, sort{bits: n})), nil
}

// regexpProgFun defines the function name: whether prog matches, from the
// position whose rune before is p, the runes l, in the states S, a vector with
// a bit for each instruction that a rune consumed has led to.
func regexpProgFun(name string, prog *syntax.Prog, l sort, pred func(runeSet, string) string) string {
	n := len(prog.Inst)
	// reach[p][q] are the assertions under which an instruction that
	// consumes nothing at p leads to q, a rune or Match: each a mask of
	// flags, the least ones.
	type key struct{ pc, mask int }
	reach := make([]map[int][]int, n)
	for p := range n {
		reach[p] = map[int][]int{}
		seen := map[key]bool{}
		var walk func(pc, mask int)
		walk = func(pc, mask int) {
			if seen[key{pc, mask}] {
				return
			}
			seen[key{pc, mask}] = true
			in := prog.Inst[pc]
			switch in.Op {
			case syntax.InstAlt, syntax.InstAltMatch:
				walk(int(in.Out), mask)
				walk(int(in.Arg), mask)
			case syntax.InstNop, syntax.InstCapture:
				walk(int(in.Out), mask)
			case syntax.InstEmptyWidth:
				walk(int(in.Out), mask|int(in.Arg))
			case syntax.InstFail:
			default:
				reach[p][pc] = append(reach[p][pc], mask)
			}
		}
		walk(p, 0)
	}
	cond := func(mask int) string {
		var cs []string
		for _, f := range regexpFlags {
			if mask&int(f.op) != 0 {
				cs = append(cs, f.name)
			}
		}
		switch len(cs) {
		case 0:
			return "true"
		case 1:
			return cs[0]
		}
		return "(and " + strings.Join(cs, " ") + ")"
	}
	bit := func(i int) string { return fmt.Sprintf("(= ((_ extract %d %d) S) #b1)", i, i) }
	// c_q: the closure holds q, a rune instruction or Match.
	var lets []string
	closed := make([]bool, n)
	for q := range n {
		var ors []string
		for p := range n {
			ms, ok := reach[p][q]
			if !ok {
				continue
			}
			var cs []string
			for _, m := range ms {
				cs = append(cs, cond(m))
			}
			src := bit(p)
			if p == prog.Start {
				src = "true"
			}
			ors = append(ors, fmt.Sprintf("(and %s (or %s))", src, strings.Join(cs, " ")))
		}
		if len(ors) > 0 {
			closed[q] = true
			lets = append(lets, fmt.Sprintf("(c%d (or %s))", q, strings.Join(ors, " ")))
		}
	}
	// The states after the rune r: bit q is set where a rune instruction in
	// the closure that matches r leads to q.
	steps := make([]string, n)
	for q := range n {
		var ors []string
		for p, in := range prog.Inst {
			if !closed[p] || int(in.Out) != q {
				continue
			}
			var set runeSet
			switch in.Op {
			case syntax.InstRune1:
				set = runeSet{in.Rune[0], in.Rune[0]}
			case syntax.InstRune:
				if len(in.Rune) == 1 {
					set = setOf(syntax.OpLiteral, in.Rune, syntax.Flags(in.Arg)&syntax.FoldCase != 0)
				} else {
					set = normalize(in.Rune)
				}
			case syntax.InstRuneAny:
				set = runeSet{0, unicode.MaxRune}
			case syntax.InstRuneAnyNotNL:
				set = runeSet{0, '\n' - 1, '\n' + 1, unicode.MaxRune}
			default:
				continue
			}
			ors = append(ors, fmt.Sprintf("(and c%d %s)", p, pred(set, "r")))
		}
		if len(ors) == 0 {
			steps[q] = "#b0"
			continue
		}
		steps[q] = fmt.Sprintf("(ite (or %s) #b1 #b0)", strings.Join(ors, " "))
	}
	match := -1
	for i, in := range prog.Inst {
		if in.Op == syntax.InstMatch {
			match = i
		}
	}
	matched := "false"
	if match >= 0 && closed[match] {
		matched = fmt.Sprintf("c%d", match)
	}
	word := func(r string) string {
		return fmt.Sprintf("(or (and (bvsge %s #x00000030) (bvsle %s #x00000039)) (and (bvsge %s #x00000041) (bvsle %s #x0000005a)) (and (bvsge %s #x00000061) (bvsle %s #x0000007a)) (= %s #x0000005f))", r, r, r, r, r, r, r)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "(define-fun-rec %s ((l %s) (p (_ BitVec 32)) (S (_ BitVec %d))) Bool ", name, l.smt(), n)
	fmt.Fprintf(&b, "(let ((nx (ite %s #xffffffff %s))) ", isNil(l, "l"), hd(l, "l"))
	fmt.Fprintf(&b, "(let ((bt (= p #xffffffff)) (et (= nx #xffffffff)) (bl (or (= p #xffffffff) (= p #x0000000a))) (el (or (= nx #xffffffff) (= nx #x0000000a))) (wb (distinct %s %s))) ", word("p"), word("nx"))
	b.WriteString("(let ((nwb (not wb))) ")
	if len(lets) > 0 {
		fmt.Fprintf(&b, "(let (%s) ", strings.Join(lets, " "))
	} else {
		b.WriteString("(let ((c_none false)) ")
	}
	fmt.Fprintf(&b, "(ite %s true (ite %s false (let ((r %s)) (%s %s r (concat", matched, isNil(l, "l"), hd(l, "l"), name, tl(l, "l"))
	for q := n - 1; q >= 0; q-- {
		fmt.Fprintf(&b, " %s", steps[q])
	}
	b.WriteString("))))))))))")
	return b.String()
}

// regexpSample is a string made from re, which it matches unless an
// assertion of re does not hold of it: each repetition taken up to three
// times, each rune of a class one of its first thousand.
func regexpSample(re *syntax.Regexp, rng *rand.Rand) (string, bool) {
	return regexpSampleOf(re, rng, -1)
}

// regexpSampleBudget bounds the bytes a sample is made of, and the steps
// taken to make it: a repetition inside a repetition multiplies the length,
// so a few nested stars would make one of gigabytes. A sample past it is
// dropped; it is only an input tried, and the match is translated all the
// same.
const regexpSampleBudget = 1 << 12

// regexpSampleOf is regexpSample with each repetition taken as few times as
// it may be, with reps 0, or as many, up to three more, with reps 1, where a
// bound is most often got wrong; at random with -1. It is false when the
// sample would pass regexpSampleBudget.
func regexpSampleOf(re *syntax.Regexp, rng *rand.Rand, reps int) (string, bool) {
	var b strings.Builder
	steps := 0
	var gen func(re *syntax.Regexp)
	pick := func(set runeSet) {
		if len(set) == 0 {
			return
		}
		i := 2 * rng.IntN(len(set)/2)
		lo, hi := set[i], set[i+1]
		b.WriteRune(lo + rune(rng.IntN(int(min(hi-lo, 1000))+1)))
	}
	gen = func(re *syntax.Regexp) {
		steps++
		if steps > regexpSampleBudget || b.Len() > regexpSampleBudget {
			return
		}
		switch re.Op {
		case syntax.OpLiteral:
			for _, r := range re.Rune {
				pick(setOf(syntax.OpLiteral, []rune{r}, re.Flags&syntax.FoldCase != 0))
			}
		case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
			pick(setOf(re.Op, re.Rune, false))
		case syntax.OpCapture:
			gen(re.Sub[0])
		case syntax.OpConcat:
			for _, s := range re.Sub {
				gen(s)
			}
		case syntax.OpAlternate:
			gen(re.Sub[rng.IntN(len(re.Sub))])
		case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
			lo, hi := 0, 3
			switch re.Op {
			case syntax.OpPlus:
				lo = 1
			case syntax.OpQuest:
				hi = 1
			case syntax.OpRepeat:
				lo, hi = re.Min, re.Max
				if hi < 0 {
					hi = lo + 2
				}
			}
			n := lo + rng.IntN(hi-lo+1)
			switch reps {
			case 0:
				n = lo
			case 1:
				n = hi
			}
			for range n {
				gen(re.Sub[0])
			}
		}
	}
	gen(re)
	if steps > regexpSampleBudget || b.Len() > regexpSampleBudget {
		return "", false
	}
	return b.String(), true
}

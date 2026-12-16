package verify

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What Go reads of a string with s[i] is byte_at, of which the solver is told
// only what the first bytes are (see gotypes.go). Those facts tie byte_at to
// the characters of the string with str.at, which some versions of z3 do not
// always see past, and a model may give a string whose bytes past the first
// are not what byte_at says. So, for a script that reads bytes:
//
//   - the script is put twice at once, whole and without the facts that name
//     str.at: a script with fewer facts that cannot be broken cannot be broken
//     with them either, and of the two, one is often decided at once where
//     the other takes the solver past its time;
//   - a model of either is read back as the strings its bytes say (byte_at at
//     each index up to the length), and that input is put again, every
//     parameter fixed and every byte stated: the counterexample is the input
//     only if the obligation is still broken there.

// maxRebuilt is the longest string a model is read back as from its bytes.
const maxRebuilt = 128

// readsBytes reports whether the script reads bytes of strings with byte_at.
func readsBytes(script string) bool {
	return strings.Contains(script, "(declare-fun byte_at ")
}

// withoutStrAt is the script without the assertions that name str.at.
func withoutStrAt(script string) string {
	var kept []string
	for line := range strings.SplitSeq(script, "\n") {
		if strings.HasPrefix(line, "(assert ") && namesStrAt(line) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

// namesStrAt says whether a line of a script names str.at outside its string
// literals: a literal of the program may hold the same characters.
func namesStrAt(line string) bool {
	var b strings.Builder
	in := false
	for _, r := range line {
		if r == '"' {
			// A quote in a literal is two, which leave it and enter it again.
			in = !in
			continue
		}
		if !in {
			b.WriteRune(r)
		}
	}
	return strings.Contains(b.String(), "(str.at ")
}

// byteParams are the string parameters the script reads bytes of.
func byteParams(params []Param, script string) []Param {
	var out []Param
	for _, p := range params {
		if p.Sort == "String" && p.Path == nil && strings.Contains(script, "(byte_at "+p.Sym+" ") {
			out = append(out, p)
		}
	}
	return out
}

// rebuild asks the solver for a model of script, and reads each string
// parameter it reads bytes of as the bytes the model gives it. verdict is the
// solver's; ok is false when there is no model, or a string is longer than
// maxRebuilt; err is set when the solver could not be run or read the script.
func rebuild(ctx context.Context, z3, script string, params []Param, timeout time.Duration) (verdict string, model map[string]sexp, ok bool, err error) {
	strs := byteParams(params, script)
	var sb strings.Builder
	sb.WriteString(script)
	syms := make([]string, len(params))
	for i, p := range params {
		syms[i] = p.Sym
	}
	if len(syms) > 0 {
		fmt.Fprintf(&sb, "(get-value (%s))\n", strings.Join(syms, " "))
	}
	for _, p := range strs {
		asked := []string{fmt.Sprintf("(str.len %s)", p.Sym)}
		for k := range maxRebuilt {
			asked = append(asked, fmt.Sprintf("(byte_at %s (_ bv%d 64))", p.Sym, k))
		}
		fmt.Fprintf(&sb, "(get-value (%s))\n", strings.Join(asked, " "))
	}
	verdict, rest, err := askIn(ctx, z3, sb.String(), timeout)
	if err != nil || verdict != "sat" {
		return verdict, nil, false, err
	}
	tops := readSexps(rest)
	if len(tops) != len(strs)+1 {
		return verdict, nil, false, nil
	}
	model = parseModel(rest)
	for i, p := range strs {
		pairs := tops[i+1].list
		if len(pairs) != maxRebuilt+1 || len(pairs[0].list) != 2 {
			return verdict, nil, false, nil
		}
		n, nerr := strconv.Atoi(pairs[0].list[1].atom)
		if nerr != nil || n < 0 || n > maxRebuilt {
			return verdict, nil, false, nil
		}
		b := make([]byte, n)
		for k := range b {
			v := pairs[k+1]
			if len(v.list) != 2 {
				return verdict, nil, false, nil
			}
			b[k] = byte(number(v.list[1].atom, Param{Bits: 8}).Int64())
		}
		model[p.Sym] = sexp{atom: stringLit(string(b))}
	}
	return verdict, model, true, nil
}

// groundStrings states, for each string parameter fixed by the model, every
// byte of it the script reads with byte_at, and the list of its bytes where the
// script takes them with toBytes; and of every other string Go reads a byte
// of, roots, that each byte is its character (see tieRoots).
func groundStrings(params []Param, model map[string]sexp, script string, roots []string) string {
	var b strings.Builder
	if readsBytes(script) {
		syms := make([]string, len(params))
		for i, p := range params {
			syms[i] = p.Sym
		}
		b.WriteString(tieRoots(roots, syms, maxRebuilt, true))
	}
	n := sort{bits: 64, signed: true}
	list := sort{elem: &n}
	for _, p := range params {
		if p.Sort != "String" || p.Path != nil {
			continue
		}
		s, ok := stringValue(valueOf(model, p))
		if !ok {
			continue
		}
		if readsBytes(script) {
			for k := 0; k < len(s); k++ {
				fmt.Fprintf(&b, "(assert (= (byte_at %s (_ bv%d 64)) (_ bv%d 8)))\n", p.Sym, k, s[k])
			}
		}
		if strings.Contains(script, "(declare-fun bytes_of ") {
			term := nilOf(list)
			for k := len(s) - 1; k >= 0; k-- {
				term = fmt.Sprintf("(cons_%s %s %s)", list.smt(), bvLit(int64(s[k]), n), term)
			}
			fmt.Fprintf(&b, "(assert (= (bytes_of %s) %s))\n", p.Sym, term)
		}
	}
	return b.String()
}

// tieRoots states, of each string of roots that is not a parameter, named by
// its symbol in params (a slice of one, a field of a struct, say), that its
// byte at each index below n is its character there; with bounded, that it is
// no longer than n either, so that no byte of it is left out. The script ties
// only the first bytes (see tieBytes); with the parameters fixed, these are
// facts about strings that are known, which the solver works out.
func tieRoots(roots, params []string, n int, bounded bool) string {
	var b strings.Builder
	for _, x := range roots {
		if slices.Contains(params, x) {
			continue
		}
		if bounded {
			fmt.Fprintf(&b, "(assert (<= (str.len %s) %d))\n", x, n)
		}
		for k := range n {
			fmt.Fprintf(&b, "(assert (=> (> (str.len %s) %d) (= (byte_at %s (_ bv%d 64)) ((_ int2bv 8) (str.to_code (str.at %s %d))))))\n", x, k, x, k, x, k)
		}
	}
	return b.String()
}

// byteVerdict decides an obligation whose script reads bytes (see above):
// "unsat", "sat" with a model whose strings are their bytes, "sat" with no
// model when the solver breaks the obligation only for strings that are not
// their bytes, or the solver's verdict on the whole script when it decides
// nothing. The scripts are given timeout, as any other obligation is, and the
// input put again what is left of it and half of timeout more: a model the
// solver finds near the end of its time is still checked, and the whole,
// a solver that does not stop at its own time included, is stopped at one and
// a half times timeout. One script that is unsat is the answer at once, an
// input still being put again or not. An error of the solver on either
// script is the answer, unless the other one is unsat.
func (v *Verification) byteVerdict(z3 string, o Obligation, timeout time.Duration) (verdict string, model map[string]sexp, agree bool, err error) {
	type tried struct {
		verdict  string
		model    map[string]sexp
		ok, full bool
		err      error
	}
	type put struct {
		verdict string
		model   map[string]sexp
		agree   bool
		err     error
	}
	deadline := time.Now().Add(timeout + timeout/2)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	params := withTraces(v.Params, o.traces)
	answers := make(chan tried, 2)
	for _, full := range []bool{true, false} {
		script := o.Script
		if !full {
			script = withoutStrAt(script)
		}
		go func() {
			got, candidate, ok, rerr := rebuild(ctx, z3, script, params, timeout)
			answers <- tried{got, candidate, ok, full, rerr}
		}()
	}
	// Each model is put again beside the script still running, so that it
	// being unsat ends both.
	again := make(chan put, 2)
	whole := "unknown"
	var failed error
	for racing, putting := 2, 0; racing > 0 || putting > 0; {
		select {
		case a := <-answers:
			racing--
			if a.full {
				whole = a.verdict
			}
			if a.verdict == "unsat" {
				return "unsat", nil, false, nil
			}
			if a.err != nil {
				failed = cmp.Or(failed, a.err)
				continue
			}
			if a.ok {
				putting++
				go func() {
					gv, gm, ga, gerr := v.grounded(ctx, z3, o, a.model, time.Until(deadline))
					again <- put{gv, gm, ga, gerr}
				}()
			}
		case g := <-again:
			putting--
			if g.err != nil || g.verdict == "sat" {
				return g.verdict, g.model, g.agree, g.err
			}
		}
	}
	if failed != nil {
		return "", nil, false, failed
	}
	// A sat of the whole script with no model of strings that are their
	// bytes names no input either, so the short strings are tried then too.
	if cv, cm, ca, cerr := v.tryCandidates(z3, o, timeout); cv == "sat" || cerr != nil && whole != "sat" {
		return cv, cm, ca, cerr
	}
	return whole, nil, false, nil
}

// The solver seldom builds a string that breaks an obligation through the
// recursive models of strings (see strlemmas.go), and answers unknown where
// a short string does break it. So, when an obligation of string parameters
// is not decided, it is put again with the parameters fixed to each of a few
// short strings in turn, the ones its script names among them, and byte_at
// defined as the byte each character is: a definition of a function the
// script leaves undeclared narrows its models, so an input that breaks the
// obligation with it breaks it without it too, and the solver works out the
// rest of a script whose inputs are known at once.

// maxCandidates is how many inputs are tried, candidateTime the longest each
// is given, and candidateWorkers how many are put at once.
const (
	maxCandidates    = 20
	candidateTime    = 10 * time.Second
	candidateWorkers = 3
)

// byteAtDefined is byte_at as the byte each character of a string is.
const byteAtDefined = "(define-fun byte_at ((s String) (i (_ BitVec 64))) (_ BitVec 8) ((_ int2bv 8) (str.to_code (str.at s (bv2nat i)))))"

// candidateStrings are the inputs tried: a few short strings; strings the
// patterns of regexp matched with match (samples); the short strings the
// script names, alone and between two letters; and, for each
// small number its assertions and values state, a string of that many letters
// and one of one more, as a bound on a length is where a contract breaks.
func candidateStrings(head, goal string, samples []string) []string {
	out := []string{"", "a", " ", "a ", " a", "A", "a b"}
	out = append(out, samples...)
	for _, lit := range stringLiterals(head + goal) {
		if lit == "" || len(lit) > 8 || strings.Contains(lit, `\`) {
			continue
		}
		out = append(out, lit, "a"+lit+"b", "A"+lit+"B")
	}
	var lengths []int
	for line := range strings.SplitSeq(head+"\n"+goal, "\n") {
		if !strings.HasPrefix(line, "(assert ") && !valueDef.MatchString(line) && line != goal {
			continue
		}
		for _, m := range smallNumbers.FindAllStringSubmatch(strings.ReplaceAll(line, "(_ BitVec 64)", ""), -1) {
			n, err := strconv.Atoi(m[1] + m[2])
			if err == nil && n >= 2 && n <= maxRebuilt/2 && !slices.Contains(lengths, n) {
				lengths = append(lengths, n)
			}
		}
	}
	slices.Sort(lengths)
	for _, n := range lengths {
		out = append(out, strings.Repeat("a", n), strings.Repeat("a", n+1))
	}
	var kept []string
	for _, c := range out {
		if !slices.Contains(kept, c) {
			kept = append(kept, c)
		}
	}
	return kept[:min(len(kept), maxCandidates)]
}

// stringLiterals are the string literals of script, as SMT-LIB writes them
// (a quote inside one is two), each with its quotes taken off.
func stringLiterals(script string) []string {
	var out []string
	for i := 0; i < len(script); i++ {
		if script[i] != '"' {
			continue
		}
		var b strings.Builder
		j := i + 1
		for ; j < len(script); j++ {
			if script[j] == '"' {
				if j+1 < len(script) && script[j+1] == '"' {
					b.WriteByte('"')
					j++
					continue
				}
				break
			}
			b.WriteByte(script[j])
		}
		out = append(out, b.String())
		i = j
	}
	return out
}

var (
	valueDef     = regexp.MustCompile(`^\(define-fun \S+ \(\) `)
	smallNumbers = regexp.MustCompile(`\(_ bv(\d+) 64\)|[ (](\d+)\)`)
)

// tryCandidates puts o again for each candidate input, every parameter fixed
// to it, and answers the first that breaks it: "sat" and its model, or
// "unknown" when none does or the parameters are not all strings.
func (v *Verification) tryCandidates(z3 string, o Obligation, timeout time.Duration) (verdict string, model map[string]sexp, agree bool, err error) {
	if len(v.Params) == 0 {
		return "unknown", nil, false, nil
	}
	for _, p := range v.Params {
		if p.Sort != "String" || p.Path != nil {
			return "unknown", nil, false, nil
		}
	}
	head := strings.Replace(o.head, byteAtDecl, byteAtDefined, 1)
	if head == o.head && len(v.regexpSamples) == 0 {
		// Neither the bytes of a string nor a pattern are read: the solver
		// has had what the inputs would give it.
		return "unknown", nil, false, nil
	}
	// The inputs share one timeout, so an obligation left unknown costs at
	// most twice what it did, and are put a few at a time. Of those that
	// break it, the first in order is the counterexample, the same on each
	// run.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	type answer struct {
		verdict string
		model   map[string]sexp
		agree   bool
		err     error
	}
	inputs := candidateStrings(o.head, o.goal, v.regexpSamples)
	var fallback *answer
	for start := 0; start < len(inputs); start += candidateWorkers {
		left := time.Until(deadlineOf(ctx))
		if left <= 0 {
			break
		}
		batch := inputs[start:min(start+candidateWorkers, len(inputs))]
		answers := make([]answer, len(batch))
		var wg sync.WaitGroup
		for i, c := range batch {
			candidate := map[string]sexp{}
			for _, p := range v.Params {
				candidate[p.Sym] = sexp{atom: stringLit(c)}
			}
			// Only a model counts here, which the run with the lemmas does
			// not give (see askIn): the script is put once, without them.
			// The list of its bytes too, where the script takes them with
			// toBytes, which the solver does not work out of a string.
			script := stripMarked(head+fixParams(v.Params, candidate)+groundStrings(v.Params, candidate, head, nil)+finish("", o.goal), lemmaMark, opaqueMark, instanceMark)
			wg.Go(func() {
				cv, cm, ca, cerr := solveIn(ctx, z3, script, withTraces(v.Params, o.traces), v.bytesArgs, min(left, candidateTime))
				answers[i] = answer{cv, cm, ca, cerr}
			})
		}
		wg.Wait()
		// An input that breaks the obligation is the answer though the
		// solver failed on another of the batch: one whose model agrees with
		// its strings, or else, once every input is tried, the first that
		// broke it at all (which run then reports as it does any model that
		// does not agree).
		for _, a := range answers {
			if a.verdict == "sat" && a.agree {
				return a.verdict, a.model, a.agree, nil
			}
		}
		for _, a := range answers {
			if a.verdict == "sat" && fallback == nil {
				fallback = &a
			}
		}
		if fallback == nil {
			for _, a := range answers {
				if a.err != nil {
					return "", nil, false, a.err
				}
			}
		}
	}
	if fallback != nil {
		return fallback.verdict, fallback.model, fallback.agree, nil
	}
	return "unknown", nil, false, nil
}

// grounded puts the obligation again with every parameter fixed to candidate
// and every byte of its strings stated, in what is left of the time, left. A
// byte of a string that changes with the index of a loop cannot be stated, so
// then nothing is decided.
func (v *Verification) grounded(ctx context.Context, z3 string, o Obligation, candidate map[string]sexp, left time.Duration) (verdict string, model map[string]sexp, agree bool, err error) {
	if v.byteLoopRead {
		return "unknown", nil, false, nil
	}
	if left <= 0 {
		return "timeout", nil, false, nil
	}
	fixed := fixParams(v.Params, candidate) + groundStrings(v.Params, candidate, o.Script, v.byteRoots)
	return solveIn(ctx, z3, o.head+fixed+finish("", o.goal), withTraces(v.Params, o.traces), v.bytesArgs, left)
}

// deadlineOf is the deadline of ctx, which has one.
func deadlineOf(ctx context.Context) time.Time {
	d, _ := ctx.Deadline()
	return d
}

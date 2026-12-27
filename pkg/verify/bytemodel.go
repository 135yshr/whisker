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
func rebuild(ctx context.Context, z3, script string, params []Param, limit Limit) (verdict string, model map[string]sexp, ok bool, err error) {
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
	verdict, rest, err := askIn(ctx, z3, sb.String(), limit)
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

// byteEarly is the part of the steps a script that reads bytes has in a first
// try, where it matches no pattern: proofs through the lemmas of strings that
// a fifth of them does not settle mostly need under half, and make them in a
// second or so, where asking twice takes several.
const byteEarly = 2

// byteVerdict decides an obligation whose script reads bytes (see above):
// "unsat", "sat" with a model whose strings are their bytes, "sat" with no
// model when the solver breaks the obligation only for strings that are not
// their bytes, or the solver's verdict on the whole script when it decides
// nothing. Each script is given limit, as any other obligation is, and so is
// the input put again. One script that is unsat is the answer at once, an
// input still being put again or not. Where both give an input that breaks
// the obligation, the one of the script without what ties the bytes is taken,
// whichever came first, so that it is the same on each run. An error of the
// solver on either script is the answer, unless the other one settles it.
func (v *Verification) byteVerdict(z3 string, o Obligation, limit Limit) (verdict string, model map[string]sexp, agree bool, err error) {
	type tried struct {
		verdict string // of the script
		// again is the verdict of the input put again, "" when none was.
		again string
		model map[string]sexp
		agree bool
		full  bool
		err   error
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if len(v.regexpSamples) == 0 {
		limit = limit.earlyAtMost(byteEarly)
	}
	params := withTraces(v.Params, o.traces)
	// The model of a script is put again beside the other still running, so
	// that that one being unsat ends both.
	answers := make(chan tried, 2)
	all := limit
	limit, undecided := all.apart()
	for _, full := range []bool{true, false} {
		script := o.Script
		if !full {
			script = withoutStrAt(script)
		}
		go func() {
			got, candidate, ok, rerr := rebuild(ctx, z3, script, params, limit)
			if got == "unsat" || rerr != nil || !ok {
				answers <- tried{verdict: got, full: full, err: rerr}
				return
			}
			gv, gm, ga, gerr := v.grounded(ctx, z3, o, candidate, limit)
			answers <- tried{verdict: got, again: gv, model: gm, agree: ga, full: full, err: gerr}
		}()
	}
	whole := "unknown"
	var failed, stopped error
	var found *tried
	for range 2 {
		a := <-answers
		if a.full {
			whole = a.verdict
		}
		switch {
		case a.verdict == "unsat" && a.err == nil:
			return "unsat", nil, false, nil
		case a.err != nil:
			failed = cmp.Or(failed, a.err)
			stopped = cmp.Or(stopped, interrupted(a.err))
		case a.again == "sat" && !a.full:
			// Taken before the other script ended. When it is no
			// counterexample, whether that one had run out of steps by now is
			// chance, so it counts as if it had.
			if !a.agree {
				all.ranOut()
			}
			return a.again, a.model, a.agree, nil
		case a.again == "sat":
			found = &a
		}
	}
	undecided()
	if stopped != nil {
		return "", nil, false, stopped
	}
	if found != nil {
		return found.again, found.model, found.agree, nil
	}
	if failed != nil {
		return "", nil, false, failed
	}
	// A sat of the whole script with no model of strings that are their
	// bytes names no input either, so the short strings are tried then too.
	if len(v.regexpSamples) > 0 && all.askedAgain() {
		// Those of a pattern are dear, and seldom settle a question.
		return whole, nil, false, nil
	}
	cv, cm, ca, cerr := v.tryCandidatesOnce(z3, o, all)
	if cv == "sat" || cerr != nil && whole != "sat" {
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

// maxCandidates is how many inputs are tried, and candidateWorkers how many
// are put at once.
const (
	maxCandidates    = 20
	candidateWorkers = 3
)

// candidateShare is the part of an obligation's limit each input is given:
// one in as many as there are batches, so that an obligation left unknown
// costs about twice what it did at most.
const candidateShare = (maxCandidates + candidateWorkers - 1) / candidateWorkers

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

// tryCandidatesOnce is tryCandidates with all the steps, in a first try too: no
// more steps can follow, so where no input breaks o it is not asked again when
// all of v is, and answers "unknown" at once.
func (v *Verification) tryCandidatesOnce(z3 string, o Obligation, limit Limit) (verdict string, model map[string]sexp, agree bool, err error) {
	own, _ := limit.whole().apart()
	key := fmt.Sprint(own.steps(o.Script)) + "\n" + o.head + "\n" + o.goal
	if short, ok := v.candidatesTried[key]; ok {
		if short {
			limit.ranOut()
		}
		return "unknown", nil, false, nil
	}
	verdict, model, agree, err = v.tryCandidates(z3, o, own)
	short := own.short.Load()
	if short {
		limit.ranOut()
	}
	if verdict == "unknown" && err == nil {
		if v.candidatesTried == nil {
			v.candidatesTried = map[string]bool{}
		}
		v.candidatesTried[key] = short
	}
	return verdict, model, agree, err
}

// tryCandidates puts o again for each candidate input, every parameter fixed
// to it, and answers the first that breaks it: "sat" and its model, or
// "unknown" when none does or the parameters are not all strings.
func (v *Verification) tryCandidates(z3 string, o Obligation, limit Limit) (verdict string, model map[string]sexp, agree bool, err error) {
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
	// The inputs are put a few at a time. Of those that break it, the first
	// in order is the counterexample, the same on each run.
	type answer struct {
		verdict string
		model   map[string]sexp
		agree   bool
		err     error
	}
	inputs := candidateStrings(o.head, o.goal, v.regexpSamples)
	var fallback *answer
	for start := 0; start < len(inputs); start += candidateWorkers {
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
				cv, cm, ca, cerr := solve(z3, script, withTraces(v.Params, o.traces), v.bytesArgs, limit.Share(candidateShare))
				answers[i] = answer{cv, cm, ca, cerr}
			})
		}
		wg.Wait()
		for _, a := range answers {
			if stopped := interrupted(a.err); stopped != nil {
				return "", nil, false, stopped
			}
		}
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
// and every byte of its strings stated. A
// byte of a string that changes with the index of a loop cannot be stated, so
// then nothing is decided.
func (v *Verification) grounded(ctx context.Context, z3 string, o Obligation, candidate map[string]sexp, limit Limit) (verdict string, model map[string]sexp, agree bool, err error) {
	if v.byteLoopRead {
		return "unknown", nil, false, nil
	}
	fixed := fixParams(v.Params, candidate) + groundStrings(v.Params, candidate, o.Script, v.byteRoots)
	return solveIn(ctx, z3, o.head+fixed+finish("", o.goal), withTraces(v.Params, o.traces), v.bytesArgs, limit)
}

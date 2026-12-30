package verify

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A text built from itself doubles each time: written twenty times so, a byte
// is a megabyte. The solver works out a concatenation of values it knows to the
// whole text, in time and memory its steps do not count, on a proof and where
// a model is run against Go alike. So how long a text is when written out is
// bounded here, by what the translation says, the same on every machine.
//
// maxTextSize is the longest a text a Go function builds may be written out,
// each literal as long as it is and each value not known as 1.
const maxTextSize = 1 << 16

// noteDoubles records that the loop at at, of f, doubles (see
// translator.doubles). The first is kept, and refuses the translation at its
// end if the contract is then over what is newly read (see refuseDoubled): a
// later part of it can be what says so, and the loop may be of a function that
// was read before. A contract over what was read is translated as it was,
// since a loop that concatenates two copies of what it carries need not grow,
// as s = s[1:] + s[:1] does not, and many that do are proved.
func (t *translator) noteDoubles(at goreader.Pos, f *goreader.Func) {
	if t.doubled == "" {
		t.doubled = fmt.Sprintf("%s: the loop in %s makes a text of more than one copy of itself, which may double each time round: it is not supported in a contract over a buffer, a pointer written through or another of the forms that are only tried where not decided",
			at, f.Qualified)
	}
}

// refuseDoubled is why the translation is refused for a loop noteDoubles
// recorded, "" when it is not.
func (t *translator) refuseDoubled() string {
	if !t.newly {
		return ""
	}
	return t.doubled
}

// textParts counts, of the term e, what a text written out is made of: the
// parts of a concatenation add up, and what of gives stands for an atom. Any
// other application is as much as the largest of its arguments (a choice, a
// part of a text, a struct or an error and what is taken out of one, which
// adding up would double at each field written), and a length is no text. The
// count stops growing just past maxTextSize.
func textParts(e sexp, of func(atom string) int) int {
	if e.isAtom() {
		return of(e.atom)
	}
	args := e.list
	if len(args) == 0 {
		return 0
	}
	head := ""
	if args[0].isAtom() {
		head = args[0].atom
		switch head {
		case "str.len":
			return 0
		case "ite":
			if len(args) == 4 {
				args = args[1:]
			}
		}
		args = args[1:]
	}
	n := 0
	for _, a := range args {
		if part := textParts(a, of); head == "str.++" {
			n = min(n+part, maxTextSize+1)
		} else {
			n = max(n, part)
		}
	}
	return n
}

// mayHoldText says whether a value of the sort smt may have a text in it: a
// bit vector, a number or a Bool has none.
func mayHoldText(smt string) bool {
	return smt != "Bool" && smt != "Int" && !strings.HasPrefix(smt, "(_ ")
}

// textSize is how long the value of the sort smt that term says is, written
// out, sizes holding that of each symbol defined before.
func textSize(smt, term string, sizes map[string]int) int {
	if !mayHoldText(smt) {
		return 1
	}
	n := 0
	for _, e := range readSexps(term) {
		n += textParts(e, func(atom string) int {
			if s, ok := stringValue(sexp{atom: atom}); ok {
				return len(s)
			}
			if size, ok := sizes[atom]; ok {
				return size
			}
			return 1
		})
	}
	return min(n, maxTextSize+1)
}

// sizeText notes how long the text is that the symbol name, defined as v,
// holds written out.
func (t *translator) sizeText(name string, v val) {
	size := textSize(v.sort.smt(), v.term, t.textSizes)
	if size <= 1 {
		return
	}
	if t.textSizes == nil {
		t.textSizes = map[string]int{}
	}
	t.textSizes[name] = size
	t.longText = t.longText || size > maxTextSize
}

// doubles says whether a loop concatenates more than one copy of what it
// carries into what it carries, so that a text grows with each iteration as
// many times over: the symbols accs are what the loop carries, nexts what an
// iteration leaves in each, and the definitions from mark on are those of an
// iteration.
func (t *translator) doubles(mark int, accs, nexts []val) bool {
	defs := map[string]string{}
	for _, d := range t.defRecs[mark:] {
		if mayHoldText(d.sort) {
			defs[d.name] = d.term
		}
	}
	// copies of the variables of in term, through the definitions of the
	// iteration.
	copies := func(term string, of map[string]bool) int {
		seen := map[string]int{}
		var count func(atom string) int
		count = func(atom string) int {
			if of[atom] {
				return 1
			}
			if n, ok := seen[atom]; ok {
				return n
			}
			seen[atom] = 0
			d, ok := defs[atom]
			if !ok {
				return 0
			}
			n := 0
			for _, e := range readSexps(d) {
				n += textParts(e, count)
			}
			seen[atom] = min(n, 2)
			return seen[atom]
		}
		n := 0
		for _, e := range readSexps(term) {
			n += textParts(e, count)
		}
		return n
	}
	// from[i][j]: what i is, some iterations on, has a copy of j.
	from := make([][]bool, len(nexts))
	for i, next := range nexts {
		from[i] = make([]bool, len(nexts))
		for j := range nexts {
			if mayHoldText(accs[i].sort.smt()) && mayHoldText(accs[j].sort.smt()) {
				from[i][j] = copies(next.term, map[string]bool{accs[j].term: true}) > 0
			}
		}
	}
	for k := range from {
		for i := range from {
			for j := range from {
				from[i][j] = from[i][j] || from[i][k] && from[k][j]
			}
		}
	}
	for i, next := range nexts {
		// What is made of i again, i itself among them: two copies of any of
		// these in what i is left as, and it doubles.
		back := map[string]bool{}
		for j := range nexts {
			if from[j][i] {
				back[accs[j].term] = true
			}
		}
		if len(back) > 0 && copies(next.term, back) > 1 {
			return true
		}
	}
	return false
}

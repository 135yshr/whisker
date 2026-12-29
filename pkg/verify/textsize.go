package verify

import "strings"

// A text built from itself doubles each time: written twenty times so, a byte
// is a megabyte. The solver works out a concatenation of values it knows to the
// whole text, in time and memory its steps do not count, on a proof and where
// a model is run against Go alike. So how long a text is when written out is
// bounded here, by what the translation says, the same on every machine.
//
// maxTextSize is the longest a text a Go function builds may be written out,
// each literal as long as it is and each value not known as 1.
const maxTextSize = 1 << 16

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

// doubles says whether a loop builds a text it carries from more than one
// copy of what it carries, so that the text grows with each iteration as many
// times over: the symbols accs are what the loop carries, nexts what an
// iteration leaves in each, and the definitions from mark on are those of an
// iteration.
func (t *translator) doubles(mark int, accs, nexts []val) bool {
	defs := map[string]string{}
	for _, d := range t.defRecs[mark:] {
		if mayHoldText(d.sort) {
			defs[d.name] = d.term
		}
	}
	// copies of acc in term, through the definitions of the iteration.
	copies := func(term, acc string) int {
		seen := map[string]int{}
		var count func(atom string) int
		count = func(atom string) int {
			if atom == acc {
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
	// of[i][j] is how many copies of the variable j the next i is made of.
	of := make([][]int, len(nexts))
	for i, next := range nexts {
		of[i] = make([]int, len(nexts))
		for j := range nexts {
			if mayHoldText(accs[i].sort.smt()) && mayHoldText(accs[j].sort.smt()) {
				of[i][j] = copies(next.term, accs[j].term)
			}
		}
	}
	// from[i][j]: what i is, some iterations on, has a copy of j.
	from := make([][]bool, len(nexts))
	for i := range from {
		from[i] = make([]bool, len(nexts))
		for j := range from[i] {
			from[i][j] = of[i][j] > 0
		}
	}
	for k := range from {
		for i := range from {
			for j := range from {
				from[i][j] = from[i][j] || from[i][k] && from[k][j]
			}
		}
	}
	for i := range of {
		// The copies of what is made of i again, i itself among them.
		n := 0
		for j := range of {
			if from[j][i] {
				n += of[i][j]
			}
		}
		if n > 1 {
			return true
		}
	}
	return false
}

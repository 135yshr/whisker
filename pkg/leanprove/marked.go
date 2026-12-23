package leanprove

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A proof file is the exported file with the proofs in place, as Assemble
// writes it: one Lean file, which Lean checks as it is. Each part that is not
// the export's own is between two marker comments:
//
//	-- whisker: lemmas
//	-- whisker: termination <definition>
//	-- whisker: proof <theorem> sha256:<the first 16 hex digits of its statement's SHA-256>
//	-- whisker: end
//
// The proof of a theorem goes in its tactics, after `:= by`, and its markers
// are lined up with them; a termination clause goes under its definition's
// body, and the lemmas ahead of the theorems. Only what is between the markers
// is taken out of a proof file: the statements and the definitions always come
// from the source.
const (
	markPrefix      = "-- whisker:"
	markLemmas      = "-- whisker: lemmas"
	markTermination = "-- whisker: termination "
	markProof       = "-- whisker: proof "
	markEnd         = "-- whisker: end"
	hashPrefix      = "sha256:"
	hashDigits      = 16
)

// ErrNoMarkers is what ReadMarked answers for a file with no marker in it.
var ErrNoMarkers = errors.New("it has no " + markPrefix + " markers, so no proof can be taken out of it")

var statementHash = regexp.MustCompile(`^` + hashPrefix + `[0-9a-f]{` + strconv.Itoa(hashDigits) + `}$`)

// Marked is what a proof file holds between its markers.
type Marked struct {
	Proofs Proofs
	// Statements holds, for each theorem with a proof, the hash of the
	// statement its marker records (see StatementHash), or "" where the
	// marker records none.
	Statements map[string]string
}

// part is a marked part of a proof file, while it is read.
type part struct {
	kind, name, hash string
	line             int
	body             []string
}

// what names the part as a message does.
func (p *part) what() string {
	switch p.kind {
	case "lemmas":
		return "the lemmas"
	case "termination":
		return "the termination proof of " + p.name
	}
	return "the proof of " + p.name
}

// ReadMarked takes the parts out of a proof file by its markers. A marker out
// of place (an end with no part to end, a part that starts inside another or
// never ends, a part marked twice) or one whisker does not know is an error
// that names its line: where a proof starts is never guessed.
func ReadMarked(src string) (Marked, error) {
	m := Marked{
		Proofs:     Proofs{Termination: map[string]string{}, Theorems: map[string]string{}},
		Statements: map[string]string{},
	}
	var open *part
	seen := map[string]int{}
	markers := false
	for i, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		n := i + 1
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, markPrefix) {
			if open != nil {
				open.body = append(open.body, line)
			}
			continue
		}
		markers = true
		p, err := readMarker(trimmed, n)
		if err != nil {
			return m, err
		}
		if p == nil {
			if open == nil {
				return m, fmt.Errorf("line %d: %s ends nothing: no marker starts a part before it", n, markEnd)
			}
			text := strings.Join(open.body, "\n")
			switch open.kind {
			case "lemmas":
				m.Proofs.Lemmas = text
			case "termination":
				m.Proofs.Termination[open.name] = text
			default:
				m.Proofs.Theorems[open.name] = text
				m.Statements[open.name] = open.hash
			}
			open = nil
			continue
		}
		if open != nil {
			return m, fmt.Errorf("line %d: %s starts inside %s, which starts at line %d and has no %s before it", n, p.what(), open.what(), open.line, markEnd)
		}
		key := p.kind + " " + p.name
		if first, ok := seen[key]; ok {
			return m, fmt.Errorf("line %d: %s is marked a second time (first at line %d)", n, p.what(), first)
		}
		seen[key] = n
		open = p
	}
	if open != nil {
		return m, fmt.Errorf("line %d: %s has no %s after it", open.line, open.what(), markEnd)
	}
	if !markers {
		return m, ErrNoMarkers
	}
	return m, nil
}

// named is what the marker of each kind of part names.
var named = map[string]string{"termination": "definition", "proof": "theorem"}

// readMarker reads the marker on line n: the part it starts, or nil for an
// end.
func readMarker(trimmed string, n int) (*part, error) {
	words := strings.Fields(strings.TrimPrefix(trimmed, markPrefix))
	kind := ""
	if len(words) > 0 {
		kind = words[0]
	}
	switch {
	case kind == "end" && len(words) == 1:
		return nil, nil
	case kind == "lemmas" && len(words) == 1:
		return &part{kind: kind, line: n}, nil
	case (kind == "termination" || kind == "proof") && len(words) >= 2 && strings.HasPrefix(words[1], hashPrefix):
		// A hash where the name goes: the name is missing.
		return nil, fmt.Errorf("line %d: %q does not name one %s", n, trimmed, named[kind])
	case kind == "termination" && len(words) == 2:
		return &part{kind: kind, name: words[1], line: n}, nil
	case kind == "proof" && (len(words) == 2 || len(words) == 3):
		p := &part{kind: kind, name: words[1], line: n}
		if len(words) == 3 {
			if !statementHash.MatchString(words[2]) {
				return nil, fmt.Errorf("line %d: %q is not the hash of a statement (%s and %d hex digits)", n, words[2], hashPrefix, hashDigits)
			}
			p.hash = words[2]
		}
		return p, nil
	case kind == "termination" || kind == "proof":
		return nil, fmt.Errorf("line %d: %q does not name one %s", n, trimmed, named[kind])
	}
	return nil, fmt.Errorf("line %d: %q is not a marker whisker writes (%s lemmas, termination <definition>, proof <theorem> or end)", n, trimmed, markPrefix)
}

// Reuse sorts the parts of a proof file by f, the file as the source exports
// it now. kept are the parts f has a place for: the lemmas, the termination
// proof of each definition f has that the export wrote none under, and the
// proof of each theorem whose marker
// records the statement f has, or records none. changed are the theorems of f
// whose proof was written for another statement, missing those of f with no
// proof at all, and gone the parts f has no place for, named.
func (f *File) Reuse(m Marked) (kept Proofs, changed, missing, gone []string) {
	kept = Proofs{Lemmas: m.Proofs.Lemmas, Termination: map[string]string{}, Theorems: map[string]string{}}
	for _, name := range sortedKeys(m.Proofs.Termination) {
		if slices.Contains(f.unmeasured(), name) {
			kept.Termination[name] = m.Proofs.Termination[name]
		} else {
			gone = append(gone, "the termination proof of "+name)
		}
	}
	for _, name := range f.Theorems {
		proof, ok := m.Proofs.Theorems[name]
		switch {
		case !ok:
			missing = append(missing, name)
		case m.Statements[name] != "" && m.Statements[name] != StatementHash(f.Statements[name]):
			changed = append(changed, name)
		default:
			kept.Theorems[name] = proof
		}
	}
	for _, name := range sortedKeys(m.Proofs.Theorems) {
		if !slices.Contains(f.Theorems, name) {
			gone = append(gone, "the proof of "+name)
		}
	}
	return kept, changed, missing, gone
}

// Sound answers the parts of p that break none of the rules Check makes, and
// why each of the others was turned away.
func (p Proofs) Sound() (ok Proofs, why []string) {
	ok = Proofs{Termination: map[string]string{}, Theorems: map[string]string{}}
	if err := (Proofs{Lemmas: p.Lemmas}).Check(); err != nil {
		why = append(why, err.Error())
	} else {
		ok.Lemmas = p.Lemmas
	}
	for _, name := range sortedKeys(p.Termination) {
		if err := (Proofs{Termination: map[string]string{name: p.Termination[name]}}).Check(); err != nil {
			why = append(why, err.Error())
		} else {
			ok.Termination[name] = p.Termination[name]
		}
	}
	for _, name := range sortedKeys(p.Theorems) {
		if err := (Proofs{Theorems: map[string]string{name: p.Theorems[name]}}).Check(); err != nil {
			why = append(why, err.Error())
		} else {
			ok.Theorems[name] = p.Theorems[name]
		}
	}
	return ok, why
}

// with is p with the parts of q added, each in place of p's of the same name.
// The lemmas of q go after p's. Lemmas of q that start with all of p's, as an
// AI that writes its last answer again writes them, add only what follows
// those: the same lemmas twice would be declared twice.
func (p Proofs) with(q Proofs) Proofs {
	out := Proofs{Termination: map[string]string{}, Theorems: map[string]string{}}
	more := dedent(q.Lemmas)
	if before := dedent(p.Lemmas); before != "" {
		// What follows must start a declaration of its own: an indented line
		// would go on with the last of p's.
		rest, ok := strings.CutPrefix(more, before)
		next := strings.TrimLeft(rest, "\n")
		if ok && (rest == "" || strings.HasPrefix(rest, "\n") && next == strings.TrimLeft(next, " \t")) {
			more = rest
		}
	}
	for _, l := range []string{p.Lemmas, more} {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if out.Lemmas != "" {
			out.Lemmas += "\n\n"
		}
		out.Lemmas += dedent(l)
	}
	for _, from := range []Proofs{p, q} {
		for k, v := range from.Termination {
			if strings.TrimSpace(v) != "" {
				out.Termination[k] = v
			}
		}
		for k, v := range from.Theorems {
			if strings.TrimSpace(v) != "" {
				out.Theorems[k] = v
			}
		}
	}
	return out
}

// only is p with the proofs of the theorems in names alone, and its lemmas
// and termination proofs.
func (p Proofs) only(names []string) Proofs {
	out := Proofs{Lemmas: p.Lemmas, Termination: p.Termination, Theorems: map[string]string{}}
	for _, n := range names {
		out.Theorems[n] = p.Theorems[n]
	}
	return out
}

// Blame is a problem Lean found, with the part of the file it is in.
type Blame struct {
	Problem string
	// Theorem is the theorem whose statement or proof the problem is in, or
	// "" when it is in none.
	Theorem string
	// Part names where the problem is: "the proof of t", "the termination
	// proof of d", "the definition of d" or "the lemmas"; "" when Lean named
	// no line or declaration of the file's.
	Part string
}

// where is the problem with the part of the file it is in, as a message says
// it.
func (b Blame) where() string {
	if b.Part == "" {
		return "the file: " + b.Problem
	}
	return b.Part + ": " + b.Problem
}

var (
	problemAt = regexp.MustCompile(`:(\d+):\d+: (?:error|warning)`)
	restsOn   = regexp.MustCompile(`^(\S+) rests on the axiom `)
	saidNot   = regexp.MustCompile(`^Lean did not say which axioms (\S+) rests on$`)
)

// Blame puts each of problems, which Lean found in src, a file Assemble wrote,
// on the part of src it is in: by the line Lean names, or by the declaration
// whose axioms it is about.
func (f *File) Blame(src string, problems []string) []Blame {
	type where struct{ theorem, part string }
	lines := strings.Split(src, "\n")
	starts := lineStarts(lines)
	at := make([]where, len(lines))
	// upToEnd marks the lines from i to the end marker after it, and answers
	// the line of the marker.
	upToEnd := func(i int, w where) int {
		for ; i < len(lines); i++ {
			at[i] = w
			if strings.TrimSpace(lines[i]) == markEnd {
				break
			}
		}
		return i
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == markLemmas {
			i = upToEnd(i, where{part: "the lemmas"})
			continue
		}
		if m := defLine.FindStringSubmatch(line); m != nil {
			// The definition runs to the first blank line, its termination
			// clause, whatever lines it holds, with it.
			j := i
			for ; j < len(lines) && lines[j] != ""; j++ {
				if strings.TrimSpace(lines[j]) == markTermination+m[1] {
					j = upToEnd(j, where{part: "the termination proof of " + m[1]})
					continue
				}
				at[j] = where{part: "the definition of " + m[1]}
			}
			i = j
			continue
		}
		if !theoremStart.MatchString(line) {
			continue
		}
		// The header of a theorem to prove, with its proof or its sorry. A
		// problem in another, one of the models, is no theorem's.
		if h, ok := readHead(src[starts[i]:]); ok && h.by && h.endsItsLine(lines[i:]) && slices.Contains(f.Theorems, h.name) {
			w := where{theorem: h.name, part: "the proof of " + h.name}
			for j := i; j <= i+h.lastLine; j++ {
				at[j] = w
			}
			i += h.lastLine
			if i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), markProof+h.name+" ") {
				i = upToEnd(i+1, w)
			}
		}
	}
	byName := func(full string) where {
		name := unquote(strings.TrimPrefix(full, f.Namespace+"."))
		for _, t := range f.Theorems {
			if unquote(t) == name {
				return where{theorem: t, part: "the proof of " + t}
			}
		}
		for _, d := range f.Defs {
			if unquote(d) == name {
				return where{part: "the definition of " + d}
			}
		}
		return where{}
	}
	var out []Blame
	for _, p := range problems {
		var w where
		if m := problemAt.FindStringSubmatch(p); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= len(lines) {
				w = at[n-1]
			}
		} else if m := restsOn.FindStringSubmatch(p); m != nil {
			w = byName(m[1])
		} else if m := saidNot.FindStringSubmatch(p); m != nil {
			w = byName(m[1])
		}
		out = append(out, Blame{Problem: p, Theorem: w.theorem, Part: w.part})
	}
	return out
}

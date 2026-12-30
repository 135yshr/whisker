package leanexport

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// What stops a program is written as Lean's Except: a definition whose body
// can stop gives `Except Whisker.Defect T`, `.error` with the kind of defect at
// each place it can stop and `.ok` with its value where it returns. A place is
// one `verify` asks about (see Verify in docs/spec.md): a Whisker division or
// remainder of integers by what may be 0, an operation of integers whose
// result can leave the 64-bit range, an index of a list out of its range, and
// an int handed to a Go integer it may not fit; in Go, a division by zero, a
// negative shift count, a nil pointer, a `panic`, an index of a string, a
// slice or an array out of range, a make of a length out of range, a write to
// a nil map, and a Go pointer handed to Whisker that is nil. A call of a
// definition that can stop can stop too. A
// definition with no such place, that calls none that has one, returns its
// value as it did.
//
// The places are found as an expression is written: each adds a step that
// comes before the term that uses it, a check that gives `.error` or a
// binding with ← of what a call that can stop gives. A statement writes the
// steps of its expressions ahead of itself, in the order the program meets
// them. A Whisker expression's operands are calls in the Go it compiles to,
// which run as they are written; a Go function's are met in the order gc
// evaluates them (see goorder.go). What runs only sometimes (the right side of && and ||, a match arm)
// keeps its steps to itself, in a `do` of its own.

const noteExcept = "-- A definition that can stop gives an Except: `.error` with the defect where the program stops (a division\n" +
	"-- by zero, an overflow, a Go panic or nil pointer), and `.ok` with its value where it returns. A theorem about\n" +
	"-- one states that it gives `.ok`, so a proof of it shows that the function does not stop on its requires."

// defectKinds are the constructors of Defect, in the order they are declared.
var defectKinds = []string{"divByZero", "overflow", "index", "nil", "shift", "panic", contractKind}

// contractKind is the kind of a requires clause that does not hold where a
// function is called (see requires.go).
const contractKind = "contract"

// defectDecl declares the defects, named n, inside the file's namespace, as
// Whisker.Defect of Whisker's Lean library declares them, for a file that
// does not import it. contract says that the file uses the kind of a broken
// requires, which a file that does not is written without.
func defectDecl(n string, contract bool) string {
	var b strings.Builder
	b.WriteString("inductive " + n + " where\n")
	for _, k := range defectKinds {
		if k == contractKind && !contract {
			continue
		}
		b.WriteString("  | " + k + "\n")
	}
	b.WriteString("  deriving Repr, DecidableEq\n")
	return b.String()
}

// step is what is done ahead of a term: a check, `if cond then .error .kind`,
// a binding, `let name : typ ← m`, of what a definition that can stop gives,
// or, with no name, m alone, which gives nothing but .error where it stops.
type step struct {
	cond, kind   string
	name, typ, m string
	// of is, where Lean would not find the type of m on its own, the type of
	// the defects of its Except.
	of string
}

// steps gathers the steps of the expressions of one statement.
type steps struct {
	pre []step
	// moved are, in a Go function, the steps of what gc evaluates ahead of
	// the rest of the expression being written, which pre holds (see
	// goorder.go).
	moved []step
	// once says that a check made twice is made once, as one of a Go
	// function is: what it reads is the same both times.
	once bool
	// n counts the steps ever added, so that a caller can tell whether a part
	// it wrote added any.
	n int
	// checks counts the checks ever added: the places of the definition's
	// own.
	checks int
	// fresh counts the names made up for bindings.
	fresh int
	// taken reports a name that a made-up one must not be.
	taken func(string) bool
	// oneLine writes what is monadic on one line, as a theorem's statement
	// has to be; otherwise it is a `do` block over several.
	oneLine bool
	// inRun says that the term being written is of Whisker.Run, not of an
	// Except (see run.go).
	inRun bool
	// settled holds the conditions of checks that are false where the term
	// being written runs, as a condition around it rules them out: such a
	// check cannot stop the function and is left out. It is replaced, never
	// changed in place, so that a part can put back what it was given.
	settled map[string]bool
}

// check adds `if cond then .error .kind`, unless cond is settled false.
func (s *steps) check(cond, kind string) {
	if s.settled[cond] {
		return
	}
	s.pre = append(s.pre, step{cond: cond, kind: kind})
	s.n++
	s.checks++
}

// bind adds a binding of m, a term of an Except, and answers the name that
// holds its value. typ is the value's Lean type, "" when unknown.
func (s *steps) bind(m, typ string) string {
	n := s.freshName()
	s.pre = append(s.pre, step{name: n, typ: typ, m: m})
	s.n++
	return n
}

// run adds m, a term of an Except Unit that is done for where it stops, a
// place the definition can stop at.
func (s *steps) run(m string) {
	s.checks++
	s.pre = append(s.pre, step{m: m})
	s.n++
}

// freshName makes up a name that nothing else in the definition has.
func (s *steps) freshName() string {
	for {
		s.fresh++
		n := fmt.Sprintf("__v%d", s.fresh)
		if s.taken == nil || !s.taken(n) {
			return n
		}
	}
}

// place adds a binding of m, a term of an Except that gives .error of its
// own, a place the definition can stop at, as a check is; it answers the name
// that holds its value.
func (s *steps) place(m, typ string) string {
	s.checks++
	return s.bind(m, typ)
}

// pureName answers how Lean's pure is written: by its full name where a
// parameter, a local or a function called pure would hide it.
func (s *steps) pureName() string {
	if s.taken != nil && s.taken("pure") {
		return "Pure.pure"
	}
	return "pure"
}

// assuming runs f with the conditions conds settled false as well, and puts
// back those settled before.
func (s *steps) assuming(conds []string, f func()) {
	outer := s.settled
	if len(conds) > 0 {
		s.settled = maps.Clone(outer)
		if s.settled == nil {
			s.settled = map[string]bool{}
		}
		for _, c := range conds {
			s.settled[c] = true
		}
	}
	f()
	s.settled = outer
}

// unsettle forgets the settled conditions that mention one of names, as what
// the names hold has changed, and answers what was settled before.
func (s *steps) unsettle(names []string) map[string]bool {
	outer := s.settled
	for c := range outer {
		if mentionsAny(c, names) {
			s.settled = maps.Clone(outer)
			maps.DeleteFunc(s.settled, func(c string, _ bool) bool { return mentionsAny(c, names) })
			break
		}
	}
	return outer
}

// mentionsAny reports whether the Lean term c has one of names among its
// identifiers, the parts of a dotted name included. A name is compared
// whole, as it is written: «match» or «c#2» in its guillemets, which hold
// what the identifier is.
func mentionsAny(c string, names []string) bool {
	return slices.ContainsFunc(identifiers(c), func(w string) bool { return slices.Contains(names, w) })
}

// identifiers answers the identifiers of a Lean term, each part of a dotted
// name on its own: a run of letters, digits, _ and ', or a name in
// «guillemets» with them.
func identifiers(c string) []string {
	var out []string
	rs := []rune(c)
	for i := 0; i < len(rs); {
		switch {
		case rs[i] == '«':
			j := i + 1
			for j < len(rs) && rs[j] != '»' {
				j++
			}
			j = min(j+1, len(rs))
			out = append(out, string(rs[i:j]))
			i = j
		case identRune(rs[i]):
			j := i + 1
			for j < len(rs) && identRune(rs[j]) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
		default:
			i++
		}
	}
	return out
}

func identRune(r rune) bool {
	return r == '_' || r == '\'' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// take answers the steps gathered so far and starts again.
func (s *steps) take() []step {
	pre := slices.Concat(s.moved, s.pre)
	s.moved, s.pre = nil, nil
	if !s.once {
		return pre
	}
	made := map[string]bool{}
	return slices.DeleteFunc(pre, func(st step) bool {
		if st.m != "" {
			return false
		}
		again := made[st.cond]
		made[st.cond] = true
		if again {
			s.checks--
		}
		return again
	})
}

// apart runs f with no steps gathered, and answers those it added, what gc
// evaluates first and the rest, with those gathered before it put back.
func (s *steps) apart(f func()) (moved, rest []step) {
	outerMoved, outer := s.moved, s.pre
	s.moved, s.pre = nil, nil
	f()
	moved, rest = s.moved, s.pre
	s.moved, s.pre = outerMoved, outer
	return moved, rest
}

// aside runs f with no steps gathered, and answers the steps it added, with
// those gathered before it put back.
func (s *steps) aside(f func()) []step {
	var mine []step
	outerMoved, outer := s.moved, s.pre
	s.moved, s.pre = nil, nil
	f()
	mine = s.take()
	s.moved, s.pre = outerMoved, outer
	return mine
}

// lines writes steps as the lines of a `do` block, each ending in a line break.
func (s *steps) lines(pre []step) string {
	var b strings.Builder
	for _, st := range pre {
		if st.m == "" {
			if s.inRun {
				fmt.Fprintf(&b, "Run.check (%s) .%s\n", st.cond, st.kind)
				continue
			}
			if st.kind == contractKind {
				b.WriteString(nestMark)
			}
			fmt.Fprintf(&b, "if %s then .error .%s\n", st.cond, st.kind)
			continue
		}
		if st.name == "" {
			// A Run need not show that it ends where it calls itself, and so
			// needs no hypothesis of a check that passed.
			if !s.inRun {
				b.WriteString(nestMark)
			}
			b.WriteString(st.m + "\n")
			continue
		}
		decl := "let " + st.name
		if st.typ != "" {
			decl += " : " + st.typ
		}
		if rest, ok := strings.CutPrefix(st.m, "do\n"); ok {
			fmt.Fprintf(&b, "%s ← do\n%s\n", decl, indent(rest))
			continue
		}
		if strings.Contains(st.m, "\n") {
			// A term over several lines (a match that first binds its
			// subject) is a `do` of its own, so that Lean reads all of it
			// as the term bound and none of it as a step of this block.
			fmt.Fprintf(&b, "%s ← do\n%s\n", decl, indent(st.m))
			continue
		}
		fmt.Fprintf(&b, "%s ← %s\n", decl, st.m)
	}
	return b.String()
}

// nestMark starts the line of a check of a called function's requires, which
// nest writes around the lines after it.
const nestMark = "\x01"

// nest writes each check of requires marked in the lines of a `do` block, with
// the rest of its block inside it: `if c then .error .contract else do`, or,
// of requires that can stop, a match on what they give. So Lean has that the
// check passed as a hypothesis where it shows that a recursive call ends,
// which it has not of a line of a `do` block on its own. held and failed are
// the names the match binds.
func nest(term, held, failed string) string {
	if !strings.Contains(term, nestMark) {
		return term
	}
	lines := strings.Split(term, "\n")
	for i, l := range lines {
		at := strings.Index(l, nestMark)
		if at < 0 {
			continue
		}
		pad, check := l[:at], l[at+len(nestMark):]
		end := i + 1
		for end < len(lines) && (lines[end] == "" || strings.HasPrefix(lines[end], pad)) {
			end++
		}
		// The rest of the block, moved in.
		var rest []string
		for _, r := range lines[i+1 : end] {
			rest = append(rest, strings.TrimPrefix(r, pad))
		}
		inner := indent(nest(strings.Join(rest, "\n"), held, failed))
		head := check + " else do"
		if !strings.HasPrefix(check, "if ") {
			head = fmt.Sprintf("match %s : %s with\n| .error %s => .error %s\n| .ok _ => do", held, check, failed, failed)
		}
		block := pad + strings.ReplaceAll(head+"\n"+inner, "\n", "\n"+pad)
		out := slices.Concat(lines[:i], []string{block})
		if end < len(lines) {
			out = append(out, nest(strings.Join(lines[end:], "\n"), held, failed))
		}
		return strings.Join(out, "\n")
	}
	return term
}

// finish writes the steps and then the value term as what a `do` block ends
// with. A value that is what the last binding holds is that binding's term
// itself.
func (s *steps) finish(pre []step, term string) string {
	last := s.pureName() + " " + atom(term)
	if n := len(pre); n > 0 && pre[n-1].m != "" && pre[n-1].name == term {
		last, pre = pre[n-1].m, pre[:n-1]
	}
	if s.oneLine {
		return s.wrap(pre, last)
	}
	return s.lines(pre) + last
}

// wrap writes steps around last on one line: a check as an `if`, a binding
// with >>=.
func (s *steps) wrap(pre []step, last string) string {
	out := last
	for i := len(pre) - 1; i >= 0; i-- {
		st := pre[i]
		if st.m == "" {
			if s.inRun {
				out = fmt.Sprintf("Run.check (%s) .%s >>= fun _ => %s", st.cond, st.kind, out)
				continue
			}
			out = fmt.Sprintf("if %s then .error .%s else %s", st.cond, st.kind, out)
			continue
		}
		binder := st.name
		if binder == "" {
			binder = "_"
		}
		if st.typ != "" {
			binder = fmt.Sprintf("(%s : %s)", st.name, st.typ)
		}
		m := atom(st.m)
		if st.of != "" {
			if s.inRun {
				m = fmt.Sprintf("(%s : Run %s)", m, atom(st.typ))
			} else {
				m = fmt.Sprintf("(%s : Except %s %s)", m, st.of, atom(st.typ))
			}
		}
		out = fmt.Sprintf("%s >>= fun %s => %s", m, binder, out)
	}
	return out
}

// monadic writes the steps and the value term as a term of an Except: what
// is pure as `pure`, and anything else as a `do` block (on one line, the
// steps around it).
func (s *steps) monadic(pre []step, term string) string {
	body := s.finish(pre, term)
	if s.oneLine || len(pre) == 0 {
		return body
	}
	return "do\n" + indent(body)
}

// letIn writes the binding of v to n ahead of the term that follows it: on a
// line of its own, or, on one line, ended by `;`.
func (s *steps) letIn(n, v string) string {
	if s.oneLine {
		return fmt.Sprintf("let %s := %s; ", n, v)
	}
	return fmt.Sprintf("let %s := %s\n", n, v)
}

// afterLet is the term next as the lines after a let: Lean would read a line
// that starts with - as subtracted from the value the let gives.
func afterLet(next string) string {
	if strings.HasPrefix(next, "-") {
		return "(" + next + ")"
	}
	return next
}

// then writes steps ahead of m, a term of an Except: as a `do` of its own
// (on one line, the steps around it).
func (s *steps) then(pre []step, m string) string {
	if s.oneLine {
		return s.wrap(pre, m)
	}
	return "do\n" + indent(s.lines(pre)+m)
}

// branch writes `if cond then a else b` of two terms of an Except.
func (s *steps) branch(cond, a, b string) string {
	if s.oneLine {
		return fmt.Sprintf("if %s then %s else %s", cond, paren(a), paren(b))
	}
	return fmt.Sprintf("if %s then\n%s\nelse\n%s", cond, indent(a), indent(b))
}

// flat writes a term over several lines on one: each line break and the
// indentation after it become one space, and the marks of closeArms
// parentheses. A term written on one line has no
// `do` in it, and a line break in a string is written as \n, so nothing else
// changes.
func flat(s string) string {
	lines := strings.Split(s, "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = strings.TrimLeft(lines[i], " ")
	}
	return asParens.Replace(strings.Join(lines, " "))
}

// paren parenthesizes a term that has a space in it.
func paren(s string) string {
	if strings.ContainsAny(s, " \n") {
		return "(" + s + ")"
	}
	return s
}

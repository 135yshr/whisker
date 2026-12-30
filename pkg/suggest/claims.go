package suggest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/builtins"
)

// Candidates are the claims written for f, a function or method of pkg, in the
// order they are tried and shown. A function left out has none.
func Candidates(pkg Package, f Func) []Candidate {
	if f.LeftOut != "" {
		return nil
	}
	s := newShape(pkg, f)
	out := []Candidate{s.stops()}
	if s.object {
		out = append(out, s.notNegative()...)
		out = append(out, s.writtenAndRead()...)
	} else {
		out = append(out, s.identities()...)
		out = append(out, s.characters()...)
		out = append(out, s.limits()...)
		out = append(out, s.invariances()...)
		out = append(out, s.roundTrips()...)
		out = append(out, s.agreements()...)
		out = append(out, s.validators()...)
	}
	return append(out, orders(pkg, f)...)
}

func (s *shape) stops() Candidate {
	inner := "_ := " + s.invoke("") + "\ntrue"
	c := s.candidate(NoStop, s.base+"DoesNotStop", "Bool", slices.Concat(s.wide, s.madeRequires()), "result", s.binding(inner, "true"))
	c.Stops = true
	return c
}

// resultName is the Whisker type a call of f gives, and false when no claim is
// written of the result.
func resultName(f Func) (string, bool) {
	r := f.Result
	if r == nil || r.Kind == Object {
		return "", false
	}
	name := typeName(r.Kind, r.Elem)
	if f.Fails {
		name = "Result[" + name + ", String]"
	}
	return name, true
}

func (s *shape) identities() []Candidate {
	result, ok := resultName(s.f)
	if !ok || s.text < 0 || s.f.Result.Kind != String {
		return nil
	}
	requires := slices.Clone(s.bounds)
	if s.size >= 0 {
		// Only what fits in the length or width asked for is to come back.
		requires = append(requires, s.atMost("len(toRunes("+s.names[s.text]+"))"))
	}
	var out []Candidate
	for _, class := range classes {
		given := class.helper + "(" + s.names[s.text] + ")"
		want := given
		if s.f.Fails {
			want = "Ok(" + given + ")"
		}
		c := s.candidate(Unchanged, s.base+class.suffix, result, requires, "result == "+want, s.invoke(given), class.helper)
		for _, wider := range class.wider {
			c.Wider = append(c.Wider, s.base+wider)
		}
		out = append(out, c)
	}
	return out
}

// atMost says that the Int expr is no more than the size parameter.
func (s *shape) atMost(expr string) string {
	name := s.names[s.size]
	if s.types[s.size] == "UInt" {
		return fmt.Sprintf("match toUInt(%s) { Some(k) => k <= %s, None => false }", expr, name)
	}
	return expr + " <= " + name
}

// onResult writes the candidate that claim holds of the result, which is of
// the value v. A call that fails claims nothing, and an input it fails on is
// not one of those the claim was tried on.
func (s *shape) onResult(typ int, suffix string, claim func(v string) string, used ...string) Candidate {
	result, _ := resultName(s.f)
	requires := slices.Clone(s.bounds)
	ensures := claim("result")
	if s.f.Fails {
		requires = append(requires, "match "+s.invoke("")+" { Ok(_) => true, Err(_) => false }")
		ensures = "match result { Ok(v) => " + claim("v") + ", Err(_) => true }"
	}
	c := s.candidate(typ, s.base+suffix, result, requires, ensures, s.invoke(""), used...)
	c.Whole = !s.f.Fails
	return c
}

func (s *shape) characters() []Candidate {
	if _, ok := resultName(s.f); !ok || s.text < 0 || s.f.Result.Kind != String {
		return nil
	}
	text := s.names[s.text]
	var texts []string
	for i, t := range s.types {
		if t == "String" {
			texts = append(texts, s.names[i])
		}
	}
	given := strings.Join(texts, " + ")
	out := []Candidate{
		s.onResult(Characters, "KeepsInk", func(v string) string { return "inkOf(" + v + ") == inkOf(" + text + ")" }, "inkOf"),
		s.onResult(Characters, "AddsNoCharacter", func(v string) string {
			return "len(filter(toRunes(" + v + "), fn(c Rune) { !contains(" + given + ", runesToString([c])) })) == 0"
		}),
	}
	for _, sym := range symbols {
		out = append(out, s.onResult(Characters, sym.suffix, func(v string) string { return fmt.Sprintf("!contains(%s, %q)", v, sym.text) }))
	}
	return out
}

func (s *shape) limits() []Candidate {
	if _, ok := resultName(s.f); !ok {
		return nil
	}
	var out []Candidate
	switch r := s.f.Result; r.Kind {
	case String, List:
		if s.size < 0 {
			return nil
		}
		length := "len(toRunes(%s))"
		if r.Kind == List {
			length = "len(%s)"
		}
		out = append(out, s.onResult(Limits, "FitsTheLimit", func(v string) string { return s.atMost(fmt.Sprintf(length, v)) }))
		if r.Kind == String {
			lines := s.onResult(Limits, "LinesFitTheLimit", func(v string) string {
				return fmt.Sprintf("len(filter(split(%s, \"\\n\"), fn(line String) { !(%s) })) == 0", v, s.atMost("len(toRunes(line))"))
			})
			lines.Wider = []string{s.base + "FitsTheLimit"}
			out = append(out, lines)
		}
	case Int, UInt:
		if r.Kind == Int {
			out = append(out, s.onResult(Limits, "IsNotNegative", func(v string) string { return v + " >= 0" }))
		}
		var most, suffix string
		switch {
		case s.text >= 0:
			most, suffix = "2 * len(toRunes("+s.names[s.text]+"))", "IsAtMostTwiceTheLength"
		case len(s.types) == 1 && s.types[0] == "Rune":
			most, suffix = "2", "IsAtMostTwo"
		default:
			return out
		}
		out = append(out, s.onResult(Limits, suffix, func(v string) string {
			if r.Kind == UInt {
				return fmt.Sprintf("match toInt(%s) { Some(k) => k <= %s, None => false }", v, most)
			}
			return v + " <= " + most
		}))
	}
	return out
}

// same says that the calls a and b of f came to the same: where f fails, both
// values are the same, or both failed, whatever they said.
func same(f Func, a, b string) string {
	if !f.Fails {
		return a + " == " + b
	}
	return fmt.Sprintf("match (%s, %s) { (Ok(a), Ok(b)) => a == b, (Err(_), Err(_)) => true, _ => false }", a, b)
}

func (s *shape) invariances() []Candidate {
	result, ok := resultName(s.f)
	if !ok || s.text < 0 {
		return nil
	}
	var out []Candidate
	for _, change := range changes {
		for _, domain := range domains {
			// A text of letters has no hyphen to change.
			if change.helper == "swappedOf" && strings.Contains(domain.suffix, "Letters") {
				continue
			}
			text := s.names[s.text]
			if domain.helper != "" {
				text = domain.helper + "(" + text + ")"
			}
			compared := change.against(text)
			// Writing a character for another writes the text anew, where a
			// byte of no character comes back changed: what it is compared
			// with is written anew too.
			if change.helper == "swappedOf" && domain.helper == "" {
				compared = "runesToString(toRunes(" + text + "))"
			}
			given, against := change.given(text), s.invoke(compared)
			c := s.candidate(Invariant, s.base+change.suffix+domain.suffix, result, s.bounds,
				same(s.f, "result", against), s.invoke(given), change.helper, domain.helper)
			if domain.helper != "" {
				c.Wider = []string{s.base + change.suffix}
				if domain.suffix == "OfLetters" {
					c.Wider = append(c.Wider, s.base+change.suffix+"OfLettersWithMarks")
				}
			} else {
				c.Whole = true
			}
			out = append(out, c)
		}
	}
	return out
}

// partners are the pairs of words two functions that undo each other are told
// apart by: the one that reads, and the one that writes.
var partners = [][2]string{
	{"Unescape", "Escape"}, {"Decode", "Encode"}, {"Unquote", "Quote"},
	{"Unmarshal", "Marshal"}, {"Decompress", "Compress"}, {"Parse", "Format"}, {"Parse", ""},
}

// find is the function of the package called name that can be run, and false
// when there is none.
func (s *shape) find(name string) (Func, bool) {
	for _, g := range s.pkg.Funcs {
		if g.Name == name && g.Recv == "" && g.LeftOut == "" && !slices.ContainsFunc(g.Params, func(t Type) bool { return t.Kind == Object }) {
			return g, true
		}
	}
	return Func{}, false
}

// reads says that r takes what w gives and gives what w takes, each one value.
func reads(r, w Func) bool {
	return len(r.Params) == 1 && len(w.Params) == 1 && r.Result != nil && w.Result != nil &&
		r.Result.Kind == w.Params[0].Kind && r.Result.Elem == w.Params[0].Elem &&
		w.Result.Kind == r.Params[0].Kind && w.Result.Elem == r.Params[0].Elem &&
		!r.Params[0].Named && !w.Params[0].Named
}

// undone is the candidate that second gives back what first was given: where
// first fails, only what it takes is tried.
func (s *shape) undone(name string, first, second Func) Candidate {
	in := newShape(s.pkg, first)
	arg := in.names[0]
	requires := slices.Clone(in.bounds)
	given := in.invoke("")
	if first.Fails {
		requires = append(requires, "match "+given+" { Ok(_) => true, Err(_) => false }")
	}
	want := arg
	if second.Fails {
		want = "Ok(" + arg + ")"
	}
	result, _ := resultName(second)
	body := in.call(second, []string{given})
	ensures := "result == " + want
	if first.Fails {
		body = fmt.Sprintf("match %s {\nOk(v) => %s\nErr(_) => %s\n}", given, in.call(second, []string{"v"}), want)
	}
	return in.candidate(RoundTrip, name, result, requires, ensures, body)
}

func (s *shape) roundTrips() []Candidate {
	var out []Candidate
	for _, p := range partners {
		if !strings.Contains(s.f.Name, p[0]) {
			continue
		}
		w, ok := s.find(strings.Replace(s.f.Name, p[0], p[1], 1))
		if !ok || w.Name == s.f.Name || !reads(s.f, w) {
			continue
		}
		out = append(out, s.undone(s.base+"ReadsBack"+capital(w.Name), w, s.f), s.undone(s.base+"WritesBackFor"+capital(w.Name), s.f, w))
		break
	}
	// A number written as text reads back as itself.
	if r := s.f.Result; (strings.HasPrefix(s.f.Name, "Parse") || s.f.Name == "Atoi") && len(s.f.Params) == 1 && s.text == 0 &&
		r != nil && !r.Named && (r.Kind == Int || r.Kind == UInt) {
		n := emptyShape(s.pkg, s.f, nil)
		name := n.param(Type{Kind: r.Kind})
		want := name
		if s.f.Fails {
			want = "Ok(" + name + ")"
		}
		result, _ := resultName(s.f)
		out = append(out, n.candidate(RoundTrip, s.base+"ReadsNumbersBack", result, nil, "result == "+want, n.call(s.f, []string{"toString(" + name + ")"})))
	}
	return out
}

// variants are what the name of a function that does what another does, for
// another sort of input, ends in.
var variants = []string{"InString", "String", "Bytes"}

func (s *shape) agreements() []Candidate {
	result, ok := resultName(s.f)
	if !ok {
		return nil
	}
	var out []Candidate
	for _, suffix := range variants {
		base, cut := strings.CutSuffix(s.f.Name, suffix)
		if !cut || base == "" {
			continue
		}
		g, found := s.find(base)
		if !found || g.Fails != s.f.Fails || g.Result == nil || *g.Result != *s.f.Result || !slices.Equal(g.Params, s.f.Params) {
			continue
		}
		c := s.candidate(Agreement, s.base+"AgreesWith"+capital(g.Name), result, s.bounds, same(s.f, "result", s.call(g, s.args(""))), s.invoke(""))
		c.Whole = true
		out = append(out, c)
	}
	// RuneWidth is StringWidth of a text of that one character.
	if rest, cut := strings.CutPrefix(s.f.Name, "Rune"); cut && len(s.f.Params) > 0 && s.f.Params[0].Kind == Rune {
		g, found := s.find("String" + rest)
		if found && g.Fails == s.f.Fails && g.Result != nil && *g.Result == *s.f.Result && len(g.Params) == len(s.f.Params) &&
			g.Params[0].Kind == String && slices.Equal(g.Params[1:], s.f.Params[1:]) {
			args := s.args("")
			args[0] = "runesToString([" + args[0] + "])"
			c := s.candidate(Agreement, s.base+"AgreesWith"+capital(g.Name), result, s.bounds, same(s.f, "result", s.call(g, args)), s.invoke(""))
			out = append(out, c)
		}
	}
	return out
}

// isValidator reports whether f says whether a text is one of a sort: its name
// says so, and it gives a Bool, or nothing but an error.
func isValidator(f Func) bool {
	name := strings.ToLower(f.Name)
	named := strings.HasPrefix(name, "valid") || strings.HasPrefix(name, "isvalid") || strings.HasSuffix(name, "valid")
	gives := f.Result != nil && f.Result.Kind == Bool && !f.Fails || f.Result == nil && f.Fails
	return named && gives && len(f.Params) == 1 && f.Params[0].Kind == String
}

// validators are the claims that what a function accepts, the validator f
// accepts, and the other way round.
func (s *shape) validators() []Candidate {
	if !isValidator(s.f) {
		return nil
	}
	var out []Candidate
	for _, g := range s.pkg.Funcs {
		if _, ok := s.find(g.Name); !ok || g.Recv != "" || g.Name == s.f.Name || isValidator(g) ||
			len(g.Params) == 0 || g.Params[0].Kind != String {
			continue
		}
		isBool := g.Result != nil && g.Result.Kind == Bool
		if !g.Fails && !isBool {
			continue
		}
		in := newShape(s.pkg, g)
		call := in.invoke("")
		valid := in.call(s.f, []string{in.names[0]})
		if s.f.Fails {
			valid = "match " + valid + " { Ok(_) => true, Err(_) => false }"
		}
		accepted := call
		switch {
		case g.Fails && isBool:
			accepted = "match " + call + " { Ok(b) => b, Err(_) => false }"
		case g.Fails:
			accepted = "match " + call + " { Ok(_) => true, Err(_) => false }"
		}
		out = append(out, in.holds(Agreement, s.base+"AcceptsWhat"+capital(g.Name)+"Accepts", []string{accepted}, valid))
		if g.Fails {
			fails := "match " + call + " { Ok(_) => true, Err(_) => false }"
			out = append(out, in.holds(Agreement, s.base+"AcceptsOnlyWhat"+capital(g.Name)+"Takes", []string{valid}, fails))
		}
	}
	return out
}

// notNegative claims of a number made from a value of the package that it is
// not negative.
func (s *shape) notNegative() []Candidate {
	if r := s.f.Result; r == nil || r.Kind != Int || s.f.Fails {
		return nil
	}
	return []Candidate{s.holds(Limits, s.base+"IsNotNegative", nil, s.invoke("")+" >= 0")}
}

// writtenAndRead claims that what the String method of a value writes makes a
// value that writes the same.
func (s *shape) writtenAndRead() []Candidate {
	maker, ok := s.pkg.Makers[s.f.Recv]
	if s.f.Name != "String" || !ok || len(s.f.Params) != 0 || s.f.Result == nil || s.f.Result.Kind != String || s.f.Fails ||
		len(maker.Params) != 1 || maker.Params[0].Kind != String {
		return nil
	}
	written := s.invoke("")
	again := s.qualifier + "." + member(maker.Name) + "(" + written + ")"
	claim := fmt.Sprintf("%s.%s() == %s", again, member(s.f.Name), written)
	if maker.Fails {
		claim = fmt.Sprintf("match %s {\nOk(w) => w.%s() == %s\nErr(_) => false\n}", again, member(s.f.Name), written)
	}
	return []Candidate{s.holds(RoundTrip, s.base+"ReadsBack", nil, claim)}
}

// orderWords name a function that says whether one value comes before another,
// and threeWayWords one that gives a number below, at or above 0 for it.
var orderWords = []string{"Less", "LessThan", "Before", "After", "Greater", "GreaterThan"}

// orders are the laws of an order, for a function or method that compares two
// values of one sort.
func orders(pkg Package, f Func) []Candidate {
	takes := f.takes()
	r := f.Result
	if len(takes) != 2 || takes[0] != takes[1] || r == nil || f.Fails || r.Named {
		return nil
	}
	strict := slices.Contains(orderWords, f.Name) && r.Kind == Bool
	threeWay := (strings.HasPrefix(f.Name, "Compare") || f.Name == "Cmp") && r.Kind == Int
	if !strict && !threeWay {
		return nil
	}
	s := emptyShape(pkg, f, takes)
	for range 3 {
		s.add(takes[0])
	}
	a, b, c := s.operands[0].expr, s.operands[1].expr, s.operands[2].expr
	call := func(x, y string) string { return s.call(f, []string{x, y}) }
	laws := [][2]string{
		{"IsNotBeforeItself", "!" + call(a, a)},
		{"IsNotBothWays", fmt.Sprintf("!(%s && %s)", call(a, b), call(b, a))},
		{"CarriesOver", fmt.Sprintf("!%s || !%s || %s", call(a, b), call(b, c), call(a, c))},
	}
	if threeWay {
		laws = [][2]string{
			{"IsNothingToItself", call(a, a) + " == 0"},
			{"IsTheOppositeTheOtherWay", fmt.Sprintf("(%s < 0) == (%s > 0)", call(a, b), call(b, a))},
			{"CarriesOver", fmt.Sprintf("!(%s < 0 && %s < 0) || %s < 0", call(a, b), call(b, c), call(a, c))},
		}
	}
	out := make([]Candidate, len(laws))
	for i, law := range laws {
		out[i] = s.holds(Order, s.base+law[0], nil, law[1])
	}
	return out
}

// Unique renames the candidates of all whose names are taken, by another or
// by a builtin or a helper, so that one program can hold them.
func Unique(all [][]Candidate) {
	taken := map[string]bool{}
	for _, name := range builtins.Names() {
		taken[name] = true
	}
	for name := range helpers {
		taken[name] = true
	}
	for _, group := range all {
		renamed := map[string]string{}
		for i := range group {
			c := &group[i]
			name := c.Name
			for n := 2; taken[name]; n++ {
				name = fmt.Sprintf("%s%d", c.Name, n)
			}
			if name != c.Name {
				c.Source = strings.Replace(c.Source, "fn "+c.Name+"(", "fn "+name+"(", 1)
				renamed[c.Name], c.Name = name, name
			}
			taken[name] = true
			for j, wider := range c.Wider {
				if to, ok := renamed[wider]; ok {
					c.Wider[j] = to
				}
			}
		}
	}
}

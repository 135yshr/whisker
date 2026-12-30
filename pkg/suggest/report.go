package suggest

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/formatter"
)

// Tried is a function and what became of its candidates.
type Tried struct {
	Func       Func
	Candidates []Candidate
	Trials     []Trial
}

// Result is what suggest found of a package.
type Result struct {
	// Path is the Go package's import path.
	Path string
	// Seed and Count are what the inputs were made from.
	Seed  uint64
	Count int
	// Tried are the functions that have candidates, and LeftOut those that do
	// not, both in the order of their names.
	Tried   []Tried
	LeftOut []Func
	// Code has the report give the code of the claims that held too, which a
	// line says otherwise.
	Code bool
}

// Program writes the Whisker program that declares candidates: the imports
// and the helpers they use, then each of them, as `whisker fmt` writes it.
func Program(candidates []Candidate) string {
	imports, used := uses(candidates)
	var b strings.Builder
	writeHead(&b, imports, used)
	for _, c := range candidates {
		b.WriteString("\n")
		b.WriteString(c.Source)
	}
	return format(b.String())
}

func uses(candidates []Candidate) (imports, used []string) {
	for _, c := range candidates {
		imports = append(imports, c.Imports...)
		used = append(used, c.Helpers...)
	}
	slices.Sort(imports)
	slices.Sort(used)
	return slices.Compact(imports), slices.Compact(used)
}

func writeHead(b *strings.Builder, imports, used []string) {
	for _, line := range imports {
		b.WriteString(line + "\n")
	}
	for _, name := range used {
		b.WriteString("\n")
		b.WriteString(helpers[name])
	}
}

func format(src string) string { return formatter.FormatSource(src, "suggest.wsk") }

// found is a candidate with its trial and class.
type found struct {
	c     Candidate
	t     Trial
	class Class
}

func (t Tried) found() []found {
	out := make([]found, len(t.Candidates))
	for i, c := range t.Candidates {
		out[i] = found{c, t.Trials[i], Classify(c, t.Trials[i])}
	}
	return out
}

// of are the candidates of fs in one of classes.
func of(fs []found, classes ...Class) []found {
	var out []found
	for _, f := range fs {
		if slices.Contains(classes, f.class) {
			out = append(out, f)
		}
	}
	return out
}

// held are the claims no input broke that say something: that a call does not
// stop is not said again where another claim of every input held.
func held(fs []found) []found {
	out := of(fs, Held)
	// Another claim says it only where it was tried on all the inputs "does
	// not stop" was, and every one of both ended.
	return slices.DeleteFunc(out, func(stop found) bool {
		return stop.c.Stops && stop.t.Slow == 0 && slices.ContainsFunc(fs, func(f found) bool {
			return f.c.Whole && !f.c.Stops && f.class == Held && f.t.Slow == 0 && f.t.Cases >= stop.t.Cases
		})
	})
}

// look are the claims a few inputs broke, those fewest broke first.
func look(fs []found) []found {
	out := of(fs, Look)
	// A change that all of a domain breaks on a few inputs is not said again
	// for each part of it.
	names := map[string]bool{}
	for _, f := range out {
		names[f.c.Name] = true
	}
	out = slices.DeleteFunc(out, func(f found) bool {
		return f.c.Type == Invariant && slices.ContainsFunc(f.c.Wider, func(w string) bool { return names[w] })
	})
	rate := func(f found) float64 {
		cases, broken := Counts(f.c, f.t)
		return float64(broken) / float64(cases)
	}
	slices.SortStableFunc(out, func(a, b found) int { return cmp.Compare(rate(a), rate(b)) })
	return out
}

// shown are the candidates a person is shown: those no input broke and those
// a few did.
func (r Result) shown() (kept, looked []found) {
	for _, t := range r.Tried {
		fs := t.found()
		kept = append(kept, held(fs)...)
		looked = append(looked, look(fs)...)
	}
	return kept, looked
}

// Write prints what was found.
func (r Result) Write(w io.Writer) {
	total := len(r.Tried) + len(r.LeftOut)
	fmt.Fprintf(w, "%s: claims tried for %d of %d exported %s, %d inputs each, seed %d\n",
		r.Path, len(r.Tried), total, plural(total, "function"), r.Count, r.Seed)
	for _, why := range reasons {
		var names []string
		for _, f := range r.LeftOut {
			if f.LeftOut == why {
				names = append(names, f.Key())
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(w, "  left out %d, since %s: %s\n", len(names), why, strings.Join(names, ", "))
		}
	}
	kept, looked := r.shown()
	given := slices.Clone(looked)
	if r.Code {
		given = append(given, kept...)
	}
	if len(given) > 0 {
		var all []Candidate
		for _, f := range given {
			all = append(all, f.c)
		}
		imports, used := uses(all)
		var b strings.Builder
		writeHead(&b, imports, used)
		fmt.Fprintf(w, "\nThe claims below use:\n\n%s", indent(format(b.String())))
	}
	for _, t := range r.Tried {
		t.write(w, r.Code)
	}
	fmt.Fprintf(w, "\n%d %s held on every input tried, %d to be looked at. Nothing here is proved: `whisker check` proves what it can of the claims you keep.\n",
		len(kept), plural(len(kept), "claim"), len(looked))
}

func (t Tried) write(w io.Writer, code bool) {
	fs := t.found()
	fmt.Fprintf(w, "\n== %s\n", t.Func.Key())
	if look := look(fs); len(look) > 0 {
		fmt.Fprintf(w, "\nTo be looked at. Each is a bug, or a thing the library does not promise, and a person decides which:\n")
		for _, f := range look {
			cases, broken := Counts(f.c, f.t)
			fmt.Fprintf(w, "\n%s", indent(format(f.c.Source)))
			fmt.Fprintf(w, "  broke on %d of %d inputs (%s)\n", broken, cases, Rate(broken, cases))
			for _, line := range f.example() {
				fmt.Fprintf(w, "    %s\n", line)
			}
		}
	}
	if held := held(fs); len(held) > 0 {
		fmt.Fprintf(w, "\nHeld on every input tried, which is not a proof:\n")
		for _, f := range held {
			cases, _ := Counts(f.c, f.t)
			if code {
				fmt.Fprintf(w, "\n%s", indent(format(f.c.Source)))
			}
			fmt.Fprintf(w, "  %s: %s, on %d inputs%s\n", f.c.Name, f.c.Says, cases, slow(f.t))
		}
	}
	for _, line := range notShown(fs) {
		fmt.Fprintf(w, "\n%s", line)
	}
	if len(of(fs, Look))+len(held(fs)) == 0 {
		fmt.Fprintf(w, "\nNo claim to show.")
	}
	fmt.Fprintln(w)
}

// example says inputs that broke a claim and what came of them.
func (f found) example() []string {
	if len(f.t.Examples) == 0 {
		out := []string{"input: " + Visible(f.t.StopArgs)}
		first := f.t.StopSaid
		if at, msg, ok := strings.Cut(first, ": "); ok && strings.Count(at, ":") >= 2 {
			first = msg
		}
		if first != "" {
			out = append(out, "stops with: "+Visible(first))
		}
		return out
	}
	var out []string
	for _, e := range f.t.Examples {
		line := "input: " + Visible(e.Args)
		if e.Gives != "" && e.Gives != "false" {
			line += "  gives: " + Visible(e.Gives)
		}
		share := ""
		if f.t.Shapes > 1 {
			share = fmt.Sprintf("  (%d%% of them)", (e.Of*100+f.t.Grouped/2)/f.t.Grouped)
		}
		out = append(out, line+share)
	}
	if more := f.t.Shapes - len(f.t.Examples); more > 0 {
		out = append(out, fmt.Sprintf("and %d more %s of input", more, plural(more, "shape")))
	}
	if _, broken := Counts(f.c, f.t); f.t.Grouped < broken {
		out = append(out, fmt.Sprintf("(shapes and shares are of the first %d)", f.t.Grouped))
	}
	return out
}

// Visible writes the characters of text that show as nothing, or on the one
// before them, by their numbers, so that a person sees what was given.
func Visible(text string) string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsMark(r) || r > 0x7F && !unicode.IsGraphic(r) || r != ' ' && unicode.IsSpace(r) && r > 0x7F {
			fmt.Fprintf(&b, "\\u{%X}", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func slow(t Trial) string {
	if t.Slow == 0 {
		return ""
	}
	return fmt.Sprintf("; %d more did not end within the steps a run has", t.Slow)
}

// notShown counts the claims that are not shown, and says why.
func notShown(fs []found) []string {
	var out []string
	add := func(class Class, say func(n int, fs []found) string) {
		if some := of(fs, class); len(some) > 0 {
			out = append(out, say(len(some), some))
		}
	}
	claims := func(n int, what string) string {
		return fmt.Sprintf("Not shown: %d %s %s", n, plural(n, "claim"), what)
	}
	add(Often, func(n int, _ []found) string {
		return claims(n, fmt.Sprintf("broke on more than %d%% of inputs.", MaxBroken))
	})
	// What left too few is the difference between a claim that asks too much and
	// a function that stops, or is slow.
	var stopped, unended, unmet int
	for _, f := range of(fs, Few) {
		switch {
		case f.t.Cases >= MinCases:
			stopped++
		case f.t.Slow > 0:
			unended++
		default:
			unmet++
		}
	}
	for _, few := range []struct {
		n   int
		why string
	}{
		{stopped, "gave a result on fewer than %d inputs: the call stopped on others (see the claim that it never stops with an error)."},
		{unended, "ran to an end on fewer than %d inputs: others did not end within the steps a run has."},
		{unmet, "had fewer than %d inputs that meet the requires."},
	} {
		if few.n > 0 {
			out = append(out, claims(few.n, fmt.Sprintf(few.why, MinCases)))
		}
	}
	add(Stopping, func(n int, _ []found) string {
		return claims(n, "broke on no input, but the call stopped on some (see the claim that it never stops with an error).")
	})
	add(Untried, func(n int, some []found) string { return claims(n, "could not be tried: "+some[0].t.Not) })
	add(Undecided, func(n int, some []found) string {
		are, them, why := "are", "them", some[0].t.Undecided
		if n == 1 {
			are, them = "is", "it"
		}
		// What the clock ended, another machine, or a quieter one, may not.
		by := ": " + why
		if strings.Contains(why, "still running") {
			by = " by the time limit (" + why + ")"
		}
		return claims(n, are+" undecided"+by+", so nothing is known of "+them+".")
	})
	return out
}

// File writes what -write puts in a file: the claims that held and that
// passes says `whisker check` passes, and the others shown as comments. It is
// "" when there is no claim to write.
func (r Result) File(passes func(name string) bool) string {
	kept, looked := r.shown()
	if len(kept)+len(looked) == 0 {
		return ""
	}
	var all []Candidate
	for _, f := range slices.Concat(kept, looked) {
		all = append(all, f.c)
	}
	// An import or a helper that only a commented claim uses is there too, so
	// that taking the comment out is all it takes to have the claim.
	imports, used := uses(all)
	var b strings.Builder
	fmt.Fprintf(&b, "// Claims about %s, written by whisker suggest with seed %d.\n", r.Path, r.Seed)
	b.WriteString("// Each held on the inputs it was tried on. None is proved. `whisker check`\n" +
		"// proves each, counts as tried and not proved one over Go it cannot prove,\n" +
		"// or refuses it, as where its solver answers `unknown`. Delete a claim it\n" +
		"// refuses, or keep it as a property in a _test.wsk file. The solver can take\n" +
		"// a minute over a claim: check a few claims at a time.\n\n")
	writeHead(&b, imports, used)
	commented := func(f found) {
		for line := range strings.Lines(format(f.c.Source)) {
			b.WriteString("// " + line)
		}
	}
	for _, f := range kept {
		cases, _ := Counts(f.c, f.t)
		if !passes(f.c.Name) {
			fmt.Fprintf(&b, "\n// Held on %d inputs, but the inputs `whisker check` makes do not try it:\n", cases)
			commented(f)
			continue
		}
		fmt.Fprintf(&b, "\n// Held on %d inputs.\n%s", cases, f.c.Source)
	}
	for _, f := range looked {
		cases, broken := Counts(f.c, f.t)
		first := f.t.StopArgs
		if len(f.t.Examples) > 0 {
			first = f.t.Examples[0].Args
		}
		fmt.Fprintf(&b, "\n// To be looked at: broke on %d of %d inputs, one being\n// %s\n", broken, cases, Visible(first))
		commented(f)
	}
	return format(b.String())
}

// Kept are the names of the claims File would write as code.
func (r Result) Kept() []string {
	kept, _ := r.shown()
	names := make([]string, len(kept))
	for i, f := range kept {
		names[i] = f.c.Name
	}
	return names
}

func indent(s string) string {
	var b strings.Builder
	for line := range strings.Lines(s) {
		if line != "\n" {
			b.WriteString("  ")
		}
		b.WriteString(line)
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// Program writes the program that declares the claims of r called names.
func (r Result) Program(names []string) string {
	var out []Candidate
	for _, t := range r.Tried {
		for _, c := range t.Candidates {
			if slices.Contains(names, c.Name) {
				out = append(out, c)
			}
		}
	}
	return Program(out)
}

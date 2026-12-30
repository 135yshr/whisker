package suggest

import (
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

// shown are the candidates a person is shown: those no input broke and those
// a few did.
func (r Result) shown() (held, look []found) {
	for _, t := range r.Tried {
		fs := t.found()
		held = append(held, of(fs, Held)...)
		look = append(look, of(fs, Look)...)
	}
	return held, look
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
				names = append(names, f.Name)
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(w, "  left out %d, since %s: %s\n", len(names), why, strings.Join(names, ", "))
		}
	}
	held, look := r.shown()
	if len(held)+len(look) > 0 {
		var all []Candidate
		for _, f := range slices.Concat(held, look) {
			all = append(all, f.c)
		}
		imports, used := uses(all)
		var b strings.Builder
		writeHead(&b, imports, used)
		fmt.Fprintf(w, "\nThe claims below use:\n\n%s", indent(format(b.String())))
	}
	for _, t := range r.Tried {
		t.write(w)
	}
	fmt.Fprintf(w, "\n%d %s held on every input tried, %d to be looked at. Nothing here is proved: `whisker check` proves what it can of the claims you keep.\n",
		len(held), plural(len(held), "claim"), len(look))
}

func (t Tried) write(w io.Writer) {
	fs := t.found()
	fmt.Fprintf(w, "\n== %s\n", t.Func.Name)
	if look := of(fs, Look); len(look) > 0 {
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
	if held := of(fs, Held); len(held) > 0 {
		fmt.Fprintf(w, "\nHeld on every input tried, which is not a proof:\n")
		for _, f := range held {
			cases, _ := Counts(f.c, f.t)
			fmt.Fprintf(w, "\n%s", indent(format(f.c.Source)))
			fmt.Fprintf(w, "  held on %d inputs%s\n", cases, slow(f.t))
		}
	}
	for _, line := range notShown(fs) {
		fmt.Fprintf(w, "\n%s", line)
	}
	if len(of(fs, Look, Held)) == 0 {
		fmt.Fprintf(w, "\nNo claim to show.")
	}
	fmt.Fprintln(w)
}

// example says the input that broke a claim and what came of it.
func (f found) example() []string {
	args, said := f.t.Args, f.t.Said
	if args == "" {
		args, said = f.t.StopArgs, f.t.StopSaid
	}
	out := []string{"input: " + Visible(args)}
	lines := strings.Split(strings.TrimRight(said, "\n"), "\n")
	// A broken claim names what the function gave, among the values of the
	// clause; anything else that stopped the call is its first line.
	for _, line := range lines[1:] {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "result = "); ok {
			if f.c.Stops {
				break
			}
			return append(out, "gives: "+Visible(value))
		}
	}
	first := lines[0]
	if at, msg, ok := strings.Cut(first, ": "); ok && strings.Count(at, ":") >= 2 {
		first = msg
	}
	if first != "" {
		out = append(out, "stops with: "+Visible(first))
	}
	return out
}

// Visible writes the characters of text that show as nothing, or on the one
// before them, as Whisker's escapes, so that a person sees what was given.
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
	add(Often, func(n int, some []found) string {
		var rates []string
		for _, f := range some {
			cases, broken := Counts(f.c, f.t)
			rates = append(rates, f.c.Name+" "+Rate(broken, cases))
		}
		return claims(n, fmt.Sprintf("broke on more than %d%% of inputs (%s).", MaxBroken, strings.Join(rates, ", ")))
	})
	add(Few, func(n int, _ []found) string {
		return claims(n, fmt.Sprintf("had fewer than %d inputs that meet the requires.", MinCases))
	})
	add(Stopping, func(n int, _ []found) string {
		return claims(n, "broke on no input, but the call stopped on some (see the claim that it does not stop).")
	})
	add(Untried, func(n int, some []found) string { return claims(n, "could not be tried: "+some[0].t.Not) })
	add(Undecided, func(n int, some []found) string {
		return claims(n, "are undecided: "+some[0].t.Undecided+", so nothing is known of them.")
	})
	return out
}

// File writes what -write puts in a file: the claims that held, and those to
// be looked at as comments, so that `whisker check` passes on it as it is. It
// is "" when there is no claim to write.
func (r Result) File() string {
	held, look := r.shown()
	if len(held)+len(look) == 0 {
		return ""
	}
	var all []Candidate
	for _, f := range slices.Concat(held, look) {
		all = append(all, f.c)
	}
	// An import or a helper that only a commented claim uses is there too, so
	// that taking the comment out is all it takes to have the claim.
	imports, used := uses(all)
	var b strings.Builder
	fmt.Fprintf(&b, "// Claims about %s, written by whisker suggest with seed %d.\n", r.Path, r.Seed)
	fmt.Fprintf(&b, "// Each held on the inputs it was tried on. None is proved.\n\n")
	writeHead(&b, imports, used)
	for _, f := range held {
		cases, _ := Counts(f.c, f.t)
		fmt.Fprintf(&b, "\n// Held on %d inputs.\n%s", cases, f.c.Source)
	}
	for _, f := range look {
		cases, broken := Counts(f.c, f.t)
		fmt.Fprintf(&b, "\n// To be looked at: broke on %d of %d inputs, the first being\n// %s\n", broken, cases, Visible(f.t.Args+f.t.StopArgs))
		for line := range strings.Lines(format(f.c.Source)) {
			b.WriteString("// " + line)
		}
	}
	return format(b.String())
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

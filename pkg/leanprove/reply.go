package leanprove

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The AI's reply is divided into sections, each headed by a line of its own:
//
//	### lemmas
//	### termination <definition>
//	### proof <theorem>
//
// Anything ahead of the first heading is ignored, and so are the lines of a
// Markdown code fence.
const (
	headLemmas      = "### lemmas"
	headTermination = "### termination "
	headProof       = "### proof "
)

// ParseReply reads the proofs out of the AI's reply. A section for a theorem or
// a definition the file does not have is an error, so that a misspelled name
// does not pass for a proof that was left out.
func (f *File) ParseReply(reply string) (Proofs, error) {
	p := Proofs{Termination: map[string]string{}, Theorems: map[string]string{}}
	var cur *strings.Builder
	var lemmas strings.Builder
	sections := map[string]*strings.Builder{}
	for _, line := range strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```"):
			continue
		case trimmed == headLemmas:
			cur = &lemmas
			continue
		case strings.HasPrefix(trimmed, headTermination):
			name := strings.TrimSpace(strings.TrimPrefix(trimmed, headTermination))
			if !slices.Contains(f.Defs, name) {
				return p, fmt.Errorf("there is no definition named %s to give a termination proof for", name)
			}
			if slices.Contains(f.Measured, name) {
				return p, fmt.Errorf("%s has its termination proof written under it already: give none", name)
			}
			cur = &strings.Builder{}
			sections["t:"+name] = cur
			continue
		case strings.HasPrefix(trimmed, headProof):
			name := strings.TrimSpace(strings.TrimPrefix(trimmed, headProof))
			if !slices.Contains(f.Theorems, name) {
				return p, fmt.Errorf("there is no theorem named %s to prove", name)
			}
			cur = &strings.Builder{}
			sections["p:"+name] = cur
			continue
		}
		if cur != nil {
			cur.WriteString(line + "\n")
		}
	}
	p.Lemmas = lemmas.String()
	for k, b := range sections {
		kind, name, _ := strings.Cut(k, ":")
		if kind == "t" {
			p.Termination[name] = b.String()
		} else {
			p.Theorems[name] = b.String()
		}
	}
	return p, nil
}

// forbidden are the words no proof may use. Some leave a proof unfinished or
// take something on trust (sorry, axiom, native_decide); the rest could change
// what a statement of the file means, or what Lean checks, without touching
// the statement's text: a new notation or instance, an option that turns the
// kernel's check off, a command run while the file is read.
var forbidden = []string{
	"sorry", "admit", "axiom", "axioms", "native_decide", "ofReduceBool", "ofReduceNat",
	"notation", "macro", "macro_rules", "syntax", "elab", "elab_rules", "declare_syntax_cat",
	"infix", "infixl", "infixr", "prefix", "postfix",
	"instance", "attribute", "set_option", "open", "export", "import",
	"namespace", "section", "end", "variable", "universe", "mutual",
	"def", "abbrev", "structure", "inductive", "class", "opaque", "unsafe", "partial",
	"implemented_by", "extern", "local", "scoped",
	"run_cmd", "run_tac", "run_elab", "run_meta", "initialize", "builtin_initialize",
	"deriving", "debug", "example",
}

var (
	word       = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_'!?.]*`)
	hashCmd    = regexp.MustCompile(`#[A-Za-z]`)
	attributes = regexp.MustCompile(`@\[([^\]]*)\]`)
	// quoted is a name in «»: an identifier whatever its letters spell, so
	// «axiom», the name of a function called axiom, is no axiom command.
	// Only letters, digits and _ may stand between the marks. Wherever Lean
	// reads such a span, in a comment, a string or as a name, it holds no
	// command; a span with anything else in it, a space, a comment mark, a
	// quote or a #, is scanned as it is, so /- « -/ axiom x : False /- » -/,
	// which Lean reads as an axiom between two comments, is turned away.
	quoted = regexp.MustCompile(`«[\p{L}\p{N}_]+»`)
)

// Check reports the first thing in the proofs that cannot be taken, whatever
// Lean would make of it.
func (p Proofs) Check() error {
	check := func(where, text string, theorems bool) error {
		// A line of the markers would end the part, or start another, when
		// the proof file is read again.
		for line := range strings.SplitSeq(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), markPrefix) {
				return fmt.Errorf("%s has a line that starts with %s, as the markers of a proof file do", where, markPrefix)
			}
		}
		// The spaces keep the words on each side apart, as Lean reads them:
		// axiom«x» is axiom and then a name, not one word.
		text = quoted.ReplaceAllString(text, " name ")
		if hashCmd.MatchString(text) {
			return fmt.Errorf("%s runs a # command", where)
		}
		for _, m := range attributes.FindAllStringSubmatch(text, -1) {
			if strings.TrimSpace(m[1]) != "simp" {
				return fmt.Errorf("%s gives the attribute @[%s]; only @[simp] may be given", where, m[1])
			}
		}
		for _, w := range word.FindAllString(text, -1) {
			// A dotted name is checked a part at a time: Lean.ofReduceBool is
			// as much ofReduceBool as the bare name is.
			for part := range strings.SplitSeq(w, ".") {
				if slices.Contains(forbidden, part) {
					return fmt.Errorf("%s uses %q, which a proof here may not use", where, part)
				}
				if !theorems && (part == "theorem" || part == "lemma") {
					return fmt.Errorf("%s declares a theorem; theorems of your own go in the lemmas section", where)
				}
			}
		}
		return nil
	}
	if err := check("the lemmas section", p.Lemmas, true); err != nil {
		return err
	}
	for _, name := range sortedKeys(p.Termination) {
		t := strings.TrimSpace(p.Termination[name])
		if !strings.HasPrefix(t, "termination_by") && !strings.HasPrefix(t, "decreasing_by") {
			return fmt.Errorf("the termination proof of %s must start with termination_by or decreasing_by", name)
		}
		if err := check("the termination proof of "+name, t, false); err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(p.Theorems) {
		if err := check("the proof of "+name, p.Theorems[name], false); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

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
			if slices.Contains(f.Run, name) {
				return p, fmt.Errorf("%s is a Run, which needs no termination proof: give none", name)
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

// terminationStart is what a termination proof starts with.
var terminationStart = regexp.MustCompile(`^(?:termination_by\??|decreasing_by)(?:[^A-Za-z0-9_'!?.]|$)`)

// Check reports the first thing in the proofs that cannot be taken, whatever
// Lean would make of it.
func (p Proofs) Check() error {
	check := func(where, text string, theorems bool) error {
		if err := refuse(text, theorems); err != nil {
			return fmt.Errorf("%s %w", where, err)
		}
		return nil
	}
	if err := check("the lemmas section", p.Lemmas, true); err != nil {
		return err
	}
	for _, name := range sortedKeys(p.Termination) {
		t := strings.TrimSpace(p.Termination[name])
		if !terminationStart.MatchString(t) {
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

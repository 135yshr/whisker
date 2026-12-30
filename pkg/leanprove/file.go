// Package leanprove fills the `sorry` of a file that `export lean` wrote, with
// proofs that an AI writes and Lean checks.
//
// The AI is never trusted. It supplies only the text of proofs: the tactics of
// each theorem, a termination proof for a recursive definition, and theorems
// of its own to help. The statements stay as the export wrote them, since the
// file is put together here, and a proof is taken only when Lean accepts the
// whole file, nothing in it says sorry, and every theorem and definition
// rests on Lean's own axioms alone.
//
// The file written marks each proof with comments (see ReadMarked), so that
// its proofs can be taken out of it again: checked once more against the
// source with no AI, or kept when the AI is asked for the others.
package leanprove

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"

	leanlib "github.com/135yshr/whisker/lean"
)

// File is an exported Lean file, with the places a proof goes found in it.
type File struct {
	// Source is the file as the export wrote it.
	Source string
	// Namespace is the namespace the file's declarations are in.
	Namespace string
	// Imports are the modules the file imports: Whisker's Lean library, when
	// the export could import it (see BuildLibrary).
	Imports []string
	// Theorems are the theorems to prove, in the order of the file.
	Theorems []string
	// Statements holds, for each theorem, its statement as the export wrote
	// it: from the word theorem to the := of its proof.
	Statements map[string]string
	// Defs are the definitions, in the order of the file. Lean may need to be
	// shown that a recursive one terminates.
	Defs []string
	// Measured are the definitions whose termination proof the export wrote
	// under them, a Go loop's: no proof of it is asked for or taken.
	Measured []string
	// Run are the definitions of the type Run, which need no termination
	// proof: a recursive one is a partial_fixpoint, which the export wrote,
	// and Lean asks none of the others. No proof of one is asked for or taken.
	Run []string
}

// ModelsBegin and ModelsEnd are the lines an older export wrote the models of
// the standard library a file calls between, ahead of its definitions, before
// they moved into the library (lean.StdModule): the definitions and lemmas
// between them are the export's, and no proof of them is asked for or taken.
const (
	ModelsBegin = "-- The models of Go's strings, unicode and unicode/utf8, and of the runtime's string builtins, that the file calls."
	ModelsEnd   = "-- End of the models."
)

var (
	defLine       = regexp.MustCompile(`^def (\S+)`)
	namespaceLine = regexp.MustCompile(`^namespace (\S+)$`)
	importsLine   = regexp.MustCompile(`^import (\S+)$`)
	runHead       = regexp.MustCompile(`^def \S+ (?:.*[)\] }] )?: (?:_root_\.)?Whisker\.Run .* := do$`)
)

// Read finds the theorems and definitions of an exported file.
func Read(source string) (*File, error) {
	f := &File{Source: source, Statements: map[string]string{}}
	lines := strings.Split(source, "\n")
	starts := lineStarts(lines)
	inModels := false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if m := namespaceLine.FindStringSubmatch(line); m != nil && f.Namespace == "" {
			f.Namespace = m[1]
		}
		if m := importsLine.FindStringSubmatch(line); m != nil && f.Namespace == "" {
			f.Imports = append(f.Imports, m[1])
		}
		switch line {
		case ModelsBegin:
			inModels = true
		case ModelsEnd:
			inModels = false
		}
		if inModels {
			continue
		}
		// The theorem of a clause with a requirement ID is protected.
		if theoremStart.MatchString(line) {
			h, ok := readHead(source[starts[i]:])
			if !ok {
				// A theorem passed over would be one -check never checks.
				return nil, fmt.Errorf("line %d: the theorem has no := that starts its proof", i+1)
			}
			if h.sorry {
				f.Theorems = append(f.Theorems, h.name)
				f.Statements[h.name] = h.statement
			}
			// A line of the header, one in a comment, is no other theorem.
			i += h.lastLine
			continue
		}
		if m := defLine.FindStringSubmatch(line); m != nil {
			f.Defs = append(f.Defs, m[1])
			if runHead.MatchString(line) && slices.Contains(f.Imports, leanlib.RunModule) {
				f.Run = append(f.Run, m[1])
			}
			// The clauses come under the body, before the blank line that
			// ends the definition.
			for _, l := range lines[i+1:] {
				if l == "" {
					break
				}
				if strings.HasPrefix(l, "termination_by") || strings.HasPrefix(l, "decreasing_by") {
					f.Measured = append(f.Measured, m[1])
					break
				}
			}
		}
	}
	if f.Namespace == "" {
		return nil, fmt.Errorf("the file has no namespace: it was not written by export lean")
	}
	return f, nil
}

// unmeasured are the definitions that may need a termination proof: those
// the export wrote none under, and that are not a Run.
func (f *File) unmeasured() []string {
	var out []string
	for _, d := range f.Defs {
		if !slices.Contains(f.Measured, d) && !slices.Contains(f.Run, d) {
			out = append(out, d)
		}
	}
	return out
}

// Proofs are what the AI supplies: the text that goes in each place.
type Proofs struct {
	// Lemmas are theorems of the AI's own, put ahead of the theorems to prove.
	Lemmas string
	// Termination holds, for a definition, the termination_by or decreasing_by
	// clause that goes after its body.
	Termination map[string]string
	// Theorems holds, for a theorem, the tactics of its proof.
	Theorems map[string]string
}

// StatementHash is what the marker of a proof records of the statement it
// proves: sha256: and the first 16 hex digits of the statement's SHA-256.
func StatementHash(statement string) string {
	sum := sha256.Sum256([]byte(statement))
	return hashPrefix + hex.EncodeToString(sum[:])[:hashDigits]
}

// Assemble writes the file with the proofs in place, each part between the
// markers of a proof file (see ReadMarked). A theorem with no proof keeps its
// sorry.
func (f *File) Assemble(p Proofs) string {
	lines := strings.Split(f.Source, "\n")
	starts := lineStarts(lines)
	var out []string
	lemmasPlaced := strings.TrimSpace(p.Lemmas) == ""
	placeLemmas := func() {
		if lemmasPlaced {
			return
		}
		lemmasPlaced = true
		out = append(out, markLemmas)
		out = append(out, strings.Split(dedent(p.Lemmas), "\n")...)
		out = append(out, markEnd, "")
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if m := defLine.FindStringSubmatch(line); m != nil {
			// The body runs to the first line that is blank or starts a new
			// declaration; the clause goes under it.
			j := i + 1
			for j < len(lines) && lines[j] != "" && strings.HasPrefix(lines[j], " ") {
				j++
			}
			out = append(out, lines[i:j]...)
			// Only blank lines are trimmed: the first line's indentation is
			// as much a part of the layout as the others'.
			if t := p.Termination[m[1]]; strings.TrimSpace(t) != "" && slices.Contains(f.unmeasured(), m[1]) {
				out = append(out, markTermination+m[1])
				out = append(out, strings.Split(dedent(t), "\n")...)
				out = append(out, markEnd)
			}
			i = j - 1
			continue
		}
		if strings.HasPrefix(line, "-- Each theorem states a ") {
			placeLemmas()
		}
		if theoremStart.MatchString(line) {
			if h, ok := readHead(f.Source[starts[i]:]); ok && h.sorry {
				placeLemmas()
				if proof := p.Theorems[h.name]; strings.TrimSpace(proof) != "" {
					// The markers are comments in the tactics, lined up with
					// them: the header above stays as the export wrote it.
					out = append(out, lines[i:i+h.byLine]...)
					out = append(out, lines[i+h.byLine][:h.byEnd])
					out = append(out, indent(markProof+h.name+" "+StatementHash(h.statement)))
					out = append(out, indent(dedent(proof)))
					out = append(out, indent(markEnd))
					i += h.lastLine
					continue
				}
				out = append(out, lines[i:i+h.lastLine+1]...)
				i += h.lastLine
				continue
			}
		}
		if line == "end "+f.Namespace {
			placeLemmas()
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// dedent takes off the indentation that every line of s shares.
func dedent(s string) string {
	lines := strings.Split(s, "\n")
	// Blank lines ahead of the text and after it go; the indentation of the
	// first line stays, for the common part to be found.
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	common := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if common < 0 || n < common {
			common = n
		}
	}
	for i, l := range lines {
		switch {
		case strings.TrimSpace(l) == "":
			lines[i] = ""
		case common > 0:
			lines[i] = l[common:]
		}
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	return strings.Join(lines, "\n")
}

func indent(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = "  " + l
		}
	}
	return strings.Join(lines, "\n")
}

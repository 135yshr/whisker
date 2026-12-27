package leanprove

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// pieces are what the texts of TestTheTokensAreLeans are made of: what a
// proof is written with, and the marks where a reading of it could differ
// from Lean's.
var pieces = []string{
	" ", " ", " ", "\n", "x", "h'", "α₁", "axiom", "instance", "by", "where", "r", "s", "e", "exact?", "«end»", "«a", "»", "_", "λ", "ₐ", "⁻¹", "é", "日",
	"0", "1", "12", "0x", "0xF", "0b1", "0o7", "1e5", "1e", "1_0", ".", "..", ".5", ".x", "'", "'a'", `'\n'`, `'"'`, `'\''`, "''", "]'", "×'",
	`"`, `"`, `"a"`, `\`, `\q`, `\n`, `\"`, "--", "/-", "-/", "/--", "/-!", "/", "-", "<-", "<", "!", "?", "#", "%", "@[", "[", "]", "(", ")", "⟨", "⟩",
	":=", "+", "|", "$", "`", "`x", "=>", "·", "∀", "≤", "\t", "\r", "{", "}", ",", ";",
}

var fieldOrDoc = regexp.MustCompile(`\.\d|/--|/-!`)

// Lean divides a text the rules take as tokenize does: no name, number or
// literal of the one starts or ends inside one of the other, and Lean reads
// nothing in what is a comment or a string here. A text that is taken and read
// in another way could hide a word, or a theorem, from the rules.
func TestTheTokensAreLeans(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	r := rand.New(rand.NewPCG(1, 2))
	var texts []string
	var divided [][]token
	for len(texts) < 20000 {
		var b strings.Builder
		for range 1 + r.IntN(9) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		// A # command is refused before the text is divided; a number after a
		// dot is a field, and a /-- comment a declaration's, to the parser
		// alone.
		tokens, err := tokenize(b.String())
		if err == nil && !hashCmd.MatchString(b.String()) && !fieldOrDoc.MatchString(b.String()) {
			texts, divided = append(texts, b.String()), append(divided, tokens)
		}
	}
	file := filepath.Join(t.TempDir(), "texts")
	if err := os.WriteFile(file, []byte(strings.Join(texts, "\x00")), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--run", "testdata/tokens.lean", file, lib.Path)
	cmd.Env = LeanEnv("")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(texts) {
		t.Fatalf("%d lines for %d texts", len(lines), len(texts))
	}
	for i, line := range lines {
		if why := differ(divided[i], line); why != "" {
			t.Errorf("%q: %s: Lean reads %s", texts[i], why, line)
		}
	}
}

// differ says how the tokens Lean found, as testdata/tokens.lean prints them,
// are not those of ours, or "".
func differ(ours []token, line string) string {
	starts, ends := map[int]bool{}, map[int]bool{}
	for f := range strings.FieldsSeq(line) {
		var from, to int
		if n, _ := fmt.Sscanf(f, "!%d", &from); n == 1 {
			// An error at a symbol: Lean goes on with the next character.
			starts[from] = true
			continue
		}
		if n, _ := fmt.Sscanf(f, "%d-%d", &from, &to); n != 2 {
			return "an error in a comment or a space"
		}
		starts[from], ends[to] = true, true
	}
	for i, t := range ours {
		end := t.at + len(t.text)
		// A symbol, and a word that is part of one (exact?%), may go on.
		symbolNext := i+1 < len(ours) && ours[i+1].kind == symbolToken
		if t.kind != symbolToken && t.kind != spaceToken && (!starts[t.at] || !ends[end] && (t.kind != nameToken || !symbolNext)) {
			return fmt.Sprintf("%q is no token", t.text)
		}
		if t.kind == symbolToken {
			continue
		}
		for at := range starts {
			if t.at < at && at < end || t.kind == spaceToken && at == t.at {
				return fmt.Sprintf("a token starts in %q", t.text)
			}
		}
	}
	return ""
}

// words are what the parts of TestLeanReadsNoCommandOfAProofs are made of.
var words = []string{
	" ", " ", " ", " ", "\n", "\n", "\n  ", "theorem", "theorem a : True := trivial", "theorem b.{u} (x : Nat) : x = x := by", "lemma", "protected", "private", "nonrec",
	"noncomputable", "@[simp]", "@[", "simp", "/-- x -/", "/- opaque x -/", "/-x", "-/", "-- y\n", "by", "by/-x", "q", "q.{", "}", ".{by/-x", "u", ",", "'", "'a'", `"a"`, `"b c"`, `"`,
	"0x1", "0x1opaque z : Nat := 1", "opaque", "def z := 1", "where", "where z : Nat := 1", "let", "rec", "let rec z : Nat := 1", "in", "open", "native_decide", "decide", "+native",
	"include_str", "termination_by", "termination_by n", "decreasing_by", ":=", ":", "|", "=>", "fun x =>", "match n with", "(", ")", "[", "]", "⟨", "⟩", "trivial", "omega", "exact", "·", "<;>",
	"end", "axiom z : False", "instance", "if", "then", "else", "$", "`", "*", "_", "«end»", ".", "1", "?", "at", "#eval", "calc", "show", "from", "have", "=", "x", "do", "return",
}

// Whatever proofs the rules take, Lean's parser finds an error in the file, or
// reads no command in them but the theorems of the lemmas, and the file's own
// declarations as they are, with no modifier or where of a proof's. Compared
// with the file as whisker wrote it, one that is more than proofs is found.
func TestLeanReadsNoCommandOfAProofs(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	r := rand.New(rand.NewPCG(3, 4))
	part := func(start string, n int) string {
		for {
			var b strings.Builder
			b.WriteString(start)
			for range r.IntN(n) {
				b.WriteString(words[r.IntN(len(words))])
				if r.IntN(3) > 0 {
					b.WriteString(" ")
				}
			}
			if refuse(b.String(), start == "") == nil {
				return b.String()
			}
		}
	}
	dir := t.TempDir()
	exported, err := writeTemp(dir, "exported*", "def f (n : Nat) : Nat :=\n  n\n\ndef g (n : Nat) : Nat :=\n  n\n\ntheorem t (n : Nat) : n = n := by sorry\n\ntheorem s : True := by\n  trivial\n")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--run", "parse.lean", "--exported", exported}
	files := map[string]string{}
	for range 6000 {
		src := "def f (n : Nat) : Nat :=\n  n\n" + part("termination_by n\n", 4) + "\n\ndef g (n : Nat) : Nat :=\n  n\n\n" + part("", 5) +
			"\n\ntheorem t (n : Nat) : n = n := by\n" + part("  exact ", 5) + "\n\ntheorem s : True := by\n  trivial\n"
		var file string
		file, err = writeTemp(dir, "f*", src)
		if err != nil {
			t.Fatal(err)
		}
		files[file] = src
		args = append(args, file)
	}
	// Windows takes no more than 32767 characters of arguments: the files are
	// read a few hundred at a time.
	var output strings.Builder
	for some := range slices.Chunk(args[4:], 200) {
		run, err := runLean(t.Context(), bin, "", lib.Path, append(args[:4:4], some...)...)
		if err != nil {
			t.Fatal(err)
		}
		output.WriteString(run.Output)
	}
	allowed := regexp.MustCompile(`^definition:f definition:g (?:theorem:\S*\+? )*theorem:t (?:theorem:\S*\+? )*theorem:s$`)
	whole, other := 0, 0
	for line := range strings.Lines(output.String()) {
		// The rules let the text of the lemmas go on with the definition ahead
		// of it, here g, on line 6; nothing else may differ.
		// The path of a file on Windows starts with its drive, which has a
		// colon of its own.
		volume := filepath.VolumeName(line)
		path, at, _ := strings.Cut(line[len(volume):], ":")
		path = volume + path
		if strings.Contains(at, "not what whisker wrote") {
			other++
			if !strings.HasPrefix(at, "6:0:") {
				t.Errorf("a proof the rules took changes more than a proof: %sin:\n%s", line, files[path])
			}
		}
		file, commands, _ := strings.Cut(strings.TrimSpace(line), ": ")
		src, ok := files[file]
		if !ok {
			continue // an error
		}
		whole++
		if !allowed.MatchString(commands) {
			t.Errorf("Lean reads %s in:\n%s", commands, src)
		}
	}
	if whole < 50 {
		t.Errorf("Lean could parse %d files of %d: too few to say much\n%.2000s", whole, len(files), output.String())
	}
	t.Logf("%d files parsed whole, %d more with another g", whole, other)
}

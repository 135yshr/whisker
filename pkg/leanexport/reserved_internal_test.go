package leanexport

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
)

// Every word of Lean's, as keywords.txt of prove's rules lists them, is
// written so that Lean reads it as a name where the export writes one. Lean is
// asked of each, so a word it reserves that is written as it is fails here.
func TestEveryWordOfLeanIsWrittenAsAName(t *testing.T) {
	t.Parallel()
	lean, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "leanprove", "testdata", "keywords.txt"))
	if err != nil {
		t.Fatal(err)
	}
	isWord := regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_']*$`)
	var lines strings.Builder
	var words []string
	for line := range strings.Lines(string(data)) {
		_, w, _ := strings.Cut(strings.TrimSpace(line), " ")
		if strings.HasPrefix(line, "//") || w == "_" || !isWord.MatchString(w) {
			continue
		}
		words = append(words, w)
		fmt.Fprintf(&lines, "%s\t%s\t%s\n", w, name(w), varName(w))
	}
	// A word written as it is, which Lean reserves, is one it is seen to
	// refuse: the script is asked, and answers.
	lines.WriteString("as-it-is\tdef\tdef\n")
	for _, w := range []string{"meta", "def"} {
		if !slices.Contains(words, w) {
			t.Fatalf("keywords.txt has no %s", w)
		}
	}
	path := filepath.Join(t.TempDir(), "words")
	if err = os.WriteFile(path, []byte(lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(lean, "--run", "testdata/names.lean", path).Output()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := strings.Fields(string(out)); !slices.Equal(got, []string{"as-it-is"}) {
		t.Errorf("Lean does not read these as names: %q", got)
	}
}

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/formatter"
)

// suggestGo holds functions with a mistake planted in them, each beside one
// without it, one that panics on a rare input, and one with a side effect.
const suggestGo = `package text

import (
	"os"
	"strconv"
	"strings"
	"unicode"
)

// Snake puts a separator before a combining mark, which it should leave alone.
// strconv keeps Whisker from reading it, so that a proof of a claim about it
// is not looked for, which would take long.
func Snake(s string) string {
	if strconv.Quote("") == "" {
		return ""
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && unicode.IsMark(r) {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func SnakeRight(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(r)
	}
	return b.String()
}

// Wrap counts bytes where it should count characters.
func Wrap(s string, width int) string {
	if width <= 0 || len(s) <= width {
		return s
	}
	rs := []rune(s)
	n := min(width, len(rs))
	return string(rs[:n]) + "\n" + string(rs[n:])
}

func WrapRight(s string, width int) string {
	rs := []rune(s)
	if width <= 0 || len(rs) <= width {
		return s
	}
	return string(rs[:width]) + "\n" + string(rs[width:])
}

// First panics on a text that starts with a tab.
func First(s string) string {
	if strings.HasPrefix(s, "\t") {
		panic("a tab comes first")
	}
	return s
}

func Save(s string) string {
	_ = os.WriteFile("SAVED", []byte(s), 0o600)
	return s
}

// RuneWidth is how many columns a character takes.
func RuneWidth(r rune) int {
	if unicode.IsMark(r) || r == 0x200B || r == 0x200C || r == 0x200D || r == 0x2060 || r == 0xFEFF {
		return 0
	}
	return 1
}

type Kind struct{}

func Sort(k *Kind) {}
`

// suggestModule is a module with suggestGo in its package text.
func suggestModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	// A run is in a directory of its own, so the file is named in full.
	writeGuardFile(t, dir, "text/text.go", strings.Replace(suggestGo, "SAVED", filepath.ToSlash(filepath.Join(dir, "saved")), 1))
	return dir
}

func suggestIn(t *testing.T, dir string, args ...string) (out string, err error) {
	t.Helper()
	var o, notes bytes.Buffer
	err = suggestContracts(&o, &notes, dir, args)
	if notes.Len() > 0 {
		t.Logf("notes:\n%s", notes.String())
	}
	return o.String(), err
}

// sectionsOf are, of the part of out about the function name, the claims
// shown to be looked at and those shown as held.
func sectionsOf(out, name string) (look, held string) {
	_, part, _ := strings.Cut(out, "\n== "+name+"\n")
	part, _, _ = strings.Cut(part, "\n== ")
	before, held, _ := strings.Cut(part, "\nHeld on every input tried")
	if _, l, ok := strings.Cut(before, "To be looked at."); ok {
		look = l
	}
	held, _, _ = strings.Cut(held, "\nNot shown:")
	return look, held
}

func TestSuggestFindsThePlantedMistakes(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := suggestModule(t)
	args := []string{"-prop-count", "3000", "example.com/app/text"}
	out, err := suggestIn(t, dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ fn, broken, rightFn string }{
		{"Snake", "fn snakeKeepsLowercaseWithMarks(", "SnakeRight"},
		{"Wrap", "fn wrapKeepsLowercaseWithMarks(", "WrapRight"},
		{"First", "fn firstDoesNotStop(", ""},
	} {
		look, _ := sectionsOf(out, c.fn)
		if !strings.Contains(look, c.broken) {
			t.Errorf("%s: %s is not to be looked at:\n%s", c.fn, c.broken, out)
		}
		if c.rightFn == "" {
			continue
		}
		look, held := sectionsOf(out, c.rightFn)
		claim := strings.Replace(c.broken, strings.ToLower(c.fn[:1])+c.fn[1:], strings.ToLower(c.rightFn[:1])+c.rightFn[1:], 1)
		// A claim that held is a line: its name and what it says.
		claim = strings.TrimSuffix(strings.TrimPrefix(claim, "fn "), "(") + ": "
		if !strings.Contains(held, claim) || look != "" {
			t.Errorf("%s: %s did not hold:\n%s", c.rightFn, claim, out)
		}
	}
	for _, want := range []string{"stops with: ", "a tab comes first", "may have side effects, so it is never run: Save", "no exported function makes the value it takes from ones that can be made: Sort", "which is not a proof", "runeWidthIsNothingForNoWidth: gives 0"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "\nproved:") || strings.Contains(out, "== Save") {
		t.Errorf("output:\n%s", out)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "saved")); statErr == nil {
		t.Error("a function with a side effect was run")
	}
	again, err := suggestIn(t, dir, args...)
	if err != nil || again != out {
		t.Errorf("a second run differs (%v):\n%s\n---\n%s", err, out, again)
	}
}

func TestSuggestWritesANewFileThatCheckPasses(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	needZ3(t)
	offlineGo(t)
	dir := suggestModule(t)
	file := filepath.Join(dir, "claims.wsk")
	out, err := suggestIn(t, dir, "-prop-count", "3000", "-write", file, "example.com/app/text", "snake")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "== SnakeRight") || !strings.Contains(out, "== Snake\n") {
		t.Errorf("only the functions named:\n%s", out)
	}
	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if formatted := formatter.FormatSource(string(written), file); formatted != string(written) {
		t.Errorf("fmt changes the file:\n%s", formatted)
	}
	got, errs, code := checkIn(t, "-no-lean", file)
	if code != 0 || !strings.Contains(got, "All checks passed") {
		t.Errorf("check: code %d\n%s\n%s\n%s", code, got, errs, written)
	}
	if _, err := suggestIn(t, dir, "-write", file, "example.com/app/text"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("writing over a file: %v", err)
	}
	if after, err := os.ReadFile(file); err != nil || string(after) != string(written) {
		t.Errorf("the file changed: %v", err)
	}
}

func TestSuggestSaysWhatIsWrong(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := suggestModule(t)
	writeGuardFile(t, dir, "none/none.go", "package none\n\nfunc Now() int { return 1 }\n")
	for _, c := range []struct {
		dir  string
		args []string
		want string
	}{
		{dir, nil, "Please specify the import path"},
		{dir, []string{"-write", "x.go", "example.com/app/text"}, "takes the name of a .wsk file"},
		{dir, []string{"-prop-count", "0", "example.com/app/text"}, "-prop-count must be 1 or more"},
		{dir, []string{"example.com/app/missing"}, `Cannot read the Go package "example.com/app/missing"`},
		{t.TempDir(), []string{"example.com/app/text"}, "No go.mod in "},
		{dir, []string{"example.com/app/text", "Snak"}, "has no exported function Snak; did you mean Snake?"},
		{dir, []string{"example.com/app/none"}, "has no function suggest can try"},
	} {
		if _, err := suggestIn(t, c.dir, c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

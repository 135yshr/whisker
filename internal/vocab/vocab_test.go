// Package vocab holds one test: the repository no longer carries the words
// Whisker's ancestor, Meow, wrote its keywords, builtins and types in.
package vocab

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

// meowWords are the cat words of the language Whisker was forked from: the
// keywords, the builtin names and the type names it used. Each one now has a
// Whisker word (peek is match, basket is Dict, hairball is false) and a
// program, a message or a comment has no reason to say the old one.
var legacyWords = []string{
	"meow", "meowrt", "nyan", "nya", "bring", "sniff", "scratch", "paw", "lick", "picky",
	"peek", "hiss", "nab", "flaunt", "catnap", "yarn", "hairball", "kitty", "breed",
	"collar", "groom", "slink", "furball", "litter", "basket", "trill", "pounce", "beg",
	"vow", "prey", "catwalk", "zoomies", "chew_int", "chew_float", "sheathe",
	"unsheathe", "shred", "fluff", "scram", "whiff", "snag", "stalk", "knead", "prowl",
	"nibble", "scent", "tangle", "sift", "haul", "sniffed", "yowl", "hunt", "landing",
	"tumbled", "landed", "missed", "mystery", "palate", "purr", "clip", "bolt", "pose", "betray",
}

// meowWords finds a word on its own, in the plural too: baskets, scrams.
var meowWords = regexp.MustCompile(`(?i)\b(` + strings.Join(legacyWords, "|") + `)(s|es)?\b|\b(taste|chew)_|\bcat[- ]themed\b`)

// A name written in camelCase or snake_case holds words that \b does not see:
// builtinNya, TestReplacesAReturnedPeek, PeekValue, foo_peek. identifiers
// finds the names and parts splits one into its words, each checked alone, so
// that an allowed word does not hide the one after it.
var (
	identifiers = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]*`)
	parts       = regexp.MustCompile(`[A-Z]?[a-z0-9]+`)
	legacyPart  = regexp.MustCompile(`(?i)^(` + strings.Join(legacyWords, "|") + `)(s|es)?$`)
)

// embedded are the legacy words a name holds when it is made of more than one
// word. A name that is one word is already read by meowWords.
func embedded(line string) []string {
	var out []string
	for _, id := range identifiers.FindAllString(line, -1) {
		var ps []string
		chunks := strings.Split(id, "_")
		for i, chunk := range chunks {
			ps = append(ps, parts.FindAllString(chunk, -1)...)
			// chew_int is one word that has an underscore in it.
			if i+1 < len(chunks) && legacyPart.MatchString(chunk+"_"+chunks[i+1]) {
				out = append(out, chunk+"_"+chunks[i+1])
			}
		}
		if len(ps) < 2 {
			continue
		}
		for _, w := range ps {
			if legacyPart.MatchString(w) {
				out = append(out, w)
			}
		}
	}
	return out
}

// allowedFiles may say any of the words, for the reason each one gives.
var allowedFiles = map[string]string{
	"README.md":                    "says Whisker was forked from Meow",
	"CLAUDE.md":                    "says Meow is maintained apart and is not to be changed",
	"CHANGELOG.md":                 "is written by the release, and the past is the past",
	"internal/vocab/vocab_test.go": "lists the words",
	// Tests that the old words never reach a user.
	"internal/cli/check_test.go":             "checks no old word reaches a message",
	"internal/cli/guard_test.go":             "checks no old word reaches a message",
	"internal/cli/verify_test.go":            "checks no old word reaches a message",
	"pkg/whisker/run_test.go":                "checks no old word reaches a message",
	"pkg/codegen/gomembers_test.go":          "checks no old word reaches a message",
	"pkg/codegen/prefix_test.go":             "checks no old word reaches a message",
	"compiler/test_files_test.go":            "checks no old word reaches a message",
	"compiler/prop_contract_wording_test.go": "checks no old word reaches a message",
	"runtime/rt/keys_wording_test.go":        "checks no old word reaches a message",
	"runtime/rt/option_wording_test.go":      "checks no old word reaches a message",
	"pkg/leanexport/skipped_test.go":         "checks no old word reaches a message",
	"pkg/formatter/retired_return_test.go":   "reads an old source that still has the retired word",
}

// allowedWords are words that are also ordinary English, with where they are
// used so.
var allowedWords = []struct{ dir, word, why string }{
	{"pkg/goeffect/", "clip", "slices.Clip of Go"},
	{"pkg/goeffect/", "peek", "Peek of a reader of Go"},
	{"pkg/lexer/", "peek", "looks at the next rune"},
	{"pkg/whisker/", "peek", "looks at the next token"},
	{"runtime/rt/", "landed", "a write landed on a copy"},
	{"docs/functional-redesign.md", "missed", "a missed case"},
	{"docs/functional-redesign.md", "slink", "SlinkStmt, the AST node of a loop that was removed"},
	{"docs/functional-redesign.md", "bolt", "BoltStmt, the AST node of a loop that was removed"},
	{"pkg/dialect/dialect_test.go", "catwalk", "tests the retired catwalk_ prefix"},
	{"static/js/", "bring", "bring it into view"},
	{".claude/", "scratch", "a scratch file"},
	{"docs/spec.md", "bring", "brings in a Go package"},
	{"static/css/", "clip", "background-clip"},
	// Go values and programs the tests read: these words are data.
	{"runtime/rt/bridge_test.go", "hairball", "a Go string that is not read as true"},
	{"runtime/rt/bridge_test.go", "purr", "a method of a Go value"},
	{"runtime/rt/bridge_test.go", "nya", "a Go string a program reads"},
	{"runtime/rt/struct_test.go", "breed", "a dog's breed"},
	{"pkg/checker/checker_test.go", "purr", "a field of a Go value"},
	{"pkg/interpreter/interpreter_test.go", "purr", "a field of a Go value"},
	{"runtime/rt/bridge.go", "hairball", "explains why the string is not read as true"},
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test")
		}
		dir = parent
	}
}

func allowed(rel, word string) bool {
	if _, ok := allowedFiles[rel]; ok {
		return true
	}
	for _, a := range allowedWords {
		if strings.HasPrefix(strings.ToLower(word), a.word) && (rel == a.dir || strings.HasPrefix(rel, a.dir)) {
			return true
		}
	}
	return false
}

func TestNoMeowWordRemains(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	// The files git knows about: what a checkout has, not what a person left
	// lying around.
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err)
	}
	var rels []string
	for rel := range strings.SplitSeq(string(out), "\x00") {
		if rel == "" || strings.HasPrefix(rel, "static/playground/") {
			continue
		}
		rels = append(rels, rel)
	}
	// The files are read on every processor at once, each one's complaints
	// kept apart and reported in the order git lists the files.
	complaints := make([][]string, len(rels))
	next := make(chan int)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range next {
				complaints[i] = legacyWordsIn(root, rels[i])
			}
		})
	}
	for i := range rels {
		next <- i
	}
	close(next)
	wg.Wait()
	for _, cs := range complaints {
		for _, c := range cs {
			t.Error(c)
		}
	}
}

// legacyWordsIn says where the file rel, under root, uses a legacy word that
// is not allowed there: in its name or in its text.
func legacyWordsIn(root, rel string) []string {
	var complaints []string
	// A file's name is a word too.
	if w := meowWords.FindString(strings.ReplaceAll(filepath.Base(rel), "_", " ")); w != "" && !allowed(rel, w) {
		complaints = append(complaints, fmt.Sprintf("%s: the file name says %q", rel, w))
	}
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil || !utf8.Valid(data) || strings.ContainsRune(string(data[:min(len(data), 512)]), 0) {
		return complaints
	}
	for i, line := range strings.Split(string(data), "\n") {
		words := append(meowWords.FindAllString(line, -1), embedded(line)...)
		for _, w := range words {
			if !allowed(rel, w) {
				complaints = append(complaints, fmt.Sprintf("%s:%d: %q is a word of the language Whisker was forked from; say its Whisker word", rel, i+1, w))
			}
		}
	}
	return complaints
}

// Package docexamples holds the tests of the whisker code shown in the README,
// the documents and the site's pages, so that what they show stays what the
// language reads.
package docexamples

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/whisker"
)

type block struct {
	line   int
	source string
}

// blocks returns the ```whisker blocks of a Markdown file, each with the
// indentation of its fence taken off.
func blocks(t *testing.T, path string) []block {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []block
	var body []string
	indent, start := "", 0
	for i, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case start == 0 && strings.HasPrefix(trimmed, "```whisker"):
			indent, start, body = line[:len(line)-len(strings.TrimLeft(line, " \t"))], i+1, nil
		case start != 0 && trimmed == "```":
			out = append(out, block{start, strings.Join(body, "\n") + "\n"})
			start = 0
		case start != 0:
			body = append(body, strings.TrimPrefix(line, indent))
		}
	}
	if start != 0 {
		t.Fatalf("%s:%d: the block is not closed", path, start)
	}
	return out
}

// The documents the site shows (scripts/sync-docs.sh copies those of docs/)
// and the pages written for it. docs/functional-redesign.md and the other notes
// are not among them: they show syntax that was considered and dropped.
var pages = []string{
	"README.md",
	"docs/spec.md",
	"docs/reference.md",
	"docs/stdlib.md",
	"docs/guardrails.md",
	"docs/proving-loops.md",
	"content/learn/getting-started.md",
	"content/learn/tour.md",
	"content/learn/tools.md",
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// Every example parses: a fragment may use names it does not declare, but not
// syntax the language does not have. One that shows what is refused says so in
// a "// error: message" comment, and the compiler refuses it with that message.
func TestExamplesParse(t *testing.T) {
	t.Parallel()
	n := 0
	for _, page := range pages {
		for _, b := range blocks(t, filepath.Join("..", "..", page)) {
			n++
			_, errs := whisker.Parse(b.source, "main.wsk")
			_, said, ok := strings.Cut(b.source, "// error: ")
			said, _, _ = strings.Cut(said, "\n")
			if len(errs) == 0 {
				if !ok {
					continue
				}
				c := compiler.New(slog.New(slog.DiscardHandler))
				_, err := c.CompileToGo(b.source, "main.wsk")
				// The lines after the first quote the source, comment and all.
				if err == nil || !strings.Contains(firstLine(err.Error()), said) {
					t.Errorf("%s:%d: shows the error %q, but compiling gives: %v", page, b.line, said, err)
				}
				continue
			}
			if !ok || !strings.Contains(firstLine(errs[0].Error()), said) {
				t.Errorf("%s:%d: %v", page, b.line, errs[0])
			}
		}
	}
	if n == 0 {
		t.Fatal("no examples found")
	}
}

// Each example a newcomer is led through is a whole program, and compiles. One
// that declares a test, or names itself one on its first
// line, is a test file. One whose first line says it is "beside" a file is
// compiled with the block before it, which holds that file.
func TestLearningExamplesCompile(t *testing.T) {
	t.Parallel()
	for _, page := range []string{"README.md", "content/learn/getting-started.md", "content/learn/tour.md", "content/learn/tools.md"} {
		before := ""
		for _, b := range blocks(t, filepath.Join("..", "..", page)) {
			first, _, _ := strings.Cut(b.source, "\n")
			source := b.source
			if strings.Contains(first, "_test.wsk, beside ") {
				source = before + "\n" + source
			}
			before = b.source
			t.Run(fmt.Sprintf("%s:%d", page, b.line), func(t *testing.T) {
				t.Parallel()
				c := compiler.New(slog.New(slog.DiscardHandler))
				var err error
				if strings.Contains(b.source, "test(\"") || strings.HasSuffix(first, "_test.wsk") {
					_, err = c.CompileTestToGo(source, "main_test.wsk")
				} else {
					_, err = c.CompileToGo(source, "main.wsk")
				}
				if err != nil {
					t.Error(err)
				}
			})
		}
	}
}

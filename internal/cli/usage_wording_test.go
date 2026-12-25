package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestTheUsageHeadingCarriesNoEmoji(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	writeUsage(&buf)
	first, _, _ := strings.Cut(buf.String(), "\n")
	if first != "Whisker Language Compiler" {
		t.Errorf("first line is %q", first)
	}
}

// The rules help lint lists are the ones pkg/linter has, no more and no fewer.
func TestHelpLintListsTheRulesOfTheLinter(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "pkg", "linter", "rule_*.go"))
	if err != nil {
		t.Fatal(err)
	}
	name := regexp.MustCompile(`\) Name\(\) string \{ return "([^"]+)" \}`)
	var want []string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range name.FindAllStringSubmatch(string(src), -1) {
			want = append(want, m[1])
		}
	}
	_, rules, _ := strings.Cut(helpText(t, "lint"), "\nRules:\n")
	rules, _, _ = strings.Cut(rules, "\n\n")
	var got []string
	for line := range strings.Lines(rules) {
		got = append(got, strings.Fields(line)[0])
	}
	slices.Sort(want)
	slices.Sort(got)
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("help lint lists %v, the linter has %v", got, want)
	}
}

// help test names a property as a test file does, not by the retired prefix.
func TestHelpTestNamesPropertiesByTheirPrefix(t *testing.T) {
	t.Parallel()
	help := helpText(t, "test")
	if strings.Contains(help, "prop_") || !strings.Contains(help, "propXxx") {
		t.Errorf("help test:\n%s", help)
	}
}

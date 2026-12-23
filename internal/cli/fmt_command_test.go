package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeWhisker(t *testing.T, name, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// `fmt` prints the formatted source and leaves the file alone; `fmt -w` writes it
// back, and a file already formatted is not rewritten.
func TestFmtPrintsOrWritesTheFormattedSource(t *testing.T) {
	t.Parallel()
	path := writeWhisker(t, "a.wsk", "x:=1\nprint(x)\n")

	stdout, stderr, err := tool(t, "whisker", "fmt", path)
	if err != nil || stdout != "x := 1\nprint(x)\n" {
		t.Fatalf("fmt: %v, stdout %q, stderr %q", err, stdout, stderr)
	}
	if got, _ := os.ReadFile(path); string(got) != "x:=1\nprint(x)\n" {
		t.Errorf("fmt without -w changed the file: %q", got)
	}

	if _, stderr, err := tool(t, "whisker", "fmt", "-w", path); err != nil {
		t.Fatalf("fmt -w: %v\n%s", err, stderr)
	}
	if got, _ := os.ReadFile(path); string(got) != "x := 1\nprint(x)\n" {
		t.Errorf("fmt -w left %q", got)
	}

	before, _ := os.Stat(path)
	if _, stderr, err := tool(t, "whisker", "fmt", "-w", path); err != nil {
		t.Fatalf("second fmt -w: %v\n%s", err, stderr)
	}
	after, _ := os.Stat(path)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("a formatted file was written again")
	}
}

func TestFmtRefusesWhatItCannotFormat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"an unknown flag", []string{"fmt", "-x", "a.wsk"}, "Unknown flag for fmt: -x"},
		{"no files", []string{"fmt"}, "Please specify .wsk files to format"},
		{"a missing file", []string{"fmt", filepath.Join(t.TempDir(), "none.wsk")}, "Cannot read"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, err := tool(t, "whisker", c.args...)
			if err == nil {
				t.Fatalf("expected a failure, stdout %q", stdout)
			}
			if !strings.Contains(stderr, c.want) {
				t.Errorf("stderr %q does not say %q", stderr, c.want)
			}
		})
	}
}

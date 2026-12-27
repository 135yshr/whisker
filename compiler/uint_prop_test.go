package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/internal/short"
)

// runPropsWith is runProps for a compiler of any dialect; file is the test
// file's name, whose extension says the dialect.
func runPropsWith(t *testing.T, c *compiler.Compiler, file, src string, env ...string) (out string, failed bool) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, goenv.Exe("p.bin"))
	if err := c.BuildTest(path, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(isolatedEnv(), env...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return buf.String(), err != nil
}

// A property may take a UInt, and is run on values past the largest Int.
func TestPropTakesUInt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, file string
		c          *compiler.Compiler
		pass, fail string
	}{
		{"whisker", "p_test.wsk", whiskerCompiler(),
			"fn propUintOk(x UInt) {\n  assert(x >= 0u)\n}\n",
			"fn propUintSmall(x UInt, n Int) {\n  assert(x < 10u)\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, failed := runPropsWith(t, tc.c, tc.file, tc.pass)
			if failed || !strings.Contains(out, "(100 cases)") {
				t.Fatalf("should pass:\n%s", out)
			}
			out, failed = runPropsWith(t, tc.c, tc.file, tc.fail, "WHISKER_PROP_SEED=42")
			if !failed || !regexp.MustCompile(`x = 10\b`).MatchString(out) {
				t.Fatalf("should fail and shrink x to 10:\n%s", out)
			}
		})
	}
}

// The edge phase reaches the largest UInt, which no Int can hold.
func TestPropMeetsTheLargestUInt(t *testing.T) {
	t.Parallel()
	out, failed := runPropsWith(t, whiskerCompiler(), "p_test.wsk",
		"fn propNotMax(x UInt) {\n  assert(x != 18446744073709551615u)\n}\n", "WHISKER_PROP_SEED=1")
	if !failed || !strings.Contains(out, "x = 18446744073709551615") {
		t.Fatalf("the largest UInt should be generated:\n%s", out)
	}
}

// A seed example of a property may be a UInt literal.
func TestPropSeedUInt(t *testing.T) {
	t.Parallel()
	out, failed := runPropsWith(t, whiskerCompiler(), "p_test.wsk",
		"fn propSeeded(x UInt) {\n  seed(77u)\n  assert(x != 77u)\n}\n", "WHISKER_PROP_SEED=1")
	if !failed || !strings.Contains(out, "falsified by an example") {
		t.Fatalf("the example 77u should fail first:\n%s", out)
	}
}

func fuzzUIntFile(t *testing.T, name, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A fuzz target may take a UInt, and a seed 5u is a corpus entry.
func TestFuzzTakesUInt(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	cases := []struct {
		name, file string
		c          *compiler.Compiler
		src        string
	}{
		{"whisker", "fuzz_u.wsk", whiskerCompiler(),
			"fn fuzzUint(x UInt) {\n  seed(7u)\n  assert(x != 7u)\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := fuzzUIntFile(t, tc.file, tc.src)
			out, err := fuzzOutput(tc.c, path, fuzzTime)
			if err == nil {
				t.Fatalf("the seed 7u should fail the target:\n%s", out)
			}
			if !strings.Contains(out, "x=7u") {
				t.Errorf("the report should name the input as 7u:\n%s", out)
			}
		})
	}
	path := fuzzUIntFile(t, "fuzz_ok.wsk", "fn fuzzOk(x UInt) {\n  seed(5u)\n  assert(x >= 0u)\n}\n")
	out, err := fuzzOutput(whiskerCompiler(), path, fuzzTime)
	if err != nil {
		t.Fatalf("fuzz run failed: %v\n%s", err, out)
	}
}

func TestPropAndFuzzMessagesListUInt(t *testing.T) {
	t.Parallel()
	_, _, _, err := whiskerCompiler().CompileFuzzToGo("fn fuzzL(xs List) {\n  seed([1, 2])\n}\n", "x_fuzz.wsk")
	if err == nil || !strings.Contains(err.Error(), "Int, UInt, Rune, Float, String or Bool") {
		t.Errorf("fuzz message: %v", err)
	}
	_, err = whiskerCompiler().CompileTestToGo("fn propX(x Dict) {\n  assert(true)\n}\n", "p_test.wsk")
	if err == nil || !strings.Contains(err.Error(), "Int, UInt, Rune, Float, String, Bool, Unit, List, Dict, Option, Result, a tuple, or a type declared from these") {
		t.Errorf("whisker prop message: %v", err)
	}
}

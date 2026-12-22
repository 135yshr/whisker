package compiler_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

func writeSrc(t *testing.T, name, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Every way of compiling a program says the same thing about a Go call made
// with the wrong number of arguments: it is the program's mistake, at its
// position, before anything is built.
func TestEveryEntryPointRefusesAGoCallWithTheWrongArgumentCount(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	const want = "strings.toUpper expects 1 argument but got 2"
	bad := "import go \"strings\"\nx := strings.toUpper(\"a\", \"b\")\n"
	badTest := bad + "testA := test(\"test_a\", fn() {\n  assertEq(1, 1)\n})\n"
	badFuzz := bad + "fn fuzzA(x Int) {\n  assertEq(x, x)\n}\n"
	entries := map[string]func() error{
		"CompileToGo": func() error { _, err := whiskerCompiler().CompileToGo(bad, "p.wsk"); return err },
		"CompileTestToGo": func() error {
			_, err := whiskerCompiler().CompileTestToGo(badTest, "p_test.wsk")
			return err
		},
		"CompileFuzzToGo": func() error { _, _, _, err := whiskerCompiler().CompileFuzzToGo(badFuzz, "p.wsk"); return err },
		"Build": func() error {
			return whiskerCompiler().Build(writeSrc(t, "p.wsk", bad), filepath.Join(t.TempDir(), "p"))
		},
		"BuildTest": func() error {
			return whiskerCompiler().BuildTest(writeSrc(t, "p_test.wsk", badTest), filepath.Join(t.TempDir(), "p"))
		},
		"RunFuzz": func() error { return whiskerCompiler().RunFuzz(writeSrc(t, "p.wsk", badFuzz), "1x") },
		"RunMutationTest": func() error {
			src := writeSrc(t, "m.wsk", bad+"fn twice(x Int) Int {\n  x * 2\n}\n")
			test := writeSrc(t, "m_test.wsk", "testTwice := test(\"test_twice\", fn() {\n  assertEq(twice(2), 4)\n})\n")
			return whiskerCompiler().RunMutationTest(src, []string{test})
		},
	}
	for name, run := range entries {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := run()
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("got %v, want an error containing %q", err, want)
			}
		})
	}
}

// Whisker says the same in its own words: its types are written Int and String.
func TestWhiskerGoCallErrorsAreInWhiskerWords(t *testing.T) {
	t.Parallel()
	tests := []struct{ src, want string }{
		{"import go \"strings\"\n\nx := strings.toUpper(\"a\", \"b\")\n", "strings.toUpper expects 1 argument but got 2"},
		{"import go \"strings\"\n\nx := strings.toUpper(5)\n", "Argument 1: expected String but got Int"},
		{"import go \"strings\"\n\nx := strings.toUpper(_)\n", "strings.toUpper argument 1: _ marks where a Go function writes its result, so the parameter has to be a pointer or any; this one is string"},
		{"import go \"strconv\"\n\nx := strconv.atoi(\"1\") + 1\n", "Cannot add Result[Int, error] and Int"},
	}
	for _, tt := range tests {
		_, err := compileToGo(t, tt.src)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: got %v, want %q", tt.src, err, tt.want)
		}
	}
}

// `whisker build` ends with a compile error, status 1, for a _ that stands
// where the parameter is a string: it is no longer a defect found by running.
func TestWhiskerBuildRefusesAnOutParamAtAStringParameter(t *testing.T) {
	t.Parallel()
	src := writeSrc(t, "p.wsk", "import go \"strings\"\n\nprint(strings.toUpper(_))\n")
	cmd := exec.Command("go", "run", "../cmd/whisker", "build", src, "-o", filepath.Join(t.TempDir(), "p"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exit.ExitCode() != 1 {
		t.Fatalf("got %v, want exit status 1; stderr %s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "the parameter has to be a pointer or any; this one is string") {
		t.Errorf("stderr %q", stderr.String())
	}
}

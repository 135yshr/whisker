package cli

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseTestArgs(t *testing.T) {
	seed, count := uint64(42), 500
	for _, c := range []struct {
		line string
		want testArgs
	}{
		{"", testArgs{}},
		{"a_test.wsk dir/...", testArgs{files: []string{"a_test.wsk", "dir/..."}}},
		{"-seed 42 -prop-count 500 a.wsk", testArgs{files: []string{"a.wsk"}, seed: &seed, count: &count}},
		{"-seed=42 -prop-count=500", testArgs{seed: &seed, count: &count}},
		{"-fuzz -fuzztime 30s", testArgs{fuzz: true, fuzzTime: "30s"}},
		{"-fuzz -fuzztime=30s", testArgs{fuzz: true, fuzzTime: "30s"}},
		{"-mutate a.wsk a_test.wsk", testArgs{mutate: true, files: []string{"a.wsk", "a_test.wsk"}}},
		{"a.wsk -cover", testArgs{cover: true, files: []string{"a.wsk"}}},
		{"-coverprofile=c.out", testArgs{cover: true, coverProfile: "c.out"}},
		{"-coverprofile c.out", testArgs{cover: true, coverProfile: "c.out"}},
	} {
		got, err := parseTestArgs(strings.Fields(c.line))
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseTestArgs(%q) = %+v, %v; want %+v", c.line, got, err, c.want)
		}
	}
}

func TestArgsRefused(t *testing.T) {
	test := func(args []string) error { _, err := parseTestArgs(args); return err }
	build := func(args []string) error { _, _, err := parseBuildArgs(args); return err }
	transpile := func(args []string) error { _, err := parseFileArg("transpile", args); return err }
	compare := func(args []string) error { _, err := parseCompareArgs(args); return err }
	for _, c := range []struct {
		parse func([]string) error
		line  string
		want  string
	}{
		{test, "-nope", "Unknown flag for test: -nope"},
		{test, "a_test.wsk -fuz", "Unknown flag for test: -fuz"},
		{test, "--fuzz", "Unknown flag for test: --fuzz"},
		{test, "-cover=true", "Unknown flag for test: -cover=true"},
		{test, "-", "Unknown flag for test: -"},
		{test, "-seed", "-seed needs a value"},
		{test, "-fuzz -fuzztime", "-fuzztime needs a value"},
		{test, "-coverprofile", "-coverprofile needs a value"},
		{test, "-coverprofile=", "-coverprofile needs a value"},
		{test, "-seed=-1", "-seed must be"},
		{test, "-prop-count 0", "-prop-count must be"},
		{build, "", "Please specify"},
		{build, "a.wsk -nope", "Unknown flag for build: -nope"},
		{build, "a.wsk -o", "-o needs a value"},
		{build, "a.wsk b.wsk", "build takes one file"},
		{transpile, "-o x a.wsk", "Unknown flag for transpile: -o"},
		{transpile, "a.wsk b.wsk", "transpile takes one file"},
		{compare, "example.com/lib v1.0.0 v1.1.0 -nope", "Unknown flag for compare: -nope"},
		{compare, "example.com/lib v1.0.0 v1.1.0 -seed", "-seed needs a value"},
		{compare, "example.com/lib v1.0.0", "compare takes"},
	} {
		if err := c.parse(strings.Fields(c.line)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: error %v, want %q", c.line, err, c.want)
		}
	}
}

func TestParseBuildArgs(t *testing.T) {
	for _, line := range []string{"a.wsk -o bin", "-o bin a.wsk", "a.wsk -o=bin"} {
		file, output, err := parseBuildArgs(strings.Fields(line))
		if err != nil || file != "a.wsk" || output != "bin" {
			t.Errorf("parseBuildArgs(%q) = %q, %q, %v", line, file, output, err)
		}
	}
}

func TestHelpTopic(t *testing.T) {
	for line, want := range map[string]string{
		"": "", "test": "test", "export lean": "export", "export go": "export", "lean path": "lean",
	} {
		if got, err := helpTopic(strings.Fields(line)); err != nil || got != want {
			t.Errorf("helpTopic(%q) = %q, %v; want %q", line, got, err, want)
		}
	}
	for _, line := range []string{"test x", "export lean x", "lean go"} {
		if _, err := helpTopic(strings.Fields(line)); err == nil {
			t.Errorf("helpTopic(%q) was taken", line)
		}
	}
}

// An empty argument, as an unset "$VAR" gives, is not left out for the next one.
func TestEmptyFileRefused(t *testing.T) {
	if _, _, err := parseBuildArgs([]string{"", "a.wsk"}); err == nil {
		t.Error("build took an empty file name")
	}
	if _, err := parseFileArg("transpile", []string{"", "a.wsk"}); err == nil {
		t.Error("transpile took an empty file name")
	}
}

//go:build js && wasm

package main

import (
	"encoding/json"
	"strings"
	"syscall/js"
	"testing"
)

// play runs source the way the page does and reads the JSON it answers.
func play(t *testing.T, source string) result {
	t.Helper()
	answer, ok := run([]js.Value{js.ValueOf(source)}).(string)
	if !ok {
		t.Fatal("run did not answer a string")
	}
	var r result
	if err := json.Unmarshal([]byte(answer), &r); err != nil {
		t.Fatalf("cannot read %q: %v", answer, err)
	}
	return r
}

// A program that calls a Go package the playground carries runs, in the build
// that is shipped.
func TestPlaygroundCallsGo(t *testing.T) {
	t.Parallel()
	r := play(t, "import go \"strings\"\n\nprint(strings.toUpper(\"whisker\"))\n")
	if r.Error != "" || r.Output != "WHISKER\n" {
		t.Errorf("output %q, error %q", r.Output, r.Error)
	}
}

// A dict literal that writes a key twice is refused before anything runs, as
// it is by `whisker check`.
func TestPlaygroundRefusesADictKeyWrittenTwice(t *testing.T) {
	t.Parallel()
	r := play(t, "print(\"before\")\nprint({\"a\": 1, \"a\": 2})\n")
	if r.Output != "" {
		t.Errorf("printed %q before refusing", r.Output)
	}
	if want := `playground.wsk:2:16: error: key "a" is written twice`; !strings.Contains(r.Error, want) {
		t.Errorf("error %q lacks %q", r.Error, want)
	}
}

// A package it does not carry is refused before anything runs, with the list
// of those it does and how to run the program with the command line.
func TestPlaygroundRefusesOtherGoPackages(t *testing.T) {
	t.Parallel()
	r := play(t, "print(\"before\")\nimport go \"net/http\"\n")
	if r.Output != "" {
		t.Errorf("printed %q before refusing", r.Output)
	}
	for _, want := range []string{
		`import go "net/http"`, "not supported in the playground",
		"encoding/json, math, regexp, strconv, strings, time, unicode, unicode/utf8",
		"whisker run file.wsk",
	} {
		if !strings.Contains(r.Error, want) {
			t.Errorf("error %q lacks %q", r.Error, want)
		}
	}
}

// A recursion up to the playground's limit answers, and one past it is a
// defect: the JavaScript engine's own stack, which holds far fewer calls, is
// emptied on the way down.
func TestPlaygroundRecursesToItsLimit(t *testing.T) {
	t.Parallel()
	const sum = "fn sum(n Int) Int {\n  if n == 0 { 0 } else { n + sum(n - 1) }\n}\n"
	if r := play(t, sum+"print(sum(9000))\n"); r.Error != "" || r.Output != "40504500\n" {
		t.Errorf("output %q, error %q", r.Output, r.Error)
	}
	r := play(t, sum+"print(sum(100000))\n")
	if want := "recursion depth exceeded"; !r.Defect || !strings.Contains(r.Error, want) {
		t.Errorf("error %q lacks %q", r.Error, want)
	}
}

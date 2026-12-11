package compiler

import (
	"path/filepath"
	"strings"
	"testing"
)

// [F1] The module line written as a block is read as go.mod reads it.
func TestModulePathReadsTheBlockForm(t *testing.T) {
	for name, text := range map[string]string{
		"block":                 "module (\n    example.com/app\n)\n\ngo 1.27\n",
		"block without a space": "module(\n\texample.com/app\n)\n",
		"quoted in a block":     "module (\n\t\"example.com/app\"\n)\n",
		"comments in a block":   "module ( // the module\n\t// the path\n\n\texample.com/app // the app\n  )\n",
		"empty block first":     "module (\n)\nmodule (\n\texample.com/app\n)\n",
		"crlf block":            "module (\r\n\texample.com/app\r\n)\r\n",
	} {
		if got := modulePath(text); got != "example.com/app" {
			t.Errorf("%s: modulePath = %q", name, got)
		}
	}
}

func TestGoModUserModuleWrittenAsABlock(t *testing.T) {
	app := t.TempDir()
	writeTree(t, app, map[string]string{"go.mod": "module (\n    example.com/app\n)\n\ngo 1.27\n", "main.wsk": ""})
	got := goModFor(t, filepath.Join(app, "main.wsk"), "example.com/app/password")
	if !strings.Contains(got, "require example.com/app v0.0.0") {
		t.Errorf("the module was not added:\n%s", got)
	}
}

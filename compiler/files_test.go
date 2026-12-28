package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
)

// A Go package has another name in a program of several files when one of them
// declares its name: an error says the name the file it is in writes.
func TestAMemberAGoPackageDoesNotHaveIsNamedAsItsFileWritesIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const source = "import \"low\"\nprint(low.lower(\"a\"))\nfn strings(x Int) Int { x }\n"
	path := filepath.Join(dir, "main.wsk")
	for name, text := range map[string]string{
		"main.wsk": source,
		"low.wsk":  "import go \"strings\"\neffect fn lower(s String) String { strings.nope(s) }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := compiler.New(nil).CompileToGo(source, path)
	if err == nil || !strings.HasSuffix(err.Error(), `low.wsk:2:43: error: Go package "strings" has no member for strings.nope`) {
		t.Errorf("got: %v", err)
	}
}

// So is one whose alias has a _ and another name in the program.
func TestAnAliasWithAnUnderscoreIsNamedAsItsFileWritesIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const source = "import \"a\"\nimport go g_alias \"net/url\"\nprint(a.x, g_alias.nosuch(\"x\"))\n"
	if err := os.WriteFile(filepath.Join(dir, "a.wsk"), []byte("import go g_alias \"strings\"\nx := 1\neffect fn f() String { g_alias.toUpper(\"a\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := compiler.New(nil).CompileToGo(source, filepath.Join(dir, "main.wsk"))
	if err == nil || !strings.HasSuffix(err.Error(), "has no member for g_alias.nosuch") {
		t.Errorf("got: %v", err)
	}
}

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// namesGo holds functions whose names mean something to Whisker, or cannot be
// written in it.
const namesGo = `package names

func PropName(s string) string { return s }

func TestIt(s string) string { return s }

func Snake_case(s string) string { return s }

// Compare answers below, at or above 0, as a comparison does.
func Compare(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
`

func TestSuggestNamesAreOnesWhiskerAccepts(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "names/names.go", namesGo)
	out, err := suggestIn(t, dir, "-prop-count", "200", "example.com/app/names")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"claimPropNameKeepsInk: ", "claimTestItKeepsInk: ", "its Go name has an underscore, which Whisker cannot write: Snake_case"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	// A comparison gives a number below 0 by its nature.
	if strings.Contains(out, "compareIsNotNegative") {
		t.Errorf("a comparison is claimed not negative:\n%s", out)
	}
}

// Where -write cannot write, it is said before the functions are run.
func TestSuggestRefusesAPlaceItCannotWriteTo(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	dir := suggestModule(t)
	file := filepath.Join(dir, "no", "claims.wsk")
	out, err := suggestIn(t, dir, "-write", file, "example.com/app/text")
	if err == nil || !strings.Contains(err.Error(), "there is no directory") {
		t.Errorf("err: %v", err)
	}
	if out != "" {
		t.Errorf("the functions were tried first:\n%s", out)
	}
}

func TestSuggestSaysItDoesNotRunInitializationCode(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "ini/ini.go", "package ini\n\nimport \"os\"\n\nfunc init() { _ = os.Setenv(\"A\", \"1\") }\n\nfunc ID(s string) string { return s }\n")
	_, err := suggestIn(t, dir, "example.com/app/ini")
	if err == nil || !strings.Contains(err.Error(), "has initialization code, which suggest does not run") || strings.Contains(err.Error(), "verify") ||
		!strings.Contains(err.Error(), "ini/ini.go:5: it calls os.Setenv") {
		t.Errorf("err: %v", err)
	}
}

// Nothing of a package with initialization code can be run, so it is said
// once, and no function is tried alone after.
func TestSuggestSaysInitializationCodeOnce(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, "ini/ini.go", "package ini\n\nimport \"os\"\n\nfunc init() { _ = os.Setenv(\"A\", \"1\") }\n\nfunc A(s string) string { return s }\n\nfunc B(s string) string { return s }\n")
	_, err := suggestIn(t, dir, "example.com/app/ini")
	if err == nil || strings.Count(err.Error(), "initialization code") != 1 {
		t.Errorf("err: %v", err)
	}
}

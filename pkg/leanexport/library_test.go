package leanexport_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
	leanlib "github.com/135yshr/whisker/lean"
	"github.com/135yshr/whisker/pkg/leanexport"
)

// Every file export lean writes imports Whisker's Lean library: the tests
// that have Lean check what they write find it on Lean's path. The Go
// commands the tests run, through checkGoFiles, fetch nothing from the
// network: GOPROXY is set here, once, as the tests run in parallel and the
// compiler reads it from the process environment.
func TestMain(m *testing.M) {
	if err := os.Setenv("GOPROXY", "off"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(leantest.Main(m))
}

// [AC2] A file imports the library instead of declaring the defects and the
// bytes of a string itself, and Lean takes it with the library on its path.
func TestAFileImportsTheLibraryInsteadOfDeclaringIt(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn half(n Int, d Int) Int { n / d }\n\nfn id(s String) String { s }\n",
		"\nimport Whisker\n\nnamespace Whisker\n",
		"def half (n : Int) (d : Int) : Except Whisker.Defect Int := do\n",
		"def id (s : Whisker.Bytes) : Whisker.Bytes := s\n",
	)
	for _, own := range []string{"inductive Defect", "abbrev Bytes"} {
		if strings.Contains(r.Source, own) {
			t.Errorf("the file declares %s itself:\n%s", own, r.Source)
		}
	}
	if strings.Index(r.Source, "import Whisker") > strings.Index(r.Source, "namespace") {
		t.Errorf("the import is not ahead of the namespace:\n%s", r.Source)
	}
}

// A file whose definitions need nothing of the library imports it all the
// same: its lemmas and its tactic are there for the proofs.
func TestAFileThatNeedsNoDefectImportsTheLibrary(t *testing.T) {
	t.Parallel()
	r := wantsWhisker(t, "fn twice(n Bool) Bool { n }\n", "\nimport Whisker\n")
	if strings.Contains(r.Source, "Defect") {
		t.Errorf("got:\n%s", r.Source)
	}
}

// The header says what the file imports and where Lean finds it.
func TestTheHeaderSaysTheFileImportsTheLibrary(t *testing.T) {
	t.Parallel()
	r := export(t, "fn half(n Int, d Int) Int { n / d }\n", leanexport.Options{})
	head, _, _ := strings.Cut(r.Source, "\nimport Whisker\n")
	if !strings.Contains(head, "Whisker's Lean library") || !strings.Contains(head, "whisker prove") {
		t.Errorf("the header does not say what the file imports:\n%s", head)
	}
}

// A file written in another namespace than the library's, or one that
// declares a name the library declares, cannot import it: it declares what it
// needs itself, as before.
func TestAFileThatCannotImportTheLibraryDeclaresItsOwn(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]*leanexport.Result{
		"another namespace": export(t, "fn half(n Int, d Int) Int { n / d }\n", leanexport.Options{Language: "Tabby"}),
		"a type Defect":     export(t, "type Defect struct { Minor, Major }\n\nfn f(d Defect, n Int, m Int) Int { n / m }\n", withTheorems),
		"a type Bytes":      export(t, "type Bytes struct { n Int }\n\nfn f(b Bytes, s String) Int { b.n + len(s) }\n", withTheorems),
	} {
		if strings.Contains(r.Source, "import Whisker") || !strings.Contains(r.Source, "inductive Defect") {
			t.Errorf("%s: got:\n%s", name, r.Source)
		}
		leanAccepts(t, r.Source)
	}
}

// A Go package with the name of one of the library's lemmas would put its
// functions inside it: the file declares its own then, too.
func TestAGoPackageWithTheNameOfALemmaKeepsTheFileItsOwn(t *testing.T) {
	t.Parallel()
	r := exportGoFiles(t, map[string]string{"lib/lib.go": "package check_eq_false_iff\n\nfunc F(x, y int) int { return x / y }\n"},
		"fn f(x Int, y Int) Int { lib.f(x, y) }\n")
	if strings.Contains(r.Source, "import Whisker") || !strings.Contains(r.Source, "def check_eq_false_iff.F ") {
		t.Errorf("got:\n%s", r.Source)
	}
	leanAccepts(t, r.Source)
}

// A requirement ID gives its theorem a name, which is never changed: when the
// name is one the library declares, the file declares its own defects and
// bytes rather than import the library and drop the contract. An ID that
// gives a name the library does not declare keeps the import.
func TestARequirementIDWithTheNameOfALemmaKeepsTheFileItsOwn(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"check_eq_false_iff", "whisker_tactic", "slice_ok"} {
		r := export(t, "fn f(x Bool) Bool\n  ensures \""+id+"\": result == x\n{\n  x\n}\n", withTheorems)
		if strings.Contains(r.Source, "import Whisker") || len(r.Theorems) != 1 || r.Theorems[0].Name != id {
			t.Errorf("%s: theorems %v, skipped %v, got:\n%s", id, r.Theorems, r.Skipped, r.Source)
		}
		leanAccepts(t, r.Source)
	}
	r := export(t, "fn f(x Bool) Bool\n  ensures \"F-1\": result == x\n{\n  x\n}\n", withTheorems)
	if !strings.Contains(r.Source, "import Whisker") || len(r.Theorems) != 1 {
		t.Errorf("theorems %v, skipped %v, got:\n%s", r.Theorems, r.Skipped, r.Source)
	}
}

// leanlib.Names, which export holds a program's names to, are the names the
// library declares inside the namespace Whisker, the first part of each, but
// the macros' own, which start with _; with leanlib.StdNames and
// leanlib.RunNames, those leanlib.StdModule and leanlib.RunModule declare.
func TestTheLibrarysNamesAreTheOnesItDeclares(t *testing.T) {
	t.Parallel()
	lean, err := leantest.LookLean()
	if err != nil {
		t.Skip(err)
	}
	for module, want := range map[string][]string{
		leanlib.Module:    leanlib.Names,
		leanlib.StdModule: slices.Concat(leanlib.Names[:4], leanlib.IndexNames, leanlib.StdNames),
		leanlib.RunModule: slices.Concat([]string{"Defect", "instDecidableEqDefect", "instReprDefect"}, leanlib.RunNames),
	} {
		namesOf(t, lean, module, slices.Clone(want))
	}
}

// namesOf holds the names that module declares to want.
func namesOf(t *testing.T, lean, module string, want []string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Names.lean")
	src := "import " + module + "\n" + listNames
	var err error
	if err = os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(lean, path).CombinedOutput()
	if err != nil {
		t.Fatalf("lean: %v\n%s", err, out)
	}
	var got []string
	for _, m := range regexp.MustCompile(`(?m)^name: (\S+)$`).FindAllStringSubmatch(string(out), -1) {
		if !strings.HasPrefix(m[1], "_") && !slices.Contains(got, m[1]) {
			got = append(got, m[1])
		}
	}
	if strings.Contains(string(out), "outside: ") {
		t.Errorf("the library declares names outside the namespace Whisker:\n%s", out)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s declares %v, and package lean says %v", module, got, want)
	}
}

// listNames prints the first part, inside Whisker, of each name the library
// declares.
const listNames = `import Lean

open Lean in
#eval show CoreM Unit from do
  let env ← getEnv
  for mod in env.header.moduleNames, data in env.header.moduleData do
    unless (` + "`" + `Whisker).isPrefixOf mod do continue
    for n in data.constNames do
      -- The compiler's private helpers are no file's to collide with.
      if Lean.isPrivateName n then continue
      match n.components with
      | ` + "`" + `Whisker :: top :: _ => IO.println s!"name: {top}"
      | _ => IO.println s!"outside: {n}"
`

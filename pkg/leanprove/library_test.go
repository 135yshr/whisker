package leanprove

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	leanlib "github.com/135yshr/whisker/lean"
)

// TestMain puts the library, built with the Lean on the PATH, on the
// LEAN_PATH of the Lean the tests run: every file export lean writes imports
// it.
func TestMain(m *testing.M) {
	os.Exit(testMain(m))
}

func testMain(m *testing.M) int {
	bin, err := exec.LookPath("lean")
	if err != nil {
		if LeanRequired() {
			fmt.Fprintf(os.Stderr, "%s=1: lean is not on the PATH, and the tests that need it would skip\n", LeanRequiredEnv)
			return 1
		}
		return m.Run()
	}
	ctx := context.Background()
	bin = ResolveLean(ctx, bin)
	version := LeanVersion(ctx, bin)
	// A Lean the library is not built with is no Lean to the tests: those
	// that need one skip, as with none (see lookLean); prove refuses it.
	if testLeanUnusable = SupportedLean(version); testLeanUnusable != nil {
		if LeanRequired() {
			fmt.Fprintf(os.Stderr, "%s=1: %v\n", LeanRequiredEnv, testLeanUnusable)
			return 1
		}
		fmt.Fprintf(os.Stderr, "note: the tests that need Lean skip: %v\n", testLeanUnusable)
		return m.Run()
	}
	dir, err := os.MkdirTemp("", "whisker-lean-library-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	lib, err := BuildLibrary(ctx, LibraryOptions{Lean: bin, LeanVersion: version, Version: "test", Cache: dir})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := os.Setenv("LEAN_PATH", lib.Path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	testLibrary = lib
	return m.Run()
}

// testLibrary is the library testMain built, which the tests only read:
// those that run in parallel share it, and none builds into its folder.
var testLibrary Library

// testLeanUnusable says why the Lean on the PATH is one the library is not
// built with, when testMain found such a Lean.
var testLeanUnusable error

// lookLean answers the Lean the tests run, as exec.LookPath("lean") does,
// and an error when there is none on the PATH or it is one the library is
// not built with: a test that needs Lean skips then.
func lookLean() (string, error) {
	if testLeanUnusable != nil {
		return "", fmt.Errorf("the lean on the PATH cannot run the tests: %w", testLeanUnusable)
	}
	return exec.LookPath("lean")
}

// [AC2] A file export lean writes imports the library, and Read says so.
func TestReadFindsTheImportOfTheLibrary(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn half(x Int, y Int) Int\n  requires y > 0\n  ensures result == x / y\n{\n  x / y\n}\n")
	if !slices.Equal(f.Imports, []string{"Whisker"}) {
		t.Errorf("imports %v of:\n%s", f.Imports, f.Source)
	}
}

// [AC3] The AI is told what the library the file imports holds: its tactic
// and its lemmas, which a proof may use as they are, with no open, set_option
// or attribute. A file that does not import it says nothing of it.
func TestThePromptNamesTheLibrarysTacticAndLemmas(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn half(x Int, y Int) Int\n  requires y > 0\n  ensures result == x / y\n{\n  x / y\n}\n")
	prompt := f.prompt(f.Source, f.Theorems, nil, nil, false, "", nil)
	for _, want := range []string{"whisker [", "whisker_norm", "Whisker.check_eq_false_iff", "Whisker.filter_beq_nil_iff_forall", "Whisker.int64_toInt_ofNat", "Whisker.Dict.get_put", "Whisker.Dict.mem_of_get"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("no %q in the prompt:\n%s", want, prompt)
		}
	}
	own, err := Read(strings.Replace(f.Source, "import Whisker\n", "", 1))
	if err != nil {
		t.Fatal(err)
	}
	if prompt := own.prompt(own.Source, own.Theorems, nil, nil, false, "", nil); strings.Contains(prompt, "whisker_norm") {
		t.Errorf("the prompt names the library of a file that does not import it:\n%s", prompt)
	}
}

// [AC3] An answer that proves a theorem with the tactic of the library and
// a lemma of it is taken as any other: it needs no open, set_option or
// attribute, so the rules turn nothing of it away, and Lean takes it.
func TestAnAnswerThatUsesTheLibraryIsTaken(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn half(x Int, y Int) Int\n  requires y > 0\n  ensures result == x / y\n{\n  x / y\n}\n")
	p, err := f.ParseReply("### proof half_ensures_1\nhave := Whisker.check_eq_false_iff (x := y) (lo := 1) (hi := 2 ^ 63)\nwhisker [half]\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Check(); err != nil {
		t.Fatalf("the rules turn it away: %v", err)
	}
	v, err := f.Check(context.Background(), f.Assemble(p), realLean(t))
	if err != nil {
		t.Fatal(err)
	}
	if !v.Proved {
		t.Errorf("Lean did not take it: %v\n%s", v.Problems, v.Output)
	}
}

// [AC4] Lean.ofReduceBool reached through a proof is refused as before, with
// the library imported: decide +native names no word the rules turn away, and
// the axiom Lean gives what it evaluates natively, in place of ofReduceBool,
// is not one of Lean's own.
func TestOfReduceBoolIsRefusedWithTheLibraryImported(t *testing.T) {
	t.Parallel()
	f := exportWhisker(t, "fn same(x Bool) Bool\n  ensures result == x\n{\n  x\n}\n")
	p, err := f.ParseReply("### proof same_ensures_1\nrevert x\ndecide +native\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Check(); err != nil {
		t.Fatalf("the rules turn it away before Lean sees it: %v", err)
	}
	v, err := f.Check(context.Background(), f.Assemble(p), realLean(t))
	if err != nil {
		t.Fatal(err)
	}
	native := func(s string) bool {
		return strings.Contains(s, "rests on the axiom Lean.ofReduceBool") || strings.Contains(s, "._native.")
	}
	if v.Proved || !slices.ContainsFunc(v.Problems, native) {
		t.Errorf("taken, or refused for another reason: %v\n%s", v.Problems, v.Output)
	}
}

// The library is built and tested with the Lean versions of its range alone:
// one outside it is refused, and the error names the range.
func TestSupportedLeanIsTheLibrarysRange(t *testing.T) {
	t.Parallel()
	for _, v := range []string{
		"Lean (version 4.37.1, x86_64-unknown-linux-gnu, commit 6be762c4573d, Release)",
		"Lean (version 4.37.9, arm64-apple-darwin, commit 0, Release)",
	} {
		if err := SupportedLean(v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	for _, v := range []string{
		"Lean (version 4.37.0, x86_64-unknown-linux-gnu, commit 0, Release)",
		"Lean (version 4.36.2, x86_64-unknown-linux-gnu, commit 0, Release)",
		"Lean (version 4.38.0, x86_64-unknown-linux-gnu, commit 0, Release)",
		"Lean (version 4.38.0-rc1, x86_64-unknown-linux-gnu, commit 0, Release)",
		"Lean (version 5.0.0, x86_64-unknown-linux-gnu, commit 0, Release)",
		"lean 4",
		"",
	} {
		err := SupportedLean(v)
		if err == nil || !strings.Contains(err.Error(), "4.37.1 up to, but not including, 4.38.0") {
			t.Errorf("%q: %v", v, err)
		}
	}
}

// fakeCompile stands for Lean building a module: it writes the files Lean
// would, and records each source it was given, by its path under src.
type fakeCompile struct {
	built []string
	fail  string
}

func (c *fakeCompile) compile(_ context.Context, root, src, olean, ilean, _ string) error {
	rel, err := filepath.Rel(root, src)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	c.built = append(c.built, rel)
	if rel == c.fail {
		return errors.New(rel + ":1:0: error: unknown identifier")
	}
	for _, p := range []string{olean, ilean} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(rel), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func libraryOptions(cache string, c *fakeCompile) LibraryOptions {
	return LibraryOptions{
		Lean:        "lean",
		LeanVersion: "Lean (version 4.37.1, x86_64-unknown-linux-gnu, commit 6be762c4573d, Release)",
		Version:     "v1.2.3",
		Cache:       cache,
		compile:     c.compile,
	}
}

// [AC6] The sources embedded in the binary are written to a folder of the
// cache and built there, each module after those it imports; Lean finds the
// library in the folder answered.
func TestBuildLibraryBuildsTheEmbeddedSources(t *testing.T) {
	t.Parallel()
	c := &fakeCompile{}
	lib, err := BuildLibrary(context.Background(), libraryOptions(t.TempDir(), c))
	if err != nil {
		t.Fatal(err)
	}
	if !lib.Built {
		t.Error("the library was not built")
	}
	// Each module is built after those it imports: Whisker.lean after those
	// of the core, and the models, which it does not import, after their
	// tables.
	for _, after := range [][2]string{
		{"Whisker/Defect.lean", "Whisker.lean"}, {"Whisker/Tactic.lean", "Whisker.lean"},
		{"Whisker/Bytes.lean", "Whisker/Dict.lean"}, {"Whisker/Dict.lean", "Whisker/Tactic.lean"},
		{"Whisker/Unicode.lean", "Whisker/Std.lean"}, {"Whisker/Bytes.lean", "Whisker/Std.lean"},
	} {
		if i := slices.Index(c.built, after[0]); i < 0 || i > slices.Index(c.built, after[1]) {
			t.Errorf("%s is not built before %s, which imports it: %v", after[0], after[1], c.built)
		}
	}
	if slices.Index(c.built, "Whisker/List.lean") > slices.Index(c.built, "Whisker/Tactic.lean") {
		t.Errorf("Whisker/Tactic.lean is built before Whisker/List.lean, which it imports: %v", c.built)
	}
	if _, err = os.Stat(filepath.Join(lib.Path, "Whisker", "Defect.olean")); err != nil {
		t.Errorf("the library is not in %s: %v", lib.Path, err)
	}
	embedded, err := leanlib.Sources.ReadFile("Whisker/Defect.lean")
	if err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(filepath.Join(filepath.Dir(lib.Path), "src", "Whisker", "Defect.lean"))
	if err != nil || string(written) != string(embedded) {
		t.Errorf("the sources written are not the embedded ones: %v", err)
	}
}

// [AC9] A library built for this version and toolchain is not built again.
func TestBuildLibraryBuildsOnce(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	c := &fakeCompile{}
	first, err := BuildLibrary(context.Background(), libraryOptions(cache, c))
	if err != nil {
		t.Fatal(err)
	}
	n := len(c.built)
	second, err := BuildLibrary(context.Background(), libraryOptions(cache, c))
	if err != nil {
		t.Fatal(err)
	}
	if second.Built || len(c.built) != n || second.Path != first.Path {
		t.Errorf("built again: %+v, then %+v, modules %v", first, second, c.built)
	}
}

// [AC6] [AC7] The cache is keyed by whisker's version and the toolchain, and
// by the sources too, so that two binaries that say the same version, as go
// install's do, each use the library they carry.
func TestTheCacheIsKeyedByVersionAndToolchain(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	base := libraryOptions(cache, &fakeCompile{})
	first, err := BuildLibrary(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	other := base
	other.Version = "v1.2.4"
	byVersion, err := BuildLibrary(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	other = base
	other.LeanVersion = "Lean (version 4.37.2, x86_64-unknown-linux-gnu, commit 0, Release)"
	byLean, err := BuildLibrary(context.Background(), other)
	if err != nil {
		t.Fatal(err)
	}
	if !byVersion.Built || !byLean.Built || first.Path == byVersion.Path || first.Path == byLean.Path || byVersion.Path == byLean.Path {
		t.Errorf("one folder for different keys: %s, %s, %s", first.Path, byVersion.Path, byLean.Path)
	}
	for _, p := range []string{first.Path, byVersion.Path, byLean.Path} {
		if !strings.HasPrefix(p, cache+string(filepath.Separator)) {
			t.Errorf("%s is not in the cache %s", p, cache)
		}
	}
	if !strings.Contains(byVersion.Path, "v1.2.4") || !strings.Contains(byLean.Path, "4.37.2") {
		t.Errorf("the folders do not say what they are for: %s, %s", byVersion.Path, byLean.Path)
	}
}

// [AC8] A library that did not build is reported, with what Lean said, and
// nothing of it is kept: the next prove builds it again.
func TestALibraryThatDidNotBuildIsNotKept(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	c := &fakeCompile{fail: "Whisker/Int.lean"}
	_, err := BuildLibrary(context.Background(), libraryOptions(cache, c))
	if err == nil || !strings.Contains(err.Error(), "Whisker/Int.lean:1:0: error: unknown identifier") {
		t.Fatalf("got %v", err)
	}
	c.fail = ""
	c.built = nil
	lib, err := BuildLibrary(context.Background(), libraryOptions(cache, c))
	if err != nil || !lib.Built || len(c.built) == 0 {
		t.Errorf("not built again: %+v %v %v", lib, err, c.built)
	}
}

// [AC8] A Lean outside the range is refused before anything is built.
func TestBuildLibraryRefusesALeanOutsideTheRange(t *testing.T) {
	t.Parallel()
	c := &fakeCompile{}
	opts := libraryOptions(t.TempDir(), c)
	opts.LeanVersion = "Lean (version 4.30.0, x86_64-unknown-linux-gnu, commit 0, Release)"
	_, err := BuildLibrary(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "4.37.1 up to, but not including, 4.38.0") || len(c.built) > 0 {
		t.Errorf("got %v, built %v", err, c.built)
	}
}

// libraryLean answers the toolchain's lean and the library built with it,
// the one testMain built, or skips the test when Lean is not installed.
func libraryLean(t *testing.T) (bin string, lib Library) {
	t.Helper()
	path, err := lookLean()
	if err != nil {
		t.Skip(err)
	}
	bin = ResolveLean(context.Background(), path)
	if testLibrary.Path != "" {
		return bin, testLibrary
	}
	lib, err = BuildLibrary(context.Background(), LibraryOptions{
		Lean: bin, LeanVersion: LeanVersion(context.Background(), bin), Version: "test", Cache: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return bin, lib
}

// leanWith runs Lean on the file at path with the library on its path, and
// answers what it said; the test fails when Lean did not take the file.
func leanWith(t *testing.T, bin string, lib Library, path string) string {
	t.Helper()
	cmd := exec.Command(bin, path)
	cmd.Env = LeanEnv(lib.Path)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.Contains(string(out), "error") {
		t.Errorf("lean does not take %s: %v\n%s", path, err, out)
	}
	return string(out)
}

// The laws of Whisker.Dict hold of every dict, a list with a key twice among
// them, and the tactic closes goals about get, put and remove with them
// (#245).
func TestTheLibrarysDictHoldsItsLaws(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	src := `import Whisker

open Whisker

variable (d : Dict Int) (j k : Bytes) (v : Int)

example : (d.put k v).get k = some v := by whisker
example (h : j ≠ k) : (d.put k v).get j = d.get j := Dict.get_put_of_ne d v h
example (h : j ≠ k) : (d.put k v).get j = d.get j := by whisker
example : (d.remove k).get k = none := by whisker
example (h : j ≠ k) : (d.remove k).get j = d.get j := Dict.get_remove_of_ne d h
example (h : j ≠ k) : (d.remove k).get j = d.get j := by whisker
example : (Dict.empty : Dict Int).get k = none := by whisker
example (x : Int) (h : x ∈ d.put k v) : x = v ∨ x ∈ d := Dict.mem_put h
example (x : Int) (h : x ∈ d.remove k) : x ∈ d := Dict.mem_of_mem_remove h
example (h : d.get k = some v) : v ∈ d := Dict.mem_of_get h

-- An entry another one hides is read by nothing.
def hidden : Dict Int := ⟨[([1], 1), ([1], 2)]⟩
example : hidden.get [1] = some 1 := by decide
example : (hidden.remove [1]).get [1] = none := by decide
example : ¬ (2 : Int) ∈ hidden := by
  rintro ⟨k, h⟩
  simp only [hidden, Dict.get, List.lookup_cons, List.lookup_nil] at h
  cases hk : k == [1] <;> simp [hk] at h
`
	path := filepath.Join(t.TempDir(), "Dict.lean")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	leanWith(t, bin, lib, path)
}

// [AC1] The library builds with Lean, and its tests, which close with the
// tactic the goals export writes for the password example and the Int32
// arithmetic of lib.Clamp, pass.
func TestTheLibraryBuildsAndItsTestsPass(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	tests, err := filepath.Glob(filepath.Join("..", "..", "lean", "WhiskerTest", "*.lean"))
	if err != nil || len(tests) == 0 {
		t.Fatalf("no tests of the library: %v", err)
	}
	for _, path := range tests {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			leanWith(t, bin, lib, path)
		})
	}
}

// [AC1] #print axioms says of every theorem and definition of the library
// that it rests on Lean's own three axioms at most.
func TestEveryDeclarationOfTheLibraryRestsOnLeansOwnAxioms(t *testing.T) {
	t.Parallel()
	bin, lib := libraryLean(t)
	dir := t.TempDir()
	list := filepath.Join(dir, "List.lean")
	if err := os.WriteFile(list, []byte(listDeclarations), 0o644); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^declaration: (\S+)$`).FindAllStringSubmatch(leanWith(t, bin, lib, list), -1) {
		names = append(names, m[1])
	}
	for _, want := range []string{"Whisker.Defect", "Whisker.Bytes", "Whisker.Dict.get_put", "Whisker.Dict.get_remove", "Whisker.filter_eq_nil_iff_forall", "Whisker.check_eq_false_iff", "Whisker.int32_toInt_ofInt", "Whisker.strings.Join_Split", "Whisker.unicode.IsSpace"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s is not among the declarations %v", want, names)
		}
	}
	var b strings.Builder
	b.WriteString("import Whisker\nimport Whisker.Std\n\n")
	for _, n := range names {
		fmt.Fprintf(&b, "#print axioms %s\n", n)
	}
	axioms := filepath.Join(dir, "Axioms.lean")
	if err := os.WriteFile(axioms, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	out := wrapped.ReplaceAllString(leanWith(t, bin, lib, axioms), ", ")
	seen := 0
	for line := range strings.SplitSeq(out, "\n") {
		if dependsNo.MatchString(line) {
			seen++
		}
		if m := dependsOn.FindStringSubmatch(line); m != nil {
			seen++
			for ax := range strings.SplitSeq(m[2], ",") {
				if ax = strings.TrimSpace(ax); !slices.Contains(standardAxioms, ax) {
					t.Errorf("%s rests on %s", m[1], ax)
				}
			}
		}
	}
	if seen != len(names) {
		t.Errorf("Lean said which axioms %d of the %d declarations rest on:\n%s", seen, len(names), out)
	}
}

// listDeclarations prints the name of each declaration of the library, one a
// line.
const listDeclarations = `import Whisker
import Whisker.Std
import Lean

open Lean in
#eval show CoreM Unit from do
  let env ← getEnv
  for mod in env.header.moduleNames, data in env.header.moduleData do
    unless (` + "`" + `Whisker).isPrefixOf mod do continue
    for n in data.constNames do
      -- A private helper of the compiler's cannot be named in a file: what it
      -- rests on, those that use it do, and WhiskerTest/Axioms checks it.
      if Lean.isPrivateName n then continue
      IO.println s!"declaration: {n}"
`

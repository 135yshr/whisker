package cli

import (
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// update has the tests of the library's proofs write the proof files prove
// -o writes to lean/WhiskerTest, where the library tests them.
var update = flag.Bool("update", false, "write the proof files of lean/WhiskerTest")

// libraryTest is a program whose proofs the library keeps among its tests:
// the files of testdata/<dir>, the Go file put in the package pkg of a module
// example.com/app, the answer an AI gives, and the proof file, of
// lean/WhiskerTest, prove -o writes with it. uncompared says that the model is
// not held to the program first: no input verify draws for password3 is a
// password its requires take, so the comparison refuses it (see leandiff),
// and these tests are of the proofs.
type libraryTest struct {
	dir, wsk, goFile, pkg, answer, proofs string
	uncompared                            bool
}

var (
	// The password example of #117: what the password must hold, through
	// a loop of Go, and the lemmas a proof of it needs.
	passwordLibraryTest = libraryTest{
		dir: "password", wsk: "password.wsk", goFile: "password.go", pkg: "password",
		answer: passwordAnswer, proofs: "Password.lean", uncompared: true,
	}
	// The Int32 arithmetic of lib.Clamp, which the tactic closes as it is.
	clampLibraryTest = libraryTest{
		dir: "clamp", wsk: "clamp.wsk", goFile: "clamp.go", pkg: "lib",
		answer: "### proof clamp_ensures_1\nwhisker [clamp, lib.Clamp]\n", proofs: "Clamp.lean",
	}
)

// app writes the program of c as a module, and gives the path of its
// main.wsk.
func (c libraryTest) app(t *testing.T) string {
	t.Helper()
	if c.uncompared {
		setEnv(t).compare = func(model, io.Writer) bool { return true }
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("testdata", c.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	writeGuardFile(t, dir, c.pkg+"/"+c.goFile, read(c.goFile))
	writeGuardFile(t, dir, "main.wsk", read(c.wsk))
	return filepath.Join(dir, "main.wsk")
}

// libraryProofs is the path of the proof file of c the library tests.
func (c libraryTest) libraryProofs() string {
	return filepath.Join("..", "..", "lean", "WhiskerTest", c.proofs)
}

// [AC3, AC5] An answer that proves what the password must hold with the
// tactic and the lemmas of the library, and lemmas of its own written with
// them, is taken under the same rules as any: Lean checks it, and every
// theorem rests on Lean's own axioms. The proof file it writes is the one the
// library keeps among its tests.
func TestProveTakesAProofOfThePasswordThatUsesTheLibrary(t *testing.T) {
	t.Parallel()
	proveWithTheLibrary(t, passwordLibraryTest)
}

// [AC3, AC5] The tactic closes the theorem about the Int32 arithmetic of
// lib.Clamp with the definitions it unfolds named, and nothing else.
func TestProveTakesAProofOfClampThatUsesTheLibrary(t *testing.T) {
	t.Parallel()
	proveWithTheLibrary(t, clampLibraryTest)
}

func proveWithTheLibrary(t *testing.T, c libraryTest) {
	short.Skip(t)
	offlineGo(t)
	withAI(t, func(context.Context, string) (string, error) { return c.answer, nil })
	path := c.app(t)
	dest := filepath.Join(t.TempDir(), c.proofs)
	var errOut bytes.Buffer
	if code := runProve(envOf(t), []string{path, "-seed", "1", "-tries", "1", "-o", dest}, io.Discard, &errOut); code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut.String())
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "  sorry\n") || !strings.Contains(string(got), "\nimport Whisker\n") {
		t.Errorf("not every theorem is proved, or the file does not import the library:\n%s", got)
	}
	if *update {
		if err = os.WriteFile(c.libraryProofs(), got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(c.libraryProofs())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is not what prove -o writes (go test -run %s -update writes it):\n%s", c.libraryProofs(), t.Name(), got)
	}
}

// [AC5] The proof files the library keeps among its tests are proofs of the
// programs they were written from as prove -check finds them: written as prove
// -o writes them, and taken by Lean.
func TestProveCheckTakesTheProofsTheLibraryTests(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	withAI(t, noAI(t))
	for _, c := range []libraryTest{passwordLibraryTest, clampLibraryTest} {
		t.Run(c.dir, func(t *testing.T) {
			t.Parallel()
			var errOut bytes.Buffer
			path := c.app(t)
			code := runProve(envOf(t), []string{path, "-seed", "1", "-check", c.libraryProofs()}, io.Discard, &errOut)
			if code != 0 || strings.Contains(errOut.String(), "not as prove -o would write it") {
				t.Errorf("code %d:\n%s", code, errOut.String())
			}
		})
	}
}

// [AC8] A Lean outside the range the library supports makes prove and prove
// -check stop, naming the range, before a proof is asked for or checked: no
// proof is ever checked against a library that was not built.
func TestProveRefusesALeanOutsideTheLibrarysRange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake lean is a shell script")
	}
	// Not parallel: replaces leanCache, which every prove that sets Lean up reads.
	bin := filepath.Join(t.TempDir(), "lean")
	writeGuardFile(t, filepath.Dir(bin), "lean", "#!/bin/sh\necho 'Lean (version 4.36.0, x86_64-unknown-linux-gnu, commit 0, Release)'\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	saved := leanCache
	t.Cleanup(func() { leanCache = saved })
	leanCache = t.TempDir()
	const same = "fn same(x Bool) Bool\n  ensures result == x\n{\n  x\n}\n"
	proofs := writeProofs(t, same, "### proof same_ensures_1\nsimp\n")
	withAI(t, noAI(t))
	for _, args := range [][]string{{"-lean", bin}, {"-lean", bin, "-check", proofs}} {
		stdout, errOut, code := proveFile(t, same, args...)
		if code != 1 || stdout != "" || !strings.Contains(errOut, leanprove.SupportedRange()) || !strings.Contains(errOut, "4.36.0") {
			t.Errorf("%q: code %d:\n%s", args, code, errOut)
		}
	}
	if entries, _ := os.ReadDir(leanCache); len(entries) != 0 {
		t.Errorf("something was built for a Lean outside the range: %v", entries)
	}
}

// passwordAnswer proves the three requirements of the password example with
// the library: allUsable_iff reads the filter as what it says of each byte,
// the loop1 lemmas say what the loop of NewPassword gives, and each theorem
// is the tactic given the definitions and the lemmas.
const passwordAnswer = `### lemmas
theorem allUsable_iff (s : Whisker.Bytes) : allUsable s = true ↔ ∀ b ∈ s, 33 ≤ b.toNat ∧ b.toNat ≤ 126 := by
  whisker_norm [allUsable]
  constructor <;> intro h b hb <;> have := h b hb <;> omega

theorem loop1_none (s : Whisker.Bytes) (hall : allUsable s = true) (hs : s.length < 2 ^ 63) :
    ∀ n : Nat, ∀ k : Int, (↑s.length - k).toNat = n → 0 ≤ k →
      password.NewPassword.loop1 s s.length k = .ok none := by
  rw [allUsable_iff] at hall
  intro n
  induction n with
  | zero =>
    intro k hk h0
    rw [password.NewPassword.loop1]
    whisker
  | succ n ih =>
    intro k hk h0
    rw [password.NewPassword.loop1, ih (k + 1) (by omega) (by omega)]
    have hb := hall _ (Whisker.getElem!_toNat_mem (l := s) h0 (by omega))
    whisker

theorem loop1_none0 (s : Whisker.Bytes) (hall : allUsable s = true) (hs : s.length < 2 ^ 63) :
    password.NewPassword.loop1 s s.length 0 = .ok none :=
  loop1_none s hall hs _ 0 rfl (by omega)

theorem loop1_some (s : Whisker.Bytes) (j : Nat) (hj : j < s.length)
    (hbad : s[j].toNat < 33 ∨ 126 < s[j].toNat) (hs : s.length < 2 ^ 63) :
    ∀ n : Nat, ∀ k : Int, (↑j - k).toNat = n → 0 ≤ k → k ≤ j →
      password.NewPassword.loop1 s s.length k
        = .ok (some ({ value := [] }, GoError.password.ErrInvalidCharacter)) := by
  intro n
  induction n with
  | zero =>
    intro k hk h0 hkj
    have : k = j := by omega
    subst this
    rw [password.NewPassword.loop1]
    have := Whisker.getElem!_eq_getElem (l := s) (i := (j : Int).toNat) (by omega)
    simp only [Int.toNat_natCast] at this
    whisker
  | succ n ih =>
    intro k hk h0 hkj
    rw [password.NewPassword.loop1, ih (k + 1) (by omega) (by omega) (by omega)]
    whisker

### proof PASSWORD_1
whisker_norm [allUsable]
obtain ⟨b, hb, hbad⟩ := h1
obtain ⟨j, hj, rfl⟩ := List.mem_iff_getElem.mp hb
have := loop1_some s j hj (by omega) (by omega) _ 0 rfl (by omega) (by omega)
whisker [password1, password.NewPassword, Whisker.int64_toInt_ofNat (n := s.length) (by omega), this]

### proof PASSWORD_2
whisker [password2, password.NewPassword, Whisker.int64_toInt_ofNat (n := s.length) (by omega), loop1_none0 s h1 (by omega)]

### proof PASSWORD_3
whisker [password3, password.NewPassword, password.Password.String, Whisker.int64_toInt_ofNat (n := s.length) (by omega), loop1_none0 s h1 (by omega)]
`

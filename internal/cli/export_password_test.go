package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/leantest"
)

// [AC5] The password example is written whole: NewPassword, of a value and an
// error, with its loop and the sentinel errors it returns, the method String,
// and password1, password2 and password3, which match on its Result, with
// their theorems; Lean takes the file, and works each out as Go and the
// bridge run it (#199). Each theorem is said in English above it, starting
// with its requirement ID (#210).
func TestExportLeanWritesThePasswordExample(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	path := passwordApp(t, func(s string) string { return s })
	out, errs, code := exportPath(t, path)
	// Nothing is said on the error stream but which module the Go was read from.
	said, rest, _ := strings.Cut(errs, "\n")
	if code != 0 || rest != "" || !strings.HasPrefix(said, "Go module example.com/app: this program's own module") {
		t.Fatalf("code %d:\n%s", code, errs)
	}
	for _, want := range []string{
		"inductive GoError where\n  | nil\n  | password.ErrInvalidCharacter -- errors.New(\"password contains a character that cannot be used\")\n  | password.ErrInvalidLength -- errors.New(\"password length is out of range\")\n",
		"def password.NewPassword (s : Whisker.Bytes) : Except Whisker.Defect (password.Password × Whisker.GoError) := do\n",
		"      pure (some ({ value := ([] : Whisker.Bytes) : password.Password }, Whisker.GoError.password.ErrInvalidCharacter))\n",
		"      pure ({ value := s : password.Password }, Whisker.GoError.nil)\n",
		"def password.Password.String (p : password.Password) : Whisker.Bytes := p.value\n",
		"def password1 (s : Whisker.Bytes) : Except Whisker.Defect Bool := do\n",
		"  | Result.Err e => e == Whisker.GoError.password.ErrInvalidCharacter)\n",
		"  | Result.Err e => e == Whisker.GoError.password.ErrInvalidLength)\n",
		"  | Result.Ok p => password.Password.String p == s\n",
		"-- requirement ID: PASSWORD-1: For every s such that not allUsable(s): password1(s) returns without stopping, and its result is true.\nprotected theorem PASSWORD_1 (s : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) (h1 : !allUsable s) : match password1 s with | .ok result => result | .error _ => False := by sorry\n",
		"-- requirement ID: PASSWORD-2: For every s such that allUsable(s), and len(s) is less than 12 or greater than 64: password2(s) returns without stopping, and its result is true.\nprotected theorem PASSWORD_2 (s : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) (h1 : allUsable s) (h2 : (s.length : Int) < 12 || (s.length : Int) > 64) : match password2 s with | .ok result => result | .error _ => False := by sorry\n",
		"-- requirement ID: PASSWORD-3: For every s such that allUsable(s), and len(s) is at least 12 and at most 64: password3(s) returns without stopping, and its result is true.\nprotected theorem PASSWORD_3 (s : Whisker.Bytes) (s_lt : s.length < 2 ^ 63) (h1 : allUsable s) (h2 : (s.length : Int) >= 12 && (s.length : Int) <= 64) : match password3 s with | .ok result => result | .error _ => False := by sorry\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}

	lean, err := leantest.LookLean()
	if err != nil {
		return
	}
	bytes := func(s string) string {
		parts := make([]string, len(s))
		for i := range len(s) {
			parts[i] = fmt.Sprint(s[i])
		}
		return "([" + strings.Join(parts, ", ") + "] : Whisker.Bytes)"
	}
	evals := [][2]string{
		{"password1 " + bytes("pass word with space"), "Except.ok true"},
		{"password2 " + bytes("short"), "Except.ok true"},
		{"password2 " + bytes(strings.Repeat("a", 65)), "Except.ok true"},
		{"password3 " + bytes("correct-horse-battery"), "Except.ok true"},
		{"password3 " + bytes("short"), "Except.ok false"},
		{"password.NewPassword " + bytes("\x7f"), "Except.ok ({ value := [] }, Whisker.GoError.password.ErrInvalidCharacter)"},
	}
	var b strings.Builder
	for _, ev := range evals {
		fmt.Fprintf(&b, "#eval s!\"%s = {repr (%s)}\"\n", ev[0], ev[0])
	}
	src := strings.Replace(out, "\nend Whisker\n", "\n"+b.String()+"\nend Whisker\n", 1)
	file := filepath.Join(t.TempDir(), "Password.lean")
	if err = os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := exec.Command(lean, file).CombinedOutput()
	if err != nil || strings.Contains(string(res), "error:") {
		t.Fatalf("lean does not take the file: %v\n%s\n%s", err, res, src)
	}
	for _, ev := range evals {
		if want := fmt.Sprintf("%q", ev[0]+" = "+ev[1]); !strings.Contains(string(res), want) {
			t.Errorf("no %s in what Lean says:\n%s", want, res)
		}
	}
}

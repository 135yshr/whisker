package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// signSame has a theorem the program breaks, SIGN_1, on every n up to 5, and
// one it keeps, same_ensures_1.
const signSame = "fn sign(n Int) Int\n  ensures \"SIGN-1\": result > 0\n{\n  if n > 5 { 1 } else { 0 }\n}\n\n" +
	"fn same(n Int) Int\n  ensures result == n\n{\n  n\n}\n"

// withSearch puts the search for counterexamples back in place of the one
// withProvers stands in.
func withSearch(t *testing.T) {
	t.Helper()
	setEnv(t).search = searchCounterexamples
}

// [AC1, AC2] A theorem whose function verify disproves, with a counterexample
// a run confirms, is not asked for: it is reported refused, with the input
// and what it breaks as verify says them, and the exit status is 1. The other
// theorem, which z3 proves, is asked for as before.
func TestProveRefusesATheoremTheProgramBreaks(t *testing.T) {
	t.Parallel()
	needTrial(t)
	var prompts []string
	withProvers(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof same_ensures_1\nrfl\n", nil
	}, leanRefusingBad)
	withSearch(t)
	out, errOut, code := proveFile(t, signSame, "-seed", "7")
	if code != 1 || len(prompts) != 1 {
		t.Fatalf("code %d after %d prompts:\n%s", code, len(prompts), errOut)
	}
	for _, want := range []string{
		"refused: SIGN_1 (counterexample)\n  counterexample: sign (n = ",
		"\n  breaks: SIGN-1 (ensures result > 0)\n  confirmed by a run: ",
		": contract violated: sign ensures result > 0\nproved: same_ensures_1\n",
		"error: A counterexample shows SIGN_1 false, so no proof was asked for; the file is written with the proofs Lean took and a sorry for each other\n",
	} {
		if !strings.Contains(withoutAt(errOut), want) {
			t.Errorf("missing %q in:\n%s", want, errOut)
		}
	}
	if !strings.Contains(prompts[0], "- same_ensures_1\n") || strings.Contains(prompts[0], "- SIGN_1\n") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
	if !strings.HasPrefix(out, leanprove.Incomplete([]string{"SIGN_1"})+"\n") || !strings.Contains(out, "protected theorem SIGN_1 (n : Int) (n_range : -2 ^ 63 ≤ n ∧ n < 2 ^ 63) : sign n > 0 := by sorry\n") {
		t.Errorf("stdout:\n%s", out)
	}
}

// [AC3] A theorem the AI does not prove says what verify found of its
// function: here that z3 proves it, so the theorem is hard, not doubtful.
func TestProveSaysWhatVerifyFoundOfATheoremNotProved(t *testing.T) {
	t.Parallel()
	needTrial(t)
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof same_ensures_1\nexact bad_tactic\n", nil
	}, leanRefusingBad)
	withSearch(t)
	_, errOut, code := proveFile(t, signSame, "-seed", "7", "-tries", "1")
	if code != 1 || !strings.Contains(errOut, "failed: same_ensures_1 (after 1 try)\n  P.lean:") ||
		!strings.Contains(errOut, "error: unknown identifier 'bad_tactic'\n  proved by z3, as verify proves it\n") ||
		!strings.Contains(errOut, "error: A counterexample shows SIGN_1 false, so no proof was asked for\nerror: Lean did not take the proofs after 1 try; nothing is written\n") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

// [AC3, AC4] With no z3 on the PATH, the contracts are still tried on
// generated inputs, and a note says z3 was not used: the theorem a run broke
// is refused, and the one the AI does not prove says how many inputs did not
// break it, and the seed.
func TestProveTriesTheContractsWithNoZ3(t *testing.T) {
	// Not parallel: sets PATH, which the lookups of go, z3 and lean in every test read.
	needTrial(t)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	dir := filepath.Dir(goBin)
	if _, err := exec.LookPath(filepath.Join(dir, "z3")); err == nil {
		t.Skip("z3 is beside go")
	}
	t.Setenv("PATH", dir)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withProvers(t, func(context.Context, string) (string, error) {
		return "### proof same_ensures_1\nexact bad_tactic\n", nil
	}, leanRefusingBad)
	withSearch(t)
	_, errOut, code := proveFile(t, signSame, "-seed", "7", "-tries", "1")
	for _, want := range []string{
		"note: z3 was not found on your PATH, so it was not used to look for a counterexample: the contracts are tried on generated inputs alone\n",
		"refused: SIGN_1 (counterexample)\n  counterexample: sign (n = 0)\n  breaks: SIGN-1 (ensures result > 0)\n  found by a run on generated inputs, seed 7\n",
		"error: unknown identifier 'bad_tactic'\n  tried: 20 generated inputs did not break it, seed 7\n",
	} {
		if !strings.Contains(withoutAt(errOut), want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != 1 {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}

// [AC5] With -no-try, no counterexample is looked for, and the AI is asked
// for every theorem; -check, which asks no AI, takes no -no-try.
func TestProveNoTryLooksForNoCounterexample(t *testing.T) {
	t.Parallel()
	var prompts []string
	withProvers(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof same_ensures_1\nrfl\n### proof SIGN_1\nexact bad_tactic\n", nil
	}, leanRefusingBad)
	setEnv(t).search = func(search, io.Writer) (searched, bool) {
		t.Error("a counterexample was looked for")
		return searched{}, true
	}
	_, errOut, code := proveFile(t, signSame, "-no-try", "-tries", "1")
	if code != 1 || len(prompts) != 1 || !strings.Contains(prompts[0], "- SIGN_1\n") ||
		!strings.Contains(errOut, "failed: SIGN_1 (after 1 try)\n") || strings.Contains(errOut, "refused:") {
		t.Errorf("code %d after %d prompts:\n%s", code, len(prompts), errOut)
	}
	_, errOut, code = proveFile(t, signSame, "-check", "P.lean", "-no-try")
	if code != 1 || !strings.Contains(errOut, "error: -check takes no -no-try") {
		t.Errorf("-check -no-try: code %d:\n%s", code, errOut)
	}
}

// [AC2] An error after the search, of the AI or of writing the file, does
// not leave the theorem it refused unsaid: the theorem and its
// counterexample come before the error, and once, as when nothing fails.
func TestProveSaysWhatItRefusedBeforeALaterError(t *testing.T) {
	t.Parallel()
	proving := func(context.Context, string) (string, error) {
		return "### proof same_ensures_1\nrfl\n", nil
	}
	refusing := func(search, io.Writer) (searched, bool) {
		return searched{
			refused: []string{"SIGN_1"},
			found:   map[string][]string{"SIGN_1": {"counterexample: sign (n = 0)", "breaks: SIGN-1 (ensures result > 0)"}},
		}, true
	}
	const said = "refused: SIGN_1 (counterexample)\n  counterexample: sign (n = 0)\n  breaks: SIGN-1 (ensures result > 0)\n"
	for _, tc := range []struct {
		name  string
		ai    leanprove.AI
		noAI  bool
		extra []string
		want  string
	}{
		{name: "the AI stops", ai: func(context.Context, string) (string, error) {
			return "", errors.New("the AI stopped")
		}, want: said + "error: the AI could not be asked: the AI stopped\n"},
		{name: "no AI command", ai: proving, noAI: true, want: said + "error: no AI here\n"},
		{name: "the file cannot be written", ai: proving, extra: []string{"-o", filepath.Join(t.TempDir(), "missing", "P.lean")},
			want: said + "error: Cannot write "},
		{name: "nothing fails", ai: proving, want: said + "proved: same_ensures_1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			withProvers(t, tc.ai, leanRefusingBad)
			setEnv(t).search = refusing
			if tc.noAI {
				setEnv(t).ai = func(string, string) (leanprove.AI, error) { return nil, errors.New("no AI here") }
			}
			_, errOut, code := proveFile(t, signSame, tc.extra...)
			if code != 1 || !strings.Contains(errOut, tc.want) || strings.Count(errOut, "refused: SIGN_1") != 1 {
				t.Errorf("code %d:\n%s", code, errOut)
			}
		})
	}
}

// [E2E, AC1] With Lean itself: half, with no requires on y, stops where y is
// 0, which z3 finds and a run confirms, so its theorem that it gives .ok is
// refused and the AI is not asked at all.
func TestProveRefusesADivisionThatCanStopWithLean(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withAI(t, noAI(t))
	out, errOut, code := proveFile(t, "fn half(x Int, y Int) Int\n  ensures result == x / y\n{\n  x / y\n}\n", "-seed=1")
	if code != 1 || out != "" || !strings.Contains(errOut, "refused: half_ensures_1 (counterexample)\n  counterexample: half (") ||
		!strings.Contains(errOut, "error: A counterexample shows half_ensures_1 false, so no proof was asked for; nothing is written\n") {
		t.Errorf("code %d, stdout %q:\n%s", code, out, errOut)
	}
}

// [E2E, AC1] With Lean itself: keep cannot stop, but its ensures divides by d,
// so its theorem states that the clause gives .ok true, which it does not
// where d is 0: z3 finds that, a run stops on it, and the theorem is refused
// with no AI asked.
func TestProveRefusesAnEnsuresThatCanStop(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	withAI(t, noAI(t))
	out, errOut, code := proveFile(t, "fn keep(x Int, d Int) Int\n  ensures result / d == x / d\n{\n  x\n}\n", "-seed=1")
	if code != 1 || out != "" || !strings.Contains(errOut, "refused: keep_ensures_1 (counterexample)\n  counterexample: keep (") ||
		!strings.Contains(withoutAt(errOut), "d = 0)\n  breaks: the divisor in result / d is not zero\n  confirmed by a run: ") ||
		!strings.Contains(errOut, ": error: Division by zero\nerror: A counterexample shows keep_ensures_1 false, so no proof was asked for; nothing is written\n") {
		t.Errorf("code %d, stdout %q:\n%s", code, out, errOut)
	}
}

// A defect breaks every theorem of a function whose definition gives an
// Except and whose clauses cannot stop, and, of one that cannot stop, the
// theorem of its only clause that can: where two of its clauses can, or its
// body and a clause, which one stopped is not known from where they can stop
// alone, so a defect breaks none of them, nor a clause that cannot stop.
func TestDefectBreaks(t *testing.T) {
	t.Parallel()
	prog, errs := whisker.Parse("fn f(n Int) Int\n  ensures 1 / n > 0\n  ensures n > 0\n{\n  n\n}\n\n"+
		"fn g(n Int) Int\n  ensures 1 / n > 0\n  ensures 2 / n > 0\n{\n  n\n}\n\n"+
		"fn h(n Int) Int\n  ensures n > 0\n{\n  1 / n\n}\n\n"+
		"fn k(n Int) Int\n  ensures 1 / n > 0\n  ensures n > 0\n{\n  1 / n\n}\n", "f.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	f, g, h, k := prog.Stmts[0].(*ast.FuncStmt), prog.Stmts[1].(*ast.FuncStmt), prog.Stmts[2].(*ast.FuncStmt), prog.Stmts[3].(*ast.FuncStmt)
	res := &leanexport.Result{
		Defs: []leanexport.Def{{Name: "f", Func: f}, {Name: "g", Func: g}, {Name: "h", Func: h, Except: true}, {Name: "k", Func: k, Except: true}},
		Theorems: []leanexport.Theorem{
			{Name: "f_ensures_1", Func: f, Stops: true}, {Name: "f_ensures_2", Func: f, Clause: 1},
			{Name: "g_ensures_1", Func: g, Stops: true}, {Name: "g_ensures_2", Func: g, Clause: 1, Stops: true},
			{Name: "h_ensures_1", Func: h},
			{Name: "k_ensures_1", Func: k, Stops: true}, {Name: "k_ensures_2", Func: k, Clause: 1},
		},
	}
	got := defectBreaks(res)
	want := map[string]bool{"f_ensures_1": true, "h_ensures_1": true}
	if len(got) != len(want) || !got["f_ensures_1"] || !got["h_ensures_1"] {
		t.Errorf("defectBreaks = %v, want %v", got, want)
	}
}

// What a run broke refutes the theorem of the clause it broke, and a theorem
// a defect breaks (see defectBreaks) when it stopped on a defect the Lean
// model names; not another clause, nor a contract of a callee.
func TestRefutes(t *testing.T) {
	t.Parallel()
	prog, errs := whisker.Parse("fn f(n Int) Int\n  ensures result > 0\n  ensures result < 9\n{\n  n\n}\n", "f.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	fn := prog.Stmts[0].(*ast.FuncStmt)
	first, second := leanexport.Theorem{Name: "f_ensures_1", Func: fn}, leanexport.Theorem{Name: "f_ensures_2", Func: fn, Clause: 1}
	for _, c := range []struct {
		t      leanexport.Theorem
		broke  string
		except bool
		want   bool
	}{
		{first, "ensures result > 0", false, true},
		{second, "ensures result > 0", false, false},
		{first, "contract violated: f ensures result > 0", false, true},
		{second, "contract violated: f ensures result < 9", false, true},
		{first, "contract violated: g ensures result > 0", false, false},
		{first, "contract violated: g requires x > 0", true, true},
		{first, "contract violated: g requires x > 0", false, false},
		{first, "error: Division by zero", true, true},
		{second, "error: Division by zero", true, true},
		{first, "error: Division by zero", false, false},
		{first, "panic: boom", true, true},
		{first, "runtime: goroutine stack exceeds 67108864-byte limit", true, false},
		{first, "", true, false},
	} {
		if got := refutes(c.t, c.broke, c.except); got != c.want {
			t.Errorf("refutes(%s, %q, %v) = %v", c.t.Name, c.broke, c.except, got)
		}
	}
}

// [E2E, AC1] The body of f divides, so f gives an Except, and its first
// clause divides by n - 1, so its theorem states that the clause gives .ok
// true. Where n is 1 the body returns 1 and only the first clause stops: the
// run that confirms the counterexample stops on a division, and the body, run
// again with no ensures checked, returns, so the defect is the first
// clause's. Its theorem is refused, and the second, which holds, is asked of
// the AI and not refused.
func TestProveRefusesOnlyTheClauseADefectIsIn(t *testing.T) {
	t.Parallel()
	needTrial(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	var prompts []string
	withProvers(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof f_ensures_2\nrfl\n", nil
	}, leanRefusingBad)
	withSearch(t)
	_, errOut, code := proveFile(t, "fn f(n Int) Int\n  requires n > 0\n  ensures 1 / (n - 1) >= 0\n  ensures result == 1\n{\n  n / n\n}\n", "-seed=1")
	if code != 1 || len(prompts) != 1 {
		t.Fatalf("code %d after %d prompts:\n%s", code, len(prompts), errOut)
	}
	for _, want := range []string{
		"refused: f_ensures_1 (counterexample)\n  counterexample: f (n = 1)\n",
		": error: Division by zero\nproved: f_ensures_2\n",
		"error: A counterexample shows f_ensures_1 false, so no proof was asked for; the file is written with the proofs Lean took and a sorry for each other\n",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("missing %q in:\n%s", want, errOut)
		}
	}
	if strings.Contains(errOut, "refused: f_ensures_2") {
		t.Errorf("f_ensures_2 is refused:\n%s", errOut)
	}
	if !strings.Contains(prompts[0], "- f_ensures_2\n") || strings.Contains(prompts[0], "- f_ensures_1\n") {
		t.Errorf("the prompt:\n%s", prompts[0])
	}
}

// With no z3, the trial's counterexample is run again as z3's is: a defect in
// one clause refuses that clause's theorem, and not its sibling's.
func TestProveRefusesOnlyTheClauseATrialsDefectIsIn(t *testing.T) {
	// Not parallel: sets PATH, which the lookups of go, z3 and lean in every test read.
	short.Skip(t)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	dir := filepath.Dir(goBin)
	if _, err := exec.LookPath(filepath.Join(dir, "z3")); err == nil {
		t.Skip("z3 is beside go")
	}
	t.Setenv("PATH", dir)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	var prompts []string
	withProvers(t, func(_ context.Context, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		return "### proof f_ensures_2\nrfl\n", nil
	}, leanRefusingBad)
	withSearch(t)
	_, errOut, code := proveFile(t, "fn f(n Int) Int\n  requires n > 0\n  ensures 1 / (n - 1) >= 0\n  ensures result == 1\n{\n  n / n\n}\n", "-seed=1")
	for _, want := range []string{
		"refused: f_ensures_1 (counterexample)\n  counterexample: f (n = 1)\n",
		"  found by a run on generated inputs, seed 1\nproved: f_ensures_2\n",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("missing %q in:\n%s", want, errOut)
		}
	}
	if code != 1 || len(prompts) != 1 || strings.Contains(prompts[0], "- f_ensures_1\n") {
		t.Errorf("code %d after %d prompts:\n%s", code, len(prompts), errOut)
	}
}

// Where a function could have stopped in its body and in a clause, or in two
// clauses, the counterexample is run again, on the bytes export lean read:
// the body with no ensures checked, which stops on a defect where the body
// does, then each clause that can stop on its own. A body whose run cannot be
// made, or stops on a contract, leaves where unknown.
func TestStoppedWhere(t *testing.T) {
	// Not parallel: replaces runChecking, which every search for counterexamples reads.
	prog, errs := whisker.Parse("fn f(n Int) Int\n  ensures 1 / n > 0\n  ensures 2 / n > 0\n  ensures n > 0\n{\n  10 / n\n}\n", "f.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	fn := prog.Stmts[0].(*ast.FuncStmt)
	st := &stops{body: true, clauses: []int{0, 1}}
	o := &outcome{rep: verify.Report{Args: []string{"0"}}}
	source := []byte("the bytes export lean read")
	saved := runChecking
	t.Cleanup(func() { runChecking = saved })
	for _, tc := range []struct {
		name string
		said map[string]string
		err  error
		want stopped
		ok   bool
	}{
		{name: "in the body", said: map[string]string{"[]": "f.wsk:6:3: error: Division by zero"}, want: stopped{body: true}, ok: true},
		{name: "in the first clause", said: map[string]string{"[0]": "f.wsk:2:11: error: Division by zero", "[1]": "f.wsk:1:1: contract violated: f ensures 2 / n > 0"},
			want: stopped{clauses: map[int]bool{0: true, 1: false}}, ok: true},
		{name: "on a callee's requires", said: map[string]string{"[]": "f.wsk:1:1: contract violated: g requires x > 0"}, want: stopped{body: true}, ok: true},
		{name: "on a contract", said: map[string]string{"[]": "f.wsk:1:1: contract violated: g ensures result > 0"}},
		{name: "not run", err: errors.New("error: go build failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runChecking = func(_ string, src []byte, name string, clauses []int, args []string, _ map[string]string, _ map[rune]rune) (string, error) {
				if string(src) != string(source) || name != "f" || len(args) != 1 || args[0] != "0" {
					t.Errorf("ran %s(%v) of %q", name, args, src)
				}
				return tc.said[fmt.Sprint(clauses)], tc.err
			}
			got, ok := stoppedWhere("f.wsk", source, fn, st, o)
			if ok != tc.ok || ok && (got.body != tc.want.body || len(got.clauses) != len(tc.want.clauses) || got.clauses[0] != tc.want.clauses[0] || got.clauses[1] != tc.want.clauses[1]) {
				t.Errorf("stoppedWhere = %+v, %v; want %+v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// What is run, to confirm a counterexample and to try a contract on
// generated inputs, is the program export lean read: the file saved again
// while prove runs, here with a sign that keeps its clause, does not change
// what the counterexample is of, and SIGN_1 is still refused: with z3, on the
// counterexample z3 found and a run confirmed, and with none, on the input
// the trial found.
func TestProveRunsTheProgramItExported(t *testing.T) {
	// Not parallel: one subtest sets PATH, which the lookups of go, z3 and lean in every test read.
	needTrial(t)
	const saved = "fn sign(n Int) Int\n  ensures \"SIGN-1\": result > 0\n{\n  1\n}\n\n" +
		"fn same(n Int) Int\n  ensures result == n\n{\n  n\n}\n"
	for _, tc := range []struct {
		noZ3 bool
		by   string
	}{{false, "\n  confirmed by a run: "}, {true, "\n  found by a run on generated inputs, seed 7\n"}} {
		t.Run(fmt.Sprintf("no z3 %v", tc.noZ3), func(t *testing.T) {
			if !tc.noZ3 {
				t.Parallel()
			}
			if tc.noZ3 {
				goBin, err := exec.LookPath("go")
				if err != nil {
					t.Skip("go is not installed")
				}
				dir := filepath.Dir(goBin)
				if _, err := exec.LookPath(filepath.Join(dir, "z3")); err == nil {
					t.Skip("z3 is beside go")
				}
				t.Setenv("PATH", dir)
			}
			setenv(t, "WHISKER_PROP_COUNT", "20")
			withProvers(t, func(context.Context, string) (string, error) {
				return "### proof same_ensures_1\nrfl\n", nil
			}, leanRefusingBad)
			setEnv(t).search = func(s search, stderr io.Writer) (searched, bool) {
				if err := os.WriteFile(s.path, []byte(saved), 0o644); err != nil {
					t.Fatal(err)
				}
				return searchCounterexamples(s, stderr)
			}
			_, errOut, code := proveFile(t, signSame, "-seed", "7")
			if code != 1 || !strings.Contains(errOut, "refused: SIGN_1 (counterexample)\n  counterexample: sign (n = ") || !strings.Contains(errOut, tc.by) {
				t.Errorf("code %d:\n%s", code, errOut)
			}
		})
	}
}

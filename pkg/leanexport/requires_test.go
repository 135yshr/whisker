package leanexport_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/leanexport"
)

const inReqSrc = "fn inReq(n Int) Int\n  requires n == 0\n{\n  n\n}\n\n"

func wantsAll(t *testing.T, source string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(source, w) {
			t.Errorf("no %q in:\n%s", w, source)
		}
	}
}

// A call of a function with requires checks them, so the function that makes
// it is one that can stop; the function called is written as before.
func TestACallChecksTheRequiresOfWhatItCalls(t *testing.T) {
	t.Parallel()
	r := export(t, inReqSrc+"fn callsReq(n Int) Int\n  ensures result == n\n{\n  inReq(n)\n}\n", withTheorems)
	wantsAll(t, r.Source,
		"def inReq.requires (n : Int) : Bool := n == 0\n\ndef inReq (n : Int) : Int := n\n",
		"def callsReq (n : Int) : Except Whisker.Defect Int := do\n  if !(inReq.requires n) then .error .contract else do\n    pure (inReq n)\n",
		": match callsReq n with | .ok result => (result == n) | .error _ => False := by sorry\n",
		"`.error .contract` where one does not hold",
	)
	if want := []string{"inReq", "callsReq"}; !slices.Equal(r.Exported, want) {
		t.Errorf("exported %v, want %v", r.Exported, want)
	}
	if len(r.Defs) != 2 || r.Defs[0].Requires != "inReq.requires" || r.Defs[1].Requires != "" {
		t.Errorf("defs: %+v", r.Defs)
	}
}

// The requires of a function no definition and no theorem calls is not
// written.
func TestTheRequiresOfAFunctionNotCalledIsNotWritten(t *testing.T) {
	t.Parallel()
	r := export(t, inReqSrc+"fn other(n Int) Int\n  ensures result == n\n{\n  n\n}\n", withTheorems)
	if strings.Contains(r.Source, "requires (n") || strings.Contains(r.Source, ".contract") {
		t.Errorf("got:\n%s", r.Source)
	}
}

func TestEachPlaceOfACallChecksTheRequires(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"under an if": {
			"fn f(n Int) Int { if n == 0 { inReq(n) } else { 0 } }\n",
			[]string{"  if n == 0 then\n    if !(inReq.requires n) then .error .contract else do\n      pure (inReq n)\n  else\n    pure 0\n"},
		},
		"right of &&": {
			"fn f(n Int) Bool { n == 0 && inReq(n) == 0 }\n",
			[]string{"  if n == 0 then\n    do\n      if !(inReq.requires n) then .error .contract else do\n        pure (inReq n == 0)\n  else\n    pure false\n"},
		},
		"an arm": {
			"fn f(n Int) Int {\n  match n {\n    0 => inReq(n),\n    _ => 0,\n  }\n}\n",
			[]string{"  | 0 => do\n    if !(inReq.requires n) then .error .contract else do\n      pure (inReq n)\n  | _ => pure 0\n"},
		},
		"a lambda": {
			"fn f(xs List[Int]) List[Int] { map(xs, fn(x Int) { inReq(x) }) }\n",
			[]string{"List.mapM (fun (x : Int) => do\n    if !(inReq.requires x) then .error .contract else do\n      pure (inReq x)) xs"},
		},
		"handed over to map": {
			"fn f(xs List[Int]) List[Int] { map(xs, inReq) }\n",
			[]string{"List.mapM (fun (__a1 : Int) => do\n    if !(inReq.requires __a1) then .error .contract else do\n      pure (inReq __a1)) xs"},
		},
		"an argument of a call": {
			"fn f(n Int) Int { inReq(inReq(n)) }\n",
			[]string{"if !(inReq.requires n) then .error .contract else do\n    if !(inReq.requires (inReq n)) then .error .contract else do\n      pure (inReq (inReq n))\n"},
		},
		"an argument first": {
			"fn f(n Int) Int { inReq(n + 1) }\n",
			[]string{"then .error .overflow\n  if !(inReq.requires (n + 1)) then .error .contract else do\n"},
		},
		"a clause": {
			"fn f(n Int) Int\n  requires inReq(n) == 0\n  ensures inReq(result) == 0\n{\n  n\n}\n",
			[]string{
				"def inReq.requires (n : Int) : Bool",
				"(h1 : ((if !(inReq.requires n) then .error .contract else pure (inReq n == 0)) : Except Whisker.Defect Bool) = .ok true)",
				"((if !(inReq.requires (f n)) then .error .contract else pure (inReq (f n) == 0)) : Except Whisker.Defect Bool) = .ok true",
			},
		},
	} {
		r := export(t, inReqSrc+c.src, withTheorems)
		if len(r.Skipped) > 0 {
			t.Errorf("%s: skipped %v", name, r.Skipped)
		}
		t.Run(name, func(t *testing.T) { wantsAll(t, r.Source, c.want...) })
	}
}

// Requires that can stop are a definition that gives an Except, which checks
// them in the order written; the call is matched on what it gives.
func TestRequiresThatCanStopAreCheckedInTheOrderWritten(t *testing.T) {
	t.Parallel()
	src := "fn pos(n Int) Int\n  requires n != 0\n  requires 10 / n >= 0\n{\n  n\n}\n\nfn f(n Int) Int { pos(n) }\n"
	r := export(t, src, leanexport.Options{})
	wantsAll(t, r.Source,
		"def pos.requires (n : Int) : Except Whisker.Defect Unit := do\n  if !(n != 0) then .error .contract\n  if n == 0 then .error .divByZero\n  if !(Int.tdiv 10 n >= 0) then .error .contract\n  pure ()\n",
		"def f (n : Int) : Except Whisker.Defect Int := do\n  match __h : pos.requires n with\n  | .error __e => .error __e\n  | .ok _ => do\n    pure (pos n)\n",
	)
}

// A function that calls itself, or each other, checks each inner call.
func TestARecursiveCallChecksTheRequires(t *testing.T) {
	t.Parallel()
	r := export(t, "fn countdown(n Int) Int\n  requires n >= 0\n  ensures result == 0\n{\n  if n == 0 { 0 } else { countdown(n - 1) }\n}\n\n"+
		"fn down(n Int) Int\n  requires n >= 0\n{\n  if n == 0 { 0 } else { up(n - 1) }\n}\n\n"+
		"fn up(n Int) Int\n  requires n >= 0\n{\n  if n == 0 { 0 } else { down(n - 1) }\n}\n", withTheorems)
	wantsAll(t, r.Source,
		"if !(countdown.requires (n - 1)) then .error .contract else do\n      countdown (n - 1)\n",
		"if !(up.requires (n - 1)) then .error .contract else do\n      up (n - 1)\n",
		"def down.requires (n : Int) : Bool := n >= 0\n\ndef up.requires (n : Int) : Bool := n >= 0\n\nmutual\n",
	)
}

// The requires are named apart from a type of the function's name.
func TestTheNameOfTheRequiresGivesWayToATypes(t *testing.T) {
	t.Parallel()
	r := export(t, "type box struct {\n  requires Int\n}\n\nfn box(n Int) Int\n  requires n == 0\n{\n  n\n}\n\nfn f(n Int) Int { box(n) }\n", leanexport.Options{})
	wantsAll(t, r.Source, "def box.requires_ (n : Int) : Bool", "if !(box.requires_ n)")
}

// A theorem that rests on the ensures of a function called is written only
// where that function's theorem is, through any number of calls, and names it.
func TestATheoremRestsOnTheEnsuresOfWhatItReaches(t *testing.T) {
	t.Parallel()
	const written = "fn post(n Int) Int\n  ensures result > 0\n{\n  n\n}\n\n" +
		"fn mid(n Int) Int { post(n) }\n\nfn top(n Int) Int\n  ensures result == n\n{\n  mid(n)\n}\n"
	r := export(t, written, withTheorems)
	for _, th := range r.Theorems {
		want := []string(nil)
		if th.Name == "top_ensures_1" {
			want = []string{"post_ensures_1"}
		}
		if !slices.Equal(th.Rests, want) {
			t.Errorf("%s rests on %v, want %v", th.Name, th.Rests, want)
		}
	}

	// Each call of itself checks every ensures of a function, and one that
	// does not call itself rests on none of its own.
	r = export(t, "fn down(n Int) Int\n  requires n >= 0\n  ensures result == 0\n  ensures n != 1\n{\n  if n == 0 { 0 } else { down(n - 1) }\n}\n\n"+
		"fn once(n Int) Int\n  ensures result == n\n  ensures result != 1\n{\n  n\n}\n", withTheorems)
	rests := map[string][]string{}
	for _, th := range r.Theorems {
		rests[th.Name] = th.Rests
	}
	if len(rests) != 4 || !slices.Equal(rests["down_ensures_1"], []string{"down_ensures_2"}) ||
		!slices.Equal(rests["down_ensures_2"], []string{"down_ensures_1"}) || len(rests["once_ensures_1"]) > 0 {
		t.Errorf("rests: %v", rests)
	}

	const unwritten = "fn post(d Dict[Int]) Int\n  ensures len(keys(d)) >= 0\n{\n  0\n}\n\n" +
		"fn mid(d Dict[Int]) Int { post(d) }\n\n" +
		"fn top(d Dict[Int]) Int\n  ensures result == 0\n{\n  mid(d)\n}\n\n" +
		"fn clause(d Dict[Int]) Int\n  ensures top(d) == result\n{\n  0\n}\n\n" +
		"fn apart(n Int) Int\n  ensures result == n\n{\n  n\n}\n"
	r = export(t, unwritten, withTheorems)
	var names []string
	for _, th := range r.Theorems {
		names = append(names, th.Name)
	}
	if want := []string{"apart_ensures_1"}; !slices.Equal(names, want) {
		t.Errorf("theorems %v, want %v; skipped %v", names, want, r.Skipped)
	}
	for _, f := range []string{"top", "clause"} {
		want := leanexport.Skipped{Func: f + "'s contract", Reason: "it rests on the ensures of post, of which no theorem is written"}
		if !slices.Contains(r.Skipped, want) {
			t.Errorf("no %v in %v", want, r.Skipped)
		}
	}
}

// A call of a function whose requires cannot be written is not written
// without them.
func TestACallOfRequiresThatCannotBeWrittenSkipsTheCaller(t *testing.T) {
	t.Parallel()
	r := export(t, "fn g(d Dict[Int]) Int\n  requires len(keys(d)) == 0\n{\n  0\n}\n\nfn f(d Dict[Int]) Int { g(d) }\n\nfn h(d Dict[Int]) Int { f(d) }\n", withTheorems)
	if want := []string{"g"}; !slices.Equal(r.Exported, want) {
		t.Errorf("exported %v, want %v", r.Exported, want)
	}
	want := leanexport.Skipped{Func: "f", Reason: "it calls g, whose requires cannot be written: keys of a Dict is not written"}
	if !slices.Contains(r.Skipped, want) {
		t.Errorf("no %v in %v", want, r.Skipped)
	}
}

// A file that cannot import the library declares the kind of a broken requires
// only where it uses it.
func TestAFileWithoutTheLibraryDeclaresTheContractDefectWhereUsed(t *testing.T) {
	t.Parallel()
	const div = "type Defect struct {\n  n Int\n}\n\nfn div(a Int, b Int) Int { a / b }\n\n"
	r := export(t, div, leanexport.Options{})
	if strings.Contains(r.Source, "contract") {
		t.Errorf("got:\n%s", r.Source)
	}
	r = export(t, div+inReqSrc+"fn f(n Int) Int { inReq(n) }\n", leanexport.Options{})
	wantsAll(t, r.Source, "  | panic\n  | contract\n  deriving", "then .error .contract")
}

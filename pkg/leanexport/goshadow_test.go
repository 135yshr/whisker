package leanexport_test

import "testing"

// A variable named as its package hides the package from the words that name a
// function of it, and may have a field of the function's name too. Each is
// written as what Go reads there: the field as the field, and the function from
// the file's namespace.
func TestAVariableNamedAsItsPackageKeepsItsFieldsApartFromTheFunctions(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type T struct{ Max int }\n\n"+
			"func Max() int { return 7 }\n\n"+
			"func Local(n int) int {\n\tlib := T{Max: n}\n\tif lib.Max == 1 {\n\t\treturn lib.Max\n\t}\n\treturn Max()\n}\n\n"+
			"func param(lib T) int { return lib.Max*100 + Max() }\n\n"+
			"func Param(n int) int { return param(T{Max: n}) }\n\n"+
			"func Loop(n int) int {\n\tlib := T{Max: n}\n\ts := 0\n\tfor i := 0; i < 2; i++ {\n\t\ts += lib.Max*10 + Max()\n\t}\n\treturn s\n}\n",
		"fn viaLocal(n Int) Int { lib.local(n) }\n\n"+
			"fn viaParam(n Int) Int { lib.param(n) }\n\n"+
			"fn viaLoop(n Int) Int { lib.loop(n) }\n")
	wants(t, r,
		"    lib.Max\n  else\n    Whisker.lib.Max\n",
		"lib.Max * 100 + Whisker.lib.Max",
		"lib.Max * 10 + Whisker.lib.Max",
	)
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"viaLocal 1", "1"},
		[2]string{"viaLocal 2", "7"},
		[2]string{"viaParam 3", "307"},
		[2]string{"viaLoop 3", "74"},
	)
}

// loopCarries is a loop that carries and returns, which is written with Sum,
// over v; extra is the parameters and the statement ahead of it.
func loopCarries(name, params, ahead string) string {
	return "func " + name + "(" + params + ") int {\n" + ahead +
		"\ts := 0\n\tfor i := 0; i < 3; i++ {\n\t\tif s > 0 {\n\t\t\treturn s + i\n\t\t}\n\t\ts++\n\t}\n\treturn s\n}\n\n"
}

// What Go names as something of Lean's that the file writes, a struct, a
// function, a field, a parameter or a local, hides it in what is written where
// it is seen, where Lean's is written from the root.
func TestNoNameOfGoCapturesANameOfLean(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ lib, src string }{
		"a struct named Sum": {
			"type Sum struct{ Int64 int }\n\n" + loopCarries("F", "n int", "\t_ = Sum{Int64: n}\n\t_ = n\n"),
			"fn f(n Int) Int { lib.f(n) }\n",
		},
		"a parameter named Sum": {
			loopCarries("F", "Sum int", "\tn := Sum\n\t_ = n\n"),
			"fn f(n Int) Int { lib.f(n) }\n",
		},
		"locals named as types and constructors": {
			"type T struct{ N int }\n\n" +
				"func F(n int) int {\n\tInt64 := n\n\tUInt8 := Int64 + 1\n\tsome := &T{N: UInt8}\n\tnone := some.N\n\tpure := none / 2\n\treturn pure + some.N\n}\n",
			"fn f(n Int) Int { lib.f(n) }\n",
		},
		"a loop that carries variables named as constructors": {
			"func F(n int) int {\n\tsome := n\n\tnone := 0\n\tfor i := 0; i < 3; i++ {\n\t\tif i > 1 {\n\t\t\treturn some\n\t\t}\n\t\tnone += some\n\t}\n\treturn none\n}\n",
			"fn f(n Int) Int { lib.f(n) }\n",
		},
		"a local named as the namespace": {
			"func G() int { return 1 }\n\nfunc F(n int) int {\n\tWhisker := G() + n\n\treturn Whisker / n\n}\n",
			"fn f(n Int) Int { lib.f(n) }\n",
		},
		"functions named as constructors": {
			"type T struct{ N int }\n\n" +
				"func some() int { return 1 }\n\nfunc none() *T { return nil }\n\nfunc Int64() int { return 2 }\n\n" +
				"func F(n int) int {\n\tp := &T{N: some() + Int64() + n}\n\tif none() == nil {\n\t\treturn p.N\n\t}\n\treturn 0\n}\n",
			"fn f(n Int) Int { lib.f(n) }\n",
		},
		"fields named as types": {
			"type T struct {\n\tInt64 int\n\tBool  int\n\tList  bool\n}\n\n" +
				"func F(n int) int {\n\tt := T{Int64: n, Bool: n, List: true}\n\tif t.List {\n\t\treturn t.Int64 + t.Bool\n\t}\n\treturn 0\n}\n",
			"fn f(n Int) Int { lib.f(n) }\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := exportGo(t, c.lib, c.src)
			if len(r.Skipped) > 0 {
				t.Errorf("skipped: %v", r.Skipped)
			}
			leanTakesWhole(t, r.Source)
		})
	}
}

// A parameter named as its package hides the package from the types written
// after it, in the head of a definition or of a theorem too, where a struct of
// the package is written from the file's namespace.
func TestAParameterNamedAsItsPackageKeepsTheTypesAfterItReadable(t *testing.T) {
	t.Parallel()
	r := exportGo(t,
		"type T struct{ N int }\n\n"+
			"func Loop(n int) int {\n\tlib := n\n\tt := T{N: 2}\n\ts := 0\n\tfor i := 0; i < 2; i++ {\n\t\ts += lib + t.N\n\t}\n\treturn s\n}\n\n"+
			"func Param(lib int, t T) T { return T{N: lib + t.N} }\n\n"+
			"func Make(n int) T { return T{N: n} }\n",
		"fn viaLoop(n Int) Int { lib.loop(n) }\n\n"+
			"fn viaParam(n Int) Int { lib.param(n, lib.make(1)).n }\n")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source, [2]string{"viaLoop 3", "10"}, [2]string{"viaParam 3", "4"})
}

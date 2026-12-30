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

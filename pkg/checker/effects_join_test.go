package checker_test

import "testing"

// A value that is one of several functions may be given one with effects only
// where all of them take one, whichever comes first (#266).
func TestEffectsOfJoinedParameters(t *testing.T) {
	t.Parallel()
	const prelude = "effect fn loud(n Int) Int {\n  print(n)\n  n\n}\n" +
		"fn take(g fn(Int) Int) Int { g(7) }\n" +
		"fn takeEff(g effect fn(Int) Int) Int { 0 }\n" +
		"fn run(h fn(effect fn(Int) Int) Int) Int { h(loud) }\n" +
		"fn runAll(hs List[fn(effect fn(Int) Int) Int]) Int { 0 }\n" +
		"fn deep(h fn(fn(effect fn(Int) Int) Int) Int) Int { 0 }\n" +
		"fn outer(k fn(effect fn(Int) Int) Int) Int { k(loud) }\n" +
		"fn outerPure(k fn(fn(Int) Int) Int) Int { 0 }\n"
	const refusal = "expected fn(effect fn(Int) Int) Int but got fn(fn(Int) Int) Int"
	var cases []effectCase
	add := func(name, src, want string) {
		cases = append(cases, effectCase{name: name, wsk: prelude + src, want: want})
	}
	for _, order := range [][2]string{{"takeEff", "take"}, {"take", "takeEff"}} {
		a, b := order[0], order[1]
		first := a + " first: "
		add(first+"list", "hs := ["+a+", "+b+"]\nprint(runAll(hs))\n",
			"expected List[fn(effect fn(Int) Int) Int] but got List[fn(fn(Int) Int) Int]")
		add(first+"if", "fn f(c Bool) Int {\n  h := if c { "+a+" } else { "+b+" }\n  run(h)\n}\n", refusal)
		add(first+"match", "fn f(c Bool) Int {\n  h := match c {\n    true => "+a+"\n    false => "+b+"\n  }\n  run(h)\n}\n", refusal)
		add(first+"append", "print(runAll(append(["+a+"], "+b+")))\n", "but got List[fn(fn(Int) Int) Int]")
		add(first+"Option", "fn w(o Option[fn(effect fn(Int) Int) Int]) Int { 0 }\n"+
			"fn f(c Bool) Int {\n  w(if c { Some("+a+") } else { Some("+b+") })\n}\n",
			"but got Option[fn(fn(Int) Int) Int]")
	}
	// A dict written out has no value type, so put is given a Dict that has one.
	const dicts = "fn g(x Dict[fn(effect fn(Int) Int) Int]) Int { 0 }\n"
	add("put, the one that takes effects first",
		dicts+"fn f(d Dict[fn(effect fn(Int) Int) Int]) Int { g(put(d, \"b\", take)) }\n", "but got Dict[fn(fn(Int) Int) Int]")
	add("put, the pure one first",
		dicts+"fn f(d Dict[fn(fn(Int) Int) Int]) Int { g(put(d, \"b\", takeEff)) }\n", "but got Dict[fn(fn(Int) Int) Int]")

	// Two levels down the direction is that of the value itself again.
	for _, order := range [][2]string{{"outer", "outerPure"}, {"outerPure", "outer"}} {
		a, b := order[0], order[1]
		add("two levels, "+a+" first",
			"fn f(c Bool) Int {\n  h := if c { "+a+" } else { "+b+" }\n  deep(h)\n}\n", "")
		add("two levels, "+a+" first, one level refused",
			"fn want(h fn(fn(fn(Int) Int) Int) Int) Int { 0 }\nfn f(c Bool) Int {\n  h := if c { "+a+" } else { "+b+" }\n  want(h)\n}\n",
			"expected fn(fn(fn(Int) Int) Int) Int but got fn(fn(effect fn(Int) Int) Int) Int")
	}
	add("all take effects", "hs := [takeEff, takeEff]\nprint(runAll(hs))\nfn f(c Bool) Int {\n  h := if c { takeEff } else { takeEff }\n  run(h)\n}\n", "")
	add("all take effects, one has them", "effect fn takeLoud(g effect fn(Int) Int) Int { g(1) }\n"+
		"fn w(h effect fn(effect fn(Int) Int) Int) Int { 0 }\nprint(w(if true { takeEff } else { takeLoud }))\n", "")
	runEffectCases(t, cases)
}

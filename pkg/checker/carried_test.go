package checker_test

import "testing"

// A function with side effects keeps them wherever it is put and taken out
// again, though the type of what holds it says nothing of it.
func TestEffectsSurviveAnUnknownType(t *testing.T) {
	t.Parallel()
	const shout = "effect fn shout(s String) { print(s) }\n" +
		"fn id[T](x T) T { x }\ntype Box[T] struct { v T }\n"
	const unknown = "which may have side effects: its type is not known, and a function with side effects goes into it"
	call := func(body string) string {
		return shout + "fn f() Int {\n" + body + "\n  1\n}\n"
	}
	bad := func(name, body string) effectCase {
		return effectCase{name: name, wsk: call(body), want: unknown}
	}
	runEffectCases(t, []effectCase{
		bad("a builtin in a list", `  x := [print]
  x[0]("hi")`),
		bad("a builtin bound to a name", `  p := print
  p("hi")`),
		bad("a list written and indexed at once", `  [print][0]("hi")`),
		bad("a builtin in a dict", `  d := {"a": print}
  d["a"]("hi")`),
		bad("a declared effect fn in a dict", `  d := {"a": shout}
  d["a"]("hi")`),
		bad("a dict in a dict", `  d := {"a": {"b": print}}
  d["a"]["b"]("hi")`),
		bad("a list of mixed functions", `  x := [1, shout]
  x[1]("hi")`),
		bad("append to an empty list", `  x := append([], print)
  x[0]("hi")`),
		bad("put into an empty dict", `  d := put({}, "a", print)
  d["a"]("hi")`),
		bad("get from a dict", `  match get({"a": shout}, "a") {
    Some(g) => g("hi")
    None => {}
  }`),
		bad("a list pattern over a value of a dict", `  d := {"a": [shout]}
  match d["a"] {
    [h, .._] => h("hi")
    _ => {}
  }`),
		bad("a generic function", `  id(print)("hi")`),
		bad("a tuple taken apart", `  (g, n) := (print, 1)
  g("hi")
  _ := n`),
		bad("a generic struct", `  b := Box({"a": print})
  b.v["a"]("hi")`),
		bad("what a lambda returns", `  g := fn() { {"a": print} }
  g()["a"]("hi")`),
		bad("a pipe", `  d := {"a": print}
  "hi" |> d["a"]`),
		{name: "a bare call of a binding below the function", wsk: "fn f() { p(\"a\") }\np := print\nf()\n", want: unknown},
		{name: "a pipe into a binding below the function", wsk: "fn f() { \"a\" |> p }\np := print\nf()\n", want: unknown},
		{name: "a callback bound below the function", wsk: "fn f() { _ := map([\"a\"], p) }\np := print\nf()\n",
			want: "call map with p"},
		{name: "appended to a list of pure functions", wsk: shout + "fn ok(s String) { _ := s }\nfn f() {\n  x := append([ok], print)\n  x[1](\"a\")\n}\n",
			want: "which has side effects"},
		{name: "a list of lists", wsk: "fn ok(s String) { _ := s }\nfn f() {\n  x := [[ok], [print]]\n  x[1][0](\"a\")\n}\n",
			want: "which has side effects"},
		{name: "one of two branches", wsk: "fn ok(s String) { _ := s }\nfn f(b Bool) {\n  x := if b {\n    [ok]\n  } else {\n    [print]\n  }\n  x[0](\"a\")\n}\n",
			want: "which has side effects"},
		{name: "a default", wsk: "fn none() Option[fn(String)] { None }\nfn f() {\n  h := unwrapOr(none(), print)\n  h(\"a\")\n}\n",
			want: "which has side effects"},
		{name: "a field of a struct that also holds an effect fn",
			wsk: "type Cfg struct {\n  log effect fn(String)\n  other Dynamic\n}\nfn f(c Cfg) {\n  g := c.other\n  _ := g(1)\n}\n"},
		{name: "an unrelated result of a call that was given a builtin's length",
			wsk: "fn pick(n Int, x Dynamic) Dynamic { x }\nfn f(h Dynamic) {\n  r := pick(len([print]), h)\n  _ := r(1)\n}\n"},
		{name: "composed with a builtin", wsk: "fn same(s String) String { s }\nfn f() {\n  g := same >> print\n  _ := g(\"a\")\n}\n",
			want: "which has side effects"},
		{name: "composed to the left of a value of a dict", wsk: "fn same(s String) String { s }\nfn f() {\n  d := {\"a\": print}\n  g := d[\"a\"] << same\n  _ := g(\"a\")\n}\n",
			want: "which has side effects"},
		{name: "what map makes of a dict that holds a builtin",
			wsk: "fn double(n Int) Int { n * 2 }\nfn apply(g fn(Int) Int) Int { g(21) }\ntools := {\"log\": print}\nfs := map([tools], fn(t Dict[Dynamic]) { double })\nprint(toString(apply(fs[0])))\n"},
		{name: "a chain of bindings below the function",
			wsk:  "fn f() { g := g0()\n  h := g()\n  h(\"a\") }\ng0 := fn() { g1 }\ng1 := fn() { g2 }\ng2 := print\n",
			want: unknown},
		{name: "a builtin dropped in a lambda is not in what it gives",
			wsk: "fn double(n Int) Int { n * 2 }\nfn f() {\n  g := fn() {\n    _ := print\n    {\"a\": double}\n  }\n  h := g()[\"a\"]\n  _ := h(1)\n}\n"},
		{name: "a builtin a lambda gives from under a ?",
			wsk:  "fn f(o Option[Int]) {\n  g := fn() {\n    _ := o?\n    Some({\"a\": print})\n  }\n  match g() {\n    Some(d) => d[\"a\"](\"x\")\n    None => {}\n  }\n}\n",
			want: unknown},
		{name: "a variant matched out of a value of a dict", wsk: "fn f() {\n  d := {\"a\": Some(print)}\n  match d[\"a\"] {\n    Some(g) => g(\"x\")\n    None => {}\n  }\n}\n",
			want: unknown},
		{name: "a binding of a known type that names one with effects",
			wsk: "fn double(n Int) Int { n * 2 }\nfn choose(n Int) fn(Int) Int { double }\nfn f() { _ := g(21) }\ntools := {\"log\": print}\ng := choose(len(tools))\n"},
		{name: "a parameter of a lambda with the name of a binding",
			wsk: "fn double(n Int) Int { n * 2 }\nfn choose(n Int) fn(Int) Int { double }\nfn f() { _ := g(21) }\ntools := {\"log\": print}\ng := choose(len(map([1], fn(tools Int) { tools })))\n"},
		{name: "what a function inside a lambda returns is not in what the lambda gives",
			wsk: "fn f(h Dynamic) {\n  g := fn() {\n    fn inner() Dynamic { print }\n    h\n  }\n  _ := g()(1)\n}\n"},
		{name: "a contract clause", wsk: "fn f() Int ensures result == len([[print][0](\"c\")]) { 1 }\n",
			want: "a contract clause must be pure"},
		{name: "a binding above the function", wsk: "d := {\"a\": print}\nfn f() { d[\"a\"](\"hi\") }\n",
			want: unknown},
		{name: "a binding below the function", wsk: "fn f() { d[\"a\"](\"hi\") }\nd := {\"a\": print}\nf()\n",
			want: unknown},
		{name: "bindings below the function, one holding another",
			wsk:  "fn f() { d[\"a\"](\"hi\") }\ne := [print]\nd := {\"a\": e[0]}\nf()\n",
			want: unknown},
		{name: "a declared dict of effect functions",
			wsk:  shout + "fn f(d Dict[effect fn(String)]) { d[\"a\"](\"hi\") }\n",
			want: unknown},

		{name: "the top level may call what it took out",
			wsk: "d := {\"a\": print, \"n\": 1}\nd[\"a\"](\"hi\")\np := print\np(\"a\", \"b\")\n"},
		{name: "an effect fn may call what it took out",
			wsk: "effect fn f() {\n  x := [print]\n  x[0](\"hi\")\n}\n"},
		{name: "a pure function may hold and hand on a builtin with effects",
			wsk: "fn f() Int {\n  x := [print]\n  g := print\n  _ := g\n  len(x)\n}\n"},
		{name: "a pure function may call what it took from a dict of pure functions",
			wsk: "fn double(n Int) Int { n * 2 }\nfn f() Int {\n  d := {\"a\": double}\n  g := d[\"a\"]\n  _ := g(1)\n  1\n}\n"},
	})
}

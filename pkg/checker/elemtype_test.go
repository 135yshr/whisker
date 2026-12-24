package checker_test

import (
	"strings"
	"testing"
)

func TestAValueOfAnotherTypeDoesNotGoIntoAListOrADict(t *testing.T) {
	t.Parallel()
	const next = "fn next(d Dict[Int]) Int { unwrapOr(get(d, \"b\"), 0) }\n"
	for name, tc := range map[string]struct{ src, want string }{
		"append":                  {"fn add(xs List[Int]) List[Int] {\n  append(xs, \"x\")\n}\n", "t.wsk:2:14: error: Argument 2: expected Int but got String"},
		"append, piped":           {"fn add(xs List[Int]) List[Int] {\n  xs |> append(\"x\")\n}\n", "Argument 2: expected Int but got String"},
		"append, inferred list":   {"ys := append([1], \"x\")\n", "Argument 2: expected Int but got String"},
		"put":                     {"fn add(d Dict[Int]) Dict[Int] {\n  put(d, \"b\", \"x\")\n}\n", "t.wsk:2:15: error: Argument 3: expected Int but got String"},
		"argument":                {next + "print(next({\"a\": 1, \"b\": \"x\"}))\n", "t.wsk:2:26: error: Dict key \"b\": expected Int but got String"},
		"piped argument":          {next + "print({\"b\": \"x\"} |> next())\n", "Dict key \"b\": expected Int but got String"},
		"piped to a name":         {next + "print({\"b\": \"x\"} |> next)\n", "Dict key \"b\": expected Int but got String"},
		"binding":                 {"d Dict[Int] := {\"b\": \"x\"}\n", "Dict key \"b\": expected Int but got String"},
		"result":                  {"fn f() Dict[Int] {\n  {\"b\": \"x\"}\n}\n", "Dict key \"b\": expected Int but got String"},
		"result of an if":         {"fn f(b Bool) Dict[Int] {\n  if b { {\"a\": 1} } else { {\"b\": \"x\"} }\n}\n", "Dict key \"b\": expected Int but got String"},
		"result of a match":       {"fn f(b Bool) Dict[Int] {\n  match b {\n    true => {\"b\": \"x\"}\n    _ => {\"a\": 1}\n  }\n}\n", "Dict key \"b\": expected Int but got String"},
		"binding of an if":        {"d Dict[Int] := if true { {\"b\": \"x\"} } else { {\"a\": 1} }\n", "Dict key \"b\": expected Int but got String"},
		"binding of a match":      {"d Dict[Int] := match true {\n  true => {\"b\": \"x\"}\n  _ => {\"a\": 1}\n}\n", "Dict key \"b\": expected Int but got String"},
		"nested":                  {"d Dict[Dict[Int]] := {\"a\": {\"b\": \"x\"}}\n", "Dict key \"b\": expected Int but got String"},
		"in a list":               {"d List[Dict[Int]] := [{\"b\": \"x\"}]\n", "Dict key \"b\": expected Int but got String"},
		"in a tuple":              {"t (Dict[Int], Int) := ({\"b\": \"x\"}, 1)\n", "Dict key \"b\": expected Int but got String"},
		"under Ok":                {"fn f() Result[Dict[Int], String] {\n  Ok({\"b\": \"x\"})\n}\n", "Dict key \"b\": expected Int but got String"},
		"under Some":              {"o Option[Dict[Int]] := Some({\"b\": \"x\"})\n", "Dict key \"b\": expected Int but got String"},
		"piped to Some()":         {"o Option[Dict[Int]] := {\"b\": \"x\"} |> Some()\n", "Dict key \"b\": expected Int but got String"},
		"piped to Some":           {"o Option[Dict[Int]] := {\"b\": \"x\"} |> Some\n", "Dict key \"b\": expected Int but got String"},
		"piped to Ok":             {"fn f() Result[Dict[Int], String] {\n  {\"b\": \"x\"} |> Ok\n}\n", "Dict key \"b\": expected Int but got String"},
		"piped to a field":        {"type S struct { d Dict[Int] }\ns S := {\"b\": \"x\"} |> S()\n", "Dict key \"b\": expected Int but got String"},
		"piped to a bare field":   {"type S struct { d Dict[Int] }\ns S := {\"b\": \"x\"} |> S\n", "Dict key \"b\": expected Int but got String"},
		"constructor in a branch": {"o Option[Dict[Int]] := if true { Some({\"b\": \"x\"}) } else { None }\n", "Dict key \"b\": expected Int but got String"},
		"field":                   {"type S struct { d Dict[Int] }\ns := S({\"b\": \"x\"})\n", "Dict key \"b\": expected Int but got String"},
		"field update":            {"type S struct { d Dict[Int] }\ns := S({})\nt := { s | d: {\"b\": \"x\"} }\n", "Dict key \"b\": expected Int but got String"},
		"appended literal":        {"fn add(xs List[Dict[Int]]) List[Dict[Int]] {\n  append(xs, {\"b\": \"x\"})\n}\n", "Dict key \"b\": expected Int but got String"},
		"put literal":             {"fn add(d Dict[Dict[Int]]) Dict[Dict[Int]] {\n  put(d, \"a\", {\"b\": \"x\"})\n}\n", "Dict key \"b\": expected Int but got String"},
		"a function with effects": {"effect fn loud(x Int) Int {\n  print(x)\n  x\n}\nd Dict[fn(Int) Int] := {\"a\": loud}\n", "Dict key \"a\": expected fn(Int) Int but got effect fn(Int) Int"},
		"alias":                   {"type Ages = Dict[Int]\nd Ages := {\"b\": \"x\"}\n", "Dict key \"b\": expected Int but got String"},
	} {
		t.Run(name, func(t *testing.T) {
			got := wskErrs(t, tc.src)
			if !strings.Contains(got, tc.want) || strings.Count(got, "\n") != 1 {
				t.Errorf("errors %q, want only %q", got, tc.want)
			}
		})
	}
}

func TestWhatMayStillGoIntoAListOrADict(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a mixed dict with no declared type": "d := {\"a\": 1, \"b\": \"x\"}\nfn f(d Dict[Int]) Int { len(d) }\nprint(f(d))\nprint(put(d, \"c\", true))\n",
		"a mixed dict where Dict is bare":    "fn f(d Dict) Int { len(d) }\nprint(f({\"a\": 1, \"b\": \"x\"}))\n",
		"a mixed dict of Dynamic":            "d Dict[Dynamic] := {\"a\": 1, \"b\": \"x\"}\nprint(d)\n",
		"values of no known type": "effect fn f(v Dynamic, xs List[Int], d Dict[Int]) {\n  a Dict[Int] := {\"a\": v}\n  print(a)\n" +
			"  print(append(xs, v))\n  print(put(d, \"a\", v))\n}\n",
		"a list of no known type": "effect fn f(xs List, v Dynamic) {\n  print(append(xs, \"x\"))\n  print(append([], 1))\n  print(append(v, 1))\n}\n",
		"empty values":            "a Dict[Option[Int]] := {\"a\": None, \"b\": Some(1)}\nb Dict[List[Int]] := {\"a\": []}\nc Dict[Result[Int, String]] := {\"a\": Ok(1), \"b\": Err(\"x\")}\nprint(append([None], Some(1)))\nprint(append([[]], [1]))\nprint(a)\nprint(b)\nprint(c)\n",
		"a sum type":              "type Shape struct {\n  Circle(r Int)\n  Square(r Int)\n}\nfn f(xs List[Shape]) List[Shape] { append(xs, Square(1)) }\nd Dict[Shape] := {\"a\": Circle(1), \"b\": Square(2)}\nprint(d)\n",
		"the element type":        "effect fn f(xs List[Int], d Dict[String]) {\n  print(append(xs, 1))\n  print(put(d, \"a\", \"x\"))\n}\n",
		"a type parameter":        "fn f[T](xs List[T], x T) List[T] { append(xs, x) }\nfn g[T](x T) Dict[T] { {\"a\": x} }\nprint(f([1], 2))\nprint(g(1))\n",
		"a branch-local function named as a constructor":          "type box struct { d Dict[Int] }\nfn empty() box { box({}) }\ns box := if true {\n  box := fn(d Dict) { empty() }\n  box({\"b\": \"x\"})\n} else {\n  empty()\n}\nprint(s)\n",
		"piped to a branch-local function named as a constructor": "type box struct { d Dict[Int] }\nfn empty() box { box({}) }\ns box := if true {\n  box := fn(d Dict) { empty() }\n  {\"b\": \"x\"} |> box()\n} else {\n  empty()\n}\nprint(s)\n",
		"piped to a branch-local name":                            "type box struct { d Dict[Int] }\nfn empty() box { box({}) }\ns box := if true {\n  box := fn(d Dict) { empty() }\n  {\"b\": \"x\"} |> box\n} else {\n  empty()\n}\nprint(s)\n",
		"piped to a constructor":                                  "o Option[Dict[Int]] := {\"a\": 1} |> Some()\np Option[Dict[Int]] := {\"a\": 1} |> Some\neffect fn f(v Dynamic) {\n  q Option[Dict[Int]] := {\"a\": v} |> Some\n  print(q)\n}\nr Option[Dict[Dynamic]] := {\"a\": 1, \"b\": \"x\"} |> Some()\nprint(o)\nprint(p)\nprint(r)\n",
		"a list built by fold":                                    "xs := fold([1, 2], [], fn(acc, x) { append(acc, x) })\nprint(xs)\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := wskErrs(t, src); got != "" {
				t.Errorf("errors %q, want none", got)
			}
		})
	}
}

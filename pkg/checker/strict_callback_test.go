package checker_test

import "testing"

// What a builtin passes to its callback is held, in strict mode, to what an
// argument of a call written out is: of no known type, it does not go where a
// pure function is wanted (#266).
func TestStrictModeRefusesAnUnknownValuePassedToACallback(t *testing.T) {
	t.Parallel()
	const take = "fn take(g fn(Int) Int) Int { g(7) }\n"
	const unknown = "Argument 1 of take, which map calls: what it is given has no known type"
	runStrictCases(t, []strictCase{
		{name: "a list of no known type",
			wsk: take + "fn f(xs Dynamic) List[Int] { map(xs, take) }\n", wantWsk: unknown},
		{name: "a list of values of no known type",
			wsk: take + "fn f(xs List[Dynamic]) List[Int] { map(xs, take) }\n", wantWsk: unknown},
		{name: "a pipe",
			wsk: take + "fn f(xs Dynamic) List[Int] { xs |> map(take) }\n", wantWsk: unknown},
		{name: "a list written out",
			wsk:     take + "fn f(x Dynamic) List[Int] { map([x], take) }\n",
			wantWsk: "Argument 1 of take, which map calls: x has no known type"},
		{name: "a list inside",
			wsk:     "fn f(xs List[List[Dynamic]]) List[Int] { map(xs, fn(gs List[fn(Int) Int]) { len(gs) }) }\n",
			wantWsk: "Argument 1 of the function, which map calls: what it is given has no known type"},
		{name: "an element of fold",
			wsk:     "fn f(xs Dynamic) Int { fold(xs, 0, fn(a Int, g fn(Int) Int) { a + g(1) }) }\n",
			wantWsk: "Argument 2 of the function, which fold calls"},
		{name: "the initial value of fold",
			wsk:     "fn f(x Dynamic) fn(Int) Int { fold([1], x, fn(g fn(Int) Int, n Int) { g }) }\n",
			wantWsk: "Argument 1 of the function, which fold calls: x has no known type"},
		{name: "a decoder",
			wsk:     take + "fn f(d Decoder[Dynamic]) Decoder[Int] { decodeMap(take, d) }\n",
			wantWsk: "Argument 1 of take, which decodeMap calls: what it is given has no known type"},

		{name: "a callback that takes no function",
			wsk: "fn f(xs Dynamic) List[Int] { map(xs, fn(n Int) { n }) }\n"},
		{name: "a callback that takes effects",
			wsk: "fn any(g effect fn(Int) Int) Int { 0 }\nfn f(xs Dynamic) List[Int] { map(xs, any) }\n"},
		{name: "an empty list",
			wsk: take + "fn f() List[Int] { map([], take) }\n"},
		{name: "an empty list to start fold with",
			wsk: "fn inc(n Int) Int { n + 1 }\n" +
				"fn f() Int { len(fold([1], [], fn(gs List[fn(Int) Int], n Int) { append(gs, inc) })) }\n"},
		{name: "pure functions",
			wsk: take + "fn inc(n Int) Int { n + 1 }\nfn f(gs List[fn(Int) Int]) List[Int] { map(append(gs, inc), take) }\n"},
	})
}

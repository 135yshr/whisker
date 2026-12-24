package checker_test

import "testing"

// What a builtin passes to the function it is given has to fit that function's
// parameters as far as effects go (#266).
func TestEffectsPassedByCallbackBuiltins(t *testing.T) {
	t.Parallel()
	const prelude = "effect fn loud(n Int) Int {\n  print(n)\n  n\n}\n" +
		"fn inc(n Int) Int { n + 1 }\n" +
		"fn take(g fn(Int) Int) Int { g(7) }\n" +
		"fn takeAny(g effect fn(Int) Int) Int { 0 }\n" +
		"fn taker(n Int, g fn(Int) Int) Int { g(n) }\n" +
		"type Holder struct {\n  Mk(f fn(Int) Int)\n  Empty\n}\n"
	refused := func(name, src, want string) effectCase {
		return effectCase{name: name, wsk: prelude + src, want: want}
	}
	fine := func(name, src string) effectCase {
		return effectCase{name: name, wsk: prelude + src}
	}
	runEffectCases(t, []effectCase{
		refused("map in a pure function", "fn f() List[Int] { map([loud], take) }\n",
			"Argument 1 of take, which map calls: expected fn(Int) Int but got effect fn(Int) Int (the function has side effects"),
		refused("map at the top level", "print(map([loud], take))\n", "which map calls"),
		refused("map in an effect fn", "effect fn f() List[Int] { map([loud], take) }\n", "which map calls"),
		refused("a pipe", "fn f() List[Int] { [loud] |> map(take) }\n", "which map calls"),
		refused("a lambda", "fn f() List[Int] { map([loud], fn(g fn(Int) Int) { g(1) }) }\n",
			"Argument 1 of the function, which map calls"),
		refused("an unwritten parameter", "fn f() List[Int] { map([loud], fn(g) { g(1) }) }\n",
			"cannot call map with a function that has side effects"),
		refused("applied in part", "fn f() List[Int] { map([loud], taker(1)) }\n", "which map calls"),
		refused("composed", "fn f() List[Int] { map([loud], take >> inc) }\n", "which map calls"),
		refused("a value", "fn f(k fn(fn(Int) Int) Int) List[Int] { map([loud], k) }\n",
			"Argument 1 of k, which map calls"),
		refused("a constructor", "fn f() List[Holder] { map([loud], Mk) }\n", "Argument 1 of Mk, which map calls"),
		refused("a binding", "fn f() List[Int] {\n  gs := [loud]\n  map(gs, take)\n}\n", "which map calls"),
		refused("a parameter", "fn f(gs List[effect fn(Int) Int]) List[Int] { map(gs, take) }\n", "which map calls"),
		refused("a result", "fn gs() List[effect fn(Int) Int] { [loud] }\nfn f() List[Int] { map(gs(), take) }\n", "which map calls"),
		refused("in a list", "fn f() List[Int] { map([[loud]], fn(g List[fn(Int) Int]) { 0 }) }\n", "which map calls"),
		refused("in a tuple", "fn f() List[Int] { map([(loud, 1)], fn(p (fn(Int) Int, Int)) { 0 }) }\n", "which map calls"),
		refused("in an Option", "fn f() List[Int] { map([Some(loud)], fn(o Option[fn(Int) Int]) { 0 }) }\n", "which map calls"),
		refused("filter", "print(filter([loud], fn(g fn(Int) Int) { true }))\n", "which filter calls"),
		refused("find", "print(find([loud], fn(g fn(Int) Int) { true }))\n", "which find calls"),
		refused("flatMap", "print(flatMap([loud], fn(g fn(Int) Int) { [1] }))\n", "which flatMap calls"),
		refused("each", "each([loud], fn(g fn(Int) Int) { print(g(1)) })\n", "which each calls"),
		refused("parMap", "print(parMap([loud], take))\n", "which parMap calls"),
		refused("fold, an element", "print(fold([loud], 0, fn(a Int, g fn(Int) Int) { a }))\n",
			"Argument 2 of the function, which fold calls"),
		refused("fold, the initial value", "print(fold([1], loud, fn(a fn(Int) Int, n Int) { a }))\n",
			"Argument 1 of the function, which fold calls"),
		refused("fold, what comes back", "print(fold([1], inc, fn(a fn(Int) Int, n Int) { loud }))\n",
			"Argument 1 of the function, which fold calls"),
		refused("fold, the result", "fn f() Int {\n  g := fold([loud], inc, fn(a effect fn(Int) Int, h effect fn(Int) Int) { h })\n  take(g)\n}\n",
			"Argument 1: expected fn(Int) Int but got effect fn(Int) Int"),
		refused("decodeMap", "print(decodeMap(take, decodeSucceed(loud)))\n", "which decodeMap calls"),
		refused("decodeMap2", "print(decodeMap2(fn(a Int, g fn(Int) Int) { a }, asInt, decodeSucceed(loud)))\n",
			"Argument 2 of the function, which decodeMap2 calls"),
		refused("decodeAndThen", "print(decodeAndThen(fn(g fn(Int) Int) { asInt }, decodeSucceed(loud)))\n",
			"which decodeAndThen calls"),
		refused("an unwritten parameter of a decoder's function",
			"fn f() Decoder[Int] { decodeMap(fn(g) { g(7) }, decodeSucceed(loud)) }\n",
			"cannot call decodeMap with a function that has side effects"),
		refused("an unwritten parameter with a field that has effects",
			"type Handler struct { run effect fn(Int) Int }\n"+
				"fn f() Decoder[Int] { decodeMap(fn(h) { h.run(7) }, decodeSucceed(Handler(loud))) }\n",
			"cannot call decodeMap with a function that has side effects"),
		refused("an unwritten parameter with a variant that has effects",
			"type Act struct {\n  Run(g effect fn(Int) Int)\n  Stop\n}\nfn act() Act { Run(loud) }\n"+
				"fn f() Decoder[Int] { decodeMap(fn(a) { match a {\n  Run(g) => g(7)\n  Stop => 0\n} }, decodeSucceed(act())) }\n",
			"cannot call decodeMap with a function that has side effects"),
		refused("an unwritten parameter that takes a pure function",
			"fn f() Decoder[Int] { decodeMap(fn(k) { k(loud) }, decodeSucceed(take)) }\n",
			"Argument 1: expected fn(Int) Int but got effect fn(Int) Int"),
		refused("one decoder of several", "fn f() Decoder[Int] { decodeMap(take, decodeOneOf([decodeSucceed(inc), decodeSucceed(loud)])) }\n",
			"which decodeMap calls"),
		refused("a decoder parameter", "fn g(d Decoder[fn(Int) Int]) Int { 0 }\nprint(g(decodeSucceed(loud)))\n",
			"Argument 1: expected Decoder[fn(Int) Int] but got Decoder[effect fn(Int) Int]"),
		refused("a generic function", "fn apply[T](x T, f fn(T) Int) Int { f(x) }\nfn f() Int { apply(loud, take) }\n",
			"Argument 2: expected fn(effect fn(Int) Int) Int but got fn(fn(Int) Int) Int"),
		refused("a function that may be given effects",
			"fn run(h fn(effect fn(Int) Int) Int) Int { h(loud) }\nfn f() Int { run(take) }\n",
			"Argument 1: expected fn(effect fn(Int) Int) Int but got fn(fn(Int) Int) Int"),
		refused("append", "fn f() List[Int] { map(append([inc], loud), take) }\n", "which map calls"),
		refused("unwrapOr", "fn f() Int { take(unwrapOr(Some(inc), loud)) }\n",
			"Argument 1: expected fn(Int) Int but got effect fn(Int) Int"),

		fine("a callback that takes effects", "fn f() List[Int] { map([loud], takeAny) }\n"),
		fine("a lambda that takes effects", "fn f() List[Int] { map([loud], fn(g effect fn(Int) Int) { 0 }) }\n"),
		fine("pure elements", "fn f() List[Int] { map([inc], take) }\n"),
		fine("a pure function where effects may be given",
			"fn f() List[Int] { map([inc], takeAny) }\n"),
		fine("fold that takes effects", "effect fn f() Int { fold([loud], 0, fn(a Int, g effect fn(Int) Int) { g(a) }) }\n"),
		fine("unknown elements", "fn f(xs Dynamic) List[Int] { map(xs, take) }\n"),
		fine("a decoder's unwritten parameter", "fn f() Decoder[Int] { decodeMap(fn(n) { 1 }, asInt) }\n"),
	})
}

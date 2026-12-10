package checker_test

import "testing"

// parMap runs its function on several goroutines, so it takes only a function
// the checker can show is pure: always, not only under verify -strict.
func TestParMapTakesOnlyPureFunctions(t *testing.T) {
	runEffectCases(t, []effectCase{
		{name: "a pure lambda",
			wsk:  "print(parMap([1, 2], fn(x Int) { x * 2 }))\n",
			meow: "nya(zoomies([1, 2], paw(x int) { x * 2 }))\n"},
		{name: "a lambda without annotations that has no effects",
			wsk:  "print(parMap([1, 2], fn(x) { x * 2 }))\n",
			meow: "nya(zoomies([1, 2], paw(x) { x * 2 }))\n"},
		{name: "a pure function by name, from a pure function",
			wsk:  "fn double(x Int) Int { x * 2 }\nfn all(xs List[Int]) List[Int] { parMap(xs, double) }\nprint(all([1]))\n",
			meow: "meow double(x int) int { x * 2 }\nmeow all(xs litter[int]) litter[int] { zoomies(xs, double) }\nnya(all([1]))\n"},
		{name: "a pure builtin",
			wsk:  "print(parMap([\"a\"], upper))\n",
			meow: "nya(zoomies([\"a\"], upper))\n"},
		{name: "through a pipe",
			wsk:  "print([1, 2] |> parMap(fn(x Int) { x + 1 }))\n",
			meow: "nya([1, 2] |=| zoomies(paw(x int) { x + 1 }))\n"},
		{name: "a lambda that prints, even at the top level",
			wsk:      "print(parMap([1], fn(x Int) { print(x)\n x }))\n",
			meow:     "nya(zoomies([1], paw(x int) { nya(x)\n x }))\n",
			wantWsk:  "parMap takes only a pure function, and this one can call print, which has side effects; use map for a function that has side effects",
			wantMeow: "zoomies takes only a pure function, and this one can call nya, which has side effects; use lick for a function that has side effects"},
		{name: "an effect fn by name",
			wsk:      "effect fn show(x Int) Int {\n  print(x)\n  x\n}\nprint(parMap([1], show))\n",
			meow:     "pounce meow show(x int) int {\n  nya(x)\n  x\n}\nnya(zoomies([1], show))\n",
			wantWsk:  "parMap takes only a pure function, and show has side effects",
			wantMeow: "zoomies takes only a pure function, and show has side effects"},
		{name: "a builtin that has effects",
			wsk:      "parMap([1], print)\n",
			meow:     "zoomies([1], nya)\n",
			wantWsk:  "parMap takes only a pure function, and print has side effects",
			wantMeow: "zoomies takes only a pure function, and nya has side effects"},
		{name: "a function of unknown type",
			wsk:      "g := fn(f) { parMap([1], f) }\nprint(g(fn(x Int) { x }))\n",
			meow:     "nyan g = paw(f) { zoomies([1], f) }\nnya(g(paw(x int) { x }))\n",
			wantWsk:  "parMap takes only a pure function, and the type of f is not known, so it cannot be shown to have no side effects",
			wantMeow: "zoomies takes only a pure function, and the type of f is not known, so it cannot be shown to have no side effects"},
	})
}

package checker

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/whisker"
)

// asTold is, for each name that is gone or foreign, a program written as its
// message says to write it. A message that sends a reader to a removed type or
// construct has no such program, and a new message needs one too.
var asTold = map[string]string{
	"int":         "a Option[Int] := parseInt(\"1\")\nb Int := truncate(1.5)\n",
	"float":       "a Option[Float] := parseFloat(\"1.5\")\nb Float := toFloat(1)\n",
	"string":      "a := toString(1)\n",
	"reduce":      "a := fold([1], 0, fn(n Int, x Int) { n + x })\n",
	"err":         "a Result[Int, String] := Err(\"...\")\n",
	"fail":        "fn f(x Int) Result[Int, String] {\n  if x > 0 { Ok(x) } else { Err(\"no\") }\n}\n",
	"recover":     "a := unwrapOr(Some(1), 0)\n",
	"try":         twoWays,
	"is_error":    twoWays,
	"to_int":      "a := parseInt(\"1\")\nb := truncate(1.5)\n",
	"to_bytes":    "a := toBytes(\"a\")\n",
	"to_runes":    "a := toRunes(\"a\")\n",
	"round":       "",
	"par2":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"par3":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"par4":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"par5":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"par6":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"par7":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"par8":        "a := parallel(fn() { 1 }, fn() { 2 })\n",
	"flat_map":    "a := flatMap([1], fn(x Int) { [x] })\n",
	"unwrap_or":   "a := unwrapOr(Some(1), 0)\n",
	"parse_int":   "a := parseInt(\"1\")\n",
	"parse_float": "a := parseFloat(\"1\")\n",
	"to_string":   "a := toString(1)\n",
	"to_float":    "a := toFloat(1)\n",
	"length":      "a := len([1])\n",
	"size":        "a := len([1])\n",
	"toStr":       "a := toString(1)\n",
	"str":         "a := toString(1)\n",
	"String":      "a := toString(1)\n",
	"println":     "print(1)\n",
	"printf":      "print(\"n = \" + toString(1))\n",
	"sprintf":     "a := \"n = \" + toString(1)\n",
	"format":      "a := \"n = \" + toString(1)\n",
	"echo":        "print(1)\n",
	"forEach":     "each([1], fn(x Int) { print(x) })\n",
	"foreach":     "each([1], fn(x Int) { print(x) })\n",
	"push":        "a := append([1], 2)\n",
	"True":        "a := true\n",
	"False":       "a := false\n",
	"null":        "a Option[Int] := None\n",
	"undefined":   "a Option[Int] := None\n",
	"NULL":        "a Option[Int] := None\n",
	"none":        "a Option[Int] := None\n",
	"some":        "a := Some(1)\n",
}

const twoWays = `fn half(x Int) Result[Int, String] {
  if x % 2 == 0 { Ok(x / 2) } else { Err("odd") }
}
fn quarter(x Int) Result[Int, String] {
  h := half(x)?
  half(h)
}
a := match quarter(8) {
  Ok(n) => n
  Err(_) => 0
}
`

// retiredInTypes matches what a message must not send a reader to: the
// built-in error type and the return statement are gone.
var retiredInTypes = regexp.MustCompile("\\bError\\]|`return\\b|\\breturn (Err|Ok)\\b")

func TestEveryHintSendsAReaderToWhatCompiles(t *testing.T) {
	t.Parallel()
	hints := maps.Clone(removedBuiltins)
	maps.Copy(hints, dialect.Whisker.Retired)
	maps.Copy(hints, dialect.Whisker.Foreign)
	for old, now := range renamedBuiltins {
		hints[old] = "use " + now
	}
	for _, name := range slices.Sorted(maps.Keys(hints)) {
		src, ok := asTold[name]
		if !ok {
			t.Errorf("%s: add to asTold a program written as its message says: %s", name, hints[name])
			continue
		}
		if retiredInTypes.MatchString(hints[name]) {
			t.Errorf("%s: its message names what is gone: %s", name, hints[name])
		}
		// round is answered by a Go package, which this test does not read.
		if strings.TrimSpace(src) == "" {
			continue
		}
		prog, errs := whisker.New(lexer.New(src, "t.wsk").Tokens()).Parse()
		if len(errs) > 0 {
			t.Errorf("%s: %v", name, errs)
			continue
		}
		if _, errs := New().Check(prog); len(errs) > 0 {
			t.Errorf("%s: what its message says to write does not check: %v", name, errs)
		}
	}
}

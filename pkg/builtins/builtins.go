// Package builtins names the functions a Whisker program may call without an
// `import`, and says how many arguments each of them takes, which Go function
// generated code calls for it, what the interpreter runs for it, and whether a
// pure function may call it.
//
// All of that is written down once, here, because three components need it
// and each of them used to keep its own copy: `pkg/checker` decides
// which names a program may write, `pkg/codegen` turns a name into a call on a
// `runtime/*` function, and `pkg/interpreter` runs one for the playground. A
// name in one table and not another type-checks and then dies at run time —
// that is what #140 and #141 were — and an arity in one and not another is the
// same failure a step later, which is what #155 was.
package builtins

import (
	"maps"
	"slices"

	meow "github.com/135yshr/whisker/runtime/meowrt"
	meowtest "github.com/135yshr/whisker/runtime/testing"
)

// Variadic is the arity of a builtin that takes what it is given and decides
// for itself whether that was enough. `print` prints however many values it is
// handed; `assert` takes a condition and an optional message.
const Variadic = -1

// Purity says whether a builtin has side effects: a pure function may call
// only the builtins rated Pure.
type Purity int

const (
	// Pure builtins have no side effects.
	Pure Purity = iota
	// Impure builtins perform I/O or leave by a route other than returning.
	Impure
)

// Builtin is everything the compiler knows about one builtin.
type Builtin struct {
	// Name is the builtin's name: the one a Whisker program writes, and the one
	// every stage sees.
	Name string
	// Arity is how many arguments it takes, or [Variadic].
	Arity int
	// Go is the Go function generated code calls.
	Go string
	// Run is that same function, for the interpreter to call. It is the
	// runtime's own function rather than a second reading of it.
	Run func(args ...meow.Value) meow.Value
	// Purity says whether a pure function may call it.
	Purity Purity
	// Const marks a builtin that is a value and not a function: it is written
	// as a name, never called (`asInt`, not `asInt()`). Go is then the
	// Go variable generated code reads, Value is what the interpreter reads,
	// and Arity is 0. Run is nil.
	Const bool
	Value meow.Value
}

// constant is a builtin that is a value.
func constant(name, goName string, v meow.Value, p Purity) Builtin {
	return Builtin{Name: name, Arity: 0, Go: goName, Purity: p, Const: true, Value: v}
}

// nary is a builtin of a fixed count too long for the helpers above; run is
// handed exactly that many arguments.
func nary(name, goName string, arity int, run func(a []meow.Value) meow.Value, p Purity) Builtin {
	return Builtin{Name: name, Arity: arity, Go: goName, Purity: p,
		Run: func(a ...meow.Value) meow.Value { return run(a) }}
}

func variadic(name, goName string, fn func(...meow.Value) meow.Value, p Purity) Builtin {
	return Builtin{Name: name, Arity: Variadic, Go: goName, Run: fn, Purity: p}
}

func unary(name, goName string, fn func(meow.Value) meow.Value, p Purity) Builtin {
	return Builtin{Name: name, Arity: 1, Go: goName, Purity: p,
		Run: func(a ...meow.Value) meow.Value { return fn(a[0]) }}
}

func binary(name, goName string, fn func(a, b meow.Value) meow.Value, p Purity) Builtin {
	return Builtin{Name: name, Arity: 2, Go: goName, Purity: p,
		Run: func(a ...meow.Value) meow.Value { return fn(a[0], a[1]) }}
}

func ternary(name, goName string, fn func(a, b, c meow.Value) meow.Value, p Purity) Builtin {
	return Builtin{Name: name, Arity: 3, Go: goName, Purity: p,
		Run: func(a ...meow.Value) meow.Value { return fn(a[0], a[1], a[2]) }}
}

// table is the one table. Every count below is checked against the real Go
// signature by `testdata/builtin_value_arity`, which names each builtin as a
// value and lets `go build` disagree if a number here is wrong. Run is built
// by the same helper as the count, so it cannot take a different number.
var table = index(
	variadic("print", "meow.Nya", meow.Nya, Impure),
	variadic("exit", "meow.Scram", meow.Scram, Impure),
	// seed marks one entry of a fuzz corpus. `whisker test -fuzz` reads the calls
	// off the AST before a body is generated and everywhere else compiles one
	// to catnap, so nothing here ever counts its arguments.
	variadic("seed", "meow.Seed", meow.Seed, Impure),
	// The assertions take a condition (or a pair of values) and an optional
	// message, so the count is theirs to judge rather than ours.
	variadic("assert", "meow_testing.Judge", meowtest.Judge, Impure),
	variadic("assertEq", "meow_testing.Expect", meowtest.Expect, Impure),
	variadic("assertNot", "meow_testing.Refuse", meowtest.Refuse, Impure),
	// assertViolates runs a function and passes when it breaks a contract, answering
	// with the report of the break. It is the one way a program looks at a
	// defect, which nothing else can catch, so it belongs to tests; it is not
	// refused elsewhere, the way assert is not.
	unary("assertViolates", "meow_testing.Betray", meowtest.Betray, Impure),
	// test and describe make a test as a value, and run nothing: the test
	// runner runs the ones a test file binds at its top level. Making one is
	// pure, so a test can be made in the function map is handed. The checker
	// lets only a Whisker test file call them.
	binary("test", "meow_testing.NewTest", meowtest.NewTest, Pure),
	binary("describe", "meow_testing.Describe", meowtest.Describe, Pure),

	unary("len", "meow.Len", meow.Len, Pure),
	unary("head", "meow.Head", meow.Head, Pure),
	unary("tail", "meow.Tail", meow.Tail, Pure),
	unary("toFloat", "meow.ToFloat", meow.ToFloat, Pure),
	unary("toString", "meow.ToString", meow.ToString, Pure),
	// The core has exactly seven conversions: toString, toFloat, parseInt,
	// parseFloat, truncate, toUInt and toInt.
	unary("parseInt", "meow.ParseInt", meow.ParseInt, Pure),
	unary("parseFloat", "meow.ParseFloat", meow.ParseFloat, Pure),
	unary("truncate", "meow.Truncate", meow.Truncate, Pure),
	// toUInt and toInt turn an Int into a UInt and back; each answers
	// with an Option, since the value may not fit.
	unary("toUInt", "meow.ToUInt", meow.ToUInt, Pure),
	unary("toInt", "meow.UIntToInt", meow.UIntToInt, Pure),
	unary("upper", "meow.Upper", meow.Upper, Pure),
	unary("lower", "meow.Lower", meow.Lower, Pure),
	unary("trim", "meow.Trim", meow.Trim, Pure),
	unary("sort", "meow.Sort", meow.Sort, Pure),
	unary("reverse", "meow.Reverse", meow.Reverse, Pure),
	// keys lists a basket's keys in sorted order, the one way to walk a basket.
	unary("keys", "meow.Keys", meow.Keys, Pure),

	binary("append", "meow.Append", meow.Append, Pure),
	// find is head with a condition: Some of the first element the function
	// answers true for, or None.
	binary("find", "meow.Find", meow.Find, Pure),
	// unwrapOr takes the value out of an Option, or of a Result, or the default
	// for None and for Err.
	// get reads a basket by key as an Option: Some(value), or None when the
	// key is absent. Indexing an absent key is a defect.
	binary("get", "meow.Get", meow.Get, Pure),
	binary("unwrapOr", "meow.UnwrapOr", meow.UnwrapOr, Pure),
	binary("range", "meow.Range", meow.Range, Pure),
	// each exists to run effects: a call of it is never dropped or reordered.
	binary("each", "meow.Each", meow.Each, Impure),
	binary("flatMap", "meow.FlatMap", meow.FlatMap, Pure),
	// partition splits a litter of landing values into the values of the landed ones
	// and the errors of the tumbled ones, in order: a tuple of two litters.
	unary("partition", "meow.Sift", meow.Sift, Pure),
	binary("map", "meow.Lick", meow.Lick, Pure),
	// parMap is map on several goroutines. Compiled code calls ParMap; the
	// interpreter runs it in order, for the same answer and the same defect.
	binary("parMap", "meow.ParMap", meow.ParMapInOrder, Pure),
	binary("filter", "meow.Picky", meow.Picky, Pure),
	binary("contains", "meow.Whiff", meow.Whiff, Pure),
	binary("indexOf", "meow.Track", meow.Track, Pure),
	binary("split", "meow.Shred", meow.Shred, Pure),
	binary("join", "meow.Tangle", meow.Tangle, Pure),
	binary("pad", "meow.Pad", meow.Pad, Pure),

	// The decoders (see runtime/meowrt/decoder.go): constants for the four
	// scalar types, and functions that build, combine and apply them. All are
	// pure: a decoder only reads what it is applied to.
	constant("asInt", "meow.TasteInt", meow.TasteInt, Pure),
	constant("asFloat", "meow.TasteFloat", meow.TasteFloat, Pure),
	constant("asString", "meow.TasteString", meow.TasteString, Pure),
	constant("asBool", "meow.TasteBool", meow.TasteBool, Pure),
	unary("asList", "meow.TasteLitter", meow.TasteLitter, Pure),
	unary("asDict", "meow.TasteBasket", meow.TasteBasket, Pure),
	binary("field", "meow.SniffOut", meow.SniffOut, Pure),
	binary("optionalField", "meow.SniffMaybe", meow.SniffMaybe, Pure),
	binary("decode", "meow.Decode", meow.Decode, Pure),
	binary("decodeMap", "meow.TasteMap", meow.TasteMap, Pure),
	binary("decodeAndThen", "meow.TasteThen", meow.TasteThen, Pure),
	unary("decodeSucceed", "meow.TasteServe", meow.TasteServe, Pure),
	unary("decodeFail", "meow.TasteSpit", meow.TasteSpit, Pure),
	unary("decodeOneOf", "meow.TasteAny", meow.TasteAny, Pure),
	ternary("decodeMap2", "meow.TasteMap2", meow.TasteMap2, Pure),
	nary("decodeMap3", "meow.TasteMap3", 4, func(a []meow.Value) meow.Value { return meow.TasteMap3(a[0], a[1], a[2], a[3]) }, Pure),
	nary("decodeMap4", "meow.TasteMap4", 5, func(a []meow.Value) meow.Value { return meow.TasteMap4(a[0], a[1], a[2], a[3], a[4]) }, Pure),
	nary("decodeMap5", "meow.TasteMap5", 6, func(a []meow.Value) meow.Value {
		return meow.TasteMap5(a[0], a[1], a[2], a[3], a[4], a[5])
	}, Pure),
	nary("decodeMap6", "meow.TasteMap6", 7, func(a []meow.Value) meow.Value {
		return meow.TasteMap6(a[0], a[1], a[2], a[3], a[4], a[5], a[6])
	}, Pure),
	nary("decodeMap7", "meow.TasteMap7", 8, func(a []meow.Value) meow.Value {
		return meow.TasteMap7(a[0], a[1], a[2], a[3], a[4], a[5], a[6], a[7])
	}, Pure),
	nary("decodeMap8", "meow.TasteMap8", 9, func(a []meow.Value) meow.Value {
		return meow.TasteMap8(a[0], a[1], a[2], a[3], a[4], a[5], a[6], a[7], a[8])
	}, Pure),

	ternary("fold", "meow.Curl", meow.Curl, Pure),
	ternary("slice", "meow.Nibble", meow.Nibble, Pure),
	ternary("replace", "meow.Replace", meow.Replace, Pure),
)

func index(bs ...Builtin) map[string]Builtin {
	m := make(map[string]Builtin, len(bs))
	for _, b := range bs {
		m[b.Name] = b
	}
	return m
}

// Lookup returns the builtin of that name.
func Lookup(name string) (Builtin, bool) {
	b, ok := table[name]
	return b, ok
}

// Known reports whether name is a builtin.
func Known(name string) bool {
	_, ok := table[name]
	return ok
}

// Arity answers how many arguments the builtin of that name takes, and whether
// there is such a builtin at all. A [Variadic] count means the builtin decides
// for itself.
func Arity(name string) (int, bool) {
	b, ok := table[name]
	return b.Arity, ok
}

// Names lists every builtin, in order.
func Names() []string {
	return slices.Sorted(maps.Keys(table))
}

// Wrong reports whether a call of the builtin `name` with `got` arguments is
// the wrong number, and what the right number is. A name that is not a builtin
// and a builtin that counts for itself are both reported as fine, since
// neither is this table's to refuse.
func Wrong(name string, got int) (want int, wrong bool) {
	b, ok := table[name]
	if !ok || b.Arity == Variadic || b.Arity == got {
		return b.Arity, false
	}
	return b.Arity, true
}

// shown is the name a builtin goes by when it is held as a value: what
// `<fn ...>` prints for it and what its arity failure says. It is the name the
// runtime used before the builtins were written the way a Whisker program
// writes them, kept only so that the text a program prints does not change in
// that move (testdata/whisker/builtin_value_arity.golden records it), and so
// that a program still written with one of those names is told what to write
// instead (see Written). A builtin missing here is shown as it is written.
//
// TODO(#111): this is the last place that spells the old names. Delete it, with
// Shown and Written, together with the Meow wording of the runtime's messages,
// and regenerate that golden.
var shown = map[string]string{
	"asBool":         "taste_bool",
	"asFloat":        "taste_float",
	"asInt":          "taste_int",
	"asString":       "taste_string",
	"asDict":         "taste_basket",
	"asList":         "taste_litter",
	"assert":         "judge",
	"assertEq":       "expect",
	"assertNot":      "refuse",
	"assertViolates": "betray",
	"contains":       "whiff",
	"decode":         "taste",
	"decodeAndThen":  "taste_then",
	"decodeFail":     "taste_spit",
	"decodeMap":      "taste_map",
	"decodeMap2":     "taste_map2",
	"decodeMap3":     "taste_map3",
	"decodeMap4":     "taste_map4",
	"decodeMap5":     "taste_map5",
	"decodeMap6":     "taste_map6",
	"decodeMap7":     "taste_map7",
	"decodeMap8":     "taste_map8",
	"decodeOneOf":    "taste_any",
	"decodeSucceed":  "taste_serve",
	"each":           "prowl",
	"exit":           "scram",
	"field":          "sniff_out",
	"filter":         "picky",
	"find":           "stalk",
	"flatMap":        "knead",
	"fold":           "curl",
	"get":            "snag",
	"indexOf":        "track",
	"join":           "tangle",
	"keys":           "scent",
	"map":            "lick",
	"optionalField":  "sniff_maybe",
	"parMap":         "zoomies",
	"parseFloat":     "chew_float",
	"parseInt":       "chew_int",
	"partition":      "sift",
	"print":          "nya",
	"range":          "pace",
	"slice":          "nibble",
	"split":          "shred",
	"toFloat":        "fluff",
	"toInt":          "unsheathe",
	"toString":       "voice",
	"toUInt":         "sheathe",
	"truncate":       "clip",
	"unwrapOr":       "settle",
}

// Shown is the name a builtin is called when it is held as a value, in what
// the program prints and in the failure of a call with the wrong count.
func Shown(name string) string {
	if s, ok := shown[name]; ok {
		return s
	}
	return name
}

// Written answers the builtin a name that Shown gives stands for, and whether
// there is one: it is how a name that is no builtin any more is pointed at the
// one to write.
func Written(shownName string) (string, bool) {
	for name, s := range shown {
		if s == shownName {
			return name, true
		}
	}
	return "", false
}

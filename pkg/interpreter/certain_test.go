package interpreter

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/checker"
)

// The checker refuses a member, an index or a builtin's argument only when the
// type shows that the program would stop there, and it refuses every one that
// does. These tests write each value in each place, and compare what the
// checker says with what the runtime does with the same value hidden in a
// Dynamic, which the checker does not look into.

const certainDecls = `type P struct { x Int }
type Id Int
fn yes(x Dynamic) Bool { true }
fn loose(x Dynamic) Dynamic { x }
`

// certainValues is a value of each type a program can write.
var certainValues = []struct{ typ, expr string }{
	{"Int", "1"},
	{"UInt", "unwrapOr(toUInt(1), unwrapOr(toUInt(0), 0u))"},
	{"Float", "1.5"},
	{"Rune", "'a'"},
	{"String", `"a"`},
	{"Bool", "true"},
	{"Unit", `print("")`},
	{"List[Int]", "[1]"},
	{"List[String]", `["a"]`},
	{"List[Bool]", "[true]"},
	{"List[List[Int]]", "[[1]]"},
	{"List[Result[Int, String]]", "[Ok(1)]"},
	{"List[Decoder[Int]]", "[asInt]"},
	{"Dict[Int]", `{"a": 1}`},
	{"(Int, Int)", "(1, 2)"},
	{"Decoder[Int]", "asInt"},
	{"P", "P(1)"},
	{"Id", "Id(1)"},
	{"Option[Int]", "Some(1)"},
	{"fn()", "fn() { 1 }"},
	{"fn(Int)", "fn(a) { a }"},
}

// outcome is what the checker and the runtime make of one place with one value
// in it. use is the program with %s where the value goes.
func outcome(t *testing.T, use, typ, value string) {
	t.Helper()
	static := certainDecls + fmt.Sprintf(use, value) + "\n"
	hidden := certainDecls + "fn hide(x Dynamic) Dynamic { x }\n" + fmt.Sprintf(use, "hide("+value+")") + "\n"

	check := func(src string) []*checker.TypeError {
		_, errs := checker.New().Check(parseForTest(t, src))
		return errs
	}
	if errs := check(hidden); len(errs) > 0 {
		t.Fatalf("%s: the hidden program is refused: %v\n%s", typ, errs, hidden)
	}
	prog := parseForTest(t, hidden)
	ti, _ := checker.New().Check(prog)
	var out bytes.Buffer
	in := New(&out)
	in.SetTypeInfo(ti)
	ran := in.RunSafe(prog)
	errs := check(static)
	// A builtin handed what it does not take may answer with the report of it
	// and go on, so what is printed is read too.
	stops := ran != nil || strings.Contains(out.String(), "error: ")
	switch {
	case !stops && len(errs) > 0:
		t.Errorf("%s: check refuses what runs: %v\n%s", typ, errs, static)
	case stops && len(errs) == 0:
		t.Errorf("%s: check passes what stops with %v %s\n%s", typ, ran, out.String(), static)
	case len(errs) > 1:
		t.Errorf("%s: one mistake, %d errors: %v\n%s", typ, len(errs), errs, static)
	}
}

func TestCheckRefusesWhatABuiltinStopsOn(t *testing.T) {
	t.Parallel()
	// Every builtin is here with a %s where each argument it is particular
	// about goes. An empty list says there is none: it takes anything, ends the
	// program on purpose, or is held by a test of its own.
	uses := map[string][]string{
		"print": nil, "seed": nil, "exit": nil, "assert": nil, "assertNot": nil,
		"assertEq": nil, "assertViolates": nil, "test": nil, "describe": nil, "toString": nil,
		"toFloat":  nil, // refused for a Float and a String on purpose: callback_types_test.go
		"parseInt": {"parseInt(%s)"}, "parseFloat": {"parseFloat(%s)"},
		"truncate": {"truncate(%s)"}, "toUInt": {"toUInt(%s)"}, "toInt": {"toInt(%s)"},
		"toRunes": {"toRunes(%s)"}, "runeToInt": {"runeToInt(%s)"}, "intToRune": {"intToRune(%s)"},
		"runesToString": nil,
		"len":           {"len(%s)"}, "head": {"head(%s)"}, "tail": {"tail(%s)"},
		"reverse": {"reverse(%s)"}, "sort": {"sort(%s)"},
		"upper": {"upper(%s)"}, "lower": {"lower(%s)"}, "trim": {"trim(%s)"}, "toBytes": {"toBytes(%s)"},
		"split":    {`split(%s, "a")`, `split("a", %s)`},
		"contains": {`contains(%s, "a")`, `contains("a", %s)`},
		"indexOf":  {`indexOf(%s, "a")`, `indexOf("a", %s)`},
		"replace":  {`replace(%s, "a", "b")`, `replace("a", %s, "b")`, `replace("a", "a", %s)`},
		"pad":      {`pad(%s, 1)`, `pad("a", %s)`},
		"slice":    {"slice(%s, 0, 1)", `slice("a", %s, 1)`, `slice("a", 0, %s)`},
		"join":     {`join(%s, ",")`, `join(["a"], %s)`},
		"append":   {"append(%s, loose(1))"},
		"map":      {"map(%s, yes)", "map([1], %s)"},
		"parMap":   {"parMap(%s, yes)"}, // its function: see below
		"filter":   {"filter(%s, yes)"},
		"find":     {"find(%s, yes)"},
		"each":     {"each(%s, yes)", "each([1], %s)"},
		"flatMap":  {"flatMap(%s, fn(a) { [a] })"},
		"fold":     {"fold(%s, 0, fn(a, b) { a })"},
		"range":    {"range(%s, 2)", "range(0, %s)"},
		"keys":     {"keys(%s)"},
		"get":      {`get(%s, "a")`, `get({"a": 1}, %s)`},
		"put":      {`put(%s, "a", 1)`, `put({"a": 1}, %s, 1)`},
		"remove":   {`remove(%s, "a")`, `remove({"a": 1}, %s)`},
		"unwrapOr": {"unwrapOr(%s, 1)"}, "partition": {"partition(%s)"},
		"asList": {"asList(%s)"}, "asDict": {"asDict(%s)"},
		"field":         {"field(%s, asInt)", `field("a", %s)`},
		"optionalField": {"optionalField(%s, asInt)", `optionalField("a", %s)`},
		"decode":        {"decode(%s, 1)"},
		"decodeAndThen": {"decode(decodeAndThen(fn(a) { asInt }, %s), 1)"},
		"decodeSucceed": nil,
		"decodeFail":    {"decodeFail(%s)"},
		"decodeOneOf":   {"decodeOneOf(%s)"},
		"decodeMap":     {"decode(decodeMap(yes, %s), 1)", "decode(decodeMap(%s, asInt), 1)"},
	}
	for n := 2; n <= 8; n++ {
		ds := strings.Repeat(", asInt", n-1)
		uses[fmt.Sprintf("decodeMap%d", n)] = []string{
			fmt.Sprintf("decode(decodeMap%d(%%s%s), 1)", n, ", asInt"+ds),
		}
	}
	// A function of no known type is refused as one that may have side effects,
	// so there is nothing to compare parallel with: see par_test.go of the
	// checker.
	uses["parallel"] = nil
	for _, name := range builtins.Names() {
		if b, _ := builtins.Lookup(name); b.Const {
			continue
		}
		places, listed := uses[name]
		if !listed {
			t.Errorf("builtin %s has no row here: say what it takes in pkg/checker/certain.go and here", name)
			continue
		}
		// A builtin of one argument is piped into too.
		if len(places) == 1 && places[0] == name+"(%s)" {
			places = append(places, "%s |> "+name)
		}
		for _, place := range places {
			for _, v := range certainValues {
				t.Run(fmt.Sprintf("%s/%s", place, v.typ), func(t *testing.T) {
					outcome(t, "print(toString("+place+"))", v.typ, v.expr)
				})
			}
		}
	}
}

func TestCheckRefusesAMemberOrAnIndexThatIsNotThere(t *testing.T) {
	t.Parallel()
	for _, place := range []string{
		"v := %s\nprint(toString(v.length()))", "v := %s\nprint(toString(v.zzz))",
		"v := %s\nprint(toString(v[0]))", "v := %s\nprint(toString([1, 2][v]))",
		`v := {"a": 1}` + "\nprint(toString(v[%s]))",
	} {
		for _, v := range certainValues {
			// A record and a new type have fields and words of their own for
			// what they lack, which match_test.go and newtype tests cover.
			if slices.Contains([]string{"P", "Id", "Option[Int]"}, v.typ) && strings.Contains(place, "v.") {
				continue
			}
			t.Run(fmt.Sprintf("%s/%s", place, v.typ), func(t *testing.T) {
				outcome(t, place, v.typ, v.expr)
			})
		}
	}
}

func TestCheckRefusesWhatParallelStopsOn(t *testing.T) {
	t.Parallel()
	for _, n := range []int{2, 3, 8, 9} {
		rest := strings.Repeat(", fn() { 1 }", n-1)
		for _, bad := range []string{"fn() { 1 }", "1", "fn(a) { a }"} {
			src := fmt.Sprintf("print(toString(parallel(%s%s)))\n", bad, rest)
			_, errs := checker.New().Check(parseForTest(t, src))
			if bad == "fn() { 1 }" {
				if len(errs) != 0 {
					t.Errorf("parallel of %d: want no error, got %v", n, errs)
				}
				continue
			}
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), "parallel takes a function of 0 arguments") {
				t.Errorf("parallel of %d, %s first: got %v", n, bad, errs)
			}
		}
	}
}

func TestCheckRefusesWhatParMapStopsOn(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"1", "fn(a, b) { a }"} {
		src := fmt.Sprintf("print(toString(parMap([1], %s)))\n", bad)
		if _, errs := checker.New().Check(parseForTest(t, src)); len(errs) != 1 {
			t.Errorf("parMap([1], %s): want one error, got %v", bad, errs)
		}
	}
}

// A name the program has taken is not offered as what to write instead.
func TestCheckDoesNotSuggestABuiltinThatIsShadowed(t *testing.T) {
	t.Parallel()
	_, errs := checker.New().Check(parseForTest(t, "len := 1\nxs := [len]\nprint(toString(xs.length()))\n"))
	if len(errs) != 1 || strings.Contains(errs[0].Error(), "write len") {
		t.Errorf("errors: %v", errs)
	}
}

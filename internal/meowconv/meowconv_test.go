package meowconv

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/parser"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/whisker"
)

// shape writes a tree as text, leaving out where each node stands and writing
// every name as the two dialects share it: a builtin by its canonical name, any
// other name without case or underscores.
func shape(v reflect.Value, b *strings.Builder) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			b.WriteString("nil")
			return
		}
		shape(v.Elem(), b)
	case reflect.Slice:
		b.WriteString("[")
		for i := range v.Len() {
			shape(v.Index(i), b)
			b.WriteString(" ")
		}
		b.WriteString("]")
	case reflect.Struct:
		b.WriteString(v.Type().Name() + "{")
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if !f.IsExported() || f.Type == reflect.TypeOf(token.Token{}) || f.Type == reflect.TypeOf(token.Position{}) {
				continue
			}
			b.WriteString(f.Name + ":")
			shape(v.Field(i), b)
			b.WriteString(" ")
		}
		b.WriteString("}")
	case reflect.String:
		b.WriteString(common(v.String()))
	default:
		fmt.Fprint(b, v.Interface())
	}
}

var typeNames = map[string]string{"list": "litter", "dict": "basket", "option": "hunt", "result": "landing", "dynamic": "mystery", "decoder": "palate"}

func common(s string) string {
	if canonical, ok := dialect.Whisker.Builtin(s); ok {
		s = canonical
	}
	s = strings.ToLower(strings.ReplaceAll(s, "_", ""))
	if t, ok := typeNames[s]; ok {
		return t
	}
	return s
}

func parseMeow(t *testing.T, src string) string {
	t.Helper()
	prog, errs := parser.New(lexer.New(src, "x.nyan").Tokens()).Parse()
	if len(errs) > 0 {
		t.Fatalf("meow source does not parse: %v\n%s", errs[0], src)
	}
	var b strings.Builder
	shape(reflect.ValueOf(prog), &b)
	return b.String()
}

func parseWhisker(t *testing.T, src string) string {
	t.Helper()
	prog, errs := whisker.Parse(src, "x.wsk")
	if len(errs) > 0 {
		t.Fatalf("converted source does not parse: %v\n%s", errs[0], src)
	}
	var b strings.Builder
	shape(reflect.ValueOf(prog), &b)
	return b.String()
}

// TestConvertedSourceParsesToTheSameTree holds each kind of rewrite to the
// tree: the Whisker the converter writes reads as the Meow it was given.
func TestConvertedSourceParsesToTheSameTree(t *testing.T) {
	for name, src := range map[string]string{
		"binding":                         "nyan x = 1\nnyan name = \"a\"\nnya(x, name)\n",
		"typed binding":                   "nyan x int = 1\nnyan f float = 2.5\nnya(x, f)\n",
		"tuple binding":                   "nyan (a, b) = (1, \"two\")\nnya(a, b)\n",
		"function":                        "meow add(a int, b int) int {\n  a + b\n}\nnya(add(1, 2))\n",
		"if else":                         "nyan n = 3\nsniff (n > 2) {\n  nya(\"big\")\n} scratch {\n  nya(\"small\")\n}\n",
		"else if":                         "nyan n = 3\nsniff (n > 5) {\n  nya(1)\n} scratch sniff (n > 2) {\n  nya(2)\n} scratch {\n  nya(3)\n}\n",
		"if value":                        "nyan v = sniff (yarn) { 1 } scratch { 2 }\nnya(v)\n",
		"peek":                            "nyan r = peek(1) { 1 => \"one\", _ => \"many\" }\nnya(r)\n",
		"peek guard":                      "meow f(o hunt) string {\n  peek(o) {\n    caught(n) sniff (n > 10) => \"big\",\n    caught(n) => \"small\",\n    missed => \"none\"\n  }\n}\nnya(f(caught(3)))\n",
		"pipe":                            "nyan xs = [1, 2, 3]\nxs |=| lick(paw(x) { x * 2 }) |=| nya\n",
		"lambda":                          "nyan inc = paw(x int) { x + 1 }\nnya(inc(1))\n",
		"effect function":                 "pounce meow shout(s string) {\n  nya(s)\n}\nshout(\"hi\")\n",
		"effect lambda":                   "nyan go = pounce paw(s string) { nya(s) }\ngo(\"hi\")\n",
		"types":                           "meow f(a int, b float, c string, d bool, e litter, g basket) unit {\n  nya(a)\n}\n",
		"generic types":                   "meow f(xs litter[int]) landing[int, string] {\n  landed(1)\n}\nnya(f([1]))\n",
		"booleans":                        "nyan a = yarn\nnyan b = hairball\nnya(a, b)\n",
		"kitty fields":                    "kitty Cat {\n  name: string\n  age: int\n}\nnya(Cat(\"a\", 1))\n",
		"kitty variants":                  "kitty Shape {\n  Circle(radius: float)\n  Dot\n}\nnya(Dot)\n",
		"generic kitty":                   "kitty Box[T] {\n  value: T\n}\nnya(Box(1))\n",
		"breed":                           "breed Score = int\nnyan s Score = 3\nnya(s)\n",
		"collar":                          "collar Age = int\nnyan a = Age(3)\nnya(a)\n",
		"builtin names":                   "nya(pace(0, 3), settle(head([1]), 0), voice(3))\n",
		"snake case":                      "meow add_one(some_value int) int {\n  some_value + 1\n}\nnya(add_one(1))\n",
		"go import":                       "nab go \"strings\"\nnya(strings.to_upper(\"a\"))\n",
		"go import alias":                 "nab go \"encoding/json\" tag j\nnya(j.valid(\"1\"))\n",
		"go member acronym":               "nab go \"time\" tag t\nnya(t.UTC)\n",
		"contract":                        "meow pos(n int) int\n  beg n > 0\n  vow prey > 0\n{\n  n\n}\nnya(pos(1))\n",
		"try":                             "meow f(s string) landing[int, string] {\n  nyan n = f(s)?\n  landed(n)\n}\n",
		"record update":                   "kitty P {\n  x: int\n  y: int\n}\nnyan p = P(1, 2)\nnya({ p | x: 3 })\n",
		"dynamic type":                    "meow f(v mystery) mystery {\n  v\n}\nnya(f(1))\n",
		"a variable named by a type word": "nyan mystery = 1\nnya(mystery)\n",
	} {
		t.Run(name, func(t *testing.T) {
			out, err := Convert(src, "x.nyan")
			if err != nil {
				t.Fatalf("Convert: %v", err)
			}
			if got, want := parseWhisker(t, out), parseMeow(t, src); got != want {
				t.Errorf("trees differ\nmeow:\n%s\nconverted:\n%s\nwhisker source:\n%s", want, got, out)
			}
		})
	}
}

// TestComments holds the two comment forms: they are not in the tree, so the
// text is what is held.
func TestComments(t *testing.T) {
	out, err := Convert("# one\nnya(1) # two\n-~ block ~-\n", "x.nyan")
	if err != nil {
		t.Fatal(err)
	}
	if want := "// one\nprint(1) // two\n/* block */\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

// TestKeepsLayout holds what is not a token: blank lines, indentation and the
// space between words are the source's own.
func TestKeepsLayout(t *testing.T) {
	src := "meow f(a int) int {\n\n    sniff (a > 0) {\n        a\n    } scratch {\n        0\n    }\n}\n"
	out, err := Convert(src, "x.nyan")
	if err != nil {
		t.Fatal(err)
	}
	want := "fn f(a Int) Int {\n\n    if a > 0 {\n        a\n    } else {\n        0\n    }\n}\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

// TestTestFunctionsAreValues holds a test file's test_ function to the Whisker
// way of writing a test: a value, named as it was.
func TestTestFunctionsAreValues(t *testing.T) {
	src := "meow test_add() {\n  expect(1 + 1, 2)\n}\n\nmeow catwalk_hello() {\n  nya(\"hi\")\n  # Output:\n  # hi\n}\n\nmeow prop_even(n int) {\n  judge(n == n)\n}\n"
	out, err := Convert(src, "x_test.nyan")
	if err != nil {
		t.Fatal(err)
	}
	want := "testAdd := test(\"test_add\", fn() {\n  assertEq(1 + 1, 2)\n})\n\nfn exampleHello() {\n  print(\"hi\")\n  // Output:\n  // hi\n}\n\nfn propEven(n Int) {\n  assert(n == n)\n}\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if _, errs := whisker.Parse(out, "x_test.wsk"); len(errs) > 0 {
		t.Errorf("converted source does not parse: %v", errs[0])
	}
}

// TestNameClashesAreRefused holds the cases a program cannot be converted by
// the words alone: the name Whisker gives a builtin is one the program writes.
func TestNameClashesAreRefused(t *testing.T) {
	for name, src := range map[string]string{
		"a function named as a builtin it also calls": "meow range(a int) int {\n  a\n}\nnya(pace(0, 3), range(1))\n",
		"a binding named as a builtin":                "nyan prowl = 1\nprowl([1], paw(x) { nya(x) })\n",
	} {
		if _, err := Convert(src, "x.nyan"); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestRefusesWhatIsNotMeow(t *testing.T) {
	if _, err := Convert("nyan = \n", "x.nyan"); err == nil {
		t.Error("want an error for a source that does not parse")
	}
}

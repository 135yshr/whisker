package formatter

import (
	"strings"
	"testing"
)

func format(t *testing.T, input string) string {
	t.Helper()
	return plain(input, "test.wsk")
}

func TestFormatBasicIndentation(t *testing.T) {
	t.Parallel()
	input := `fn greet(name String) String {
"hello"
}
`
	want := `fn greet(name String) String {
  "hello"
}
`
	got := format(t, input)
	if got != want {
		t.Errorf("indentation mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatNestedIndentation(t *testing.T) {
	t.Parallel()
	input := `fn f(n Int) Int {
if n > 0 {
n
} else {
0
}
}
`
	want := `fn f(n Int) Int {
  if n > 0 {
    n
  } else {
    0
  }
}
`
	got := format(t, input)
	if got != want {
		t.Errorf("nested indentation mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatOperatorSpacing(t *testing.T) {
	t.Parallel()
	input := `x:=1+2
`
	want := `x := 1 + 2
`
	got := format(t, input)
	if got != want {
		t.Errorf("operator spacing mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatCommentPreservation(t *testing.T) {
	t.Parallel()
	input := `// this is a comment
x := 1
`
	want := `// this is a comment
x := 1
`
	got := format(t, input)
	if got != want {
		t.Errorf("comment mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatBlockCommentPreservation(t *testing.T) {
	t.Parallel()
	input := `/* block comment */
x := 1
`
	want := `/* block comment */
x := 1
`
	got := format(t, input)
	if got != want {
		t.Errorf("block comment mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatElseSameLine(t *testing.T) {
	t.Parallel()
	input := `if x > 0 {
  print(x)
}
else {
  print(0)
}
`
	want := `if x > 0 {
  print(x)
} else {
  print(0)
}
`
	got := format(t, input)
	if got != want {
		t.Errorf("else same line mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatBlankLineNormalization(t *testing.T) {
	t.Parallel()
	input := `x := 1



y := 2
`
	want := `x := 1

y := 2
`
	got := format(t, input)
	if got != want {
		t.Errorf("blank line normalization mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatIdempotent(t *testing.T) {
	t.Parallel()
	input := `fn fib(n Int) Int {
  if n <= 1 {
    n
  } else {
    fib(n - 1) + fib(n - 2)
  }
}

each(range(0, 10), fn(i) { print(fib(i)) })
`
	first := format(t, input)
	second := format(t, first)
	if first != second {
		t.Errorf("not idempotent\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

func TestFormatCommaSpacing(t *testing.T) {
	t.Parallel()
	input := `xs := [1,2,3]
`
	want := `xs := [1, 2, 3]
`
	got := format(t, input)
	if got != want {
		t.Errorf("comma spacing mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatFunctionCallNoSpaceAfterName(t *testing.T) {
	t.Parallel()
	input := `print(42)
`
	want := `print(42)
`
	got := format(t, input)
	if got != want {
		t.Errorf("function call mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// An index belongs to what it follows. Set apart by a space it read as a
// list standing on its own next to the thing it was meant to look inside,
// and every formatted file that reached into a dict came back changed.
func TestFormatIndexBracketHugsItsSubject(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"dict lookup", "print(resp[\"body\"])\n", "print(resp[\"body\"])\n"},
		{"list index", "print(xs[0])\n", "print(xs[0])\n"},
		{"indexing a list literal", "print([1, 2][0])\n", "print([1, 2][0])\n"},
		{"indexing twice", "print(resp[\"body\"][0])\n", "print(resp[\"body\"][0])\n"},
		{"indexing a call's result", "print(f()[0])\n", "print(f()[0])\n"},
		// The same bracket opening a list is a value, and keeps the spacing
		// of whatever it follows.
		{"list after assignment", "xs := [1, 2]\n", "xs := [1, 2]\n"},
		{"list after a keyword", "return [1, 2]\n", "return [1, 2]\n"},
		{"list as an argument", "print([1, 2])\n", "print([1, 2])\n"},
		{"nested lists", "p := [[1, 2], [3, 4]]\n", "p := [[1, 2], [3, 4]]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := format(t, tt.input); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// A call and a member belong to what they follow, as an index does, and can
// follow any operand now (#153). None of these may come back with a space
// between the operand and its `(`, `.` or `[`.
func TestFormatAPostfixHugsAnyOperand(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"print((c).name)\n",
		"print((f)(4))\n",
		"print((5 |> mk).x)\n",
		"print(cats[0].name)\n",
		"print(cats[0].shout())\n",
		"print(make().older().age)\n",
		"print(adder(1)(2))\n",
		"print(handlers[0](3))\n",
		"print(fn(x) { x * 2 }(5))\n",
		"print(c.home.x)\n",
	} {
		t.Run(strings.TrimSpace(src), func(t *testing.T) {
			if got := format(t, src); got != src {
				t.Errorf("got %q, want it unchanged", got)
			}
		})
	}
}

// return is never called, so a parenthesis after it opens an expression and
// keeps its space. Pulled tight, `return (make()).name` came back as
// `return(make()).name` — reading as a call of return whose result has a member
// taken — and `return (x + 1) * 2` as `return(x + 1) * 2`. #153 made the first a
// natural thing to write.
func TestFormatReturnKeepsTheSpaceBeforeAParenthesis(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"fn f() String {\n  return (make()).name\n}\n",
		"fn g(x Int) Int {\n  return (x + 1) * 2\n}\n",
	} {
		t.Run(strings.Fields(src)[4], func(t *testing.T) {
			if got := format(t, src); got != src {
				t.Errorf("got %q, want it unchanged", got)
			}
		})
	}
}

func TestFormatEmptyInput(t *testing.T) {
	t.Parallel()
	got := format(t, "")
	if got != "" {
		t.Errorf("empty input should produce empty output, got: %q", got)
	}
}

func TestFormatUnaryMinus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "negative literal",
			input: "x := -1\n",
			want:  "x := -1\n",
		},
		{
			name:  "negative in expression",
			input: "x := 1 + -2\n",
			want:  "x := 1 + -2\n",
		},
		{
			name:  "binary minus preserved",
			input: "x := 3 - 1\n",
			want:  "x := 3 - 1\n",
		},
		{
			name:  "negative at line start",
			input: "-1\n",
			want:  "-1\n",
		},
		{
			name:  "negative after assign",
			input: "x := -42\n",
			want:  "x := -42\n",
		},
		{
			name:  "negative after paren",
			input: "print(-1)\n",
			want:  "print(-1)\n",
		},
		{
			name:  "binary minus after block comment",
			input: "x := a /* c */ - 1\n",
			want:  "x := a /* c */ - 1\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := format(t, tt.input)
			if got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestFormatInlineLambdaSingleLine(t *testing.T) {
	t.Parallel()
	input := `result := map(fn(x Int) { x * 2 })
`
	want := `result := map(fn(x Int) { x * 2 })
`
	got := format(t, input)
	if got != want {
		t.Errorf("inline lambda formatting mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatPipeOperator(t *testing.T) {
	t.Parallel()
	input := `result := xs|>map(fn(x Int) { x * 2 })
`
	got := format(t, input)
	if got == "" {
		t.Fatal("unexpected empty output")
	}
	// Should contain spaces around |>
	if !strings.Contains(got, " |> ") {
		t.Errorf("expected pipe operator in output, got: %s", got)
	}
}

// A range is one thing. Spaced out as though `..` were an operator between two
// numbers, `1..5` came back as `1 .. 5`, a form in no document and no source
// file here.
func TestFormatRangeStaysTight(t *testing.T) {
	t.Parallel()
	tests := []struct{ input, want string }{
		{"r := 1..10\n", "r := 1..10\n"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			t.Parallel()
			if got := format(t, tt.input); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// A dict literal is a value, not a body. Broken open like a block, a one-line
// `{"body": "hi"}` came back across three lines and an empty `{}` across two.
func TestFormatDictLiteralKeepsItsShape(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"one line stays one line", "m := {\"a\": 1, \"b\": 2}\n", "m := {\"a\": 1, \"b\": 2}\n"},
		{"empty", "m := {}\n", "m := {}\n"},
		{"as an argument", "print({\"a\": 1})\n", "print({\"a\": 1})\n"},
		{"nested", "m := {\"h\": {\"k\": \"v\"}}\n", "m := {\"h\": {\"k\": \"v\"}}\n"},
		// Spread over lines in the source, it keeps that shape and is indented.
		{
			"several lines keep their indent",
			"m := {\n  \"a\": 1,\n  \"b\": 2\n}\n",
			"m := {\n  \"a\": 1,\n  \"b\": 2\n}\n",
		},
		// A block brace is still a block brace.
		{"a body still opens", "fn f() {\n  return 1\n}\n", "fn f() {\n  return 1\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := format(t, tt.input); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// A body written on one line is given back on one line. Only a fn was allowed
// to stay, so every other one-line body was opened out into three — a house
// style nobody asked for, applied to something already readable.
func TestFormatKeepsAOneLineBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"an if", "if n > 0 { return 1 }\n", "if n > 0 { return 1 }\n"},
		{"a fn, as before", "g := fn(x Int) { x * 2 }\n", "g := fn(x Int) { x * 2 }\n"},
		{"a type", "type Cat struct { name String }\n", "type Cat struct { name String }\n"},
		{"with an else", "if c { print(\"a\") } else { print(\"b\") }\n", "if c { print(\"a\") } else { print(\"b\") }\n"},
		{
			"one inside another",
			"c := fn(n) { if n > 10 { return \"big\" } else { return \"small\" } }\n",
			"c := fn(n) { if n > 10 { return \"big\" } else { return \"small\" } }\n",
		},
		{
			"nested in a body that is not",
			"fn f(n Int) Int {\n  if n > 0 { return 1 }\n  return 0\n}\n",
			"fn f(n Int) Int {\n  if n > 0 { return 1 }\n  return 0\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := format(t, tt.input); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// What a single line cannot hold is what opens a body out: a newline the source
// put there, or a comment. Counting braces instead turned a one-line fn
// holding a one-line if into five lines.
func TestFormatOpensOutABodyThatWasNotOnOneLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			"written over lines, kept over lines",
			"if c {\n  print(\"a\")\n}\n",
			"if c {\n  print(\"a\")\n}\n",
		},
		// A comment keeps the body open. Where the comment itself lands is the
		// same as it has always been — it moves onto its own line.
		{
			"a comment cannot share the line",
			"if c { // why\n  print(\"a\")\n}\n",
			"if c {\n  // why\n  print(\"a\")\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := format(t, tt.input); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// A line that opens with |> carries on the line above it, so it is written
// one step in. Given back at the margin the chain read as a column of
// statements, which is the very thing the indent is there to deny.
func TestFormatIndentsAContinuedPipeLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			"a chain at the top level",
			"[1, 2, 3]\n|> map(double)\n|> print\n",
			"[1, 2, 3]\n  |> map(double)\n  |> print\n",
		},
		{
			"a chain inside a body",
			"fn f(xs) {\nxs\n|> map(double)\n}\n",
			"fn f(xs) {\n  xs\n    |> map(double)\n}\n",
		},
		{
			"already indented, left alone",
			"[1, 2, 3]\n  |> print\n",
			"[1, 2, 3]\n  |> print\n",
		},
		{
			"a pipe that stays on its line keeps its spacing",
			"xs |> map(double) |> print\n",
			"xs |> map(double) |> print\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := format(t, tt.input)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if again := format(t, got); again != got {
				t.Errorf("formatting twice gave %q, want %q", again, got)
			}
		})
	}
}

// An if written as a value keeps the shape it was written in, on one line or
// over several, and a chain of one-line branches keeps its else lines.
func TestFormatIfExpressions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"whisker one line",
			"x := if c {1} else {2}\n",
			"x := if c { 1 } else { 2 }\n"},
		{"whisker an argument",
			"print(if c {1} else {2}, 3)\n",
			"print(if c { 1 } else { 2 }, 3)\n"},
		{"whisker opened out",
			"x := if c {\nprint(1)\n1\n} else {\n2\n}\n",
			"x := if c {\n  print(1)\n  1\n} else {\n  2\n}\n"},
		{"whisker a chain",
			"fn f(n Int) String {\n  if n == 1 { \"a\" }\n  else if n == 2 { \"b\" }\n  else { \"c\" }\n}\n",
			"fn f(n Int) String {\n  if n == 1 { \"a\" }\n  else if n == 2 { \"b\" }\n  else { \"c\" }\n}\n"},
		{"whisker a lambda body",
			"f := fn(c) { if c {1} else {2} }\n",
			"f := fn(c) { if c { 1 } else { 2 } }\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := plain(tc.input, "t")
			if got != tc.want {
				t.Errorf("formatted\n%s\nwant\n%s", got, tc.want)
			}
			if again := plain(got, "t"); again != got {
				t.Errorf("not idempotent:\n%s\nthen\n%s", got, again)
			}
		})
	}
}

func TestFormatListPatterns(t *testing.T) {
	t.Parallel()
	input := `fn f(xs List[Int]) Int {
match xs {
[] => 0,
[a,..rest] => a,
[ 0 , .._ ] => 1
}
}
`
	want := `fn f(xs List[Int]) Int {
  match xs {
    [] => 0,
    [a, ..rest] => a,
    [0, .._] => 1
  }
}
`
	if got := format(t, input); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatTuples(t *testing.T) {
	t.Parallel()
	input := `(oks,errs):=partition(xs)
x (Int,Bool):=(1,true)
type P struct { at (Int,Int), tag String }
fn f(p (Int,String), q List[(Int,Int)]) (String,Int) {
  match (p, 1) {
    ((a,b), n) => (b, a),
  }
}
((x,y),_ ) := ((1,2),3)
xs List[(Int,Int)]:=[(1,2)]
f(1, 2)
`
	want := `(oks, errs) := partition(xs)
x (Int, Bool) := (1, true)
type P struct { at (Int, Int), tag String }
fn f(p (Int, String), q List[(Int, Int)]) (String, Int) {
  match (p, 1) {
    ((a, b), n) => (b, a),
  }
}
((x, y), _) := ((1, 2), 3)
xs List[(Int, Int)] := [(1, 2)]
f(1, 2)
`
	got := FormatSource(input, "t.wsk")
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := FormatSource(got, "t.wsk"); again != got {
		t.Errorf("formatting is not stable:\n%s", again)
	}
}

func TestALineThatOpensWithMinusDoesNotCarryATypeClauseOn(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"type P struct { x Int }\n  requires x > 0\n-if true {\n1\n} else {\n2\n}\n": "type P struct { x Int }\n  requires x > 0\n- if true {\n  1\n} else {\n  2\n}\n",
		"type P struct { x Int }\n  requires x > 0\n|> f(fn(a) {\na\n})\n":           "type P struct { x Int }\n  requires x > 0\n  |> f(fn(a) {\n    a\n  })\n",
	} {
		got := format(t, src)
		if got != want {
			t.Errorf("%q: got %q, want %q", src, got, want)
		}
	}
}

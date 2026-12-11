package rt

import (
	"math"
	"strings"
	"testing"
)

// decoderWords installs the words Whisker's programs hand the runtime, for the
// ones a decoder's messages use, until the test ends.
func decoderWords(t *testing.T) {
	t.Helper()
	UseWords(map[string]string{
		"int": "Int", "float": "Float", "string": "String", "bool": "Bool",
		"litter": "List", "basket": "Dict", "palate": "Decoder",
		"Hiss!": "error:", "nya~": "",
	})
	t.Cleanup(func() { UseWords(nil) })
}

// decoded is what decoding v with d gives, written out: Ok(3), Err(at ...).
func decoded(d, v Value) string { return Decode(d, v).String() }

func TestDecodeIntDecodesAnInt(t *testing.T) {
	decoderWords(t)
	if got := decoded(DecodeInt, NewInt(3)); got != "Ok(3)" {
		t.Errorf("an int gave %q", got)
	}
}

func TestDecodeIntTakesAFloatOnlyWhenItIsWhole(t *testing.T) {
	decoderWords(t)
	if got := decoded(DecodeInt, NewFloat(3.0)); got != "Ok(3)" {
		t.Errorf("3.0 gave %q", got)
	}
	if got := decoded(DecodeInt, NewFloat(3.5)); got != "Err(at the top: expected Int, found Float)" {
		t.Errorf("3.5 gave %q", got)
	}
}

func TestDecodeIntRefusesWhatNoIntHolds(t *testing.T) {
	decoderWords(t)
	for _, f := range []float64{1e300, math.NaN(), math.Inf(1), math.Inf(-1), 9223372036854775808} {
		if got := decoded(DecodeInt, NewFloat(f)); got != "Err(at the top: expected Int, found Float)" {
			t.Errorf("%v gave %q", f, got)
		}
	}
	if got := decoded(DecodeInt, NewFloat(-9223372036854775808)); got != "Ok(-9223372036854775808)" {
		t.Errorf("the smallest int gave %q", got)
	}
}

func TestDecodeFloatTakesAnIntAsAFloat(t *testing.T) {
	decoderWords(t)
	r := Decode(DecodeFloat, NewInt(3))
	k := r.(*Struct)
	f, ok := k.Fields[k.FieldNames[0]].(*Float)
	if !ok || f.Val != 3 {
		t.Errorf("an int gave %v", r)
	}
	if got := decoded(DecodeFloat, NewFloat(2.5)); got != "Ok(2.5)" {
		t.Errorf("a float gave %q", got)
	}
	if got := decoded(DecodeFloat, NewString("2.5")); got != "Err(at the top: expected Float, found String)" {
		t.Errorf("a string gave %q", got)
	}
}

func TestDecodeStringAndDecodeBool(t *testing.T) {
	decoderWords(t)
	for _, c := range []struct {
		d, v Value
		want string
	}{
		{DecodeString, NewString("hi"), "Ok(hi)"},
		{DecodeString, NewInt(1), "Err(at the top: expected String, found Int)"},
		{DecodeBool, NewBool(true), "Ok(true)"},
		{DecodeBool, NewString("true"), "Err(at the top: expected Bool, found String)"},
	} {
		if got := decoded(c.d, c.v); got != c.want {
			t.Errorf("gave %q, want %q", got, c.want)
		}
	}
}

func TestADecoderSaysNullForNull(t *testing.T) {
	decoderWords(t)
	if got := decoded(DecodeInt, NewUnit()); got != "Err(at the top: expected Int, found null)" {
		t.Errorf("null gave %q", got)
	}
}

func TestDecodeListDecodesEachElement(t *testing.T) {
	decoderWords(t)
	d := DecodeList(DecodeInt)
	if got := decoded(d, NewList(NewInt(1), NewInt(2), NewInt(3))); got != "Ok([1, 2, 3])" {
		t.Errorf("a list gave %q", got)
	}
	if got := decoded(d, NewList()); got != "Ok([])" {
		t.Errorf("an empty list gave %q", got)
	}
}

func TestAListFailureSaysWhichElement(t *testing.T) {
	decoderWords(t)
	d := DecodeList(DecodeInt)
	if got := decoded(d, NewList(NewInt(1), NewString("x"))); got != "Err(at [1]: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeListRefusesWhatIsNotAList(t *testing.T) {
	decoderWords(t)
	d := DecodeList(DecodeInt)
	if got := decoded(d, NewString("x")); got != "Err(at the top: expected List, found String)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, NewMap(nil)); got != "Err(at the top: expected List, found Dict)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeDictDecodesEachValue(t *testing.T) {
	decoderWords(t)
	d := DecodeDict(DecodeInt)
	m := NewMap(map[string]Value{"a": NewInt(1), "b": NewInt(2)})
	if got := decoded(d, m); got != "Ok({a: 1, b: 2})" {
		t.Errorf("gave %q", got)
	}
	bad := NewMap(map[string]Value{"k": NewString("x")})
	if got := decoded(d, bad); got != "Err(at .k: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, NewList()); got != "Err(at the top: expected Dict, found List)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeDictReportsTheFirstBadKeyInSortedOrder(t *testing.T) {
	decoderWords(t)
	d := DecodeDict(DecodeInt)
	m := NewMap(map[string]Value{"d": NewString("x"), "b": NewBool(true), "c": NewFloat(1.5), "a": NewInt(1)})
	for i := range 100 {
		if got := decoded(d, m); got != "Err(at .b: expected Int, found Bool)" {
			t.Fatalf("run %d gave %q", i, got)
		}
	}
}

func dict(kv ...any) *Map {
	m := map[string]Value{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1].(Value)
	}
	return NewMap(m)
}

func TestFieldReadsAFieldAndNestedPathsAreJoined(t *testing.T) {
	decoderWords(t)
	d := Field(NewString("age"), DecodeInt)
	if got := decoded(d, dict("age", NewInt(4))); got != "Ok(4)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, dict("age", NewString("x"))); got != "Err(at .age: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
	nested := Field(NewString("a"), Field(NewString("b"), DecodeInt))
	if got := decoded(nested, dict("a", dict("b", NewString("x")))); got != "Err(at .a.b: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
}

func TestAFailureNamesTheWholePath(t *testing.T) {
	decoderWords(t)
	d := Field(NewString("users"), DecodeList(Field(NewString("age"), DecodeInt)))
	users := NewList(dict("age", NewInt(1)), dict("age", NewInt(2)), dict("age", NewString("x")))
	if got := decoded(d, dict("users", users)); got != "Err(at .users[2].age: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
}

func TestFieldSaysAMissingFieldAndANonDict(t *testing.T) {
	decoderWords(t)
	d := Field(NewString("name"), DecodeString)
	if got := decoded(d, dict()); got != "Err(at .name: missing field)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, NewList()); got != "Err(at the top: expected Dict, found List)" {
		t.Errorf("gave %q", got)
	}
	inner := Field(NewString("a"), d)
	if got := decoded(inner, dict("a", dict())); got != "Err(at .a.name: missing field)" {
		t.Errorf("gave %q", got)
	}
}

// joinArgs is a function that answers its arguments, joined with commas.
func joinArgs() Value {
	return NewFunc("join", func(args ...Value) Value {
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = a.String()
		}
		return NewString(strings.Join(parts, ","))
	})
}

func TestDecodeMapAppliesAFunctionToWhatWasRead(t *testing.T) {
	decoderWords(t)
	double := NewFunc("double", func(args ...Value) Value { return NewInt(args[0].(*Int).Val * 2) })
	d := DecodeMap(double, DecodeInt)
	if got := decoded(d, NewInt(4)); got != "Ok(8)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, NewString("x")); got != "Err(at the top: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeMapNHandsTheValuesToTheFunctionInOrder(t *testing.T) {
	decoderWords(t)
	// The i-th field is read with the decoder for the i-th kind, so a swapped
	// pair would fail to decode or arrive in the wrong place.
	fields := []struct {
		key string
		d   Value
	}{
		{"a", DecodeInt}, {"b", DecodeString}, {"c", DecodeBool}, {"d", DecodeFloat},
		{"e", DecodeInt}, {"f", DecodeString}, {"g", DecodeBool}, {"h", DecodeFloat},
	}
	in := dict("a", NewInt(1), "b", NewString("x"), "c", NewBool(true), "d", NewFloat(1.5),
		"e", NewInt(2), "f", NewString("y"), "g", NewBool(false), "h", NewFloat(2.5))
	ds := make([]Value, len(fields))
	for i, f := range fields {
		ds[i] = Field(NewString(f.key), f.d)
	}
	f := joinArgs()
	built := map[int]Value{
		2: DecodeMap2(f, ds[0], ds[1]),
		3: DecodeMap3(f, ds[0], ds[1], ds[2]),
		4: DecodeMap4(f, ds[0], ds[1], ds[2], ds[3]),
		5: DecodeMap5(f, ds[0], ds[1], ds[2], ds[3], ds[4]),
		6: DecodeMap6(f, ds[0], ds[1], ds[2], ds[3], ds[4], ds[5]),
		7: DecodeMap7(f, ds[0], ds[1], ds[2], ds[3], ds[4], ds[5], ds[6]),
		8: DecodeMap8(f, ds[0], ds[1], ds[2], ds[3], ds[4], ds[5], ds[6], ds[7]),
	}
	all := []string{"1", "x", "true", "1.5", "2", "y", "false", "2.5"}
	for n, d := range built {
		want := "Ok(" + strings.Join(all[:n], ",") + ")"
		if got := decoded(d, in); got != want {
			t.Errorf("DecodeMap%d gave %q, want %q", n, got, want)
		}
	}
}

func TestDecodeMapNReportsTheLeftmostFailure(t *testing.T) {
	decoderWords(t)
	d := DecodeMap3(joinArgs(),
		Field(NewString("a"), DecodeInt),
		Field(NewString("b"), DecodeInt),
		Field(NewString("c"), DecodeInt))
	in := dict("a", NewInt(1), "b", NewString("x"), "c", NewBool(true))
	if got := decoded(d, in); got != "Err(at .b: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeAndThenAppliesTheDecoderFMakesToTheSameValueAndPath(t *testing.T) {
	decoderWords(t)
	// The kind field says how to read the value field of the same object.
	pick := NewFunc("pick", func(args ...Value) Value {
		if args[0].(*String).Val == "n" {
			return Field(NewString("value"), DecodeInt)
		}
		return Field(NewString("value"), DecodeString)
	})
	d := Field(NewString("item"), DecodeAndThen(pick, Field(NewString("kind"), DecodeString)))
	if got := decoded(d, dict("item", dict("kind", NewString("n"), "value", NewInt(5)))); got != "Ok(5)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, dict("item", dict("kind", NewString("n"), "value", NewString("x")))); got != "Err(at .item.value: expected Int, found String)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, dict("item", dict("kind", NewInt(1)))); got != "Err(at .item.kind: expected String, found Int)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeAndThenWithAFunctionThatDoesNotMakeADecoderIsADefect(t *testing.T) {
	decoderWords(t)
	notDecoder := NewFunc("f", func(args ...Value) Value { return NewInt(1) })
	d := DecodeAndThen(notDecoder, DecodeInt)
	got := defectAsFailure(func() Value { return Decode(d, NewInt(1)) })
	f, ok := got.(*Failure)
	if !ok || !strings.Contains(f.Message, "decodeAndThen") {
		t.Errorf("gave %v", got)
	}
}

func TestDecodeSucceedIgnoresTheInputAndDecodeFailFails(t *testing.T) {
	decoderWords(t)
	if got := decoded(DecodeSucceed(NewInt(7)), NewString("anything")); got != "Ok(7)" {
		t.Errorf("serve gave %q", got)
	}
	d := Field(NewString("age"), DecodeFail(NewString("too young")))
	if got := decoded(d, dict("age", NewInt(1))); got != "Err(at .age: too young)" {
		t.Errorf("spit gave %q", got)
	}
	if got := decoded(DecodeFail(NewString("no")), NewInt(1)); got != "Err(at the top: no)" {
		t.Errorf("spit at the top gave %q", got)
	}
}

func TestDecodeOneOfTakesTheFirstDecoderThatReads(t *testing.T) {
	decoderWords(t)
	d := DecodeOneOf(NewList(DecodeInt, DecodeString, DecodeSucceed(NewString("never"))))
	if got := decoded(d, NewInt(1)); got != "Ok(1)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, NewString("s")); got != "Ok(s)" {
		t.Errorf("gave %q", got)
	}
}

func TestDecodeOneOfListsEveryFailureWhenNoneReads(t *testing.T) {
	decoderWords(t)
	d := Field(NewString("id"), DecodeOneOf(NewList(DecodeInt, DecodeString)))
	want := "Err(none of 2 decoders matched: (1) at .id: expected Int, found Float; (2) at .id: expected String, found Float)"
	if got := decoded(d, dict("id", NewFloat(1.5))); got != want {
		t.Errorf("gave %q", got)
	}
	if got := decoded(DecodeOneOf(NewList()), NewInt(1)); got != "Err(none of 0 decoders matched)" {
		t.Errorf("an empty list gave %q", got)
	}
}

func TestDecodeOneOfWithAnElementThatIsNoDecoderIsADefect(t *testing.T) {
	decoderWords(t)
	got := defectAsFailure(func() Value { return DecodeOneOf(NewList(DecodeInt, NewInt(1))) })
	if f, ok := got.(*Failure); !ok || !strings.Contains(f.Message, "decodeOneOf") {
		t.Errorf("gave %v", got)
	}
	got = defectAsFailure(func() Value { return DecodeOneOf(NewInt(1)) })
	if f, ok := got.(*Failure); !ok || !strings.Contains(f.Message, "decodeOneOf") {
		t.Errorf("a non-list gave %v", got)
	}
}

// Started green: the decoders already build new values and read in order.
func TestDecodingIsDeterministicAndLeavesTheInputAlone(t *testing.T) {
	decoderWords(t)
	in := dict("xs", NewList(NewInt(1), NewFloat(2), NewInt(3)), "name", NewString("x"))
	before := in.String()
	d := DecodeMap2(joinArgs(), Field(NewString("xs"), DecodeList(DecodeFloat)), Field(NewString("name"), DecodeString))
	first := decoded(d, in)
	for range 50 {
		if got := decoded(d, in); got != first {
			t.Fatalf("gave %q then %q", first, got)
		}
	}
	if in.String() != before {
		t.Errorf("the input became %s, was %s", in, before)
	}
}

// Started green: asDecoder already refuses what is not a decoder.
func TestDecodeWithAValueThatIsNoDecoderIsADefect(t *testing.T) {
	decoderWords(t)
	got := defectAsFailure(func() Value { return Decode(NewInt(1), NewInt(1)) })
	f, ok := got.(*Failure)
	if !ok || !strings.Contains(f.Message, "needs a Decoder, got Int") {
		t.Errorf("gave %v", got)
	}
}

// Started green.
func TestADecoderIsAValueOfItsOwnType(t *testing.T) {
	decoderWords(t)
	if DecodeInt.Type() != "Decoder" || DecodeInt.String() != "<Decoder>" {
		t.Errorf("a decoder is %q of type %q", DecodeInt.String(), DecodeInt.Type())
	}
	UseWords(nil)
	if DecodeInt.String() != "<palate>" {
		t.Errorf("in meow a decoder is %q", DecodeInt.String())
	}
}

// Started green: the words come from the table, and meow's are the default.
func TestMessagesUseTheDefaultWordsWhenNoneAreInstalled(t *testing.T) {
	UseWords(nil)
	d := DecodeList(DecodeDict(DecodeInt))
	in := NewList(dict("a", NewString("x")))
	if got := decoded(d, in); got != "Err(at [0].a: expected int, found string)" {
		t.Errorf("gave %q", got)
	}
	if got := decoded(d, NewMap(nil)); got != "Err(at the top: expected litter, found basket)" {
		t.Errorf("gave %q", got)
	}
}

func TestOptionalFieldReadsAFieldThatMayBeAbsent(t *testing.T) {
	decoderWords(t)
	d := OptionalField(NewString("email"), DecodeString)
	for _, c := range []struct {
		in   Value
		want string
	}{
		{dict(), "Ok(None)"},
		{dict("email", NewUnit()), "Ok(None)"},
		{dict("email", NewString("a@b")), "Ok(Some(a@b))"},
		{dict("email", NewInt(1)), "Err(at .email: expected String, found Int)"},
		{NewList(), "Err(at the top: expected Dict, found List)"},
	} {
		if got := decoded(d, c.in); got != c.want {
			t.Errorf("%v gave %q, want %q", c.in, got, c.want)
		}
	}
}

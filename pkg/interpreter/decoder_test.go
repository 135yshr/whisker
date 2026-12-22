package interpreter

import "testing"

// A decoder constant is a value: reading its name gives the decoder, which can
// be kept in a binding and applied.
func TestADecoderConstantIsAValueInTheInterpreter(t *testing.T) {
	t.Parallel()
	got := run(t, "d := asInt\nprint(d)\nprint(decode(d, 3))\nprint(decode(d, \"x\"))\n")
	want := "<Decoder>\nOk(3)\nErr(at the top: expected Int, found String)\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheInterpreterBuildsAndAppliesDecoders(t *testing.T) {
	t.Parallel()
	got := run(t, `type User struct { name String, age Int, email Option[String] }
userDecoder := decodeMap3(fn(n, a, e) { User(n, a, e) }, field("name", asString), field("age", asInt), optionalField("email", asString))
print(decode(userDecoder, {"name": "Tama", "age": 3}))
print(decode(userDecoder, {"name": "Tama", "age": "x"}))
print(decode(asList(asInt), [1, 2, 3]))
print(decode(decodeOneOf([asInt, asString]), 2.5))
`)
	want := "Ok(User{name: Tama, age: 3, email: None})\n" +
		"Err(at .age: expected Int, found String)\n" +
		"Ok([1, 2, 3])\n" +
		"Err(none of 2 decoders matched: (1) at the top: expected Int, found Float; (2) at the top: expected String, found Float)\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

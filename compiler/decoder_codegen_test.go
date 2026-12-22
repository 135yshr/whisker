package compiler_test

import (
	"strings"
	"testing"
)

func TestADecoderConstantIsReadAsAGoVariable(t *testing.T) {
	t.Parallel()
	code := transpile(t, "d := asInt\nprint(decode(d, 1))\n")
	if !strings.Contains(code, "rt.DecodeInt") {
		t.Errorf("want rt.DecodeInt in:\n%s", code)
	}
	if strings.Contains(code, "BuiltinFunc(") {
		t.Errorf("a decoder constant is a value, not a function:\n%s", code)
	}
	code = transpile(t, "d := asString\nprint(decode(d, \"x\"))\n")
	if !strings.Contains(code, "rt.DecodeString") || !strings.Contains(code, "rt.Decode(") {
		t.Errorf("want rt.DecodeString and rt.Decode in:\n%s", code)
	}
}

func TestADecoderBuilderIsCalledByItsGoFunction(t *testing.T) {
	t.Parallel()
	code := transpile(t, "d := decodeMap3(fn(a, b, c) { a }, asInt, asInt, asInt)\n")
	if !strings.Contains(code, "rt.DecodeMap3(") {
		t.Errorf("want rt.DecodeMap3 in:\n%s", code)
	}
}

func TestADecoderBuilderNamedAsAValueIsAFunction(t *testing.T) {
	t.Parallel()
	code := transpile(t, "ds := map([1, 2], decodeSucceed)\nprint(len(ds))\n")
	if !strings.Contains(code, `rt.BuiltinFunc(`) || !strings.Contains(code, `, 1, func(__a ...rt.Value) rt.Value { return rt.DecodeSucceed(__a[0]) })`) {
		t.Errorf("want decodeSucceed as a function value in:\n%s", code)
	}
}

// Started green: both backends call the same runtime functions, and the
// interpreter reads the same words. The values are written out, not read from
// JSON, because the playground has no Go to read it with.
func TestDecodersGiveTheSameResultsInBothBackends(t *testing.T) {
	t.Parallel()
	const want = `Ok(User{name: Tama, age: 3, email: None})
Err(at .age: expected Int, found String)
Err(at .users[1].name: missing field)
Err(none of 2 decoders matched: (1) at .id: expected Int, found Float; (2) at .id: expected String, found Float)
Ok([1, 2, 3])
Err(at the top: expected Dict, found List)
Err(at .item: only big is known)
`
	const src = `type User struct { name String, age Int, email Option[String] }
user := decodeMap3(fn(n, a, e) { User(n, a, e) }, field("name", asString), field("age", asInt), optionalField("email", asString))
print(decode(user, {"name": "Tama", "age": 3}))
print(decode(user, {"name": "Tama", "age": "x"}))
print(decode(field("users", asList(user)), {"users": [{"name": "A", "age": 1}, {"age": 2}]}))
print(decode(field("id", decodeOneOf([asInt, asString])), {"id": 1.5}))
print(decode(asList(asInt), [1, 2, 3]))
print(decode(asDict(asInt), [1]))
print(decode(field("item", decodeAndThen(fn(k) { if k == "big" { decodeSucceed(1) } else { decodeFail("only big is known") } }, field("kind", asString))), {"item": {"kind": "small"}}))
`
	bin, interp := runBinary(t, src), runInterp(t, src)
	if bin != interp {
		t.Errorf("binary %+v, interpreter %+v", bin, interp)
	}
	if bin.stdout != want {
		t.Errorf("printed\n%s\nwant\n%s", bin.stdout, want)
	}
}

func TestATypedFunctionThatDecodesBuildsAndRuns(t *testing.T) {
	t.Parallel()
	const src = `fn ageOf(v Dynamic) Result[Int, String] {
  decode(field("age", asInt), v)
}

print(ageOf({"age": 3}))
print(ageOf({"age": "x"}))
`
	out := runBinary(t, src)
	if out.stdout != "Ok(3)\nErr(at .age: expected Int, found String)\n" {
		t.Errorf("printed %q (stderr %q)", out.stdout, out.stderr)
	}
}

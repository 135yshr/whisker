package compiler_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestDecoderIsATypeWithOneTypeArgument(t *testing.T) {
	t.Parallel()
	wantNoErrors(t, "fn f(d Decoder[Int]) Int { 1 }\nfn g(d Decoder[List[Int]]) Int { 1 }\nfn h(d Decoder[Option[String]]) Int { 1 }\n")
}

func TestDecoderTakesExactlyOneTypeArgument(t *testing.T) {
	t.Parallel()
	wantError(t, "fn f(d Decoder[Int, Int]) Int { 1 }\n", "Decoder takes 1 type argument(s) but 2 are given")
}

func TestABareDecoderIsADecoderOfWhatIsNotKnown(t *testing.T) {
	t.Parallel()
	wantError(t, "x Decoder := 1\n", "declared as Decoder[Dynamic] but assigned Int")
}

func TestTheScalarDecodersAreDecodersOfTheirType(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"x Int := asInt\n":    "assigned Decoder[Int]",
		"x Int := asFloat\n":  "assigned Decoder[Float]",
		"x Int := asString\n": "assigned Decoder[String]",
		"x Int := asBool\n":   "assigned Decoder[Bool]",
	} {
		wantError(t, src, want)
	}
}

func TestTheDecoderBuildersGiveDecodersOfWhatTheyRead(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"x Int := field(\"age\", asInt)\n":                "assigned Decoder[Int]",
		"x Int := asList(asInt)\n":                        "assigned Decoder[List[Int]]",
		"x Int := asDict(asString)\n":                     "assigned Decoder[Dict[String]]",
		"x Int := optionalField(\"email\", asString)\n":   "assigned Decoder[Option[String]]",
		"x Int := asList(field(\"a\", asList(asBool)))\n": "assigned Decoder[List[List[Bool]]]",
	} {
		wantError(t, src, want)
	}
}

// Arguments stay on one line: a call's arguments are not read over several
// lines yet.
const userDecoderWhisker = `type User struct { name String, age Int, email Option[String] }

userDecoder := decodeMap3(fn(n, a, e) { User(n, a, e) }, field("name", asString), field("age", asInt), optionalField("email", asString))
`

func TestDecodeMap3GivesADecoderOfWhatTheFunctionMakes(t *testing.T) {
	t.Parallel()
	wantError(t, userDecoderWhisker+"x Int := userDecoder\n", "assigned Decoder[User]")
}

func TestDecodeGivesAResultOfWhatTheDecoderReads(t *testing.T) {
	t.Parallel()
	wantNoErrors(t, userDecoderWhisker+"fn load(v Dynamic) Result[User, String] { decode(userDecoder, v) }\n")
	wantError(t, userDecoderWhisker+"r Result[Int, String] := decode(userDecoder, 1)\n", "assigned Result[User, String]")
}

func TestDecodeMapNTakesAFunctionAndNDecoders(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 8; n++ {
		name := "decodeMap"
		if n > 1 {
			name = fmt.Sprintf("decodeMap%d", n)
		}
		params := strings.TrimSuffix(strings.Repeat("p, ", n), ", ")
		decs := strings.TrimSuffix(strings.Repeat("asInt, ", n), ", ")
		wantError(t, fmt.Sprintf("x Int := %s(fn(%s) { \"s\" }, %s)\n", name, params, decs), "assigned Decoder[String]")
		// One decoder short is the wrong count.
		if n > 1 {
			short := strings.TrimSuffix(strings.Repeat("asInt, ", n-1), ", ")
			wantError(t, fmt.Sprintf("x := %s(fn(%s) { 1 }, %s)\n", name, params, short), fmt.Sprintf("%s requires %d argument(s), got %d", name, n+1, n))
		}
	}
	wantError(t, "x := decodeMap9(fn(a) { a }, asInt)\n", "undefined variable decodeMap9")
}

func TestAndThenSucceedFailAndOneOfGiveDecoders(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"x Int := decodeSucceed(3)\n":                                     "assigned Decoder[Int]",
		"x Int := decodeSucceed(\"s\")\n":                                 "assigned Decoder[String]",
		"x Int := decodeFail(\"no\")\n":                                   "assigned Decoder[Dynamic]",
		"x Int := decodeOneOf([asInt, asInt])\n":                          "assigned Decoder[Int]",
		"x Int := decodeAndThen(fn(n) { decodeSucceed(\"s\") }, asInt)\n": "assigned Decoder[String]",
	} {
		wantError(t, src, want)
	}
}

func TestADecoderIsNotCalled(t *testing.T) {
	t.Parallel()
	wantError(t, "x := asInt()\n", "asInt is a decoder, not a function, and cannot be called")
	wantError(t, "x := asInt(3)\n", "asInt is a decoder, not a function, and cannot be called")
}

// Started green: a binding takes a builtin's name over, as it does for any.
func TestAUserBindingNamedLikeADecoderBuiltinTakesItsPlace(t *testing.T) {
	t.Parallel()
	wantNoErrors(t, "fn field(x Int) Int { x + 1 }\ndecode := fn(a, b) { a + b }\nprint(field(1) + decode(1, 2))\n")
	// A name that a binding took is no decoder constant.
	wantNoErrors(t, "fn f(asInt Int) Int { asInt + 1 }\nprint(f(1))\n")
}

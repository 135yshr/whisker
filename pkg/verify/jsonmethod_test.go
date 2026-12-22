package verify_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// jsonMethodLib has types whose UnmarshalJSON or UnmarshalText decodes them,
// and functions that decode the texts jsonMethodInputs into them.
const jsonMethodLib = `package lib

import (
	"encoding/json"
	"errors"
)

var (
	ErrSent = errors.New("sent")
	ErrBad  = errors.New("bad one")
	ErrTwo  = errors.New("bad two")
	ErrText = errors.New("bad text")
)

type In struct{ X int }

// J counts its calls, and keeps the bytes it is given.
type J struct {
	S  string
	N  int
	In In
}

func (j *J) UnmarshalJSON(b []byte) error {
	j.N++
	s := string(b)
	if s == "\"bad\"" {
		return ErrBad
	}
	if s == "\"sent\"" {
		return ErrSent
	}
	if s == "\"two\"" {
		return ErrTwo
	}
	if s == "\"reset\"" {
		*j = J{S: "r"}
		return nil
	}
	if s == "{ \"x\" : 1 }" {
		j.In.X += 10
	}
	j.S = s
	return nil
}

// T keeps the text it is given, but bad.
type T struct{ S string }

func (t *T) UnmarshalText(b []byte) error {
	if string(b) == "bad" {
		return ErrText
	}
	t.S = "<" + string(b) + ">"
	return nil
}

// B has both: UnmarshalJSON is the one called.
type B struct{ S string }

func (x *B) UnmarshalJSON(b []byte) error {
	x.S = "J" + string(b)
	return nil
}

func (x *B) UnmarshalText(b []byte) error {
	x.S = "T" + string(b)
	return nil
}

type S struct {
	A J            ` + "`json:\"a\"`" + `
	P *J           ` + "`json:\"p\"`" + `
	X T            ` + "`json:\"x\"`" + `
	Q *T           ` + "`json:\"q\"`" + `
	L []J          ` + "`json:\"l\"`" + `
	M map[string]J ` + "`json:\"m\"`" + `
	B B            ` + "`json:\"b\"`" + `
	N int          ` + "`json:\"n\"`" + `
}

func pick(i uint8) string {
	in := []string{` + "`INPUTS`" + `}
	return in[int(i)%len(in)]
}

func DecS(i uint8) (S, error) {
	var s S
	err := json.Unmarshal([]byte(pick(i)), &s)
	return s, err
}

func IsSent(i uint8) bool {
	var s S
	err := json.Unmarshal([]byte(pick(i)), &s)
	return err == ErrSent
}

func DecJ(i uint8) (J, error) {
	in := []string{"1", " \"bad\" ", "null", "{ \"x\" : 1 }", "\"sent\"", "[1, 2]", "\"\\u0041\"", "-0.0e+1", "\"reset\"", "{", "1 2"}
	var j J
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &j)
	return j, err
}

func DecT(i uint8) (T, error) {
	in := []string{"\"hi\"", "\"bad\"", "null", "1", "\"a\\u00e9\\n\"", "\"\\ud800\"", "{}", "\"\\\"\""}
	var t T
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &t)
	return t, err
}

func DecL(i uint8) ([]J, error) {
	in := []string{"[1,\"bad\",3]", "null", "[]", "[\"two\",\"two\"]"}
	var xs []J
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &xs)
	return xs, err
}
`

// jsonMethodInputs are the texts DecS and IsSent decode.
var jsonMethodInputs = []string{
	`{"a":1}`, `{"a": {"x" : 1} }`, `{"a":null}`, `{"a":1,"a":2}`, `{"a":"bad","n":5}`,
	`{"n":"x","a":"bad"}`, `{"a":"bad","n":"x"}`, `{"a":"two","a":"two"}`, `{"a":"sent"}`, `{"a":"reset"}`,
	`{"p":null}`, `{"p":3}`, `{"p":1,"p":2}`, `{"p":"bad"}`,
	`{"x":"hi"}`, `{"x":null}`, `{"x":5}`, `{"x":"bad","n":1}`, `{"x":"a\u00e9\n"}`, `{"x":"\ud800"}`,
	`{"q":null}`, `{"q":"z"}`, `{"q":7}`,
	`{"l":[1,null,"bad"]}`, `{"m":{"k":1,"k":2}}`, `{"m":{"x":"bad","y":1}}`,
	`{"b":"x"}`, `{"a":"\u0041"}`, `{"a":-0.0e+1}`, `{"a":[1, 2]}`, `{"a":1,"x":}`, `{"A":7}`,
}

func jsonMethodSource() string {
	qs := make([]string, len(jsonMethodInputs))
	for i, s := range jsonMethodInputs {
		qs[i] = strconv.Quote(s)
	}
	return strings.Replace(jsonMethodLib, "`INPUTS`", strings.Join(qs, ", "), 1)
}

// Unmarshal agrees with Go 1.27's encoding/json where a method decodes:
// what UnmarshalJSON is given and when, what UnmarshalText is given, the
// error a method gives kept as it is, and decoding going on past it.
func TestJSONMethodsDecodeAsGoDoes(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": jsonMethodSource()}, "lib.DecS", "lib.IsSent", "lib.DecJ", "lib.DecT", "lib.DecL")
	for _, f := range funcs {
		if f.Pkg == "encoding/json" || f.Name == "pick" || f.Recv != nil {
			continue
		}
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			count := verify.DefaultGoCases
			switch f.Name {
			case "DecS", "IsSent":
				count = casesPickingAll(t, 121, len(jsonMethodInputs))
			}
			m, err := verify.DiffGoWithin(f, run, z3, 121, count, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

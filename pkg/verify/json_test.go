package verify_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

const jsonLib = `package lib

import (
	"encoding/json"
	"errors"
)

type Item struct {
	Name string ` + "`json:\"name\"`" + `
	Qty  int    ` + "`json:\"qty,omitempty\"`" + `
}

type Order struct {
	ID       string ` + "`json:\"id\"`" + `
	Amount   int    ` + "`json:\"amount\"`" + `
	Items    []Item ` + "`json:\"items\"`" + `
	Memo     string ` + "`json:\"memo,omitempty\"`" + `
	Internal string ` + "`json:\"-\"`" + `
	Flag     bool   ` + "`json:\",string\"`" + `
	N        uint8
	K        int16  ` + "`json:\"k,string,omitempty\"`" + `
	Tags     []string
	hidden   int
}

func Enc(o Order) (string, error) {
	b, err := json.Marshal(o)
	return string(b), err
}

// Small is what Ind writes: the model of indenting is compared with Go on
// many texts in TestTheJSONIndentIsGos, and here only through MarshalIndent,
// on a value z3 works out quickly.
type Small struct {
	A string ` + "`json:\"a\"`" + `
	B []int  ` + "`json:\"b,omitempty\"`" + `
	C bool
}

func Ind(o Small, p, i string) string {
	b, _ := json.MarshalIndent(o, p, i)
	return string(b)
}

func Val(s string) bool { return json.Valid([]byte(s)) }

type Token struct{ V string }

func (t Token) MarshalJSON() ([]byte, error) { return []byte("\"***\""), nil }

var errEmpty = errors.New("empty")

type Raw struct{ S string }

func (r Raw) MarshalJSON() ([]byte, error) {
	if r.S == "" {
		return []byte(""), errEmpty
	}
	return []byte(r.S), nil
}

type Text struct{ S string }

func (x Text) MarshalText() ([]byte, error) { return []byte(x.S), nil }

type W struct {
	T  Token
	R  Raw
	L  []Raw ` + "`json:\"l\"`" + `
	X  Text
}

// Q has strings with the tag option string: written as JSON, then as a
// string, and read back strictly.
type Q struct {
	S string ` + "`json:\"s,string\"`" + `
	O string ` + "`json:\"o,omitempty,string\"`" + `
}

func EncQ(q Q) (string, error) {
	b, err := json.Marshal(q)
	return string(b), err
}

// A has arrays: written as JSON arrays, never null, and read element by
// element into what each holds.
type A struct {
	X [3]int   ` + "`json:\"x\"`" + `
	E [0]int   ` + "`json:\"e,omitempty\"`" + `
	Z [2]bool  ` + "`json:\"z,omitempty\"`" + `
	I [2]Item  ` + "`json:\"i\"`" + `
	B [2]uint8 ` + "`json:\"b\"`" + `
	S [1]string
}

func EncA(a A) (string, error) {
	b, err := json.Marshal(a)
	return string(b), err
}

// Ptrs has pointers: null when nil, left out by omitempty only then, and read
// into a value made where they are nil, or made nil by null.
type Ptrs struct {
	N *int    ` + "`json:\"n\"`" + `
	S *string ` + "`json:\"s,omitempty\"`" + `
	I *Item   ` + "`json:\"i\"`" + `
	B *bool   ` + "`json:\"b,omitempty\"`" + `
	U *uint8
	L []*Item ` + "`json:\"l\"`" + `
}

func EncP(p Ptrs) (string, error) {
	b, err := json.Marshal(p)
	return string(b), err
}

func EncPtr(p *Item) (string, error) {
	b, err := json.Marshal(p)
	return string(b), err
}

// Maps has maps: null when nil, left out by omitempty when empty, written
// in the order of their keys' bytes, and read into member by member.
type Maps struct {
	M map[string]int              ` + "`json:\"m\"`" + `
	E map[string]bool             ` + "`json:\"e,omitempty\"`" + `
	I map[string]Item             ` + "`json:\"i\"`" + `
	P map[string]*Item            ` + "`json:\"p,omitempty\"`" + `
	N map[string]map[string]uint8 ` + "`json:\"n\"`" + `
}

func EncM(m Maps) (string, error) {
	b, err := json.Marshal(m)
	return string(b), err
}

func IndM(m Maps) (string, error) {
	b, err := json.MarshalIndent(m, ">", "  ")
	return string(b), err
}

func EncMap(m map[string]string) (string, error) {
	b, err := json.Marshal(m)
	return string(b), err
}

func EncMR(m map[string]Raw) (string, error) {
	b, err := json.Marshal(m)
	return string(b), err
}

func EncW(w W) (string, error) {
	b, err := json.Marshal(w)
	return string(b), err
}
`

// Marshal, MarshalIndent and Valid agree with Go 1.27's encoding/json on
// values and texts of every kind.
func TestTheJSONModelsAgreeWithGo(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": jsonLib}, "lib.Val", "lib.Enc", "lib.Ind", "lib.EncW", "lib.EncQ", "lib.EncA", "lib.EncP", "lib.EncPtr", "lib.EncM", "lib.IndM", "lib.EncMap", "lib.EncMR")
	for _, f := range funcs {
		if f.Pkg == "encoding/json" {
			continue
		}
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 121, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// jsonInputs are texts Unmarshal is given: of every kind of value into every
// kind of field, with keys in other cases, keys twice, slices decoded into
// twice, errors of type, range and syntax, and invalid UTF-8.
var jsonInputs = []string{
	`{"id":"a","amount":5,"items":[{"name":"x","qty":2}],"memo":"m","Flag":"true","N":7,"k":"-3","Tags":["p","q"]}`,
	`{"ID":"case","AMOUNT":1,"Items":[{"NAME":"y"}],"fLaG":"false","n":3,"K":"4","tags":[]}`,
	`{"id":"a","id":"b"}`,
	`{"items":[{"name":"a","qty":1},{"name":"b","qty":2}],"items":[{"qty":9}]}`,
	`{"items":[{"name":"a","qty":1},{"name":"b","qty":2}],"items":[{"qty":9}],"items":[{},{},{}]}`,
	`{"items":[{"name":"a"},{"name":"b"}],"items":[],"items":[{"qty":1},{}]}`,
	`{"items":[{"name":"a"},{"name":"b"}],"items":null,"items":[{"qty":1},{}]}`,
	`{"Tags":["a","b"],"Tags":[null]}`,
	`{"Tags":["a","b"],"Tags":[null,null,null]}`,
	`{"Tags":["a"],"Tags":null}`,
	`{"amount":1.5}`, `{"amount":1e2}`, `{"amount":-0}`, `{"amount":"5"}`, `{"amount":true}`,
	`{"amount":99999999999999999999}`, `{"amount":-9223372036854775808}`, `{"amount":9223372036854775808}`,
	`{"N":255}`, `{"N":256}`, `{"N":-1}`, `{"N":"7"}`, `{"N":null}`,
	`{"k":5}`, `{"k":"abc"}`, `{"k":"null"}`, `{"k":"+0012"}`, `{"k":"40000"}`, `{"k":"-32768"}`, `{"k":"-32769"}`, `{"k":""}`, `{"k":"1"}`, `{"k":[1]}`,
	`{"Flag":true}`, `{"Flag":"maybe"}`, `{"Flag":"null"}`, `{"Flag":"true"}`, `{"Flag":"trüe"}`, `{"Flag":null}`, `{"Flag":{}}`,
	`{"id":5}`, `{"id":"x","id":null}`, `{"id":[1,2]}`, `{"id":{"a":1}}`, `{"id":false}`,
	`{"items":{"name":"a"}}`, `{"items":[1,{"name":"z"}]}`, `{"items":[{"qty":"1"}]}`, `{"items":[{"qty":1},{"qty":[]}]}`, `{"items":"x"}`,
	`{"unknown":{"a":[1,2,{"b":null}]},"id":"after"}`,
	`{"amount":"x","id":5}`,
	` { "id" : "w" , "amount" : -0 , "Tags" : [ "a" , "b" ] } `,
	`[1,2]`, `"str"`, `null`, `5`, `true`, `{}`, `[]`,
	`{"id":}`, `{"id":"a",}`, ``, `{"id":"a"} x`, `{"id":"a"`, `{"id" "a"}`, `{"id":"\x"}`, `{"id":tru}`, `{"amount":01}`,
	"{\"id\":\"\xff\"}", "{\"\xff\":1,\"id\":\"v\"}", "{\"items\":[{\"\xffname\":\"q\"}],\"Tags\":[\"\xc3\"]}",
	`{"K":"7"}`, `{"ſd":"long s"}`, `{"Ⅰd":"no"}`, `{"i_d":"no"}`,
	`{"memo":"\ud800"}`, `{"memo":"é\n<>😀"}`, `{"memo":"\ud800A"}`,
	`{"x":[[[[[[]]]]]],"id":"d"}`,
	`{"Tags":"a"}`, `{"Tags":[1]}`, `{"Tags":["a",2,"c",{}]}`,
	`{"items":[{"name":"a"}],"items":[{"name":"b","qty":3},{"name":"c"}]}`,
	`{"hidden":5,"Internal":"x","-":"y"}`,
}

// jsonQuotedInputs are texts DecQ reads: a string's bytes that are, or are
// not, a JSON string, with escapes and surrogates good and bad, cut short,
// with bytes after, and null outside and inside, bare and quoted, after a
// value that null leaves as it is: Go 1.27.0 and Go 1.27.1 differ there (see
// goreader.JSONField), and the comparison is with the Go that runs it.
var jsonQuotedInputs = []string{
	`{"s":"\"x\""}`, `{"s":"null"}`, `{"s":"\"y\"","s":"\"null\""}`, `{"s":"\"y\"","s":"\"nul\\u006c\""}`, `{"s":"\"y\"","s":null,"o":"\"\""}`, `{"o":""}`,
	`{"s":"\"y\"","s":"\"\\ud800\""}`, `{"s":"\"y\"","s":"x","o":"\"z\""}`,
	`{"s":" \"x\""}`, `{"s":"\"x\" "}`, `{"s":"\"x\"\n"}`, `{"s":"nul"}`, `{"s":""}`, `{"s":"\""}`, `{"s":"\"ab\\"}`,
	`{"s":"\"\\u00e9\\/\\u0001\""}`, `{"s":"\"\\ud800\\udc00\\uD83D\\uDE00\""}`, `{"s":"\"\\ud800\""}`, `{"s":"\"\\udc00\""}`,
	`{"s":"\"\\ud800\\u0041\""}`, `{"s":"\"\\ud800x\""}`, `{"s":"\"\\ud800\\ud800\\udc00\""}`, `{"s":"\"\\ud800\\ud800\""}`,
	`{"s":"\"\\ud800\\ud800\\ud800\\udc00x"}`, `{"s":"\"\\ud800\\ud8"}`, `{"s":"\"\\ud800\\uDc"}`, `{"s":"\"\\ud800\\ude0x"}`,
	`{"s":"\"\\ud800\\u12\""}`, `{"s":"\"\\ud800\\u"}`, `{"s":"\"\\ud800\\"}`, `{"s":"\"\\ud800\\t\""}`, `{"s":"\"\\ud800\"x"}`,
	"{\"s\":\"\\\"\\\\ud800`\\\"\"}", "{\"s\":\"\\\"\\\\u`\\\"\"}",
	`{"s":"\"\\u12\""}`, `{"s":"\"\\u12g4\""}`, `{"s":"\"\\q\""}`, `{"s":"\"\u0001\""}`, `{"s":"\"é\"x"}`, `{"s":"\"x\"é"}`, `{"s":"é"}`, `{"s":"\u2028"}`,
	`{"s":"\"x\"\"y\""}`, `{"s":"\\u0022x\\u0022"}`, "{\"s\":\"\\\"\xff\\\"\"}", "{\"s\":\"\\\"\xe2\x82\\\"\"}", `{"s":"\"\ud800\""}`,
	`{"s":5}`, `{"s":true}`, `{"s":["x"]}`, `{"s":{}}`, `{"s":"x","o":"y"}`, `{"o":"\"a<\\u003e\"","s":"\"b\""}`,
	`{"s":"\"y\"","s":"null"}`, `{"s":"\"y\"","s":"nul\\u006c"}`, `{"s":" null"}`, `{"s":"null "}`, `{"s":"nullx"}`, `{"o":"\"z\"","o":"null"}`,
}

// jsonArrayInputs are texts DecA reads: arrays shorter and longer than the
// field, null, elements of the wrong kind past the end and within, and an
// array read twice, which Go merges into the one it holds.
var jsonArrayInputs = []string{
	`{"x":[1,2]}`, `{"x":[1,2,3,4]}`, `{"x":null}`, `{"x":[1,"a",3]}`, `{"x":[1,2,3,"q"]}`, `{"x":{}}`, `{"x":"s"}`, `{"x":[]}`,
	`{"i":[{"name":"a"}]}`, `{"i":[{"name":"a"},{"qty":2},{"name":"c"}]}`, `{"i":[{"name":"p"}],"i":[{"qty":6}]}`,
	`{"i":[{"name":"p"},{"name":"q"}],"i":[{"qty":6}]}`, `{"x":[1,2,3],"x":[9]}`, `{"x":[1,2,3],"x":null}`, `{"i":[{"qty":5},{"qty":7}],"i":[null]}`,
	`{"x":[1,2,3],"x":[null,8]}`, `{"x":[1,2,3,[1,{"a":[]}]]}`, `{"x":[1,2,3,4x]}`, `{"e":[1]}`, `{"e":[]}`, `{"i":[1]}`,
	`{"x":[999999999999999999999]}`, `{"b":[255,256]}`, `{"b":[1,-1]}`, `{"S":["é"],"z":[true]}`, `{"z":[false,true,"x"],"x":[ 4 , 5 ]}`,
}

// jsonPointerInputs are texts DecPt reads: values and null into pointers,
// nil and not, read twice (null between makes a new one), of the wrong kind
// (which still makes one), and out of range.
var jsonPointerInputs = []string{
	`{"n":5}`, `{"n":null}`, `{"n":5,"n":null}`, `{"i":{"name":"a"},"i":{"qty":2}}`, `{"i":{"name":"a"},"i":null,"i":{"qty":2}}`,
	`{"n":"x"}`, `{"i":{"qty":"x"}}`, `{"s":"q","b":true}`, `{"i":5}`, `{"n":1.5}`, `{"U":300}`, `{"U":7,"s":null}`, `{"i":[]}`,
	`{"b":"true"}`, `{}`, `null`, `{"s":"\u00e9","n":-0}`, `{"i":{"name":"x","qty":1},"i":{"name":null}}`,
	`{"l":[{"name":"a"},null]}`, `{"l":[null,{"qty":3}],"l":[{"name":"b"}]}`, `{"l":[{"name":"a"},{"name":"b"}],"l":[{"qty":1}]}`, `{"l":[5]}`, `{"l":null}`,
}

// jsonMapInputs are texts DecM reads: members put into maps, nil and not,
// read twice (a key again replaces its value, decoded from a zero value),
// keys that escape or are not valid UTF-8, of the wrong kind, and null.
var jsonMapInputs = []string{
	`{"m":{"a":1,"b":2}}`, `{"m":{}}`, `{"m":null}`, `{"m":{"a":1},"m":{"b":2}}`, `{"m":{"a":1},"m":null}`, `{"m":{"a":1,"a":2}}`,
	`{"m":{"a":"x","b":2}}`, `{"m":[1]}`, `{"m":5}`, `{"m":{"a":1.5}}`, `{"m":{"a":null}}`, `{"m":{"a":1},"m":{"a":null}}`,
	`{"i":{"k":{"name":"x"},"k":{"qty":2}}}`, `{"i":{"k":{"qty":"s"}}}`, `{"i":{"7":{"qty":"s"}}}`, `{"i":{"a/b~c":{"qty":"s"}}}`,
	`{"p":{"k":null,"j":{"qty":3}}}`, `{"p":{"k":{"name":"a"}},"p":{"k":{"qty":1}}}`, `{"n":{"a":{"b":1},"a":{"c":2}}}`, `{"n":{"a":{"b":300}}}`,
	"{\"m\":{\"\xff\":1,\"\\u00e9\":2,\"\":3}}", `{"m":{"\ud800":1}}`, `{"e":{"t":true,"f":"x"}}`, `{"M":{"a":1}}`, `null`, `{}`, `{"m":{"a" : 1 , "b":2 }}`,
}

// jsonDecLib is a module that decodes jsonInputs, cut short and with a text
// put in.
func jsonDecLib() string {
	var b strings.Builder
	b.WriteString(jsonLib)
	b.WriteString("\nfunc pick(i uint8) string {\n\tin := []string{\n")
	for _, s := range jsonInputs {
		fmt.Fprintf(&b, "\t\t%s,\n", strconv.Quote(s))
	}
	b.WriteString(`	}
	return in[int(i)%len(in)]
}

func Dec(i uint8) (Order, error) {
	var o Order
	err := json.Unmarshal([]byte(pick(i)), &o)
	return o, err
}

func DecCut(i, j uint8) (Order, error) {
	s := pick(i)
	n := int(j) % (len(s) + 1)
	var o Order
	err := json.Unmarshal([]byte(s[:n]), &o)
	return o, err
}

func DecIns(i, j uint8, r string) (Order, error) {
	s := pick(i)
	n := int(j) % (len(s) + 1)
	var o Order
	err := json.Unmarshal([]byte(s[:n]+r+s[n:]), &o)
	return o, err
}

func DecItems(i uint8) ([]Item, error) {
	in := []string{"[{\"name\":\"a\"}]", "[]", "null", "[1]", "[{\"qty\":\"2\"}]", "{}", "[{},{}]"}
	var xs []Item
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &xs)
	return xs, err
}

// DecBack writes again the slice it reads: Go keeps whether it is nil.
func DecBack(i uint8) string {
	in := []string{"[]", "null", "[1,2]", "[", "x", "{}"}
	var xs []int
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &xs)
	b, _ := json.Marshal(xs)
	if err != nil {
		return "error " + string(b)
	}
	return string(b)
}

func DecInt(i uint8) (int8, error) {
	in := []string{"5", "-129", "\"5\"", "null", "[1]", "127", "-128", "1.0", " 3 "}
	var n int8
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &n)
	return n, err
}

func RT(o Order) (Order, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return Order{}, err
	}
	var p Order
	err = json.Unmarshal(b, &p)
	return p, err
}

type P struct {
	A int   ` + "`json:\"a/b~c\"`" + `
	B []int ` + "`json:\"x.1\"`" + `
}

func DecP(i uint8) (P, error) {
	in := []string{"{\"a/b~c\":\"s\"}", "{\"A/B~C\":true}", "{\"x.1\":[\"q\"]}", "{\"x.1\":\"q\"}", "{\"X.1\":[1,2],\"x.1\":[3]}", "{\"a/b~c\":7}"}
	var p P
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &p)
	return p, err
}

func RTQ(q Q) (Q, error) {
	b, _ := json.Marshal(q)
	var p Q
	err := json.Unmarshal(b, &p)
	return p, err
}

func DecQ(i uint8) (Q, error) {
	in := []string{` + "`" + `QINPUTS` + "`" + `}
	var p Q
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &p)
	return p, err
}

func RTA(a A) (A, error) {
	b, _ := json.Marshal(a)
	var p A
	err := json.Unmarshal(b, &p)
	return p, err
}

func DecA(i uint8) (A, error) {
	in := []string{` + "`" + `AINPUTS` + "`" + `}
	var p A
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &p)
	return p, err
}

func RTP(p Ptrs) (Ptrs, error) {
	b, _ := json.Marshal(p)
	var q Ptrs
	err := json.Unmarshal(b, &q)
	return q, err
}

func DecPt(i uint8) (Ptrs, error) {
	in := []string{` + "`" + `PINPUTS` + "`" + `}
	var p Ptrs
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &p)
	return p, err
}

func RTM(m Maps) (Maps, error) {
	b, _ := json.Marshal(m)
	var q Maps
	err := json.Unmarshal(b, &q)
	return q, err
}

func DecM(i uint8) (Maps, error) {
	in := []string{` + "`" + `MINPUTS` + "`" + `}
	var m Maps
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &m)
	return m, err
}

func DecMap(i uint8) (map[string]int, error) {
	in := []string{"null", "{\"a\":1}", "5", "{\"7\":\"x\"}", "{\"b\":2,\"a\":1} ", "{}", "[]"}
	var m map[string]int
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &m)
	return m, err
}

func DecPtr(i uint8) (*Item, error) {
	in := []string{"null", "{\"name\":\"a\"}", "5", "{\"qty\":\"x\"}", "{\"name\":\"a\"} ", "{}"}
	var p *Item
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &p)
	return p, err
}

func DecArr(i uint8) ([2]int, error) {
	in := []string{"[1,\"x\",3]", "null", "[5]", "[1,2,3]", "{}", "[]", "[ 7 , 8 ]", "[1,[2],{\"a\":3}]"}
	var a [2]int
	err := json.Unmarshal([]byte(in[int(i)%len(in)]), &a)
	return a, err
}

func EncTags(xs []string) (string, error) {
	b, err := json.Marshal(xs)
	return string(b), err
}
`)
	qs := make([]string, len(jsonQuotedInputs))
	for i, q := range jsonQuotedInputs {
		qs[i] = strconv.Quote(q)
	}
	as := make([]string, len(jsonArrayInputs))
	for i, a := range jsonArrayInputs {
		as[i] = strconv.Quote(a)
	}
	ps := make([]string, len(jsonPointerInputs))
	for i, a := range jsonPointerInputs {
		ps[i] = strconv.Quote(a)
	}
	out := strings.Replace(b.String(), "`QINPUTS`", strings.Join(qs, ", "), 1)
	out = strings.Replace(out, "`PINPUTS`", strings.Join(ps, ", "), 1)
	ms := make([]string, len(jsonMapInputs))
	for i, a := range jsonMapInputs {
		ms[i] = strconv.Quote(a)
	}
	out = strings.Replace(out, "`MINPUTS`", strings.Join(ms, ", "), 1)
	return strings.Replace(out, "`AINPUTS`", strings.Join(as, ", "), 1)
}

// Unmarshal agrees with Go 1.27's encoding/json: values written, partly on
// an error, and messages.
func TestTheJSONDecoderAgreesWithGo(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": jsonDecLib()}, "lib.Dec", "lib.DecP", "lib.DecItems", "lib.DecBack", "lib.DecInt", "lib.EncTags", "lib.RT", "lib.DecCut", "lib.DecIns", "lib.DecQ", "lib.RTQ", "lib.DecA", "lib.RTA", "lib.DecArr", "lib.RTP", "lib.DecPt", "lib.DecPtr", "lib.RTM", "lib.DecM", "lib.DecMap")
	for _, f := range funcs {
		if f.Pkg == "encoding/json" || f.Name == "pick" {
			continue
		}
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			count := verify.DefaultGoCases
			switch f.Name {
			case "Dec":
				count = casesPickingAll(t, 121, len(jsonInputs))
			case "DecQ":
				count = casesPickingAll(t, 121, len(jsonQuotedInputs))
			case "DecA":
				count = casesPickingAll(t, 121, len(jsonArrayInputs))
			case "DecPt":
				count = casesPickingAll(t, 121, len(jsonPointerInputs))
			case "DecM":
				count = casesPickingAll(t, 121, len(jsonMapInputs))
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

// casesPickingAll is how many cases DiffGo, with the seed, draws of a function
// of one uint8 before every index modulo n has been drawn: the cases it
// draws are the same, each argument from its own edge.
func casesPickingAll(t *testing.T, seed uint64, n int) int {
	t.Helper()
	g := rttesting.WidthGen(8, false)
	r := rttesting.NewRand(seed)
	seen := map[int64]bool{}
	for i := 0; i < 10000; i++ {
		v, ok := g.Generate(r, i).(*rt.Int)
		if !ok {
			t.Fatalf("a uint8 generated as %T", g.Generate(r, i))
		}
		seen[v.Val%int64(n)] = true
		if len(seen) == n {
			return max(i+1, verify.DefaultGoCases)
		}
	}
	t.Fatalf("10000 cases do not pick each of %d inputs", n)
	return 0
}

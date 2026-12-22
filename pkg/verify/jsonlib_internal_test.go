package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/goreader"
)

// jbLit is the bytes of s as a JB.
func jbLit(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "(jcons %d ", s[i])
	}
	b.WriteString("jnil")
	b.WriteString(strings.Repeat(")", len(s)))
	return b.String()
}

// evalJSON asks z3 for the values of terms over the library, each a String.
func evalJSON(t *testing.T, terms []string) []string {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	var script strings.Builder
	for _, d := range jsonTestDatatypes() {
		script.WriteString(d + "\n")
	}
	for _, d := range jsonLibrary() {
		script.WriteString(d + "\n")
	}
	script.WriteString("(check-sat)\n")
	for _, term := range terms {
		fmt.Fprintf(&script, "(eval %s)\n", term)
	}
	cmd := exec.Command(z3, "-in", "-T:300", "rlimit=0")
	cmd.Stdin = strings.NewReader(script.String())
	out, err := cmd.CombinedOutput()
	answers := readSexps(string(out))
	if err != nil || len(answers) != len(terms)+1 || answers[0].atom != "sat" {
		t.Fatalf("z3 answered %v:\n%s", err, firstLines(string(out), 8))
	}
	var got []string
	for i, a := range answers[1:] {
		s, ok := stringValue(a)
		if !ok {
			t.Fatalf("%.80s: z3 answered %.200v", terms[i], a)
		}
		got = append(got, s)
	}
	return got
}

// jsonSamples are JSON texts, valid and not: every state of the scanner,
// with what may follow it and what may not.
var jsonSamples = []string{
	``, ` `, `1`, ` 1 `, `-`, `-0`, `-01`, `01`, `0.`, `0.5`, `1e`, `1e+`, `1E-5`, `1.5e3x`, `1x`, `-x`, `00`,
	`"`, `""`, `"a`, `"\`, `"\x"`, `"\u12"`, `"\u12g4"`, `"\u1234"`, `"\ud800"`, "\"\x01\"", "\"\x7f\"", "\"\xff\"",
	`"\/\b\f\n\r\t\\\""`, `true`, `tru`, `trux`, `false`, `fals`, `falsy`, `null`, `nul`, `nulL`, `nil`,
	`[`, `[]`, `[ ]`, `[1`, `[1,`, `[1,]`, `[1 2]`, `[1,2]`, `]`, `[}`, `{`, `{}`, `{ }`, `{"a"`, `{"a":`,
	`{"a":1`, `{"a":1,`, `{"a":1,}`, `{"a" 1}`, `{1:1}`, `{"a":1}`, `{"a":1 "b":2}`, `{"a":[1,{"b":null}]}`,
	`{"a":1}}`, `[1]]`, `1 2`, `"a" "b"`, "\t\n\r 1 \n", "1\x00", `[1,,2]`, `{,}`, `[-]`, `{"a":-}`,
	`'a'`, `"é"`, "\"\xe2\x80\xa8\"", `[true,false,null]`, `{"":""}`, `{"a":{"b":{"c":[]}}}`, "\xef\xbb\xbf1",
	`+1`, `.5`, `1.e5`, `1e5.0`, `[1e]`, `{"a":tru}`, `["a\u"]`, `[[[[]]]]`, `[[[[]]]`, `{"a":"b"`,
}

// checkValidMessage is what Unmarshal says of the syntax of data: "" when it
// is JSON.
func checkValidMessage(data []byte) string {
	var v any
	err := json.Unmarshal(data, &v)
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return se.Error()
	}
	if err != nil {
		return "unexpected: " + err.Error()
	}
	return ""
}

func mutate(s string, rng *rand.Rand) string {
	b := []byte(s)
	chars := []byte("{}[],:\"\\ 01-.eEtfnulrsa\x00\xff\t")
	switch rng.Intn(3) {
	case 0:
		if len(b) > 0 {
			b[rng.Intn(len(b))] = chars[rng.Intn(len(chars))]
		}
	case 1:
		i := rng.Intn(len(b) + 1)
		b = append(b[:i], append([]byte{chars[rng.Intn(len(chars))]}, b[i:]...)...)
	case 2:
		if len(b) > 0 {
			i := rng.Intn(len(b))
			b = append(b[:i], b[i+1:]...)
		}
	}
	return string(b)
}

func TestTheJSONScannerIsGos(t *testing.T) {
	t.Parallel()
	inputs := append([]string{}, jsonSamples...)
	rng := rand.New(rand.NewSource(121))
	for range 300 {
		inputs = append(inputs, mutate(jsonSamples[rng.Intn(len(jsonSamples))], rng))
	}
	var terms []string
	for _, s := range inputs {
		terms = append(terms, fmt.Sprintf("(j_check %s)", jbLit(s)))
	}
	// Deep nesting, to the depth jsontext allows and past it: the model is
	// given the last levels, at the depth they are at.
	const skipped = jsonMaxDepth - 10
	for _, deep := range []string{"[]", "[[]]", "{}", `{"a":[]}`, "[[", `[{"a":[{"b":{}}]}]`} {
		open := strings.Count(deep, "[") + strings.Count(deep, "{")
		for _, n := range []int{8, 9, 10, 11} {
			if open+n < 10 {
				continue
			}
			s := strings.Repeat("[", n) + deep + strings.Repeat("]", n)
			inputs = append(inputs, strings.Repeat("[", skipped)+s+strings.Repeat("]", skipped))
			terms = append(terms, fmt.Sprintf("(j_checkd %s %d)", jbLit(s), skipped+1))
		}
	}
	got := evalJSON(t, terms)
	for i, s := range inputs {
		if want := checkValidMessage([]byte(s)); got[i] != want {
			t.Errorf("%.40q: Go says %q, the model %q", s, want, got[i])
		}
		if (got[i] == "") != json.Valid([]byte(s)) {
			t.Errorf("%.40q: Valid is %v", s, json.Valid([]byte(s)))
		}
	}
}

// jsonStrings are strings to escape and read back.
var jsonStrings = []string{
	"", "a", "\"\\/", "\b\f\n\r\t\x00\x1f\x7f", "<a href='x'>&amp;</a>", "é日本🙂", "\xff", "a\xc3", "\xed\xa0\x80",
	"\xe2\x80\xa8\xe2\x80\xa9", "\xe2\x80\xa7\xe2\x80\xaa", "\xf4\x90\x80\x80", "\xc0\xaf", "\ufffd", "x\xe2\x80",
}

func TestTheJSONEscapeIsGos(t *testing.T) {
	t.Parallel()
	inputs := append([]string{}, jsonStrings...)
	rng := rand.New(rand.NewSource(7))
	for range 100 {
		inputs = append(inputs, mutate(jsonStrings[rng.Intn(len(jsonStrings))], rng))
	}
	var terms []string
	for _, s := range inputs {
		terms = append(terms, fmt.Sprintf("(j_str (j_esc %s true jnil))", jbLit(s)), fmt.Sprintf("(j_str (j_esc %s false jnil))", jbLit(s)))
	}
	got := evalJSON(t, terms)
	for i, s := range inputs {
		html, _ := json.Marshal(s)
		var plain bytes.Buffer
		enc := json.NewEncoder(&plain)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s)
		if want := string(html[1 : len(html)-1]); got[2*i] != want {
			t.Errorf("%q escaped for HTML: Go %q, the model %q", s, want, got[2*i])
		}
		if p := plain.String(); got[2*i+1] != p[1:len(p)-2] {
			t.Errorf("%q escaped: Go %q, the model %q", s, p[1:len(p)-2], got[2*i+1])
		}
	}
}

func TestTheJSONUnquoteIsGos(t *testing.T) {
	t.Parallel()
	inputs := []string{`""`, `"a"`, `"\"\\\/\b\f\n\r\t"`, `"\u0041\u00e9\u65e5"`, `"\ud83d\ude00"`, `"\ud83d"`, `"\ude00x"`,
		`"\ud83d\u0041"`, `"\ud83dx"`, "\"\xff\"", "\"a\xc3\"", "\"\xed\xa0\x80\"", `"\u0000"`, "\"é\"", `"\'"`}
	for _, s := range jsonStrings {
		b, _ := json.Marshal(s)
		inputs = append(inputs, string(b))
	}
	var terms []string
	for _, s := range inputs {
		terms = append(terms, fmt.Sprintf("(let ((r (j_uq (jtl %s)))) (ite (jp_ok r) (str.++ \"ok:\" (j_str (jp_v r)) \"|\" (j_str (jp_rest r))) \"bad\"))", jbLit(s+"]")))
	}
	got := evalJSON(t, terms)
	for i, s := range inputs {
		var v string
		err := json.Unmarshal([]byte(s), &v)
		want := "ok:" + v + "|]"
		if err != nil {
			want = "bad (" + err.Error() + ")"
		}
		if got[i] != want && (err == nil || got[i] != "bad") {
			t.Errorf("%q: Go %q, the model %q", s, want, got[i])
		}
	}
}

func TestTheJSONNumbersAreGos(t *testing.T) {
	t.Parallel()
	inputs := []string{"0", "-0", "1", "-1", "123", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
		"-9223372036854775809", "18446744073709551615", "18446744073709551616", "1.5", "1e3", "-", "+1", "01"}
	var terms []string
	for _, s := range inputs {
		terms = append(terms,
			fmt.Sprintf("(let ((r (j_pint %s))) (ite (jn_ok r) (j_str (j_itoa (jn_v r) jnil)) \"bad\"))", jbLit(s)),
			fmt.Sprintf("(let ((r (j_puint %s))) (ite (jn_ok r) (j_str (j_utoa (jn_v r) jnil)) \"bad\"))", jbLit(s)))
	}
	got := evalJSON(t, terms)
	for i, s := range inputs {
		want := "bad"
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			want = strconv.FormatInt(n, 10)
		}
		if got[2*i] != want {
			t.Errorf("ParseInt(%q): Go %q, the model %q", s, want, got[2*i])
		}
		want = "bad"
		if n, err := strconv.ParseUint(s, 10, 64); err == nil {
			want = strconv.FormatUint(n, 10)
		}
		if got[2*i+1] != want {
			t.Errorf("ParseUint(%q): Go %q, the model %q", s, want, got[2*i+1])
		}
	}
}

// rawJSON is MarshalJSON's output, as is.
type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

// What WriteValue makes of what a MarshalJSON method gives is what Marshal
// writes, or the message of the error it gives.
func TestTheJSONWriteValueIsGos(t *testing.T) {
	t.Parallel()
	inputs := append([]string{}, jsonSamples...)
	inputs = append(inputs, `{"a" : [ 1 , 2 ] , "b<>&" : "\u2028`+"\xe2\x80\xa8 \xff\xe2\xe2\x80\xa9"+`" }`, "[ ]", "{ }", `[[],{},[{}]]`, `{"a":{}}`, `["x",]`, `[1 2]`, `{"a" 1}`, `{"a":1 "b"}`, `{1:2}`)
	rng := rand.New(rand.NewSource(5))
	for range 200 {
		inputs = append(inputs, mutate(inputs[rng.Intn(len(inputs))], rng))
	}
	var terms []string
	for _, s := range inputs {
		terms = append(terms, fmt.Sprintf("(let ((r (j_wv %s 1))) (str.++ (j_str (jw_out r)) \"|\" (jw_err r)))", jbLit(s)))
	}
	got := evalJSON(t, terms)
	const prefix = "json: error calling MarshalJSON for type *verify.rawJSON: "
	for i, s := range inputs {
		b, err := json.Marshal(rawJSON(s))
		want := string(b) + "|"
		if err != nil {
			if !strings.HasPrefix(err.Error(), prefix) {
				t.Fatalf("%q: Go says %v", s, err)
			}
			want = "|" + strings.TrimPrefix(err.Error(), prefix)
		}
		if g := got[i]; g != want && (err == nil || !strings.HasSuffix(g, want)) {
			t.Errorf("%.40q: Go %q, the model %q", s, want, g)
		}
	}
}

func TestTheJSONFoldIsGos(t *testing.T) {
	t.Parallel()
	inputs := []string{"", "abc", "ABC", "aBc_1", "é", "É", "ſ", "K", "\u212a", "ǅǆǄ", "Σσς", "\xff", "İı", "ﬀ"}
	var terms []string
	for _, s := range inputs {
		terms = append(terms, fmt.Sprintf("(j_str (j_fold %s))", jbLit(s)))
	}
	got := evalJSON(t, terms)
	for i, s := range inputs {
		var b []byte
		for _, r := range s {
			if r < utf8.RuneSelf {
				if 'a' <= r && r <= 'z' {
					r -= 'a' - 'A'
				}
				b = append(b, byte(r))
				continue
			}
			b = utf8.AppendRune(b, goreader.FoldRune(r))
		}
		if got[i] != string(b) {
			t.Errorf("fold %q: %q, the model %q", s, b, got[i])
		}
	}
}

// What MarshalIndent writes is what Marshal writes, indented.
func TestTheJSONIndentIsGos(t *testing.T) {
	t.Parallel()
	values := []string{`1`, `"a"`, `[]`, `{}`, `[1,2]`, `{"a":1}`, `{"a":[1,{"b":[]},{}],"c":{"d":"e"}}`, `[[[]],[{}],"x<"]`, ` { "a" : [ 1 ] } `}
	indents := [][2]string{{"", "\t"}, {">", "  "}, {"", ""}, {"-", "ab"}, {" \t", "\t"}}
	var terms []string
	for _, v := range values {
		for _, in := range indents {
			terms = append(terms, fmt.Sprintf("(j_str (j_indent (jw_out (j_wv %s 1)) (j_of %s) (j_of %s)))", jbLit(v), stringLit(in[0]), stringLit(in[1])))
		}
	}
	got := evalJSON(t, terms)
	i := 0
	for _, v := range values {
		for _, in := range indents {
			b, err := json.MarshalIndent(rawJSON(v), in[0], in[1])
			if err != nil {
				t.Fatal(err)
			}
			if got[i] != string(b) {
				t.Errorf("%q with %q: Go %q, the model %q", v, in, b, got[i])
			}
			i++
		}
	}
}

// The scanner's message on a text that ends in an escape is Go's whatever
// the solver makes of the tail of the empty list, which the datatype leaves
// open: the model looks at no byte past the end.
func TestTheJSONScannerReadsNoBytePastTheEnd(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	var head strings.Builder
	for _, d := range jsonTestDatatypes() {
		head.WriteString(d + "\n")
	}
	for _, d := range jsonLibrary() {
		head.WriteString(d + "\n")
	}
	for _, s := range []string{`"\`, `"\u`, `"\u1`, `"\u12`, `"\u123`, `"\u1234`, `["\u`} {
		script := head.String() + fmt.Sprintf("(assert (not (= (j_check %s) %s)))\n(check-sat)\n", jbLit(s), stringLit(checkValidMessage([]byte(s))))
		verdict, rest, err := askOnce(context.Background(), z3, script, 60*time.Second)
		if err != nil || verdict != "unsat" {
			t.Errorf("%q: z3 answered %s %v %.300s", s, verdict, err, rest)
		}
	}
}

// jsonTestDatatypes are the datatypes of the model, after GoError, the sort
// of the decoder's first error, which a translator declares first.
func jsonTestDatatypes() []string {
	t := &translator{declared: map[string]bool{}}
	t.need(errorSort)
	return append(t.datatypes, jsonDatatypes...)
}

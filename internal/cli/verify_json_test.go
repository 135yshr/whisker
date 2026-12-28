package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// jsonApp is a module example.com/app with the packages of testdata/json,
// the file of edit changed by it, and testdata/json/main.wsk as main.wsk: the
// acceptance test of issue #121.
func jsonApp(t *testing.T, file string, edit func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	for _, f := range []string{"order/order.go", "token/token.go", "main.wsk"} {
		src, err := os.ReadFile(filepath.Join("testdata", "json", f))
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		if f == file {
			text = edit(text)
		}
		writeGuardFile(t, dir, f, text)
	}
	return filepath.Join(dir, "main.wsk")
}

// check proves the theorems about the Go packages as they are, which write
// and read JSON with encoding/json, with no contract written for the Go
// side, and writes nothing in the module.
func TestCheckProvesTheJSONTheoremsAgainstTheGoCode(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	path := jsonApp(t, "", nil)
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	for _, want := range []string{
		"proved: json1\n  reads Go: order.New (order/order.go:21), order.Encode (order/order.go:26), order.Decode (order/order.go:35)\n",
		"proved: json2\n  reads Go: order.New (order/order.go:21), order.Encode (order/order.go:26), order.Valid (order/order.go:57)\n",
		"proved: json3\n  reads Go: order.New (order/order.go:21), order.Encode (order/order.go:26)\n",
		"proved: json4\n  reads Go: order.Parse (order/order.go:45), order.Decode (order/order.go:35)\n",
		"proved: json5\n  reads Go: token.Encode (token/token.go:33), token.Token.MarshalJSON (token/token.go:15)\n",
		"proved: json6\n  reads Go: token.Encode (token/token.go:33), token.Token.MarshalJSON (token/token.go:15), token.Decode (token/token.go:42), token.Token.UnmarshalJSON (token/token.go:18)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	unchanged(t, filepath.Dir(path), before)
}

// Each bug planted in the Go packages is a counterexample to one of the
// theorems, and running it shows the same. The solver seldom builds JSON text
// that breaks a theorem: what finds each is an input tried (see
// verify.candidates), as the trial is on one input alone, which breaks none.
func TestAPlantedBugInTheJSONPackagesIsNotProved(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "1")
	for _, c := range []struct {
		name, file string
		edit       func(string) string
		want       string
	}{
		{"the memo is not written", "order/order.go", replaceIn(t, "`json:\"memo,omitempty\"`", "`json:\"-\"`"), "json1"},
		{"the internal field is written", "order/order.go", replaceIn(t, "`json:\"-\"`", "`json:\"internal\"`"), "json3"},
		{"a negative amount is let through", "order/order.go", replaceIn(t, "if o.Amount < 0 {", "if o.Amount < -1 {"), "json4"},
		{"the secret is written", "token/token.go", replaceIn(t, "[]byte(`\"***\"`)", "[]byte(`\"` + t.secret + `\"`)"), "json5"},
		{"a masked token is read", "token/token.go", replaceIn(t, "return ErrMasked", "return nil"), "json6"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := jsonApp(t, c.file, c.edit)
			out, errs, code := verifyIn(t, "-steps", "25M", path)
			if code != 1 || strings.Contains(out, "proved: "+c.want+"\n") ||
				!strings.Contains(out, "counterexample: "+c.want+" ") || !strings.Contains(out, "confirmed by a run") {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// refusedJSONGo writes an interface, reads with a Decoder, and writes a
// time.Time, whose MarshalJSON is outside the module: verify models none.
const refusedJSONGo = `package lib

import (
	"encoding/json"
	"time"
)

// Any writes v as JSON.
func Any(n int) string {
	var v any = n
	b, _ := json.Marshal(v)
	return string(b)
}

// Read makes a Decoder, and reads nothing with it.
func Read(s string) int {
	_ = json.NewDecoder(nil)
	return len(s)
}

// Stamp is a moment.
type Stamp struct {
	At time.Time ` + "`json:\"at\"`" + `
}

// When writes a Stamp of the zero time as JSON.
func When(n int) string {
	b, _ := json.Marshal(Stamp{})
	return string(b)
}
`

// verify -strict refuses a proof that writes an interface, reads with a
// Decoder, or writes a time.Time, and says which (#121).
func TestStrictRefusesWhatIsNotModeledOfJSON(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn any1(n Int) String\n  ensures result == result\n{\n  lib.any(n)\n}\n\n"+
		"fn read1(s String) Int\n  ensures result == result\n{\n  lib.read(s)\n}\n\n"+
		"fn when1(n Int) String\n  ensures result == result\n{\n  lib.when(n)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", refusedJSONGo)
	out, errs, code := verifyIn(t, "-strict", path)
	if code == 0 {
		t.Errorf("verify -strict passed:\n%s%s", out, errs)
	}
	for _, want := range []string{
		"lib/lib.go:10: interfaces are not read",
		"a call of json.NewDecoder is not read: a Decoder is not modeled",
		"encoding/json of time.Time is not read: it is a type of time, outside the module",
	} {
		if !strings.Contains(out+errs, want) {
			t.Errorf("missing %q in:\n%s%s", want, out, errs)
		}
	}
}

// cartGo returns structs that hold a slice, nil or not.
const cartGo = `package lib

// Cart is a few items.
type Cart struct {
	Items []int
	N     int
}

// Full is a cart of two items.
func Full(n int) Cart { return Cart{Items: []int{n, n}, N: n} }

// Empty is a cart with no items, its slice nil.
func Empty(n int) Cart { return Cart{N: n} }
`

// A Go struct that holds a slice crosses to Whisker whole: a field read from
// it is the field, and a slice read from it is a list when it is not nil,
// which is an obligation (#121).
func TestASliceInAGoStructIsReadWhenItIsNotNil(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn full1(n Int) Bool\n  ensures result\n{\n  b := lib.full(n)\n  len(b.items) == 2 && b.n == n\n}\n\n"+
		"fn empty1(n Int) Int\n  ensures true\n{\n  len(lib.empty(n).items)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", cartGo)
	out, errs, _ := verifyIn(t, path)
	for _, want := range []string{
		"proved: full1",
		"counterexample: empty1",
		"lib.empty(n).items is not a nil slice, which Whisker reads as (), not as an empty list",
	} {
		if !strings.Contains(out+errs, want) {
			t.Errorf("missing %q in:\n%s%s", want, out, errs)
		}
	}
}

// gridGo returns a struct that holds a slice of slices, one of them nil.
const gridGo = `package lib

// Grid is rows of numbers.
type Grid struct {
	Rows [][]int
	N    int
}

// M is a grid of one nil row.
func M(n int) Grid { return Grid{Rows: [][]int{nil}, N: n} }
`

// A Go struct that holds a slice of slices is refused as a result: a nil
// slice in it would be read as an empty list, not as ().
func TestAGoStructWithASliceOfSlicesIsRefused(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn g1(n Int) Bool\n  ensures result\n{\n  lib.m(n).rows == [[]]\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", gridGo)
	// -no-try: what is checked is why the proof refuses the result.
	out, errs, _ := verifyIn(t, "-no-try", path)
	if strings.Contains(out, "proved: g1") || !strings.Contains(out+errs, "holds a Go slice, which is not supported") {
		t.Errorf("not refused:\n%s%s", out, errs)
	}
}

// doubtfulJSONGo has functions whose model is not all that Go does: which of the
// errors two are, what a panic becomes, and the bytes of a string made.
const doubtfulJSONGo = `package lib

import (
	"encoding/json"
	"errors"
)

type order struct {
	Amount int ` + "`json:\"amount\"`" + `
}

// ErrNegative is the error of no function here.
var ErrNegative = errors.New("negative")

func amount(s string) (int, error) {
	var o order
	err := json.Unmarshal([]byte(s), &o)
	return o.Amount, err
}

// Neg reports whether s is an order with a negative amount.
func Neg(s string) bool {
	n, err := amount(s)
	return err == nil && n < 0
}

// Probe reads what is no JSON when the order in s has a negative amount.
func Probe(s string) (int, error) {
	if !Neg(s) {
		return 0, nil
	}
	return amount("x")
}

// Share panics when the amount of the order in s is 1.
func Share(s string) (int, error) {
	n, err := amount(s)
	if err != nil {
		return 0, err
	}
	return 100 / (n - 1), nil
}

// Dup is s twice.
func Dup(s string) string { return s + s }
`

// An input tried that breaks a contract in the model alone is not in the way of
// the counterexample there is to the rest of the contract.
func TestAnInputARunDoesNotBreakHidesNoCounterexample(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "5")
	for _, c := range []struct{ name, clause string }{
		{"the error of another", "match lib.probe(s) {\n    Ok(k) => true\n    Err(e) => e != lib.errNegative\n  }"},
		{"a panic that is an error", "match lib.share(s) {\n    Ok(k) => true\n    Err(e) => true\n  }"},
		{"the bytes of a string made", "!lib.neg(s) || len(toBytes(lib.dup(s))) > 100"},
	} {
		for _, flags := range [][]string{nil, {"-no-try"}} {
			t.Run(strings.Join(append([]string{c.name}, flags...), " "), func(t *testing.T) {
				t.Parallel()
				path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
					"fn f(s String, n Int) Bool\n  ensures "+c.clause+"\n  ensures n != 123456789\n{\n  n == n\n}\n")
				writeGuardFile(t, filepath.Dir(path), "lib/lib.go", doubtfulJSONGo)
				out, errs, code := verifyIn(t, append(flags, "-steps", "10M", path)...)
				if code != 1 || !strings.Contains(out, "counterexample: f (s = \"") || !strings.Contains(out, "n = 123456789)") || !strings.Contains(out, "confirmed by a run") {
					t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
				}
			})
		}
	}
}

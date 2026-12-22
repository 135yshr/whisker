package leanexport

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// lean/Whisker/Unicode.lean, the library's models of the unicode package, is
// written by this file, since its tables are those of the unicode package:
//
//	go test ./pkg/leanexport/ -run TestTheLibrarysUnicodeIsGos -update-unicode

var updateUnicode = flag.Bool("update-unicode", false, "write lean/Whisker/Unicode.lean")

const unicodeHeader = `/-
The models of Go's unicode package: its classifications, case mappings and
tables are the runs of code points verify's are made of, worked out from the
package itself. Generated; do not edit (see pkg/leanexport, the test
TestTheLibrarysUnicodeIsGos).
-/

namespace Whisker

`

const libUnicode = `def unicode.within : List Nat → Nat → Bool
  | lo :: hi :: rest, c => (lo ≤ c && c ≤ hi) || unicode.within rest c
  | _, _ => false

def unicode.inRuns (runs : List Nat) (r : Int32) : Bool := 0 ≤ r && unicode.within runs r.toInt.toNat

def unicode.moved : List Int → Int → Int
  | lo :: hi :: d0 :: d1 :: rest, c =>
    if lo ≤ c && c ≤ hi then c + (if (c - lo) % 2 = 0 then d0 else d1) else unicode.moved rest c
  | _, c => c

def unicode.mapRuns (runs : List Int) (r : Int32) : Int32 := Int32.ofInt (unicode.moved runs r.toInt)
`

const libUnicodeTables = `def unicode.Is (t : List Nat) (r : Int32) : Bool := unicode.inRuns t r

def unicode.In (r : Int32) (ts : List (List Nat)) : Bool := ts.any (unicode.inRuns · r)

def unicode.IsOneOf (ts : List (List Nat)) (r : Int32) : Bool := ts.any (unicode.inRuns · r)
`

const libUnicodeTo = `def unicode.To (c : Int64) (r : Int32) : Int32 :=
  if c = 0 then unicode.ToUpper r else if c = 1 then unicode.ToLower r else if c = 2 then unicode.ToTitle r else 0xFFFD
`

// unicodeSource is the text of lean/Whisker/Unicode.lean.
func unicodeSource() string {
	defs := []string{libUnicode}
	for _, c := range unicodeClasses {
		runs, _ := verify.UnicodeRuns(c)
		defs = append(defs, fmt.Sprintf("def unicode.%s (r : Int32) : Bool := unicode.inRuns %s r\n", c, numbers(runs)))
	}
	for _, c := range []string{"SimpleFold", "ToLower", "ToTitle", "ToUpper"} {
		segs, _ := verify.UnicodeCaseRuns(c)
		defs = append(defs, fmt.Sprintf("def unicode.%s (r : Int32) : Int32 := unicode.mapRuns %s r\n", c, numbers(segs)))
	}
	for _, tb := range verify.UnicodeTables() {
		runs, _ := verify.UnicodeRuns("table " + tb)
		defs = append(defs, fmt.Sprintf("def unicode.%s : List Nat := %s\n", tb, numbers(runs)))
	}
	defs = append(defs, libUnicodeTables, libUnicodeTo)
	return unicodeHeader + strings.Join(defs, "\n") + "\nend Whisker\n"
}

// numbers writes a list of numbers, sixteen to a line under the first.
func numbers[T uint32 | int32](ns []T) string {
	var b strings.Builder
	b.WriteString("[")
	for i, n := range ns {
		switch {
		case i > 0 && i%16 == 0:
			b.WriteString(",\n    ")
		case i > 0:
			b.WriteString(", ")
		}
		fmt.Fprint(&b, n)
	}
	b.WriteString("]")
	return b.String()
}

func TestTheLibrarysUnicodeIsGos(t *testing.T) {
	t.Parallel()
	const path = "../../lean/Whisker/Unicode.lean"
	want := unicodeSource()
	if *updateUnicode {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s is not what the unicode package gives: run this test with -update-unicode", path)
	}
}

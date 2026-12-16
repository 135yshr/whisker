package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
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

func Ind(o Order, p, i string) string {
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

func EncW(w W) (string, error) {
	b, err := json.Marshal(w)
	return string(b), err
}
`

// Marshal, MarshalIndent and Valid agree with Go 1.27's encoding/json on
// values and texts of every kind.
func TestTheJSONModelsAgreeWithGo(t *testing.T) {
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": jsonLib}, "lib.Val", "lib.Enc", "lib.Ind", "lib.EncW")
	for _, f := range funcs {
		if f.Pkg == "encoding/json" {
			continue
		}
		m, err := verify.DiffGo(f, run, z3, 121, verify.DefaultGoCases)
		if err != nil {
			t.Fatalf("%s: %v", f.Qualified, err)
		}
		if m != nil {
			t.Errorf("%v", m)
		}
	}
}

package verify

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// The solver does not often give a dict a value under every key, so what asks
// it again is asked here: of a dict in a record, and of one in a variant, it
// gives a model in which every dict has finitely many keys.
func TestTheFiniteTemplateReachesADictInARecord(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	for name, src := range map[string]string{
		"a record":  "type Store struct { events Dict[Int] }\ntype Two struct { a Store, b Store }\nfn f(t Two) Bool\n  ensures get(t.b.events, \"z\") == None\n{\n  true\n}\n",
		"a variant": "type T struct {\n  Has(d Dict[Int])\n  Nothing\n}\nfn f(t T) Bool\n  ensures result\n{\n  match t {\n    Has(d) => get(d, \"z\") == None\n    Nothing => true\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog, errs := whisker.Parse(src, "p.wsk")
			if len(errs) > 0 {
				t.Fatalf("parse: %v", errs)
			}
			info, cerrs := checker.New().Check(prog)
			if len(cerrs) > 0 {
				t.Fatalf("check: %v", cerrs)
			}
			var v *Verification
			for _, s := range prog.Stmts {
				if f, ok := s.(*ast.FuncStmt); ok && f.Name == "f" {
					var err error
					if v, err = Translate(prog, info, f); err != nil {
						t.Fatal(err)
					}
				}
			}
			o := v.Obligations[0]
			if template := finiteTemplate(v.Params, v.dictKeys); !strings.Contains(template, `(store ((as const`) {
				t.Fatalf("no dict is shaped:\n%s", template)
			}
			model, _ := v.finiteModel(z3, o, 30*time.Second)
			if model == nil {
				t.Fatal("no model of finitely many keys")
			}
			if isFinite, ok := finite(v.Params, model); !isFinite || !ok {
				t.Fatalf("not finite: %s", formatModel(v.Params, model))
			}
		})
	}
}

// A model that holds a value under every key of a dict in a record is told.
func TestADictInARecordWithAValueUnderEveryKeyIsNotFinite(t *testing.T) {
	t.Parallel()
	dict := Param{Sym: "d", Sort: "(Array String O)", Dict: &DictParam{Some: "Some", None: "None"}}
	params := []Param{{Sym: "s", Data: &DataParam{Struct: true, Variants: []VariantParam{{Ctor: "Store", Fields: []Param{dict}}}}}}
	for text, want := range map[string]bool{
		"(Store ((as const (Array String O)) None))":     true,
		"(Store ((as const (Array String O)) (Some 1)))": false,
	} {
		isFinite, ok := finite(params, map[string]sexp{"s": readSexps(text)[0]})
		if !ok || isFinite != want {
			t.Errorf("%s: finite %v, read %v", text, isFinite, ok)
		}
	}
}

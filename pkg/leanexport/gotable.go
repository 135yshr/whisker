package leanexport

import (
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go package variable that goreader reads as a table (goreader.Table), a
// value written out of constants that nothing in the module writes, is a
// definition of its own, named as Go names it (lib.units), which the
// functions that use it name:
//
//	def lib.units : List Int64 := [1, 1000]
//
// It takes nothing and cannot stop. It is declared before every function, as
// part of the text of those that use it (see Def.Tables), and is not a
// definition the comparison with Go runs.

// goTable is a table the file may declare: its name and its declaration.
type goTable struct {
	t    *goreader.Table
	name string
	text string
}

// table writes a use of a table: its name.
func (t *goTranslator) table(x *goreader.TableRef) (term, typ string, bad *unsupported) {
	typ, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	var g *goTable
	for _, o := range t.e.goTables {
		if o.t == x.Table {
			g = o
		}
	}
	if g == nil {
		pkg, _, _ := strings.Cut(x.Table.Qualified, ".")
		name, why := t.e.goName(pkg, x.Table.Pkg, x.Table.Name)
		if why != "" {
			return "", "", unsup("%s: %s", x.At, why)
		}
		value, _, err := t.expr(x.Table.Value, 0)
		if err != nil {
			return "", "", err
		}
		g = &goTable{t: x.Table, name: name, text: "def " + name + " : " + typ + " := " + value + "\n"}
		t.e.goTables = append(t.e.goTables, g)
	}
	if t.b.tables == nil {
		t.b.tables = map[string]bool{}
	}
	t.b.tables[g.name] = true
	return g.name, typ, nil
}

// tablesOf lists the tables the definitions named use, in the order they were
// met.
func (e *exporter) tablesOf(bodies map[string]*body, names ...string) []*goTable {
	var out []*goTable
	for _, g := range e.goTables {
		for _, n := range names {
			if b := bodies[n]; b != nil && b.tables[g.name] {
				out = append(out, g)
				break
			}
		}
	}
	return out
}

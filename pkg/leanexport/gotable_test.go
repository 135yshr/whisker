package leanexport_test

import (
	"slices"
	"strings"
	"testing"
)

const tableLib = "type unit struct {\n\tname string\n\tby   int\n}\n\n" +
	"var steps = []int{1, 10, 100}\n\n" +
	"var units = []unit{{\"b\", 1}, {\"kb\", 1000}}\n\n" +
	"var sizes = map[string]int{\"m\": 20, \"b\": 10}\n\n" +
	"var most = 9\n\n" +
	"func At(i int) int { return steps[i] + most }\n\n" +
	"func Sum(n int) int {\n\ts := n\n\tfor _, x := range steps {\n\t\ts += x\n\t}\n\treturn s + len(steps)\n}\n\n" +
	"func By(name string) int {\n\tfor _, u := range units {\n\t\tif u.name == name {\n\t\t\treturn u.by\n\t\t}\n\t}\n\treturn 0\n}\n\n" +
	"func Size(k string) int {\n\tif v, ok := sizes[k]; ok {\n\t\treturn v\n\t}\n\treturn sizes[\"none\"] - 1\n}\n"

// A package variable read as a table is a definition of its own before the
// functions, which name it, once each; one that is a number is the number. A
// definition says which tables it and its loops use, as they are part of what
// it means.
func TestAGoTableIsADefinition(t *testing.T) {
	t.Parallel()
	r := exportGo(t, tableLib,
		"fn at(i Int) Int { lib.at(i) }\n\nfn sum(n Int) Int { lib.sum(n) }\n\nfn by(k String) Int { lib.by(k) }\n\nfn size(k String) Int { lib.size(k) }\n")
	wants(t, r,
		"def lib.steps : List Int64 := ([1, 10, 100] : List Int64)\n",
		"def lib.units : List lib.unit := ",
		"def lib.sizes : Option (List (Whisker.Bytes × Int64)) := ",
		"lib.steps[i.toInt.toNat]! + 9",
	)
	if n := strings.Count(r.Source, "[1, 10, 100]"); n != 1 {
		t.Errorf("the table is written %d times:\n%s", n, r.Source)
	}
	tables := map[string][]string{}
	for _, d := range r.Defs {
		tables[d.Name] = d.Tables
	}
	for name, want := range map[string][]string{
		"lib.At": {"lib.steps"}, "lib.Sum": {"lib.steps"}, "lib.By": {"lib.units"}, "lib.Size": {"lib.sizes"}, "size": nil,
	} {
		if !slices.Equal(tables[name], want) {
			t.Errorf("%s uses %v, not %v", name, tables[name], want)
		}
	}
	if _, ok := tables["lib.steps"]; ok {
		t.Error("a table is a definition to compare with Go")
	}
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.At 2", "Except.ok 109"},
		[2]string{"lib.At 3", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Sum 5", "119"},
		[2]string{"lib.By [107, 98]", "1000"},
		[2]string{"lib.By [107]", "0"},
		[2]string{"lib.Size [98]", "10"},
		[2]string{"lib.Size [109]", "20"},
		[2]string{"lib.Size [110]", "-1"},
	)
}

// A literal whose &T is left out, in a slice, an array or a map of pointers, is
// written as &T{...} is.
func TestAGoTableOfPointersWithTheTypeLeftOut(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "type unit struct {\n\tby int\n}\n\n"+
		"var refs = []*unit{{1}, {by: 7}}\n\n"+
		"var named = map[string]*unit{\"a\": {3}}\n\n"+
		"var pair = [2]*unit{1: {4}}\n\n"+
		"func At(i int) int { return refs[i].by + named[\"a\"].by }\n\n"+
		"func Pair(i int) int {\n\tif pair[i] == nil {\n\t\treturn -1\n\t}\n\treturn pair[i].by\n}\n\n"+
		"func Made(n int) int { return []*unit{{n}, {2}}[0].by + []*unit{{n}, {2}}[1].by }\n",
		"fn at(i Int) Int { lib.at(i) }\n\nfn pair(i Int) Int { lib.pair(i) }\n\nfn made(n Int) Int { lib.made(n) }\n")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.At 1", "Except.ok 10"},
		[2]string{"lib.Pair 0", "Except.ok (-1)"},
		[2]string{"lib.Pair 1", "Except.ok 4"},
		[2]string{"lib.Made 5", "Except.ok 7"},
	)
}

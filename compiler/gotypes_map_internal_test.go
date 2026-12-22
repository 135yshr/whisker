package compiler

import (
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

// mapped converts the type of the variable V declared by decl in a package of
// its own.
func mapped(t *testing.T, imports, decl string) types.Type {
	t.Helper()
	src := "package p\n" + imports + "\nvar V " + decl + "\n"
	pkg := memPackage(t, "example.com/p", src)
	return convertGoType(pkg.Scope().Lookup("V").Type())
}

func TestMapIntegerKindsToInt(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"int", "int8", "int16", "int32", "int64", "uint8", "uint16", "uint32"} {
		if got := mapped(t, "", k); !got.Equals(types.IntType{}) {
			t.Errorf("%s maps to %s, want int", k, got)
		}
	}
}

func TestMapWideUnsignedKindsToUInt(t *testing.T) {
	t.Parallel()
	for k, want := range map[string]string{"uint": "uint", "uint64": "uint", "uintptr": "uint", "[]uint64": "List[uint]", "[3]uint": "List[uint]", "map[string]uintptr": "Dict[uint]"} {
		if got := mapped(t, "", k); got.String() != want {
			t.Errorf("%s maps to %s, want %s", k, got, want)
		}
	}
}

func TestMapFloatKindsToFloat(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"float32", "float64"} {
		if got := mapped(t, "", k); !got.Equals(types.FloatType{}) {
			t.Errorf("%s maps to %s, want float", k, got)
		}
	}
}

func TestMapStringAndBytesToString(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"string", "[]byte", "[]uint8"} {
		if got := mapped(t, "", k); !got.Equals(types.StringType{}) {
			t.Errorf("%s maps to %s, want string", k, got)
		}
	}
}

// A byte array is not text: the bridge reads a [4]byte out of Go as a list of
// four Ints and wants a list or a tuple of them going in, so only a byte slice
// is a String.
func TestMapByteArrayToListOfInt(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"[4]byte", "[32]uint8"} {
		if got := mapped(t, "", k); !got.Equals(types.ListType{Elem: types.IntType{}}) {
			t.Errorf("%s maps to %s, want List[int]", k, got)
		}
	}
}

func TestMapBoolToBool(t *testing.T) {
	t.Parallel()
	if got := mapped(t, "", "bool"); !got.Equals(types.BoolType{}) {
		t.Errorf("bool maps to %s", got)
	}
}

func TestMapSlicesAndArraysToList(t *testing.T) {
	t.Parallel()
	for decl, want := range map[string]string{
		"[]string":      "List[string]",
		"[3]int":        "List[int]",
		"[][]string":    "List[List[string]]",
		"[]float64":     "List[float]",
		"[2][]bool":     "List[List[bool]]",
		"[]interface{}": "List[any]",
	} {
		if got := mapped(t, "", decl).String(); got != want {
			t.Errorf("%s maps to %s, want %s", decl, got, want)
		}
	}
}

func TestMapStringKeyedMapsToDict(t *testing.T) {
	t.Parallel()
	for decl, want := range map[string]string{
		"map[string]int":      "Dict[int]",
		"map[string][]string": "Dict[List[string]]",
	} {
		if got := mapped(t, "", decl).String(); got != want {
			t.Errorf("%s maps to %s, want %s", decl, got, want)
		}
	}
	for _, decl := range []string{"map[int]string", "map[bool]int"} {
		if got := mapped(t, "", decl); !types.IsAny(got) {
			t.Errorf("%s maps to %s, want any: the runtime keys it by text", decl, got)
		}
	}
}

func TestMapInterfacesToAny(t *testing.T) {
	t.Parallel()
	for _, decl := range []string{"any", "interface{}", "error"} {
		if got := mapped(t, "", decl); !types.IsAny(got) {
			t.Errorf("%s maps to %s, want any", decl, got)
		}
	}
}

func TestMapWhatTheRuntimeCannotTypeToAny(t *testing.T) {
	t.Parallel()
	for _, decl := range []string{
		"chan int", "unsafe.Pointer", "func(int) string", "struct{ A int }", "complex128",
		"G[int]", "*G[int]",
	} {
		imports := "import \"unsafe\"\nvar _ unsafe.Pointer\ntype G[T any] struct{ V T }\n"
		if got := mapped(t, imports, decl); !types.IsAny(got) {
			t.Errorf("%s maps to %s, want any", decl, got)
		}
	}
}

func TestMapNamedTypesToGoType(t *testing.T) {
	t.Parallel()
	imports := "type S struct{ A int }\ntype I interface{ M() }\n"
	for decl, want := range map[string]string{"S": "p.S", "*S": "p.S", "[]*S": "List[p.S]", "I": "p.I"} {
		got := mapped(t, imports, decl)
		if got.String() != want {
			t.Errorf("%s maps to %s, want %s", decl, got, want)
		}
	}
	g, ok := mapped(t, imports, "*S").(types.GoType)
	if !ok || g.Pkg != "example.com/p" || g.Name != "S" || g.PkgName != "p" || g.Repr != nil {
		t.Errorf("got %+v", g)
	}
	if !mapped(t, imports, "S").Equals(mapped(t, imports, "*S")) {
		t.Error("a pointer and a value are the same type")
	}
}

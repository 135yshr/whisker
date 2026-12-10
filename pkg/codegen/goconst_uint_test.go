package codegen_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/types"
)

type uintSource struct{}

func (uintSource) Package(path string) (gopkg.Package, error) {
	if path != "example.com/u" {
		return gopkg.Package{}, fmt.Errorf("no package %s", path)
	}
	return gopkg.Package{Info: gopkg.Info{ImportPath: path}, Exports: []string{"Big", "Ptr"}}, nil
}

type uintTypes map[string]types.GoMember

func (u uintTypes) Member(path, written string) (types.GoMember, error) {
	if m, ok := u[written]; ok {
		return m, nil
	}
	return types.GoMember{}, &types.GoMemberError{Path: path, Written: written}
}

// Only a Go constant of type UInt is converted to a uint64: an untyped one
// such as math.MaxUint64 would otherwise become an int, which it does not fit.
// A variable of the same Whisker type (a *uint64 is a UInt) is read as it is,
// since uint64(ptr) would not compile.
func TestOnlyAGoUIntConstantIsConvertedToUint64(t *testing.T) {
	prog := parseWhisker(t, "import go u \"example.com/u\"\n\na := u.big\nb := u.ptr\nprint(a)\nprint(b)\n")
	ti, errs := checker.NewWithDialect(dialect.Whisker, checker.WithGoPackages(uintTypes{
		"big": {Kind: types.GoConstMember, Path: "example.com/u", Name: "Big", Type: types.UIntType{}},
		"ptr": {Kind: types.GoVarMember, Path: "example.com/u", Name: "Ptr", Type: types.UIntType{}},
	})).Check(prog)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	g.SetTypeInfo(ti)
	g.SetGoPackages(uintSource{})
	out, err := g.Generate(prog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "meow.FromGo(uint64(go_u.Big))") {
		t.Errorf("the constant is not converted:\n%s", out)
	}
	if !strings.Contains(out, "meow.FromGo(go_u.Ptr)") || strings.Contains(out, "uint64(go_u.Ptr)") {
		t.Errorf("the variable is converted:\n%s", out)
	}
}

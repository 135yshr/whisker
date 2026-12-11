package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

// purityGo is a fakeGo that also says which functions are read.
type purityGo struct {
	fakeGo
	// read maps path.name to the answer of Pure.
	read map[string]string // "" is pure, anything else is why not
}

func (p purityGo) Pure(path, name string) (pure bool, why string) {
	why, ok := p.read[path+"."+name]
	if !ok {
		return false, ""
	}
	return why == "", why
}

var userGo = purityGo{
	fakeGo: fakeGo{
		"example.com/app/lib.double": {Kind: types.GoFuncMember, Path: "example.com/app/lib", Name: "Double",
			Func: &types.GoFunc{Params: []types.GoParam{{Type: types.IntType{}, Go: "int"}}, Results: []types.Type{types.IntType{}}}},
		"example.com/app/lib.sum": {Kind: types.GoFuncMember, Path: "example.com/app/lib", Name: "Sum",
			Func: &types.GoFunc{Params: []types.GoParam{{Type: types.IntType{}, Go: "int"}}, Results: []types.Type{types.IntType{}}}},
		"strings.toUpper": {Kind: types.GoFuncMember, Path: "strings", Name: "ToUpper",
			Func: &types.GoFunc{Params: []types.GoParam{{Type: types.StringType{}, Go: "string"}}, Results: []types.Type{types.StringType{}}}},
	},
	read: map[string]string{
		"example.com/app/lib.Double": "",
		"example.com/app/lib.Sum":    "lib/lib.go:5: a for loop is not read",
	},
}

const userImports = "import go \"example.com/app/lib\"\nimport go \"strings\"\n"

func TestPureFnMayCallAGoFunctionThatIsRead(t *testing.T) {
	_, errs := goCheck(t, userImports+"fn f(n Int) Int { lib.double(n) }\n", userGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
}

func TestPureFnCallingAGoFunctionThatIsNotReadSaysWhereAndWhy(t *testing.T) {
	_, errs := goCheck(t, userImports+"fn f(n Int) Int { lib.sum(n) }\n", userGo)
	got := messages(errs)
	for _, want := range []string{
		"function f is pure, so it cannot call lib.sum, which has side effects",
		"lib/lib.go:5: a for loop is not read",
		"declare it as effect fn to let it have side effects",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestPureFnCallingAGoFunctionOutsideTheModuleKeepsTheOldMessage(t *testing.T) {
	_, errs := goCheck(t, userImports+"fn f(s String) String { strings.toUpper(s) }\n", userGo)
	want := "function f is pure, so it cannot call strings.toUpper, which has side effects; declare it as effect fn to let it have side effects"
	if got := messages(errs); !strings.Contains(got, want) {
		t.Errorf("got %s", got)
	}
}

func TestPureFnCallingGoWithoutPurityInformationStillFails(t *testing.T) {
	_, errs := goCheck(t, userImports+"fn f(n Int) Int { lib.double(n) }\n", userGo.fakeGo)
	if got := messages(errs); !strings.Contains(got, "function f is pure, so it cannot call lib.double") {
		t.Errorf("got %s", got)
	}
}

func TestEffectFnMayCallAnyGoFunction(t *testing.T) {
	_, errs := goCheck(t, userImports+"effect fn f(n Int) Int { lib.sum(n) + lib.double(n) }\n", userGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
}

// A Go function that is read completely is pure as a pipe stage too, under
// strict effects as well: `n |> lib.double` is `lib.double(n)`.
func TestPureFnMayPipeIntoAGoFunctionThatIsRead(t *testing.T) {
	for _, strict := range []bool{false, true} {
		if got := strictErrs(t, userImports+"fn f(n Int) Int { n |> lib.double }\n", strict, userGo); got != "" {
			t.Errorf("strict=%v: %s", strict, got)
		}
	}
}

// A Go function that is read and refused stays refused as a pipe stage, with
// the reason; so is one of no known purity, under strict effects.
func TestPureFnPipingIntoAGoFunctionThatIsNotReadFails(t *testing.T) {
	for _, strict := range []bool{false, true} {
		got := strictErrs(t, userImports+"fn f(n Int) Int { n |> lib.sum }\n", strict, userGo)
		if !strings.Contains(got, "cannot call lib.sum, which has side effects (lib/lib.go:5: a for loop is not read)") {
			t.Errorf("strict=%v: %s", strict, got)
		}
	}
	if got := strictErrs(t, userImports+"fn f(n Int) Int { n |> lib.double }\n", true, userGo.fakeGo); !strings.Contains(got, "function f is pure, so it cannot call lib.double") {
		t.Errorf("without purity information: %s", got)
	}
}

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
		"example.com/app/lib.add": {Kind: types.GoFuncMember, Path: "example.com/app/lib", Name: "Add",
			Func: &types.GoFunc{Params: []types.GoParam{{Type: types.IntType{}, Go: "int"}, {Type: types.IntType{}, Go: "int"}}, Results: []types.Type{types.IntType{}}}},
		"example.com/app/lib.not": {Kind: types.GoFuncMember, Path: "example.com/app/lib", Name: "Not",
			Func: &types.GoFunc{Params: []types.GoParam{{Type: types.BoolType{}, Go: "bool"}}, Results: []types.Type{types.BoolType{}}}},
		"strings.toUpper": {Kind: types.GoFuncMember, Path: "strings", Name: "ToUpper",
			Func: &types.GoFunc{Params: []types.GoParam{{Type: types.StringType{}, Go: "string"}}, Results: []types.Type{types.StringType{}}}},
	},
	read: map[string]string{
		"example.com/app/lib.Double": "",
		"example.com/app/lib.Sum":    "lib/lib.go:5: a for loop is not read",
		"example.com/app/lib.Add":    "",
		"example.com/app/lib.Not":    "",
	},
}

const userImports = "import go \"example.com/app/lib\"\nimport go \"strings\"\n"

func TestPureFnMayCallAGoFunctionThatIsRead(t *testing.T) {
	t.Parallel()
	_, errs := goCheck(t, userImports+"fn f(n Int) Int { lib.double(n) }\n", userGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
}

func TestPureFnCallingAGoFunctionThatIsNotReadSaysWhereAndWhy(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	_, errs := goCheck(t, userImports+"fn f(s String) String { strings.toUpper(s) }\n", userGo)
	want := "function f is pure, so it cannot call strings.toUpper, which has side effects; declare it as effect fn to let it have side effects"
	if got := messages(errs); !strings.Contains(got, want) {
		t.Errorf("got %s", got)
	}
}

func TestPureFnCallingGoWithoutPurityInformationStillFails(t *testing.T) {
	t.Parallel()
	_, errs := goCheck(t, userImports+"fn f(n Int) Int { lib.double(n) }\n", userGo.fakeGo)
	if got := messages(errs); !strings.Contains(got, "function f is pure, so it cannot call lib.double") {
		t.Errorf("got %s", got)
	}
}

// The checker records each member that names a Go function read completely,
// called or piped into, and the Go packages it asked: verify expands the call
// through them.
func TestTheGoFunctionsReadCompletelyAreRecorded(t *testing.T) {
	t.Parallel()
	info, errs := goCheck(t, userImports+"fn f(n Int) Int { lib.double(n) + (n |> lib.double) }\neffect fn g(n Int) Int { lib.sum(n) }\n", userGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
	if len(info.GoReadFuncs) != 2 {
		t.Fatalf("recorded %v", info.GoReadFuncs)
	}
	for m, member := range info.GoReadFuncs {
		if m.Member != "double" || member.Path != "example.com/app/lib" || member.Name != "Double" || member.Func == nil {
			t.Errorf("%s recorded as %+v", m.Member, member)
		}
	}
	if info.GoPackages == nil {
		t.Error("the Go packages are not recorded")
	}
}

func TestEffectFnMayCallAnyGoFunction(t *testing.T) {
	t.Parallel()
	_, errs := goCheck(t, userImports+"effect fn f(n Int) Int { lib.sum(n) + lib.double(n) }\n", userGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
}

// A Go function that is read completely is pure as a pipe stage too, under
// strict effects as well: `n |> lib.double` is `lib.double(n)`.
func TestPureFnMayPipeIntoAGoFunctionThatIsRead(t *testing.T) {
	t.Parallel()
	for _, strict := range []bool{false, true} {
		if got := strictErrs(t, userImports+"fn f(n Int) Int { n |> lib.double }\n", strict, userGo); got != "" {
			t.Errorf("strict=%v: %s", strict, got)
		}
	}
}

// A Go function that is read and refused stays refused as a pipe stage, with
// the reason; so is one of no known purity, under strict effects.
func TestPureFnPipingIntoAGoFunctionThatIsNotReadFails(t *testing.T) {
	t.Parallel()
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

// A Go function piped into is called with the value on the left as its one
// argument, and is checked as that call is: `n |> lib.add` is `lib.add(n)`,
// in a pure fn and in an effect fn alike.
func TestAPipeIntoAGoFunctionIsCheckedAsTheCall(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ pipe, call, want string }{
		{"n |> lib.add", "lib.add(n)", "lib.add expects 2 arguments but got 1"},
		{"n |> lib.not", "lib.not(n)", "Argument 1: expected Bool but got Int"},
	} {
		for _, fn := range []string{"fn", "effect fn"} {
			for _, body := range []string{tc.call, tc.pipe} {
				got := strictErrs(t, userImports+fn+" f(n Int) Int { "+body+" }\n", false, userGo)
				if !strings.Contains(got, tc.want) {
					t.Errorf("%s with %s: missing %q in %q", fn, body, tc.want, got)
				}
			}
		}
	}
	for _, fn := range []string{"fn", "effect fn"} {
		if got := strictErrs(t, userImports+fn+" f(n Int) Int { n |> lib.double }\n", false, userGo); got != "" {
			t.Errorf("%s with n |> lib.double: %s", fn, got)
		}
	}
}

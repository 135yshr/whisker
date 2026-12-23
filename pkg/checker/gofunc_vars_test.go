package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

var varGo = fakeGo{
	"math.pi":         {Kind: types.GoConstMember, Path: "math", Name: "Pi", Type: tFloat},
	"time.utc":        {Kind: types.GoVarMember, Path: "time", Name: "UTC", Type: types.GoType{Pkg: "time", Name: "Location"}},
	"os.args":         {Kind: types.GoVarMember, Path: "os", Name: "Args", Type: types.ListType{Elem: tString}},
	"strings.toUpper": funcGo["strings.toUpper"],
}

func TestGoPackageVariablesAndConstantsAreTyped(t *testing.T) {
	t.Parallel()
	tests := []struct{ imports, expr, want string }{
		{"import go \"math\"\n", "math.pi", "float"},
		{"import go \"time\"\n", "time.utc", "time.Location"},
		{"import go \"os\"\n", "os.args", "List[string]"},
		{"import go \"math\"\n", "math.pi * 2.0", "float"},
	}
	for _, tt := range tests {
		info, errs := goCheck(t, tt.imports+"x := "+tt.expr+"\n", varGo)
		if len(errs) > 0 || info.VarTypes["x"].String() != tt.want {
			t.Errorf("%s: type %v, errors %q; want %s", tt.expr, info.VarTypes["x"], messages(errs), tt.want)
		}
	}
	_, errs := goCheck(t, "import go \"math\"\nx := math.pi + \"a\"\n", varGo)
	if !strings.Contains(messages(errs), "Cannot add Float and String") {
		t.Errorf("errors %q", messages(errs))
	}
}

func TestAGoFunctionReadAsAValueStaysOpen(t *testing.T) {
	t.Parallel()
	info, errs := goCheck(t, "import go \"strings\"\nf := strings.toUpper\n", varGo)
	if len(errs) > 0 || !types.IsAny(info.VarTypes["f"]) {
		t.Errorf("type %v, errors %q", info.VarTypes["f"], messages(errs))
	}
}

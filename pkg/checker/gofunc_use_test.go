package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

var useGo = fakeGo{
	"strconv.atoi":    funcGo["strconv.atoi"],
	"strings.cut":     funcGo["strings.cut"],
	"net/url.parse":   funcGo["net/url.parse"],
	"os.args":         varGo["os.args"],
	"os.environ":      goFn("os", "Environ", types.GoFunc{Results: []types.Type{types.ListType{Elem: tString}}}),
	"url.values":      {},
	"gen.map":         {Kind: types.GoFuncMember, Path: "gen", Name: "Map"},
	"time.tick":       goFn("time", "Tick", types.GoFunc{Params: []types.GoParam{prm(tInt)}, Results: []types.Type{tAny}}),
	"net/url.userDir": goFn("net/url", "UserDir", types.GoFunc{Results: []types.Type{urlType}}),
}

func useErrs(t *testing.T, src string) string {
	t.Helper()
	_, errs := goCheck(t, src, useGo)
	return messages(errs)
}

func TestAnUnhandledGoResultIsNotANumber(t *testing.T) {
	t.Parallel()
	imp := "import go \"strconv\"\n"
	if got := useErrs(t, imp+"x := strconv.atoi(\"x\") + 1\n"); !strings.Contains(got, "Cannot add") {
		t.Errorf("errors %q", got)
	}
	ok := []string{
		"effect fn f(s String) Result[Int, String] { n := strconv.atoi(s)?\n Ok(n + 1) }\n",
		"x := unwrapOr(strconv.atoi(\"5\"), 0) + 1\n",
		"x := match strconv.atoi(\"5\") { Ok(n) => n, Err(e) => 0 } + 1\n",
	}
	for _, src := range ok {
		if got := useErrs(t, imp+src); got != "" {
			t.Errorf("%s: unexpected errors %q", src, got)
		}
	}
}

func TestMultipleGoResultsDestructureAsATuple(t *testing.T) {
	t.Parallel()
	imp := "import go \"strings\"\n"
	if got := useErrs(t, imp+"(before, after, found) := strings.cut(\"a=b\", \"=\")\ny := before + after\nz := !found\n"); got != "" {
		t.Errorf("unexpected errors %q", got)
	}
	got := useErrs(t, imp+"(before, after, found) := strings.cut(\"a=b\", \"=\")\ny := found + 1\n")
	if !strings.Contains(got, "Cannot add Bool and Int") {
		t.Errorf("errors %q", got)
	}
}

func TestSettleDefaultMustFitWhatTheGoResultHolds(t *testing.T) {
	t.Parallel()
	imp := "import go \"net/url\"\n"
	got := useErrs(t, imp+"u := unwrapOr(url.parse(\"://nope\"), \"not a url\")\n")
	if !strings.Contains(got, "the default is String, but the Result holds url.URL") {
		t.Errorf("errors %q", got)
	}
}

func TestAGoCallWithNoSignatureOrAnOpenResultIsLeftAlone(t *testing.T) {
	t.Parallel()
	// A generic function has no signature the checker reads: nothing is
	// counted or typed, so any arguments pass and the result is open.
	info, errs := goCheck(t, "import go \"gen\"\nx := gen.map(1, 2, 3)\n", useGo)
	if len(errs) > 0 || !types.IsAny(info.VarTypes["x"]) {
		t.Errorf("type %v, errors %q", info.VarTypes["x"], messages(errs))
	}
	// A result the runtime has no shape for is open too.
	info, errs = goCheck(t, "import go \"time\"\nx := time.tick(1)\n", useGo)
	if len(errs) > 0 || !types.IsAny(info.VarTypes["x"]) {
		t.Errorf("type %v, errors %q", info.VarTypes["x"], messages(errs))
	}
}

func TestANilFromGoMayBeComparedWithUnit(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"import go \"os\"\na := os.args == ()\n",
		"import go \"os\"\na := os.environ() != ()\n",
		"import go \"os\"\na := () == os.args\n",
		"import go \"net/url\"\na := url.userDir() == ()\n",
	} {
		if got := useErrs(t, src); got != "" {
			t.Errorf("%s: unexpected errors %q", src, got)
		}
	}
	// Elsewhere a list and a unit are still different things.
	got := useErrs(t, "a := [1] == 5\n")
	if !strings.Contains(got, "Cannot compare") {
		t.Errorf("errors %q", got)
	}
}

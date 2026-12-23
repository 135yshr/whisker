package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

// readerMembers is what a strings.Reader knows about itself: it can stand where
// an io.Reader is wanted.
type readerMembers struct{}

func (readerMembers) Lookup(string) (types.GoSelector, bool) { return types.GoSelector{}, false }
func (readerMembers) Names() []string                        { return nil }
func (readerMembers) AssignableTo(dst types.GoType) bool {
	return dst.Pkg == "io" && dst.Name == "Reader"
}

var (
	ioReader  = types.GoType{Pkg: "io", Name: "Reader"}
	strReader = types.GoType{Pkg: "strings", Name: "Reader", Members: readerMembers{}}
	timeType  = types.GoType{Pkg: "time", Name: "Time"}
	durType   = types.GoType{Pkg: "time", Name: "Duration", Repr: tInt}
	clientT   = types.GoType{Pkg: "aws", Name: "Client"}
	inputT    = types.GoType{Pkg: "aws", Name: "Input"}
)

func gp(t types.Type, nilable bool) types.GoParam {
	return types.GoParam{Type: t, Go: t.String(), Nilable: nilable}
}

var argGo = fakeGo{
	"strings.toUpper":   funcGo["strings.toUpper"],
	"math.sqrt":         funcGo["math.sqrt"],
	"os.writeFile":      goFn("os", "WriteFile", types.GoFunc{Params: []types.GoParam{prm(tString), {Type: tString, Go: "[]byte", Nilable: true}, prm(tInt)}, Fails: true}),
	"bytes.sum":         funcGo["bytes.sum"],
	"net/url.parse":     funcGo["net/url.parse"],
	"net/url.must":      goFn("net/url", "Must", types.GoFunc{Params: []types.GoParam{prm(tString)}, Results: []types.Type{urlType}}),
	"net/url.host":      goFn("net/url", "Host", types.GoFunc{Params: []types.GoParam{gp(urlType, true)}, Results: []types.Type{tString}}),
	"strings.newReader": goFn("strings", "NewReader", types.GoFunc{Params: []types.GoParam{prm(tString)}, Results: []types.Type{strReader}}),
	"io.readAll":        goFn("io", "ReadAll", types.GoFunc{Params: []types.GoParam{gp(ioReader, true)}, Results: []types.Type{tString}, Fails: true}),
	"aws.run":           goFn("aws", "Run", types.GoFunc{Params: []types.GoParam{gp(clientT, true), gp(inputT, true)}, Results: []types.Type{tString}}),
	"time.after":        goFn("time", "After", types.GoFunc{Params: []types.GoParam{prm(durType)}, Results: []types.Type{tInt}}),
	"time.since":        goFn("time", "Since", types.GoFunc{Params: []types.GoParam{prm(timeType)}, Results: []types.Type{tInt}}),
	"net/url.names":     goFn("net/url", "Names", types.GoFunc{Params: []types.GoParam{gp(types.ListType{Elem: tString}, true)}, Results: []types.Type{tInt}}),
}

func argErrs(t *testing.T, imports, expr string) string {
	t.Helper()
	_, errs := goCheck(t, imports+"x := "+expr+"\n", argGo)
	return messages(errs)
}

func TestGoArgumentsAreCheckedAgainstTheParameters(t *testing.T) {
	t.Parallel()
	str, mth := "import go \"strings\"\n", "import go \"math\"\n"
	tests := []struct{ imports, expr, want string }{
		{str, "strings.toUpper(5)", "Argument 1: expected String but got Int"},
		{mth, "math.sqrt(\"4\")", "Argument 1: expected Float but got String"},
		{mth, "math.sqrt(4)", ""},
		{mth, "math.sqrt(4.5)", ""},
		{"import go \"os\"\n", "os.writeFile(\"f\", \"data\", 420)", ""},
		{"import go \"os\"\n", "os.writeFile(\"f\", 5, 420)", "Argument 2: expected String but got Int"},
		{"import go \"os\"\n", "os.writeFile(\"f\", \"d\", 4.5)", "Argument 3: expected Int but got Float"},
		{"import go \"bytes\"\n", "bytes.sum([1, 2])", ""},
		{"import go \"bytes\"\n", "bytes.sum([\"a\"])", "Argument 1: expected List[Int] but got List[String]"},
		{"import go \"bytes\"\n", "bytes.sum([])", ""},
		{"import go \"bytes\"\n", "bytes.sum(())", ""},
		// A tuple goes where Go wants a slice or an array, as it does when
		// the program runs (#273).
		{"import go \"bytes\"\n", "bytes.sum((1, 2))", ""},
		{"import go \"bytes\"\n", "bytes.sum((1, \"a\"))", "Argument 1: expected List[Int] but got (Int, String)"},
		{str, "strings.toUpper(())", "Argument 1: expected String but got Unit"},
	}
	for _, tt := range tests {
		got := argErrs(t, tt.imports, tt.expr)
		if tt.want == "" && got != "" {
			t.Errorf("%s: unexpected errors %q", tt.expr, got)
		}
		if tt.want != "" && !strings.Contains(got, tt.want) {
			t.Errorf("%s: errors %q, want %q", tt.expr, got, tt.want)
		}
	}
}

func TestGoArgumentOfUnknownTypePassesEverywhere(t *testing.T) {
	t.Parallel()
	if got := argErrs(t, "import go \"strings\"\nimport go \"os\"\n", "strings.toUpper(os.nothing())"); got != "" {
		t.Errorf("%s", got)
	}
}

func TestGoValuesFitTheirOwnTypeAndNoOther(t *testing.T) {
	t.Parallel()
	url := "import go \"net/url\"\nimport go \"time\"\n"
	tests := []struct{ expr, want string }{
		{"url.host(url.must(\"x\"))", ""},
		{"time.since(url.must(\"x\"))", "Argument 1: expected time.Time but got"},
		{"time.after(5)", ""},
		{"time.after(\"5\")", "Argument 1: expected time.Duration but got String"},
		{"url.names([\"a\"])", ""},
		{"url.host({})", ""},
		{"url.host({\"a\": 1})", ""},
		{"url.host(5)", "Argument 1: expected url.URL but got Int"},
	}
	for _, tt := range tests {
		got := argErrs(t, url, tt.expr)
		if tt.want == "" && got != "" {
			t.Errorf("%s: unexpected errors %q", tt.expr, got)
		}
		if tt.want != "" && !strings.Contains(got, tt.want) {
			t.Errorf("%s: errors %q, want %q", tt.expr, got, tt.want)
		}
	}
}

func TestGoInterfaceParameterTakesWhatGoSaysIsAssignable(t *testing.T) {
	t.Parallel()
	imp := "import go \"io\"\nimport go \"strings\"\nimport go \"net/url\"\n"
	if got := argErrs(t, imp, "io.readAll(strings.newReader(\"hi\"))"); got != "" {
		t.Errorf("a strings.Reader is an io.Reader: %s", got)
	}
	got := argErrs(t, imp, "io.readAll(url.must(\"x\"))")
	if !strings.Contains(got, "Argument 1: expected io.Reader but got url.URL") {
		t.Errorf("a url.URL is not an io.Reader: %q", got)
	}
}

func TestGoStructParameterTakesADictLiteral(t *testing.T) {
	t.Parallel()
	imp := "import go \"aws\"\n"
	if got := argErrs(t, imp, "aws.run({}, {\"limit\": 1})"); got != "" {
		t.Errorf("a dict stands for a struct, as it does when the program runs: %s", got)
	}
}

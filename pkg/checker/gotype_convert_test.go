package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// A Go named type is written as a call, as in Go: time.Duration(5) (#325). The
// type is written the way its name is, and the lowercase spelling every other
// member has is refused.

var (
	convDur   = types.GoType{Pkg: "time", Name: "Duration", Repr: tInt, Members: arithDur.Members}
	convMonth = types.GoType{Pkg: "time", Name: "Month", Repr: tInt, Members: arithMonth.Members}
	convMask  = types.GoType{Pkg: "p", Name: "Mask", Repr: types.UIntType{}}
	convText  = types.GoType{Pkg: "p", Name: "Label", Repr: tString}
	convList  = types.GoType{Pkg: "p", Name: "Path", Repr: types.ListType{Elem: tString}}
	convURL   = types.GoType{Pkg: "net/url", PkgName: "url", Name: "URL"}
)

// convGo answers for a name however it is written, as the real packages do by
// matching in case alone.
var convGo = func() fakeGo {
	g := fakeGo{}
	add := func(path, name string, t types.GoType) {
		m := types.GoMember{Kind: types.GoTypeMember, Path: path, Name: name, Type: t}
		g[path+"."+name] = m
		g[path+"."+strings.ToLower(name)] = m
	}
	add("time", "Duration", convDur)
	add("time", "Month", convMonth)
	add("p", "Mask", convMask)
	add("p", "Label", convText)
	add("p", "Path", convList)
	add("net/url", "URL", convURL)
	g["time.second"] = types.GoMember{Kind: types.GoConstMember, Path: "time", Name: "Second", Type: convDur}
	return g
}()

func convVar(t *testing.T, expr string) (typ, errs string) {
	t.Helper()
	info, tes := goCheck(t, "import go \"time\"\nimport go \"p\"\nimport go \"net/url\"\nn := 3\nf := 1.5\nx := "+expr+"\n", convGo)
	if info != nil && info.VarTypes["x"] != nil {
		typ = info.VarTypes["x"].String()
	}
	return typ, messages(tes)
}

// [1] The conversion has the Go type, so its methods are reachable.
func TestGoTypeConversionHasTheGoType(t *testing.T) {
	t.Parallel()
	tests := []struct{ expr, want string }{
		{"time.Duration(5)", "time.Duration"},
		{"time.Duration(n)", "time.Duration"},
		{"time.Duration(n * 2)", "time.Duration"},
		{"time.Month(3)", "time.Month"},
		{"p.Mask(5u)", "p.Mask"},
		{"p.Label(\"x\")", "p.Label"},
		{"p.Path([\"a\", \"b\"])", "p.Path"},
		{"time.Duration(5).string()", "string"},
		{"time.Duration(5) * 2", "time.Duration"},
		// [5] Another Go type with the same representation converts, as in Go.
		{"time.Month(time.second)", "time.Month"},
		{"time.Duration(time.Month(2))", "time.Duration"},
		// A Go number is a number, so it is converted to one.
		{"time.Duration(time.second / time.second)", "time.Duration"},
	}
	for _, tt := range tests {
		got, errs := convVar(t, tt.expr)
		if errs != "" || got != tt.want {
			t.Errorf("%s: type %q, errors %q; want %q", tt.expr, got, errs, tt.want)
		}
	}
}

// [2] The type is written as Go spells it: the lowercase spelling of a function
// is not a conversion, and the message says what to write.
func TestGoTypeConversionIsWrittenAsTheType(t *testing.T) {
	t.Parallel()
	tests := []struct{ expr, want string }{
		{"time.duration(5)", "time.duration is a Go type; write time.Duration(5)"},
		{"time.month(3)", "write time.Month(3)"},
		{"p.mask(5u)", "write p.Mask(5u)"},
		{"time.duration(n)", "write time.Duration(n)"},
	}
	for _, tt := range tests {
		_, errs := convVar(t, tt.expr)
		if !strings.Contains(errs, tt.want) {
			t.Errorf("%s: errors %q, want one containing %q", tt.expr, errs, tt.want)
		}
	}
}

// [3] The argument has to be what the type is read as.
func TestGoTypeConversionChecksTheArgument(t *testing.T) {
	t.Parallel()
	tests := []struct{ expr, want string }{
		{"time.Duration(1.5)", "Cannot convert Float to time.Duration"},
		{"time.Duration(f)", "Cannot convert Float to time.Duration"},
		{"time.Duration(\"x\")", "Cannot convert String to time.Duration"},
		{"time.Duration(1 < 2)", "Cannot convert Bool to time.Duration"},
		{"time.Duration([1])", "Cannot convert List[Int] to time.Duration"},
		{"p.Mask(5)", "Cannot convert Int to p.Mask"},
		{"p.Label(5)", "Cannot convert Int to p.Label"},
		{"p.Path([1])", "Cannot convert List[Int] to p.Path"},
		{"time.Duration()", "time.Duration converts one value but got 0"},
		{"time.Duration(1, 2)", "time.Duration converts one value but got 2"},
	}
	for _, tt := range tests {
		_, errs := convVar(t, tt.expr)
		if !strings.Contains(errs, tt.want) {
			t.Errorf("%s: errors %q, want one containing %q", tt.expr, errs, tt.want)
		}
	}
}

// [4] A type with nothing it is read as (a struct) cannot be converted to, and
// the checker says so before the build does.
func TestGoTypeWithNoReprCannotBeCalled(t *testing.T) {
	t.Parallel()
	for _, expr := range []string{"url.URL(1)", "url.URL(\"x\")", "url.URL()"} {
		_, errs := convVar(t, expr)
		if !strings.Contains(errs, "url.URL is a Go type, not a value, so it cannot be used as one") {
			t.Errorf("%s: errors %q", expr, errs)
		}
	}
	// ... which is also what is said of the lowercase spelling.
	if _, errs := convVar(t, "url.url(1)"); !strings.Contains(errs, "is a Go type, not a value") {
		t.Errorf("url.url(1): errors %q", errs)
	}
}

// The checker marks which calls are conversions, for the generator.
func TestCheckerRecordsGoTypeConversions(t *testing.T) {
	t.Parallel()
	info, errs := goCheck(t, "import go \"time\"\na := time.Duration(5)\nb := time.second\n", convGo)
	if len(errs) != 0 {
		t.Fatal(messages(errs))
	}
	if len(info.GoConversions) != 1 {
		t.Fatalf("GoConversions holds %d calls, want 1", len(info.GoConversions))
	}
	for call := range info.GoConversions {
		if _, ok := ast.Expr(call).(*ast.CallExpr); !ok {
			t.Errorf("%T", call)
		}
	}
}

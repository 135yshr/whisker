package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/whisker"
)

// fakeGo knows a few members, by import path and the name as written.
type fakeGo map[string]types.GoMember

func (f fakeGo) Member(path, written string) (types.GoMember, error) {
	if m, ok := f[path+"."+written]; ok {
		return m, nil
	}
	return types.GoMember{}, &types.GoMemberError{Path: path, Written: written}
}

var urlGo = fakeGo{
	"net/url.URL": {Kind: types.GoTypeMember, Path: "net/url", Name: "URL",
		Type: types.GoType{Pkg: "net/url", PkgName: "url", Name: "URL"}},
	"net/url.parse": {Kind: types.GoFuncMember, Path: "net/url", Name: "Parse"},
	"time.Duration": {Kind: types.GoTypeMember, Path: "time", Name: "Duration",
		Type: types.GoType{Pkg: "time", Name: "Duration", Repr: types.IntType{}}},
}

func goCheck(t *testing.T, src string, gp types.GoPackages) (*checker.TypeInfo, []*checker.TypeError) {
	t.Helper()
	prog, perrs := whisker.Parse(src, "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	var opts []checker.Option
	if gp != nil {
		opts = append(opts, checker.WithGoPackages(gp))
	}
	return checker.New(opts...).Check(prog)
}

func TestGoTypeWrittenAsATypeResolvesThroughTheGoPackages(t *testing.T) {
	t.Parallel()
	info, errs := goCheck(t, "import go \"net/url\"\nfn f(u url.URL) url.URL { u }\n", urlGo)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
	ft := info.FuncTypes["f"]
	if len(ft.Params) != 1 || ft.Params[0].String() != "url.URL" || ft.Return.String() != "url.URL" {
		t.Errorf("f has type %v", ft)
	}
	if _, ok := ft.Params[0].(types.GoType); !ok {
		t.Errorf("the parameter is %T, want a GoType", ft.Params[0])
	}
}

func TestGoTypeWithoutGoPackagesIsUndetermined(t *testing.T) {
	t.Parallel()
	info, errs := goCheck(t, "import go \"net/url\"\nfn f(u url.URL) { u }\n", nil)
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
	if got := info.FuncTypes["f"].Params[0]; !types.IsAny(got) {
		t.Errorf("parameter is %v, want any", got)
	}
}

func TestGoTypeFromAnUnreadablePackageIsUndetermined(t *testing.T) {
	t.Parallel()
	_, errs := goCheck(t, "import go \"net/url\"\nfn f(u url.URL) { u }\n", &noGoPackages{})
	if len(errs) > 0 {
		t.Fatal(messages(errs))
	}
}

func TestGoTypeErrors(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, want string }{
		"unknown member": {"import go \"net/url\"\nfn f(u url.nope) { u }\n", "package url has no type nope"},
		"not imported":   {"fn f(u url.URL) { u }\n", "url is not a Go package imported with import go"},
		"imported other": {"import go \"time\"\nfn f(u url.URL) { u }\n", "url is not a Go package imported with import go"},
		"too many dots":  {"import go \"net/url\"\nfn f(u a.url.URL) { u }\n", "a.url.URL is not a type: write package.Type"},
		"not a type":     {"import go \"net/url\"\nfn f(u url.parse) { u }\n", "url.parse is not a type"},
	} {
		_, errs := goCheck(t, tc.src, urlGo)
		if len(errs) != 1 || !strings.Contains(errs[0].Message, tc.want) {
			t.Errorf("%s: got %q, want one containing %q", name, messages(errs), tc.want)
			continue
		}
		if errs[0].Pos.Line != 2 && name != "not imported" {
			t.Errorf("%s: error at line %d, want the type's line", name, errs[0].Pos.Line)
		}
	}
}

func TestGoTypeErrorsWithoutGoPackagesStillSayNotImported(t *testing.T) {
	t.Parallel()
	_, errs := goCheck(t, "fn f(u url.URL) { u }\n", nil)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "not a Go package imported") {
		t.Errorf("got %q", messages(errs))
	}
}

func TestWhiskerSaysImportGo(t *testing.T) {
	t.Parallel()
	prog, perrs := whisker.Parse("fn f(u url.URL) Int { 1 }\n", "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	_, errs := checker.New(checker.WithGoPackages(urlGo)).Check(prog)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "import go") {
		t.Errorf("got %q", messages(errs))
	}
}

func TestNamedBasicGoTypeTakesAndGivesItsRepr(t *testing.T) {
	t.Parallel()
	src := "import go \"time\"\nfn wait(d time.Duration) Int { d }\nfn secs(n Int) time.Duration { n }\nprint(wait(5))\nprint(secs(3) + 1)\n"
	if _, errs := goCheck(t, src, urlGo); len(errs) > 0 {
		t.Errorf("an int and a Duration agree: %s", messages(errs))
	}
	bad := "import go \"time\"\nfn wait(d time.Duration) { d }\nprint(wait(\"soon\"))\n"
	if _, errs := goCheck(t, bad, urlGo); !strings.Contains(messages(errs), "Argument 1: expected time.Duration but got String") {
		t.Errorf("a string is not a Duration: %q", messages(errs))
	}
}

// A package that was read and lacks the member a program calls or reads is an
// error of the checker, so a gate that does not build (check, verify) says so.
func TestGoPackageMemberTheReadPackageLacksIsRefused(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"call": "import go \"net/url\"\nx := url.nosuch(\"a\")\n",
		"read": "import go \"net/url\"\nx := url.nosuch\n",
	} {
		t.Run(name, func(t *testing.T) {
			prog, perrs := whisker.Parse(src, "t.wsk")
			if len(perrs) > 0 {
				t.Fatal(perrs)
			}
			_, errs := checker.New(checker.WithGoPackages(urlGo), checker.WithGoMemberErrors()).Check(prog)
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), `Go package "net/url" has no member for url.nosuch`) {
				t.Errorf("got %v", messages(errs))
			}
		})
	}
}

// A package that could not be read leaves the member undetermined, as before,
// unless the caller asked for member errors: then it is an error that carries
// the reason, since a gate that goes on without the package passes what it
// could not look at.
func TestGoPackageMemberOfAnUnreadablePackage(t *testing.T) {
	t.Parallel()
	src := "import go \"net/url\"\nx := url.nosuch(\"a\")\n"
	prog, perrs := whisker.Parse(src, "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	if _, errs := checker.New(checker.WithGoPackages(&noGoPackages{})).Check(prog); len(errs) > 0 {
		t.Fatalf("without the option: %v", messages(errs))
	}
	_, errs := checker.New(checker.WithGoPackages(&noGoPackages{}), checker.WithGoMemberErrors()).Check(prog)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "could not be read") {
		t.Fatalf("with the option: %v", messages(errs))
	}
}

// [F6] A Go type named from a package that could not be read is an error too
// for a caller that asked for member errors, and is left to the build
// otherwise.
func TestGoTypeOfAnUnreadablePackage(t *testing.T) {
	t.Parallel()
	src := "import go \"net/url\"\n\nfn f(u url.URL) Int {\n  1\n}\n"
	prog, perrs := whisker.Parse(src, "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	if _, errs := checker.New(checker.WithGoPackages(&noGoPackages{})).Check(prog); len(errs) > 0 {
		t.Fatalf("without the option: %v", messages(errs))
	}
	_, errs := checker.New(checker.WithGoPackages(&noGoPackages{}), checker.WithGoMemberErrors()).Check(prog)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "could not be read") || !strings.Contains(errs[0].Error(), "url.URL") {
		t.Fatalf("with the option: %v", messages(errs))
	}
}

// Without the option the member stays undetermined, as the build has the last
// word on it.
func TestGoPackageMemberTheReadPackageLacksIsLeftToTheBuildByDefault(t *testing.T) {
	t.Parallel()
	if _, errs := goCheck(t, "import go \"net/url\"\nx := url.nosuch(\"a\")\n", urlGo); len(errs) > 0 {
		t.Fatal(messages(errs))
	}
}

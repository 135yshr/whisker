package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/goreader"
)

// regexpStd is the Std of the only regexp call F makes.
func regexpStd(t *testing.T, f *goreader.Func) *goreader.Std {
	t.Helper()
	var found *goreader.Std
	var walk func(goreader.Expr)
	walk = func(e goreader.Expr) {
		switch e := e.(type) {
		case *goreader.Call:
			if s, ok := goreader.Model(e.Func); ok && s.Pkg == "regexp" {
				found = s
			}
			for _, a := range e.Args {
				walk(a)
			}
		case *goreader.Binary:
			walk(e.X)
			walk(e.Y)
		case *goreader.Unary:
			walk(e.X)
		}
	}
	var stmts func([]goreader.Stmt)
	stmts = func(ss []goreader.Stmt) {
		for _, s := range ss {
			switch s := s.(type) {
			case *goreader.Return:
				for _, v := range s.Values {
					walk(v)
				}
			case *goreader.Assign:
				for _, v := range s.Values {
					walk(v)
				}
			case *goreader.If:
				walk(s.Cond)
				stmts(s.Then)
				stmts(s.Else)
			}
		}
	}
	stmts(f.Body)
	if found == nil {
		t.Fatalf("%s calls no regexp function", f.Qualified)
	}
	return found
}

// A match with a constant pattern is read, wherever the Regexp comes from
// that the issue names: compiled where it is used, a local variable set once,
// a package variable nothing assigns, and the functions of the package.
func TestARegexpOfAConstantPatternIsRead(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for _, c := range []struct{ name, src, pattern, std string }{
		{"compiled where it is used", "func F(s string) bool { return regexp.MustCompile(`^a+$`).MatchString(s) }", "^a+$", "MatchString"},
		{"a local variable", "func F(s string) bool {\n\tre := regexp.MustCompile(`b`)\n\treturn re.MatchString(s)\n}", "b", "MatchString"},
		{"a local declared with var", "func F(s string) bool {\n\tvar re = regexp.MustCompile(`c`)\n\treturn re.MatchString(s)\n}", "c", "MatchString"},
		{"Compile, whose error is nil", "func F(s string) bool {\n\tre, err := regexp.Compile(`d`)\n\tif err != nil {\n\t\treturn false\n\t}\n\treturn re.MatchString(s)\n}", "d", "MatchString"},
		{"a package variable", "var re = regexp.MustCompile(`e`)\n\nfunc F(s string) bool { return re.MatchString(s) }", "e", "MatchString"},
		{"an exported package variable", "var Re = regexp.MustCompile(`f`)\n\nfunc F(s string) bool { return Re.MatchString(s) }", "f", "MatchString"},
		{"regexp.MatchString", "func F(s string) bool {\n\tok, err := regexp.MatchString(`g`, s)\n\treturn ok && err == nil\n}", "g", "MatchString"},
		{"a constant pattern", "const p = `h` + `i`\n\nfunc F(s string) bool { return regexp.MustCompile(p).MatchString(s) }", "hi", "MatchString"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, "import \"regexp\"\n\n"+c.src), "F")
			s := regexpStd(t, f)
			if s.Pattern != c.pattern || s.Name != c.std || len(s.Args) != 1 {
				t.Errorf("read as %s(%q) of %d values", s.Name, s.Pattern, len(s.Args))
			}
		})
	}
}

// A pattern that does not compile, given to regexp.MustCompile in a function,
// is the panic it is, with Go's message.
func TestMustCompileOfAPatternThatDoesNotCompileIsAPanic(t *testing.T) {
	t.Parallel()
	f := mustRead(t, lib(t, "import \"regexp\"\n\nfunc F(s string) bool {\n\tre := regexp.MustCompile(`a(`)\n\treturn re.MatchString(s)\n}"), "F")
	p, ok := f.Body[0].(*goreader.Panic)
	if !ok {
		t.Fatalf("the body starts with %T", f.Body[0])
	}
	want := "regexp: Compile(`a(`): error parsing regexp: missing closing ): `a(`"
	if p.Message != want {
		t.Errorf("the panic is %q, want %q", p.Message, want)
	}
}

// What is not matching with a constant pattern is refused, and says why.
func TestWhatRegexpDoesBesidesMatchingIsRefused(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for _, c := range []struct{ name, src, reason string }{
		{"a pattern made at run time", "func F(p, s string) bool { return regexp.MustCompile(p).MatchString(s) }", "the pattern given to regexp.MustCompile is read only as a constant"},
		{"a pattern made at run time, given to MatchString", "func F(p, s string) bool {\n\tok, _ := regexp.MatchString(p, s)\n\treturn ok\n}", "the pattern given to regexp.MatchString is read only as a constant"},
		{"FindString", "func F(s string) string { return regexp.MustCompile(`a`).FindString(s) }", "a call of regexp.Regexp.FindString is not read: of a Regexp, only MatchString and Match are modeled"},
		{"FindStringSubmatch", "func F(s string) int { return len(regexp.MustCompile(`a`).FindStringSubmatch(s)) }", "a call of regexp.Regexp.FindStringSubmatch is not read"},
		{"ReplaceAllString", "func F(s string) string { return regexp.MustCompile(`a`).ReplaceAllString(s, `b`) }", "a call of regexp.Regexp.ReplaceAllString is not read"},
		{"Split", "func F(s string) int { return len(regexp.MustCompile(`a`).Split(s, -1)) }", "a call of regexp.Regexp.Split is not read"},
		{"MatchReader", "func F(s string) bool { return regexp.MustCompile(`a`).MatchReader(nil) }", "a call of regexp.Regexp.MatchReader is not read"},
		{"CompilePOSIX", "func F(s string) bool {\n\tre, _ := regexp.CompilePOSIX(`a`)\n\treturn re.MatchString(s)\n}", "a call of regexp.CompilePOSIX is not read: a POSIX pattern, which matches leftmost-longest, is not modeled"},
		{"MustCompilePOSIX", "func F(s string) bool { return regexp.MustCompilePOSIX(`a`).MatchString(s) }", "a call of regexp.MustCompilePOSIX is not read"},
		{"QuoteMeta", "func F(s string) string { return regexp.QuoteMeta(s) }", "a call of regexp.QuoteMeta is not read"},
		{"Longest", "func F(s string) bool {\n\tre := regexp.MustCompile(`a`)\n\tre.Longest()\n\treturn re.MatchString(s)\n}", "a statement that is only an expression is not read"},
		{"a local assigned again", "func F(s string) bool {\n\tre := regexp.MustCompile(`a`)\n\tif s == \"\" {\n\t\tre = regexp.MustCompile(`b`)\n\t}\n\treturn re.MatchString(s)\n}", "re is set to a Regexp and assigned again"},
		{"a package variable assigned", "var re = regexp.MustCompile(`a`)\n\nfunc G() int {\n\tre = regexp.MustCompile(`b`)\n\treturn 0\n}\n\nfunc F(s string) bool { return re.MatchString(s) }", "re is used at lib/lib.go:8 other than to match with"},
		{"a package variable changed in place", "var re = regexp.MustCompile(`a`)\n\nfunc G() int {\n\t_ = re.UnmarshalText([]byte(`b`))\n\treturn 0\n}\n\nfunc F(s string) bool { return re.MatchString(s) }", "re is used at lib/lib.go:8 other than to match with"},
		{"a package variable changed through its pointer", "var re = regexp.MustCompile(`a`)\n\nfunc G() int {\n\t*re = *regexp.MustCompile(`b`)\n\treturn 0\n}\n\nfunc F(s string) bool { return re.MatchString(s) }", "re is used at lib/lib.go:8 other than to match with"},
		{"a package variable copied", "var re = regexp.MustCompile(`a`)\n\nvar other = re\n\nfunc F(s string) bool { return re.MatchString(s) }", "re is used at lib/lib.go:7 other than to match with"},
		{"an exported package variable changed in another package", "var Re = regexp.MustCompile(`a`)\n\nfunc F(s string) bool { return Re.MatchString(s) }", "Re is used at other/other.go"},
		{"a package variable that is not compiled from a constant", "var p = \"a\"\n\nvar re = regexp.MustCompile(p)\n\nfunc F(s string) bool { return re.MatchString(s) }", "the package variable re is read only as a Regexp declared var re = regexp.MustCompile"},
		{"a package variable that does not compile", "var re = regexp.MustCompile(`a(`)\n\nfunc F(s string) bool { return re.MatchString(s) }", "the pattern \"a(\" of re does not compile"},
		{"Compile of a pattern that does not compile", "func F(s string) bool {\n\tre, err := regexp.Compile(`a(`)\n\tif err != nil {\n\t\treturn false\n\t}\n\treturn re.MatchString(s)\n}", "the pattern \"a(\" does not compile"},
		{"MatchString of a pattern that does not compile", "func F(s string) bool {\n\tok, _ := regexp.MatchString(`a(`, s)\n\treturn ok\n}", "the pattern \"a(\" does not compile"},
		{"a Regexp passed on", "func g(re *regexp.Regexp) bool { return true }\n\nfunc F(s string) bool { return g(regexp.MustCompile(`a`)) }", "regexp.MustCompile is read only where a new variable is set to it once"},
		{"a Regexp as a parameter", "func F(re *regexp.Regexp, s string) bool { return re.MatchString(s) }", "a Regexp is not a value that is read"},
		{"Match of bytes", "func F(b []byte) bool { return regexp.MustCompile(`a`).Match(b) }", "a slice of bytes is not read here"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"lib/lib.go": "package lib\n\nimport \"regexp\"\n\n" + c.src}
			if c.name == "an exported package variable changed in another package" {
				files["other/other.go"] = "package other\n\nimport (\n\t\"regexp\"\n\n\t\"" + module + "/lib\"\n)\n\nfunc G() {\n\t*lib.Re = *regexp.MustCompile(`b`)\n}\n"
			}
			_, rej := newReader(t, files).Read(libPath, "F")
			if rej == nil {
				t.Fatal("should be refused")
			}
			if !strings.Contains(rej.Error(), c.reason) {
				t.Errorf("got %q, want it to say %q", rej.Error(), c.reason)
			}
		})
	}
}

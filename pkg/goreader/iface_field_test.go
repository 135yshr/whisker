package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

const holderGo = `type Repo interface{ Get() int }

type Service struct {
	repo Repo
	n    int
}

type real struct{ n int }

func (r real) Get() int { return 1 }

`

// A struct with a field that is an interface with a model is read where one
// state can stand for every interface in the function, and refused elsewhere.
func TestAnInterfaceInAFieldIsReadOrRefused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, want string }{
		{"put in a field", "func F(r Repo) *Service { return &Service{repo: r} }", ""},
		{"called", "func F(s Service) int { return s.repo.Get() }", ""},
		{"called where it is assigned", "func F(s Service) int {\n\tn := s.repo.Get() + s.n\n\treturn n\n}", ""},
		{"handed on", "func G(r Repo) int { return r.Get() }\n\nfunc F(s *Service) int { return G(s.repo) }", ""},
		{"compared with nil", "func F(s *Service) bool { return s.repo == nil }", ""},
		{"left out", "func F(n int) *Service { return &Service{n: n} }", ""},
		{"nil handed over", "func G(r Repo) *Service { return &Service{repo: r} }\n\nfunc F(n int) *Service { return G(nil) }", ""},
		{"a value of the module's in the field", "func F(n int) *Service { return &Service{repo: real{}} }", "a field that is an interface that has a model is read only when it is given nil, or an interface of that type the function was handed"},
		{"a value of the module's handed over", "func G(r Repo) int { return r.Get() }\n\nfunc F(n int) int { return G(real{n: n}) }", "a value of a type of the module's, handed over as an interface that has a model, is not read"},
		{"kept in a variable", "func F(s *Service) int {\n\tr := s.repo\n\treturn r.Get()\n}", "an interface that has a model is only called"},
		{"returned", "func F(s *Service) Repo { return s.repo }", "interfaces are not read"},
		{"type asserted", "func F(s *Service) bool {\n\t_, ok := s.repo.(real)\n\treturn ok\n}", "is not read"},
		{"two structs", "func F(a, b *Service) int { return a.n }", "a function that takes two interfaces that have a model is not read"},
		{"a struct and an interface", "func F(a *Service, r Repo) int { return r.Get() }", "a function that takes two interfaces that have a model is not read"},
		{"a receiver and a struct", "func (s *Service) M(o *Service) int { return o.repo.Get() }\n\nfunc F(s *Service) int { return s.M(s) }", "a function that takes two interfaces that have a model is not read"},
		{"two fields", "type Two struct{ a, b Repo }\n\nfunc F(t *Two) int { return 0 }", "a struct with two fields that are interfaces that have a model is not read"},
		{"in a slice", "func F(s []Service) int { return len(s) }", "not inside another value"},
		{"in a map", "func F(s map[string]*Service) int { return len(s) }", "not inside another value"},
		{"in an array", "func F(s [2]Service) int { return len(s) }", "not inside another value"},
		{"in a struct", "type App struct{ s *Service }\n\nfunc F(a App) int { return 0 }", "not inside another value"},
		{"embedded", "type App struct{ Service }\n\nfunc F(a App) int { return a.repo.Get() }", "not inside another value"},
		{"called in a loop", "func F(s *Service) int {\n\tt := 0\n\tfor i := 0; i < 3; i++ {\n\t\tt += s.repo.Get()\n\t}\n\treturn t\n}", "a call through an interface in a loop is not read"},
		{"called in a loop by another", "func G(s *Service) int { return s.repo.Get() }\n\nfunc F(s *Service) int {\n\tt := 0\n\tfor i := 0; i < 3; i++ {\n\t\tt += G(s)\n\t}\n\treturn t\n}", "a call, in a loop, of lib.G, which calls an interface, is not read"},
		{"called in the bound of a loop by another", "func G(s *Service) int { return s.repo.Get() }\n\nfunc F(s *Service) int {\n\tt := 0\n\tfor i := 0; i < G(s); i++ {\n\t\tt++\n\t}\n\treturn t\n}", "a call, in the bound of a loop, of lib.G, which calls an interface, is not read"},
		{"called by a function that calls itself", "func F(s *Service, n int) int {\n\tif n == 0 {\n\t\treturn s.repo.Get()\n\t}\n\treturn F(s, n-1)\n}", "a function that calls itself and takes an interface is not read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := lib(t, holderGo+tc.src+"\n")
			r.Model(libPath + ".Repo")
			_, rej := r.Read(libPath, "F")
			switch {
			case tc.want == "" && rej != nil:
				t.Errorf("should be read, but: %v", rej)
			case tc.want != "" && (rej == nil || !strings.Contains(rej.Error(), tc.want)):
				t.Errorf("want %q, got %v", tc.want, rej)
			}
		})
	}
}

// With no model the interface is refused as it always was.
func TestAnInterfaceInAFieldWithNoModelIsRefused(t *testing.T) {
	t.Parallel()
	_, rej := lib(t, holderGo+"func F(s *Service) int { return s.n }\n").Read(libPath, "F")
	if rej == nil || !strings.Contains(rej.Error(), "interfaces are not read") {
		t.Errorf("got %v", rej)
	}
	if goreader.HoldsModel(goreader.Type{Kind: goreader.PointerKind, Elem: &goreader.Type{Kind: goreader.Struct}}) {
		t.Error("a struct with no such field holds a model")
	}
}

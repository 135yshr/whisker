package checker_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/types"
)

var reqType = types.GoType{Pkg: "net/http", PkgName: "http", Name: "Request", Members: fakeMembers{
	"RequestURI": field("RequestURI", tString),
	"RawQuery":   field("RawQuery", tString),
	"Method":     field("Method", tString),
}}

var reqGo = fakeGo{
	"net/http.request": goFn("net/http", "Request", types.GoFunc{Results: []types.Type{reqType}}),
}

// [37] Fields are matched by the rule a package's members are: the program's
// spelling, with only its own underscores removed, against Go's name.
func TestGoFieldNamesFollowTheMemberMatchingRule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
	}{
		{"camel", "import go \"net/http\"\n\nr := http.request()\nx := r.rawQuery\n"},
		{"camel with the acronym as a word", "import go \"net/http\"\n\nr := http.request()\nx := r.requestUri\n"},
		{"lowercase", "import go \"net/http\"\n\nr := http.request()\nx := r.requesturi\n"},
		{"acronym", "import go \"net/http\"\n\nr := http.request()\nx := r.requestURI\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			info, errs := goCheck(t, tt.src, reqGo)
			if len(errs) > 0 {
				t.Fatal(messages(errs))
			}
			if got := info.VarTypes["x"]; got == nil || got.String() != "string" {
				t.Errorf("x has type %v, want string", got)
			}
		})
	}
}

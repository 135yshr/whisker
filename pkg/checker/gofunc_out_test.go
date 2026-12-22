package checker_test

import (
	"strings"
	"testing"
)

func TestOutParamGoesOnlyWhereTheParameterIsAPointerOrAny(t *testing.T) {
	t.Parallel()
	tests := []struct{ imports, expr, want string }{
		{"import go \"encoding/json\"\n", "json.unmarshal(\"{}\", _)", ""},
		{"import go \"fmt\"\n", "fmt.sprintf(\"%v\", _)", ""},
		{"import go \"fmt\"\n", "fmt.sprintf(\"%v %v\", 1, _)", ""},
		{"import go \"encoding/json\"\n", "json.unmarshal(_, _)", "json.unmarshal argument 1: _ marks where a Go function writes its result, so the parameter has to be a pointer or any; this one is string"},
		{"import go \"strings\"\n", "strings.toUpper(_)", "strings.toUpper argument 1: _ marks where a Go function writes its result, so the parameter has to be a pointer or any; this one is string"},
		// The value on the pipe's left is argument 1.
		{"import go \"strings\"\n", "\"a\" |> strings.count(_)", "strings.count argument 2: _ marks"},
	}
	for _, tt := range tests {
		_, errs := varOf(t, tt.imports, tt.expr)
		if tt.want == "" {
			if errs != "" {
				t.Errorf("%s: unexpected errors %q", tt.expr, errs)
			}
			continue
		}
		if !strings.Contains(errs, tt.want) {
			t.Errorf("%s: errors %q, want %q", tt.expr, errs, tt.want)
		}
	}
}

func TestOutParamsFoldIntoTheResult(t *testing.T) {
	t.Parallel()
	got, errs := varOf(t, "import go \"fmt\"\n", "fmt.sprintf(\"%v\", _)")
	if errs != "" || got != "(any, string)" {
		t.Errorf("type %q, errors %q", got, errs)
	}
}

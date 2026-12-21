package ast_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
)

func TestTheoremNameOfARequirementID(t *testing.T) {
	for id, want := range map[string]string{
		"PASSWORD-2":  "PASSWORD_2",
		"PASSWORD_2":  "PASSWORD_2",
		"auth.login":  "auth_login",
		"1-2":         "req_1_2",
		"#194":        "req__194",
		"要件 3":        "req____3",
		"plainName12": "plainName12",
		// Lean takes no name that is `_` alone, and keeps `_root_` and the
		// names that start with `_` for its own.
		"-":      "req__",
		"要":      "req__",
		"_root_": "req__root_",
		"_x":     "req__x",
	} {
		if got := ast.TheoremName(id); got != want {
			t.Errorf("TheoremName(%q) = %q, want %q", id, got, want)
		}
	}
}

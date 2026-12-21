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
		"#194":        "_194",
		"要件 3":        "___3",
		"plainName12": "plainName12",
	} {
		if got := ast.TheoremName(id); got != want {
			t.Errorf("TheoremName(%q) = %q, want %q", id, got, want)
		}
	}
}

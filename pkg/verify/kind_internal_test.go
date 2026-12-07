package verify

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/ast"
)

// An expression that is not translated is named in the reason. One that cannot
// be written out (ast.ExprString answers `…` for it) is named by its kind
// instead, so a reason never says `…`.
func TestTheUnsupportedMessageNeverSaysAnEllipsis(t *testing.T) {
	cases := []struct {
		e    ast.Expr
		want string
	}{
		{&ast.UpdateExpr{Base: &ast.Ident{Name: "u"}}, "the expression (an UpdateExpr) is not supported"},
		{&ast.UnitLit{}, "the expression nil is not supported"},
		{&ast.IndexExpr{Left: &ast.Ident{Name: "xs"}, Index: &ast.IntLit{Value: 0}}, "the expression xs[0] is not supported"},
	}
	for _, c := range cases {
		_, err := (&translator{}).expr(c.e, scope{"u": {}, "xs": {}}, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "…") {
			t.Errorf("%T: want %q, got %v", c.e, c.want, err)
		}
	}
}

package verify

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
)

// An expression that is not translated is named in the reason. One that cannot
// be written out (ast.ExprString answers `…` for it) is named by its kind
// instead, in the words the spec uses, so a reason never says `…` and never
// names a Go type.
func TestTheUnsupportedMessageNeverSaysAnEllipsis(t *testing.T) {
	t.Parallel()
	u := &ast.UpdateExpr{Base: &ast.Ident{Name: "u"}}
	xs := &ast.Ident{Name: "xs"}
	zero := &ast.IntLit{Value: 0}
	cases := []struct {
		name string
		e    ast.Expr
		want string
	}{
		{"a record update", u, "the expression (a record update) is not supported"},
		{"a nil literal is written out", &ast.UnitLit{}, "the expression nil is not supported"},
		{"an index is written out", &ast.IndexExpr{Left: xs, Index: zero}, "the expression xs[0] is not supported"},
		{"an index of a record update", &ast.IndexExpr{Left: u, Index: zero}, "the expression (a record update) is not supported"},
		{"a member of a record update", &ast.MemberExpr{Object: u, Member: "age"}, "the expression (a record update) is not supported"},
		{"a try of a record update", &ast.TryExpr{X: u}, "the expression (a record update) is not supported"},
		{"a pipe into a record update", &ast.PipeExpr{Left: xs, Right: u}, "the expression (a record update) is not supported"},
		{"a member of a function literal", &ast.MemberExpr{Object: &ast.LambdaExpr{}, Member: "f"}, "the expression (a function literal) is not supported"},
		{"an index of a dict", &ast.IndexExpr{Left: xs, Index: &ast.MapLit{}}, "the expression (a dict) is not supported"},
		{"an index of a match", &ast.IndexExpr{Left: xs, Index: &ast.MatchExpr{}}, "the expression (a match) is not supported"},
		{"an index of an if", &ast.IndexExpr{Left: xs, Index: &ast.IfStmt{}}, "the expression (an if) is not supported"},
		{"an index of a block", &ast.IndexExpr{Left: xs, Index: &ast.BlockExpr{}}, "the expression (a block) is not supported"},
	}
	for _, c := range cases {
		_, err := (&translator{}).expr(c.e, scope{"u": {}, "xs": {}}, nil)
		if err == nil {
			t.Errorf("%s: want %q, got no error", c.name, c.want)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q, got %v", c.name, c.want, err)
		}
		for _, bad := range []string{"…", "Expr", "ast."} {
			if strings.Contains(err.Error(), bad) {
				t.Errorf("%s: the reason has %q in it: %v", c.name, bad, err)
			}
		}
	}
}

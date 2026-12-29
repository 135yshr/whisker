package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"strconv"
	"strings"
)

// Calls of errors, fmt and strconv that make an error or a string are not read
// from their source: verify models them (see pkg/verify/gotext.go), as a Std
// of a Func made for each call (see stdCall). Only a call from Go is read so:
// from Whisker these packages are Go that is not read, as before.
//
// An error errors.New or fmt.Errorf makes is a new one, equal in Go to nothing
// but itself, which the model, holding its message, does not tell: binary and
// switchStmt refuse to compare two errors unless one is nil or a sentinel
// error, which a made error is never.

// textFuncs are the functions read here, by package.
var textFuncs = map[string][]string{
	"errors": {"New"},
	"fmt":    {"Errorf"},
}

var errorType = Type{Kind: Error, Go: "error"}

// textCall reads the call e of fo, a function of one of textFuncs' packages.
func (t *fn) textCall(e *ast.CallExpr, fo *types.Func) Expr {
	path, name := fo.Pkg().Path(), fo.Name()
	q := fo.Pkg().Name() + "." + name
	if e.Ellipsis.IsValid() {
		t.reject(e.Pos(), "passing a slice to %s with ... is not read", q)
	}
	switch q {
	case "errors.New":
		msg := t.expr(e.Args[0])
		return t.modelledCall(e, &Std{Pkg: path, Name: name}, q, []Expr{msg}, errorType)
	case "fmt.Errorf":
		return t.errorf(e)
	}
	t.reject(e.Pos(), "a call of %s is not read", q)
	return nil
}

// errorf reads fmt.Errorf of a constant format with nothing to put in it: the
// error errors.New makes of that message.
func (t *fn) errorf(e *ast.CallExpr) Expr {
	format := t.formatOf(e, "fmt.Errorf", 0)
	if len(e.Args) != 1 || strings.Contains(format, "%") {
		t.reject(e.Pos(), "fmt.Errorf is read only with a constant format that has no verb")
	}
	msg := &Lit{T: stringType, Str: format, At: t.pos(e.Pos())}
	return t.modelledCall(e, &Std{Pkg: "errors", Name: "New"}, "errors.New", []Expr{msg}, errorType)
}

// formatOf is the constant format, the argument at of the call e of q.
func (t *fn) formatOf(e *ast.CallExpr, q string, at int) string {
	tv, ok := t.p.info.Types[e.Args[at]]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		t.reject(e.Args[at].Pos(), "%s is read only with a constant format", q)
	}
	return constant.StringVal(tv.Value)
}

// modelledCall is the call e of the function q that std models, which is given
// the values args and gives one result of the type res: a Call of a Func made
// for it, so that the arguments are evaluated once, as stdCall's.
func (t *fn) modelledCall(e *ast.CallExpr, std *Std, q string, args []Expr, res ...Type) Expr {
	at := t.pos(e.Pos())
	std.At = at
	std.T = res
	g := &Func{Pkg: std.Pkg, Name: std.Name, Qualified: q, At: at}
	for i, a := range args {
		p := Param{Name: fmt.Sprintf("a%d", i), Type: a.Type()}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: p.Type, At: at})
		g.Name += "." + strconv.Itoa(int(p.Type.Kind))
	}
	for _, r := range res {
		g.Results = append(g.Results, Param{Type: r})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	// A message is often not proved anything of (see Func.HardToProve).
	t.f.Hard = true
	return &Call{Func: g, Args: args, Results: std.T, At: at}
}

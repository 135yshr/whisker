package compiler

import (
	"cmp"
	goast "go/ast"
	"go/constant"
	"go/parser"
	gotoken "go/token"
	gotypes "go/types"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/pkg/suggest"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// This file reads what a module itself calls its functions with: its tests, its
// examples and the code in its README. They are parsed, and never run.

const (
	// maxSeeds is how many seeds one version gives a function, and maxFile how
	// many bytes of a file are read.
	maxSeeds, maxFile = 200, 1 << 20
	// maxPool is how many single literals a parameter is given.
	maxPool = 60
	// maxBuilt is how many parts of values are made of what one file writes,
	// and maxRows how many rows of tables it gives the functions it calls. A
	// name may stand for a list that names others, and a table may be ranged
	// over in any number of functions, so that a small file would else ask for
	// all the memory there is.
	maxBuilt, maxRows = 200_000, 50_000
)

// Seeds are the calls and tables of one version of a package.
type Seeds struct {
	v *GoVersion
	// calls are by the name called, and rows by the names the function that
	// holds the table calls.
	calls map[string][]seedCall
	rows  map[string][]seedRow
	// literals are every literal written, with where.
	literals []seedExpr
	// built and listed are what each file has used of maxBuilt and maxRows.
	built, listed map[string]int
}

// spend takes n of the parts of values the file may still be made into, and
// reports whether there were as many.
func (s *Seeds) spend(file string, n int) bool {
	if s.built[file] > maxBuilt-n {
		return false
	}
	s.built[file] += n
	return true
}

// spent reports whether the file may be made into no more.
func (s *Seeds) spent(file string) bool { return s.built[file] >= maxBuilt }

// table adds the rows of file to those of name, as far as it may.
func (s *Seeds) table(name, file string, rows []seedRow) {
	n := min(len(rows), maxRows-s.listed[file])
	s.listed[file] += n
	s.rows[name] = append(s.rows[name], rows[:n]...)
}

type seedExpr struct {
	expr  goast.Expr
	scope *seedScope
}

type seedCall struct {
	args []goast.Expr
	// on is what a method is called on.
	on    goast.Expr
	scope *seedScope
}

type seedRow struct {
	fields []goast.Expr
	scope  *seedScope
}

// seedScope is where an expression is written: the file, and what the local
// names there were given before it.
type seedScope struct {
	file string
	// names are what each was given, all through the declaration, and at how
	// many of these came before.
	names map[string][]seedGiven
	at    int
}

// seedGiven is what a name was given, the nth of its declaration, which means
// what it did in scope.
type seedGiven struct {
	nth   int
	expr  goast.Expr
	scope *seedScope
}

// given is what name was given last before s, and nil where that is not known.
func (s *seedScope) given(name string) (goast.Expr, *seedScope) {
	all := s.names[name]
	n, _ := slices.BinarySearchFunc(all, s.at, func(g seedGiven, at int) int { return cmp.Compare(g.nth, at) })
	if n == 0 {
		return nil, nil
	}
	return all[n-1].expr, all[n-1].scope
}

// give has name be given e from here on, and is the scope of what follows.
func (s *seedScope) give(name string, e goast.Expr) *seedScope {
	s.names[name] = append(s.names[name], seedGiven{s.at, e, s})
	return &seedScope{file: s.file, names: s.names, at: s.at + 1}
}

// Seeds reads the test files and the README of the package.
func (v *GoVersion) Seeds() *Seeds {
	s := &Seeds{v: v, calls: map[string][]seedCall{}, rows: map[string][]seedRow{}, built: map[string]int{}, listed: map[string]int{}}
	dir := v.packageDir()
	read := func(path string) []byte {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxFile {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return text
	}
	// ReadDir is sorted, so that the seeds come in one order.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return s
	}
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.HasSuffix(name, "_test.go"):
			if f, err := parser.ParseFile(gotoken.NewFileSet(), name, read(filepath.Join(dir, name)), parser.SkipObjectResolution); err == nil {
				s.file(f, "the module's tests ("+name+")")
			}
		case strings.HasPrefix(strings.ToUpper(name), "README") && strings.HasSuffix(strings.ToLower(name), ".md"):
			s.readme(string(read(filepath.Join(dir, name))), "the module's "+name)
		}
	}
	return s
}

// readme reads the Go code blocks of text.
func (s *Seeds) readme(text, name string) {
	for _, code := range goBlocks(text) {
		for _, source := range []string{code, "package p\n" + code, "package p\nfunc _() {\n" + code + "\n}"} {
			if f, err := parser.ParseFile(gotoken.NewFileSet(), name, source, parser.SkipObjectResolution); err == nil {
				s.file(f, name)
				break
			}
		}
	}
}

// fenceOf is the mark that starts or ends a code block on line, three or more of
// ` or ~, and what follows it, or "".
func fenceOf(line string) (mark, rest string) {
	line = strings.TrimSpace(line)
	rest = strings.TrimLeft(line, "`")
	if rest == line {
		rest = strings.TrimLeft(line, "~")
	}
	if mark = line[:len(line)-len(rest)]; len(mark) < 3 {
		return "", ""
	}
	return mark, strings.TrimSpace(rest)
}

// goBlocks are the code blocks of Go in the Markdown text.
func goBlocks(text string) (out []string) {
	var open, lang string
	var code strings.Builder
	for line := range strings.Lines(text) {
		mark, rest := fenceOf(line)
		switch {
		case open == "":
			// What follows ` in a line with more of them is code in the text.
			if mark != "" && (mark[0] == '~' || !strings.Contains(rest, "`")) {
				open = mark
				lang, _, _ = strings.Cut(rest, " ")
				code.Reset()
			}
		case mark != "" && mark[0] == open[0] && len(mark) >= len(open) && rest == "":
			if lang == "go" || lang == "golang" {
				out = append(out, code.String())
			}
			open = ""
		default:
			code.WriteString(line)
		}
	}
	return out
}

// file takes what one file calls and lists.
func (s *Seeds) file(f *goast.File, file string) {
	for _, d := range f.Decls {
		scope := &seedScope{file: file, names: map[string][]seedGiven{}}
		given := func(names []*goast.Ident, values []goast.Expr) {
			if len(names) != len(values) {
				return
			}
			for i, n := range names {
				scope = scope.give(n.Name, values[i])
			}
		}
		var called []string
		var rows []seedRow
		var visit func(n goast.Node) bool
		// before visits what is written where the names are not given yet.
		before := func(of []goast.Expr) {
			for _, e := range of {
				goast.Inspect(e, visit)
			}
		}
		visit = func(n goast.Node) bool {
			switch n := n.(type) {
			case *goast.AssignStmt:
				before(n.Lhs)
				before(n.Rhs)
				if len(n.Lhs) >= 1 && len(n.Rhs) == 1 {
					if id, ok := n.Lhs[0].(*goast.Ident); ok {
						given([]*goast.Ident{id}, n.Rhs)
					}
				}
				return false
			case *goast.ValueSpec:
				before(n.Values)
				given(n.Names, n.Values)
				return false
			case *goast.BasicLit:
				s.literals = append(s.literals, seedExpr{n, scope})
			case *goast.CallExpr:
				call := seedCall{args: n.Args, scope: scope}
				callee := n.Fun
				if i, ok := callee.(*goast.IndexExpr); ok {
					callee = i.X
				}
				var name string
				switch fun := callee.(type) {
				case *goast.Ident:
					name = fun.Name
				case *goast.SelectorExpr:
					name, call.on = fun.Sel.Name, fun.X
				}
				// json.Unmarshal calls the UnmarshalJSON of what it is given.
				if from, ok := call.on.(*goast.Ident); ok && from.Name == "json" && name == "Unmarshal" && len(n.Args) == 2 {
					s.calls["UnmarshalJSON"] = append(s.calls["UnmarshalJSON"], seedCall{on: n.Args[1], args: n.Args[:1], scope: scope})
				}
				if name != "" {
					s.calls[name] = append(s.calls[name], call)
					called = append(called, name)
				}
			case *goast.CompositeLit:
				// A table is a list of lists of values.
				_, isList := n.Type.(*goast.ArrayType)
				isMap, _ := n.Type.(*goast.MapType)
				switch {
				case isList:
					for _, elt := range n.Elts {
						if row, isRow := elt.(*goast.CompositeLit); isRow {
							rows = append(rows, seedRow{valuesOf(row), scope})
						}
					}
				case isMap != nil:
					for _, elt := range n.Elts {
						if kv, ok := elt.(*goast.KeyValueExpr); ok {
							fields := []goast.Expr{kv.Key}
							if row, ok := kv.Value.(*goast.CompositeLit); ok {
								fields = append(fields, valuesOf(row)...)
							} else {
								fields = append(fields, kv.Value)
							}
							rows = append(rows, seedRow{fields, scope})
						}
					}
				}
			}
			return true
		}
		goast.Inspect(d, visit)
		// A table of the file is used by the functions of the file.
		if len(rows) > 0 {
			slices.Sort(called)
			called = slices.Compact(called)
			if g, ok := d.(*goast.GenDecl); ok {
				for _, spec := range g.Specs {
					if vs, ok := spec.(*goast.ValueSpec); ok {
						for _, n := range vs.Names {
							s.table("table "+n.Name, file, rows)
						}
					}
				}
				continue
			}
			for _, c := range called {
				s.table(c, file, rows)
			}
		}
		// The tables of the package that a function ranges over are its own.
		if fn, ok := d.(*goast.FuncDecl); ok && fn.Body != nil {
			var tables []string
			goast.Inspect(fn.Body, func(n goast.Node) bool {
				if r, ok := n.(*goast.RangeStmt); ok {
					if id, ok := r.X.(*goast.Ident); ok {
						tables = append(tables, "table "+id.Name)
					}
				}
				return true
			})
			slices.Sort(called)
			for _, t := range tables {
				for _, c := range slices.Compact(slices.Clone(called)) {
					s.table(c, file, s.rows[t])
				}
			}
		}
	}
}

// valuesOf are the values of the fields of row, in the order they are written.
func valuesOf(row *goast.CompositeLit) []goast.Expr {
	out := make([]goast.Expr, len(row.Elts))
	for i, elt := range row.Elts {
		out[i] = elt
		if kv, ok := elt.(*goast.KeyValueExpr); ok {
			out[i] = kv.Value
		}
	}
	return out
}

// slot is one value of a call, as it is filled from a module's own code.
type slot struct {
	n     int
	plain suggest.Type
	shape *compare.Shape
}

// For are the seeds of the call, from the module at the version label.
func (s *Seeds) For(call GoCall, label string) []compare.Seed {
	key := call.Observed.Key
	name := key[strings.LastIndex(key, ".")+1:]
	var receiver, params []slot
	var maker string
	for n, arg := range call.Args {
		sl := slot{n: n, plain: call.Params[n]}
		if n < len(call.Shapes) {
			sl.shape = call.Shapes[n]
		}
		switch {
		case arg == -1:
			receiver = append(receiver, sl)
		case arg >= 0:
			params = append(params, sl)
		}
	}
	if len(call.Operands) > 0 {
		maker = call.Operands[0].Maker
	}
	var out []compare.Seed
	seen := map[string]bool{}
	add := func(args []rt.Value, file string) {
		if len(out) >= maxSeeds {
			return
		}
		var written strings.Builder
		any := false
		for _, v := range args {
			if v == nil {
				written.WriteString("-;")
				continue
			}
			any = true
			written.WriteString(rttesting.EncodeValue(v) + ";")
		}
		if any && !seen[written.String()] {
			seen[written.String()] = true
			out = append(out, compare.Seed{Args: args, From: file + " at " + label})
		}
	}
	empty := func() []rt.Value { return make([]rt.Value, len(call.Params)) }
	// received fills what the receiver is made of, from the expression e.
	received := func(args []rt.Value, e goast.Expr, scope *seedScope) bool {
		e, scope = scope.through(e)
		made, ok := e.(*goast.CallExpr)
		if maker != "" {
			if !ok || calledName(made) != maker || len(made.Args) < len(receiver) {
				return false
			}
			for i, sl := range receiver {
				v, told := s.value(made.Args[i], scope, sl, 0)
				if !told {
					return false
				}
				args[sl.n] = v
			}
			return true
		}
		if len(receiver) != 1 {
			return false
		}
		v, ok := s.value(e, scope, receiver[0], 0)
		if ok {
			args[receiver[0].n] = v
		}
		return ok
	}
	// Calls of the function with what is written there.
	for _, c := range s.calls[name] {
		if s.spent(c.scope.file) {
			continue
		}
		args := empty()
		if len(receiver) > 0 {
			if c.on == nil {
				continue
			}
			received(args, c.on, c.scope)
		}
		for _, sl := range params {
			arg := call.Args[sl.n]
			if call.Variadic && sl.n == len(call.Params)-1 {
				if arg < len(c.args) {
					list := &goast.CompositeLit{Elts: c.args[arg:]}
					if v, ok := s.value(list, c.scope, sl, 0); ok {
						args[sl.n] = v
					}
				}
				continue
			}
			if arg < len(c.args) {
				if v, ok := s.value(c.args[arg], c.scope, sl, 0); ok {
					args[sl.n] = v
				}
			}
		}
		add(args, c.scope.file)
	}
	// Rows of the tables of what calls it: their values go to the receiver and
	// the parameters by their type, in order.
	for _, row := range s.rows[name] {
		if s.spent(row.scope.file) {
			continue // no value of it is made any more
		}
		args := empty()
		used := 0
		if maker != "" {
			for _, sl := range receiver {
				for ; used < len(row.fields); used++ {
					if v, ok := s.value(row.fields[used], row.scope, sl, 0); ok {
						args[sl.n] = v
						used++
						break
					}
				}
			}
		} else if len(receiver) == 1 {
			for i := used; i < len(row.fields); i++ {
				if received(args, row.fields[i], row.scope) {
					used = i + 1
					break
				}
			}
		}
		for _, sl := range params {
			for i := used; i < len(row.fields); i++ {
				if v, ok := s.value(row.fields[i], row.scope, sl, 0); ok {
					args[sl.n] = v
					used = i + 1
					break
				}
			}
		}
		add(args, row.scope.file)
	}
	// What makes the receiver, as the module makes it.
	if maker != "" {
		for _, c := range s.calls[maker] {
			args := empty()
			if received(args, &goast.CallExpr{Fun: &goast.Ident{Name: maker}, Args: c.args}, c.scope) {
				add(args, c.scope.file)
			}
		}
	} else if len(receiver) == 1 && receiver[0].shape != nil {
		for _, m := range receiver[0].shape.Makers {
			for _, c := range s.calls[m.Name] {
				args := empty()
				if received(args, &goast.CallExpr{Fun: &goast.Ident{Name: m.Name}, Args: c.args}, c.scope) {
					add(args, c.scope.file)
				}
			}
		}
	}
	// Any literal of a parameter's type, one at a time.
	for _, sl := range slices.Concat(receiver, params) {
		if sl.shape != nil {
			continue
		}
		var pool []compare.Seed
		had := map[string]bool{}
		for _, l := range s.literals {
			if !fits(l.expr, sl.plain) {
				continue
			}
			v, ok := s.value(l.expr, l.scope, sl, 0)
			if !ok || had[rttesting.EncodeValue(v)] {
				continue
			}
			had[rttesting.EncodeValue(v)] = true
			args := empty()
			args[sl.n] = v
			pool = append(pool, compare.Seed{Args: args, From: l.scope.file})
		}
		// Spread over all of them, not the first files alone.
		for i := range min(len(pool), maxPool) {
			p := pool[i*len(pool)/min(len(pool), maxPool)]
			add(p.Args, p.From)
		}
	}
	return out
}

// fits reports whether the literal e is written as a value of the type t is.
func fits(e goast.Expr, t suggest.Type) bool {
	lit, ok := e.(*goast.BasicLit)
	if !ok {
		return false
	}
	switch t.Kind {
	case suggest.String:
		return lit.Kind == gotoken.STRING
	case suggest.Int, suggest.UInt:
		return lit.Kind == gotoken.INT
	case suggest.Float:
		return lit.Kind == gotoken.FLOAT
	case suggest.Rune:
		return lit.Kind == gotoken.CHAR
	}
	return false
}

// through follows a name to what it was given.
func (s *seedScope) through(e goast.Expr) (goast.Expr, *seedScope) {
	for range 4 {
		id, ok := e.(*goast.Ident)
		if !ok {
			break
		}
		to, scope := s.given(id.Name)
		if to == nil {
			break
		}
		e, s = to, scope
	}
	return e, s
}

func calledName(c *goast.CallExpr) string {
	switch fun := c.Fun.(type) {
	case *goast.Ident:
		return fun.Name
	case *goast.SelectorExpr:
		return fun.Sel.Name
	}
	return ""
}

// value is what the expression e gives the value sl, where it can be told from
// how it is written.
func (s *Seeds) value(e goast.Expr, scope *seedScope, sl slot, depth int) (rt.Value, bool) {
	if sl.shape == nil {
		return s.plain(e, scope, sl.plain, depth)
	}
	return s.shaped(e, scope, sl.shape, depth)
}

// constantOf is the constant e is written as: literals, the package's
// constants and what operators make of them.
func (s *Seeds) constantOf(e goast.Expr, scope *seedScope, depth int) (constant.Value, bool) {
	if depth > 8 {
		return nil, false
	}
	named := func(name string) (constant.Value, bool) {
		if c, ok := s.v.types.Scope().Lookup(name).(*gotypes.Const); ok {
			return c.Val(), true
		}
		return nil, false
	}
	switch e := e.(type) {
	case *goast.BasicLit:
		c := constant.MakeFromLiteral(e.Value, e.Kind, 0)
		return c, c.Kind() != constant.Unknown
	case *goast.Ident:
		if e.Name == "true" || e.Name == "false" {
			return constant.MakeBool(e.Name == "true"), true
		}
		if to, inner := scope.given(e.Name); to != nil {
			return s.constantOf(to, inner, depth+1)
		}
		return named(e.Name)
	case *goast.SelectorExpr:
		if q, ok := e.X.(*goast.Ident); ok && q.Name == "math" {
			limits := map[string]int64{"MaxInt": math.MaxInt64, "MinInt": math.MinInt64, "MaxInt64": math.MaxInt64, "MinInt64": math.MinInt64,
				"MaxInt32": math.MaxInt32, "MinInt32": math.MinInt32, "MaxInt16": math.MaxInt16, "MaxInt8": math.MaxInt8, "MaxUint32": math.MaxUint32,
				"MaxUint16": math.MaxUint16, "MaxUint8": math.MaxUint8}
			n, ok := limits[e.Sel.Name]
			return constant.MakeInt64(n), ok
		}
		return named(e.Sel.Name)
	case *goast.ParenExpr:
		return s.constantOf(e.X, scope, depth+1)
	case *goast.UnaryExpr:
		x, ok := s.constantOf(e.X, scope, depth+1)
		if !ok || e.Op != gotoken.SUB || x.Kind() != constant.Int && x.Kind() != constant.Float {
			return nil, false
		}
		return constant.UnaryOp(e.Op, x, 0), true
	case *goast.BinaryExpr:
		x, ok := s.constantOf(e.X, scope, depth+1)
		y, too := s.constantOf(e.Y, scope, depth+1)
		if !ok || !too || x.Kind() != y.Kind() {
			return nil, false
		}
		switch {
		case e.Op == gotoken.ADD && x.Kind() == constant.String && len(constant.StringVal(x))+len(constant.StringVal(y)) <= maxTrialString:
			return constant.BinaryOp(x, e.Op, y), true
		case x.Kind() != constant.Int:
			return nil, false
		case e.Op == gotoken.SHL:
			n, exact := constant.Uint64Val(y)
			if !exact || n > 64 {
				return nil, false
			}
			return constant.Shift(x, e.Op, uint(n)), true
		case e.Op == gotoken.ADD || e.Op == gotoken.SUB || e.Op == gotoken.MUL || e.Op == gotoken.OR || e.Op == gotoken.AND:
			return constant.BinaryOp(x, e.Op, y), true
		}
	case *goast.CallExpr:
		// A conversion to a named or a basic type.
		if len(e.Args) == 1 {
			switch name := calledName(e); name {
			case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64", "string", "rune", "byte":
				return s.constantOf(e.Args[0], scope, depth+1)
			default:
				if _, ok := s.v.types.Scope().Lookup(name).(*gotypes.TypeName); ok {
					return s.constantOf(e.Args[0], scope, depth+1)
				}
			}
		}
	}
	return nil, false
}

// plain is what e gives a value of the plain type t.
func (s *Seeds) plain(e goast.Expr, scope *seedScope, t suggest.Type, depth int) (rt.Value, bool) {
	e, scope = scope.through(e)
	if !s.spend(scope.file, 1) {
		return nil, false
	}
	switch x := e.(type) {
	case *goast.CallExpr:
		if len(x.Args) == 1 && t.Kind == suggest.String {
			if a, ok := x.Fun.(*goast.ArrayType); ok {
				if el, ok := a.Elt.(*goast.Ident); ok && el.Name == "byte" {
					return s.plain(x.Args[0], scope, t, depth+1)
				}
			}
		}
	case *goast.CompositeLit:
		if t.Kind == suggest.String {
			// A list of bytes is a text too.
			var b strings.Builder
			if !s.spend(scope.file, len(x.Elts)) {
				return nil, false
			}
			for _, elt := range x.Elts {
				c, ok := s.constantOf(elt, scope, 0)
				if !ok || c.Kind() != constant.Int {
					return nil, false
				}
				n, _ := constant.Int64Val(c)
				b.WriteByte(byte(n))
			}
			return rt.NewString(b.String()), true
		}
		if t.Kind != suggest.List || depth > 4 {
			return nil, false
		}
		if len(x.Elts) > maxBuilt-s.built[scope.file] {
			return nil, false
		}
		items := make([]rt.Value, len(x.Elts))
		for i, elt := range x.Elts {
			v, ok := s.plain(elt, scope, suggest.Type{Kind: t.Elem}, depth+1)
			if !ok {
				return nil, false
			}
			items[i] = v
		}
		return rt.NewList(items...), true
	case *goast.Ident:
		if x.Name == "nil" && (t.Kind == suggest.List || t.Kind == suggest.String) {
			if t.Kind == suggest.String {
				return rt.NewString(""), true
			}
			return rt.NewList(), true
		}
	}
	c, ok := s.constantOf(e, scope, 0)
	if !ok {
		return nil, false
	}
	switch {
	case t.Kind == suggest.String && c.Kind() == constant.String:
		if v := constant.StringVal(c); len(v) <= maxTrialString {
			return rt.NewString(v), true
		}
	case t.Kind == suggest.Bool && c.Kind() == constant.Bool:
		return rt.NewBool(constant.BoolVal(c)), true
	case t.Kind == suggest.Float && (c.Kind() == constant.Float || c.Kind() == constant.Int):
		f, _ := constant.Float64Val(c)
		return rt.NewFloat(f), true
	case c.Kind() != constant.Int:
	case t.Kind == suggest.UInt:
		if n, exact := constant.Uint64Val(c); exact {
			return rt.NewUInt(n), true
		}
	case t.Kind == suggest.Int || t.Kind == suggest.Rune:
		n, exact := constant.Int64Val(c)
		switch {
		case !exact:
		case t.Kind == suggest.Rune:
			if n >= math.MinInt32 && n <= math.MaxInt32 {
				return rt.NewRune(rune(n)), true
			}
		case t.Bits == 0 || t.Bits >= 64:
			return rt.NewInt(n), true
		case t.Unsigned && n >= 0 && n < 1<<t.Bits, !t.Unsigned && n >= -1<<(t.Bits-1) && n < 1<<(t.Bits-1):
			return rt.NewInt(n), true
		}
	}
	return nil, false
}

// shaped is the recipe e gives a value of the shape sh.
func (s *Seeds) shaped(e goast.Expr, scope *seedScope, sh *compare.Shape, depth int) (rt.Value, bool) {
	if depth > 6 {
		return nil, false
	}
	e, scope = scope.through(e)
	if !s.spend(scope.file, 1) {
		return nil, false
	}
	if id, ok := e.(*goast.Ident); ok && id.Name == "nil" {
		switch sh.Kind {
		case compare.ShapePointer, compare.ShapeSlice, compare.ShapeMap, compare.ShapeError, compare.ShapeAny:
			return compare.Recipe(compare.RecipeNil), true
		}
		return nil, false
	}
	call, isCall := e.(*goast.CallExpr)
	lit, isLit := e.(*goast.CompositeLit)
	text := func(i int) (rt.Value, bool) {
		if !isCall || i >= len(call.Args) {
			return nil, false
		}
		return s.plain(call.Args[i], scope, suggest.Type{Kind: suggest.String}, depth+1)
	}
	// from is the recipe tag of one text given to one of the functions names.
	from := func(tag string, names ...string) (rt.Value, bool) {
		if !isCall || !slices.Contains(names, calledName(call)) {
			return nil, false
		}
		v, ok := text(0)
		if !ok {
			return nil, false
		}
		return compare.Recipe(tag, v), true
	}
	switch sh.Kind {
	case compare.ShapePlain:
		return s.plain(e, scope, sh.Plain, depth)
	case compare.ShapePointer:
		if u, ok := e.(*goast.UnaryExpr); ok && u.Op == gotoken.AND {
			e = u.X
		}
		return s.shaped(e, scope, sh.Elem, depth+1)
	case compare.ShapeSlice, compare.ShapeArray:
		if !isLit || sh.Kind == compare.ShapeArray && len(lit.Elts) > sh.Len {
			return nil, false
		}
		items := make([]rt.Value, 0, min(len(lit.Elts), maxBuilt-s.built[scope.file]))
		for i, elt := range lit.Elts {
			if kv, ok := elt.(*goast.KeyValueExpr); ok {
				// A recipe has an item for each place, in order.
				at, ok := s.constantOf(kv.Key, scope, 0)
				if !ok || at.Kind() != constant.Int || at.ExactString() != strconv.Itoa(i) {
					return nil, false
				}
				elt = kv.Value
			}
			v, ok := s.shaped(elt, scope, sh.Elem, depth+1)
			if !ok {
				return nil, false
			}
			items = append(items, v)
		}
		return rt.NewList(items...), true
	case compare.ShapeMap:
		if !isLit {
			return nil, false
		}
		var items []rt.Value
		for _, elt := range lit.Elts {
			kv, ok := elt.(*goast.KeyValueExpr)
			if !ok {
				return nil, false
			}
			k, ok := s.shaped(kv.Key, scope, sh.Key, depth+1)
			v, too := s.shaped(kv.Value, scope, sh.Elem, depth+1)
			if !ok || !too {
				return nil, false
			}
			items = append(items, rt.NewList(k, v))
		}
		return rt.NewList(items...), true
	case compare.ShapeBuilt:
		if isCall {
			for _, m := range sh.Makers {
				name, _, _ := strings.Cut(m.Name, "[")
				if name != calledName(call) || len(call.Args) < len(m.Params) {
					continue
				}
				rest := []rt.Value{rt.NewString(m.Name)}
				for i, p := range m.Params {
					v, ok := s.shaped(call.Args[i], scope, p, depth+1)
					if !ok {
						return nil, false
					}
					rest = append(rest, v)
				}
				return compare.Recipe(compare.RecipeMade, rest...), true
			}
		}
		if sh.Raw != nil {
			if isCall && len(call.Args) == 1 {
				if _, ok := s.v.types.Scope().Lookup(calledName(call)).(*gotypes.TypeName); ok {
					e = call.Args[0]
				}
			}
			return s.shaped(e, scope, sh.Raw, depth+1)
		}
		// A table often writes what its test hands to the function that makes
		// the value.
		if c, ok := s.constantOf(e, scope, 0); ok && !isLit && !isCall {
			for _, m := range sh.Makers {
				if len(m.Params) != 1 || m.Params[0].Kind != compare.ShapePlain || c.Kind() != constant.String && c.Kind() != constant.Int {
					continue
				}
				if v, ok := s.plain(e, scope, m.Params[0].Plain, depth+1); ok {
					return compare.Recipe(compare.RecipeMade, rt.NewString(m.Name), v), true
				}
			}
		}
		if !isLit || !sh.HasFields {
			return nil, false
		}
		var fields []rt.Value
		for i, elt := range lit.Elts {
			var f compare.Field
			value := elt
			if kv, ok := elt.(*goast.KeyValueExpr); ok {
				name, _ := kv.Key.(*goast.Ident)
				at := -1
				if name != nil {
					at = slices.IndexFunc(sh.Fields, func(f compare.Field) bool { return f.Name == name.Name })
				}
				if at < 0 {
					return nil, false
				}
				f, value = sh.Fields[at], kv.Value
			} else if i < len(sh.Fields) {
				f = sh.Fields[i]
			} else {
				return nil, false
			}
			v, ok := s.shaped(value, scope, f.Shape, depth+1)
			if !ok {
				return nil, false
			}
			fields = append(fields, rt.NewList(rt.NewString(f.Name), v))
		}
		return compare.Recipe(compare.RecipeStruct, fields...), true
	case compare.ShapeURL:
		return from(compare.RecipeURL, "Parse", "ParseRequestURI")
	case compare.ShapeRegexp:
		return from(compare.RecipeRegexp, "MustCompile", "Compile")
	case compare.ShapeReader:
		return from(compare.RecipeReader, "NewReader", "NewBufferString")
	case compare.ShapeError:
		return from(compare.RecipeError, "New")
	case compare.ShapeTime:
		if isCall && calledName(call) == "Date" && len(call.Args) >= 7 {
			var n [7]int
			for i := range n {
				arg := call.Args[i]
				if month, ok := arg.(*goast.SelectorExpr); ok && i == 1 {
					for m := time.January; m <= time.December; m++ {
						if m.String() == month.Sel.Name {
							n[i] = int(m)
						}
					}
					continue
				}
				c, ok := s.constantOf(arg, scope, 0)
				if !ok || c.Kind() != constant.Int {
					return nil, false
				}
				v, _ := constant.Int64Val(c)
				n[i] = int(v)
			}
			at := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], n[6], time.UTC)
			return compare.Recipe(compare.RecipeTime, rt.NewInt(at.Unix()), rt.NewInt(int64(at.Nanosecond()))), true
		}
	case compare.ShapeAny:
		c, ok := s.constantOf(e, scope, 0)
		if !ok {
			return nil, false
		}
		of := func(kind string, v rt.Value) (rt.Value, bool) {
			return compare.Recipe(compare.RecipeAny, rt.NewString(kind), v), true
		}
		switch c.Kind() {
		case constant.String:
			if v := constant.StringVal(c); len(v) <= maxTrialString {
				return of("string", rt.NewString(v))
			}
		case constant.Bool:
			return of("bool", rt.NewBool(constant.BoolVal(c)))
		case constant.Int:
			if n, exact := constant.Int64Val(c); exact {
				return of("int", rt.NewInt(n))
			}
		case constant.Float:
			f, _ := constant.Float64Val(c)
			return of("float", rt.NewFloat(f))
		}
	}
	return nil, false
}

// maxFlags is how many constants a number parameter is given.
const maxFlags = 24

// Flags are, for each value of the call of key that is a number a constant of
// the package may be, the constants: those of the parameter's own type, or for
// a plain one those that have none.
func Flags(older, newer *GoVersion, key string, call GoCall) [][]int64 {
	fn := older.object(key)
	if fn == nil {
		return nil
	}
	out := make([][]int64, len(call.Params))
	params := fn.Signature().Params()
	for n, arg := range call.Args {
		if arg < 0 || arg >= params.Len() || call.Params[n].Kind != suggest.Int || call.Shapes[n] != nil {
			continue
		}
		want := gotypes.TypeString(params.At(arg).Type(), nil)
		for _, v := range []*GoVersion{older, newer} {
			scope := v.types.Scope()
			for _, name := range scope.Names() {
				c, ok := scope.Lookup(name).(*gotypes.Const)
				if !ok || c.Val().Kind() != constant.Int {
					continue
				}
				has := c.Type()
				if b, ok := has.(*gotypes.Basic); ok && b.Kind() == gotypes.UntypedInt {
					if _, named := gotypes.Unalias(params.At(arg).Type()).(*gotypes.Named); named {
						continue
					}
				} else if gotypes.TypeString(has, nil) != want {
					continue
				}
				if x, exact := constant.Int64Val(c.Val()); exact && !slices.Contains(out[n], x) && len(out[n]) < maxFlags {
					out[n] = append(out[n], x)
				}
			}
		}
		slices.Sort(out[n])
	}
	return out
}

// Alphabet is the characters the code of a call compares with, and the short
// texts it names.
func Alphabet(named rttesting.TrialValues) []string {
	var out []string
	for _, r := range named.Runes {
		if r > 0 {
			out = append(out, string(r))
		}
	}
	for _, s := range named.Strings {
		if s != "" && len(s) <= 3 {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Package link puts a program written in several files together.
//
// A file imports another by its path, `import "money"`, and names what it
// declares as money.addTax. Program reads the files imported, directly or
// through others, and answers one program that holds the statements of all of
// them, so that the checker, the code generator and the interpreter read it as
// they read one file.
//
// What an imported file declares is qualified there with a label of its own
// (dialect.Qualified): the addTax of money.wsk is money·addTax, which no file
// can write, so that two files may declare the same name. The names of the file
// that is run stay as they are.
//
// Which files are read is decided by the imports alone, and the order of the
// statements by the order the imports are written in: never by what a command
// line names.
package link

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/desugar"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/token"
)

// Error is a fault in how the files of a program are put together.
type Error struct {
	Pos     token.Position
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: error: %s", e.Pos, e.Message) }

// Root is a file the program is made of without an import: the file run, and
// for a test the file it tests before it.
type Root struct {
	// Path is where the file is, and Name what its positions call it. The files
	// it imports are called by their path from the directory of Name.
	Path, Name string
	// Prog is the file as it was parsed. It is rewritten in place.
	Prog *ast.Program
}

// Parse reads an imported file. name is what its positions are to call it.
type Parse func(path, name string) (*ast.Program, error)

// module is a file of the program.
type module struct {
	path string // where it is, with no symbolic link in it
	name string // what positions call it
	// root is set on a file that is run or tested, and label qualifies what a
	// file that is imported declares. The file a test tests can be both: another
	// file the test imports may import it too.
	root     bool
	imported bool
	label    string
	prog     *ast.Program
	// imports are the files it imports, by the name it gives each.
	imports map[string]*module
	// tops are the names its top level declares, each with the name it has in
	// the program.
	tops map[string]string
	// binds are the names bound anywhere in it.
	binds map[string]bool
	// goNames are the Go packages it imports under another name than the one
	// they have in the program, by its own.
	goNames map[string]string
	// types are the names of the types it declares.
	types map[string]bool
}

type linker struct {
	parse Parse
	dir   string // of the first root
	as    string // what positions call that directory
	errs  []*Error
	// done are the files read whole, each after those it imports, and byPath
	// every file met.
	done    []*module
	byPath  map[string]*module
	reading []*module
	labels  map[string]bool
	// apart is set for Apart, with the names that moved.
	apart bool
	moves Moves
}

// ImportsFiles reports whether prog imports another file.
func ImportsFiles(prog *ast.Program) bool {
	return slices.ContainsFunc(prog.Stmts, func(s ast.Stmt) bool {
		f, ok := s.(*ast.FetchStmt)
		return ok && !f.Go
	})
}

// Program is the roots and every file they import as one program. Where no root
// imports a file it is their statements, untouched. The errors are those of the
// imports; err is one that parse answered, or a file that cannot be read.
func Program(roots []Root, parse Parse) (prog *ast.Program, errs []*Error, err error) {
	if !slices.ContainsFunc(roots, func(r Root) bool { return ImportsFiles(r.Prog) }) {
		prog = &ast.Program{}
		for _, r := range roots {
			prog.Stmts = append(prog.Stmts, r.Prog.Stmts...)
		}
		return prog, nil, nil
	}
	l := &linker{parse: parse, byPath: map[string]*module{}, labels: map[string]bool{}}
	var files []*module
	for i, r := range roots {
		at := realPath(r.Path)
		if i == 0 {
			l.dir, l.as = filepath.Dir(at), path.Dir(filepath.ToSlash(r.Name))
		}
		// Each is known before one is read: a root can import another.
		m := &module{path: at, name: r.Name, root: true, prog: r.Prog}
		l.byPath[at] = m
		files = append(files, m)
	}
	for _, m := range files {
		if m.imports != nil {
			continue // another imports it
		}
		if err := l.read(m); err != nil {
			return nil, nil, err
		}
	}
	if len(l.errs) > 0 {
		return nil, l.errs, nil
	}
	l.label()
	l.nameGoPackages()
	if len(l.errs) > 0 {
		return nil, l.errs, nil
	}
	for _, m := range l.done {
		l.rewrite(m)
	}
	if len(l.errs) > 0 {
		return nil, l.errs, nil
	}
	return l.join(), nil, nil
}

func (l *linker) errorf(pos token.Position, format string, args ...any) {
	l.errs = append(l.errs, &Error{Pos: pos, Message: fmt.Sprintf(format, args...)})
}

// realPath is where the file at p is, with no symbolic link in it, so that a
// file reached in two ways is one file.
func realPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if at, err := filepath.EvalSymlinks(abs); err == nil {
		return at
	}
	return abs
}

func (l *linker) nameOf(at string) string {
	rel, err := filepath.Rel(l.dir, at)
	if err != nil {
		return filepath.ToSlash(at) // on another drive
	}
	return path.Join(l.as, filepath.ToSlash(rel))
}

// read reads the files m imports, and theirs, and adds m after them.
func (l *linker) read(m *module) error {
	l.reading = append(l.reading, m)
	m.imports = map[string]*module{}
	written := map[*module]string{}
	for _, s := range m.prog.Stmts {
		f, ok := s.(*ast.FetchStmt)
		if !ok || f.Go {
			continue
		}
		at, ok := l.find(m, f)
		if !ok {
			continue
		}
		name := f.Name()
		switch {
		case name == "" || !isValueName(name):
			l.errorf(f.Token.Pos, "a program cannot write %q as a name, so give the file one: import name %q", path.Base(f.Path), f.Path)
			continue
		case m.imports[name] != nil:
			l.errorf(f.Token.Pos, "import name '%s' already used for %q", name, m.imports[name].name)
			continue
		}
		to := l.byPath[at]
		switch {
		case to == nil:
			to = &module{path: at, name: l.nameOf(at)}
			l.byPath[at] = to
			prog, err := l.parse(at, to.name)
			if err != nil {
				return err
			}
			to.prog = prog
			if err := l.read(to); err != nil {
				return err
			}
		case to.imports == nil:
			if err := l.read(to); err != nil {
				return err
			}
		case slices.Contains(l.reading, to):
			var chain []string
			for _, r := range l.reading[slices.Index(l.reading, to):] {
				chain = append(chain, r.name)
			}
			l.errorf(f.Token.Pos, "files cannot import each other in a circle: %s", strings.Join(append(chain, to.name), " -> "))
			continue
		case testedBy(to, m):
			l.errorf(f.Token.Pos, "%s is read together with %s, whose names it uses as they are, without an import", m.name, to.name)
			continue
		}
		if had, twice := written[to]; twice {
			l.errorf(f.Token.Pos, "%s is already imported, as %s", to.name, had)
			continue
		}
		written[to], to.imported = name, true
		m.imports[name] = to
	}
	l.reading = l.reading[:len(l.reading)-1]
	l.done = append(l.done, m)
	return nil
}

// testedBy reports whether test is the test file of m.
func testedBy(m, test *module) bool {
	base := strings.TrimSuffix(m.path, dialect.Whisker.Ext)
	return test.path == base+"_test"+dialect.Whisker.Ext
}

// isValueName reports whether name is spelled as a binding is.
func isValueName(name string) bool {
	return !strings.Contains(name, "_") && !unicode.IsUpper([]rune(name)[0])
}

// find answers where the file is that f, an import of m, names.
func (l *linker) find(m *module, f *ast.FetchStmt) (string, bool) {
	ext := dialect.Whisker.Ext
	pos := f.Token.Pos
	switch {
	case f.Path == "":
		l.errorf(pos, "an import names a file, as import \"money\" for money%s beside this one", ext)
		return "", false
	case strings.HasSuffix(f.Path, ext):
		l.errorf(pos, "a file is imported without its extension: import %q", strings.TrimSuffix(f.Path, ext))
		return "", false
	case strings.Contains(f.Path, `\`):
		l.errorf(pos, "the parts of a path are written with / on every system: import %q", strings.ReplaceAll(f.Path, `\`, "/"))
		return "", false
	case path.IsAbs(f.Path) || filepath.VolumeName(f.Path) != "":
		l.errorf(pos, "a file is imported by its path from this one, not from the root of the disk: %q", f.Path)
		return "", false
	case path.Clean(f.Path) != f.Path:
		l.errorf(pos, "write the path in one way: import %q", path.Clean(f.Path))
		return "", false
	}
	base := path.Base(f.Path)
	if strings.HasSuffix(base, "_test") {
		l.errorf(pos, "%s is a test file, which is run by whisker test and not imported", base+ext)
		return "", false
	}
	at := filepath.Join(filepath.Dir(m.path), filepath.FromSlash(f.Path)+ext)
	info, err := os.Stat(at)
	if err != nil || !info.Mode().IsRegular() {
		if instead, ok := dialect.Whisker.GoInstead[f.Path]; ok {
			l.errorf(pos, "%q is not a Whisker package; use %s", f.Path, instead)
			return "", false
		}
		l.errorf(pos, "cannot find %s%s, looked for from %s; a Go package is imported by its path, as import go \"net/url\"", f.Path, ext, m.name)
		return "", false
	}
	if is, ok := spelledAs(filepath.Dir(m.path), f.Path+ext); !ok {
		l.errorf(pos, "the file is %s: write its capitals as they are, since on other systems %s is another file", is, f.Path+ext)
		return "", false
	}
	at = realPath(at)
	if goModule(at) != goModule(m.path) {
		l.errorf(pos, "%s is in another Go module than %s, so what the two import with import go may differ", l.nameOf(at), m.name)
		return "", false
	}
	return at, true
}

// spelledAs reports whether each part of rel, a path from dir, is spelled as
// the directory it is in has it, and answers the first that is not as it is
// there. macOS and Windows find a file by other capitals too.
func spelledAs(dir, rel string) (is string, ok bool) {
	for part := range strings.SplitSeq(rel, "/") {
		if part != ".." {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return "", true // it was found, and its directory cannot be listed
			}
			same := ""
			for _, e := range entries {
				if e.Name() == part {
					same = part
					break
				}
				if strings.EqualFold(e.Name(), part) {
					same = e.Name()
				}
			}
			if same != "" && same != part {
				return same, false
			}
		}
		dir = filepath.Join(dir, part)
	}
	return "", true
}

// goModule is the directory of the go.mod that file is under, "" for none.
func goModule(file string) string {
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// fresh is a label for m that no file has.
func (l *linker) fresh(m *module) string {
	base := labelOf(m.path)
	label := base
	for n := 2; l.labels[label]; n++ {
		label = fmt.Sprint(base, n)
	}
	l.labels[label] = true
	return label
}

// label gives each imported file its label, and each name a file declares the
// one it has in the program.
func (l *linker) label() {
	rootLabel := ""
	for _, m := range l.done {
		switch {
		case l.apart:
			m.label = apartLabel(m.name)
		case m.imported:
			m.label = l.fresh(m)
		}
	}
	for _, m := range l.done {
		m.tops, m.binds, m.types = map[string]string{}, boundIn(m.prog), typeNames(m.prog)
		for _, name := range topNames(m.prog) {
			switch {
			case m.root && !l.apart && IsTestEntry(name):
				m.tops[name] = name // the test runner calls it by its name
			case l.apart:
				label := m.label
				if to := l.moves[m.name][name]; to != "" {
					label = apartLabel(to)
				}
				m.tops[name] = dialect.Qualified(label, name)
			case m.imported:
				m.tops[name] = dialect.Qualified(m.label, name)
			case builtins.Known(name) || predeclared[name]:
				// It takes the place of what the language declares in this
				// file alone.
				if rootLabel == "" {
					rootLabel = l.fresh(m)
				}
				m.label = rootLabel
				m.tops[name] = dialect.Qualified(rootLabel, name)
			default:
				m.tops[name] = name
			}
		}
		for _, s := range m.prog.Stmts {
			f, ok := s.(*ast.FetchStmt)
			if !ok {
				if !m.root && !l.apart && !ast.Declares(s) {
					l.errorf(s.Pos(), "%s is imported, so its top level only declares: put this in a function, or in the file that is run", m.name)
				}
				continue
			}
			if name := f.Name(); name != "" && m.tops[name] != "" {
				l.errorf(f.Token.Pos, "'%s' is declared in this file too; give the import another name (e.g., import %s%s2 %q)", name, goWord(f), name, f.Path)
			}
			if f.Go && m.imports[f.Name()] != nil {
				l.errorf(f.Token.Pos, "import name '%s' already used for %q", f.Name(), m.imports[f.Name()].name)
			}
		}
	}
	// A test file and the file it tests share their names.
	for _, m := range l.done {
		if m.root {
			for _, other := range l.done {
				if l.shares(m, other) {
					for name, to := range other.tops {
						m.tops[name] = cmp.Or(m.tops[name], to)
					}
					for name := range other.types {
						m.types[name] = true
					}
				}
			}
		}
	}
}

// shares reports whether m, a root, uses the names of other as they are.
func (l *linker) shares(m, other *module) bool {
	if l.apart {
		return testedBy(other, m)
	}
	return other.root
}

func goWord(f *ast.FetchStmt) string {
	if f.Go {
		return "go "
	}
	return ""
}

// labelOf is the name of a file as a word of a name: order-rules.wsk is
// orderRules.
func labelOf(file string) string {
	base := strings.TrimSuffix(filepath.Base(file), dialect.Whisker.Ext)
	var b strings.Builder
	upper := false
	for _, r := range base {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			upper = b.Len() > 0
			continue
		case b.Len() == 0 && unicode.IsDigit(r):
			b.WriteString("file")
		case b.Len() == 0:
			r = unicode.ToLower(r)
		case upper:
			r = unicode.ToUpper(r)
		}
		upper = false
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}

// IsTestEntry reports whether the test runner calls a function of that name in
// the file it is run on. In a file that is imported it is a function like any
// other, since its qualified name does not begin so.
func IsTestEntry(name string) bool {
	p := dialect.Whisker.Prefixes
	return slices.ContainsFunc([]string{p.Test, p.Prop, p.Fuzz, p.Output}, func(prefix string) bool {
		return dialect.HasPrefix(name, prefix)
	})
}

// topNames are the names that the top level of prog declares, those of the
// functions made for the values of a sum included.
func topNames(prog *ast.Program) []string {
	var out []string
	for _, s := range prog.Stmts {
		eachDeclared(s, func(name *string) { out = append(out, *name) })
		if ks, ok := s.(*ast.StructStmt); ok && ks.HasValues() && len(ks.TypeParams) == 0 {
			code, from := desugar.ValueFuncs(ks.Name)
			out = append(out, code, from)
		}
	}
	return slices.DeleteFunc(out, func(name string) bool { return name == "_" })
}

// eachDeclared calls name with each name that s, a statement of the top level,
// declares there.
func eachDeclared(s ast.Stmt, name func(*string)) {
	switch s := s.(type) {
	case *ast.VarStmt:
		name(&s.Name)
	case *ast.DestructStmt:
		for _, b := range ast.PatternBindings(s.Pattern) {
			name(&b.Name)
		}
	case *ast.FuncStmt:
		name(&s.Name)
	case *ast.AliasStmt:
		name(&s.Name)
	case *ast.NewTypeStmt:
		name(&s.Name)
	case *ast.StructStmt:
		name(&s.Name)
		for i := range s.Variants {
			name(&s.Variants[i].Name)
		}
	}
}

// predeclared are the types that a program names without declaring them, and can
// declare itself.
var predeclared = map[string]bool{"Dynamic": true, "Decoder": true, "Test": true, "error": true}

// typeNames are the names of the types prog declares.
func typeNames(prog *ast.Program) map[string]bool {
	out := map[string]bool{}
	for _, s := range prog.Stmts {
		switch s := s.(type) {
		case *ast.AliasStmt:
			out[s.Name] = true
		case *ast.NewTypeStmt:
			out[s.Name] = true
		case *ast.StructStmt:
			out[s.Name] = true
		}
	}
	return out
}

// boundIn are the names of values bound anywhere in prog.
func boundIn(prog *ast.Program) map[string]bool {
	out := map[string]bool{}
	params := func(ps []ast.Param) {
		for _, p := range ps {
			out[p.Name] = true
		}
	}
	v := reflect.ValueOf(prog)
	scope.EachNode(v, func(n *ast.FuncStmt) bool { out[n.Name] = true; params(n.Params); return true })
	scope.EachNode(v, func(n *ast.LambdaExpr) bool { params(n.Params); return true })
	scope.EachNode(v, func(n *ast.VarStmt) bool { out[n.Name] = true; return true })
	scope.EachNode(v, func(n *ast.BindPattern) bool { out[n.Name] = true; return true })
	return out
}

// nameGoPackages gives each Go package one name in the program: the one the
// files call it by, unless another file has another package or a value of that
// name, which a name of the whole program would take the place of.
func (l *linker) nameGoPackages() {
	type pkg struct{ path, name string }
	named := map[pkg]string{}
	taken := map[string]bool{}
	for _, m := range l.done {
		for name := range m.imports {
			taken[name] = true
		}
		for _, s := range m.prog.Stmts {
			if f, ok := s.(*ast.FetchStmt); ok && f.Go && f.Name() != "" {
				taken[f.Name()] = true
			}
		}
	}
	bound := func(name string) bool {
		return slices.ContainsFunc(l.done, func(m *module) bool { return m.binds[name] })
	}
	used := map[string]bool{}
	for _, m := range l.done {
		m.goNames = map[string]string{}
		for _, s := range m.prog.Stmts {
			f, ok := s.(*ast.FetchStmt)
			if !ok || !f.Go || f.Name() == "" {
				continue
			}
			own := pkg{f.Path, f.Name()}
			if l.apart {
				named[own] = strings.ReplaceAll(f.Path, ".", "\x00") + goPackage
			}
			if named[own] == "" {
				name := own.name
				if used[name] || bound(name) {
					for n := 2; ; n++ {
						name = fmt.Sprint(own.name, n)
						if !taken[name] && !bound(name) {
							break
						}
					}
				}
				used[name], taken[name] = true, true
				named[own] = name
			}
			m.goNames[own.name] = named[own]
		}
	}
	// A test file calls the packages of the file it tests by their names there.
	for _, m := range l.done {
		if !m.root {
			continue
		}
		own := topNames(m.prog)
		for _, other := range l.done {
			if l.shares(m, other) {
				for name, to := range other.goNames {
					if m.goNames[name] == "" && m.imports[name] == nil && !slices.Contains(own, name) {
						m.goNames[name] = to
					}
				}
			}
		}
	}
}

// rewrite gives the names m uses, of its own top level and of the files it
// imports, the ones they have in the program.
func (l *linker) rewrite(m *module) {
	// of is the name in the program of what a file m imports declares.
	of := func(pos token.Position, from *module, name string) string {
		if to := from.tops[name]; to != "" {
			return to
		}
		l.errorf(pos, "%s declares no %s", from.name, name)
		return name
	}
	v := reflect.ValueOf(m.prog)
	// goPackages holds where a type names a Go package, u.Values, by its place.
	goPackages := map[*string]bool{}
	scope.EachNode(v, func(t *ast.NamedType) bool {
		if t.Pkg != "" {
			goPackages[&t.Pkg] = true
		}
		if from := m.imports[t.Pkg]; from != nil {
			t.Token.Literal = t.Pkg + "." + t.Name
			t.Pkg, t.Name = "", of(t.Token.Pos, from, t.Name)
		}
		return true
	})
	scope.EachNode(v, func(p *ast.ConstructorPattern) bool {
		if file, name, ok := strings.Cut(p.Name, "."); ok && m.imports[file] != nil {
			p.Name = of(p.Token.Pos, m.imports[file], name)
		}
		return true
	})
	use := func(key string, name *string, in *scope.Bound) {
		if in.Find(key) != nil {
			return
		}
		if !goPackages[name] && key == scope.TypeKey(*name) && predeclared[*name] && !m.types[*name] {
			return // a value of the name is another thing
		}
		if to := cmp.Or(m.goNames[*name], m.tops[*name]); to != "" {
			*name = to
			return
		}
		*name = cmp.Or(l.undeclared(m, *name), *name)
	}
	member := func(e *ast.MemberExpr, in *scope.Bound) ast.Expr {
		file := e.Object.(*ast.Ident)
		from := m.imports[file.Name]
		if in.Find(file.Name) != nil {
			return nil
		}
		if from == nil {
			if builtins.Known(file.Name) && m.goNames[file.Name] == "" && m.tops[file.Name] == "" && l.hasGoPackage(file.Name) {
				// The Go package of another file, and not the builtin, which has
				// no members.
				file.Name = dialect.Qualified(l.labelFor(m), file.Name)
			}
			return nil
		}
		tok := file.Token
		tok.Literal = file.Name + "." + e.Member
		return &ast.Ident{Token: tok, Name: of(file.Token.Pos, from, e.Member)}
	}
	testName := func(c *ast.CallExpr, in *scope.Bound) { m.nameTest(c, in) }
	for _, s := range m.prog.Stmts {
		scope.Rewrite(s, nil, use, nil, member, testName)
		eachDeclared(s, func(name *string) {
			if to := m.tops[*name]; to != "" {
				*name = to
			}
		})
		if s, ok := s.(*ast.ModelStmt); ok {
			s.Pkg = cmp.Or(m.goNames[s.Pkg], l.undeclared(m, s.Pkg), s.Pkg)
			for i := range s.Methods {
				f := &s.Methods[i].Func
				*f = cmp.Or(m.tops[*f], l.undeclared(m, *f), *f)
			}
		}
	}
}

// undeclared is a name of its own for one that m uses and nothing declares
// there, where the program has it from another file: a file reads no name of one
// that imports it, nor a Go package it does not import, and the checker says that
// it is not declared. It is "" for any other name.
func (l *linker) undeclared(m *module, name string) string {
	if builtins.Known(name) {
		return ""
	}
	for _, other := range l.done {
		if other.root && other.tops[name] == name {
			return dialect.Qualified(l.labelFor(m), name)
		}
	}
	if l.hasGoPackage(name) {
		return dialect.Qualified(l.labelFor(m), name)
	}
	return ""
}

// hasGoPackage reports whether a Go package of the program has that name.
func (l *linker) hasGoPackage(name string) bool {
	return slices.ContainsFunc(l.done, func(m *module) bool {
		for _, to := range m.goNames {
			if to == name {
				return true
			}
		}
		return false
	})
}

// labelFor is the label of m, made when it has none.
func (l *linker) labelFor(m *module) string {
	if m.label == "" {
		m.label = l.fresh(m)
	}
	return m.label
}

// nameTest gives a name written in the name of a test, `test("{len} pins",
// ...)`, the one it has in the program, where it has another. in is what is
// bound where the test is made.
func (m *module) nameTest(c *ast.CallExpr, in *scope.Bound) {
	fn, ok := c.Fn.(*ast.Ident)
	if !ok || len(c.Args) == 0 || fn.Name != "test" && fn.Name != "describe" || m.tops[fn.Name] != "" || in.Find(fn.Name) != nil {
		return
	}
	lit, ok := c.Args[0].(*ast.StringLit)
	if !ok {
		return
	}
	lit.Value = testNamePart.ReplaceAllStringFunc(lit.Value, func(part string) string {
		name := strings.Trim(part, "{}")
		if to := m.tops[name]; to != "" && part == "{"+name+"}" && in.Find(name) == nil {
			return "{" + to + "}"
		}
		return part
	})
}

// testNamePart is a {name} of the name of a test, or a brace written double.
var testNamePart = regexp.MustCompile(`\{\{|\}\}|\{[^{}]*\}`)

// join is the program of all the files: what a file imports comes before it, so
// that its bindings are bound by then.
func (l *linker) join() *ast.Program {
	prog := &ast.Program{Imported: map[ast.Stmt]bool{}, Labels: map[string]string{}, Calls: map[string]map[string]string{}}
	goImports := map[string]*ast.FetchStmt{}
	for _, m := range l.done {
		if m.label != "" {
			prog.Labels[m.name] = m.label
		}
		calls := map[string]string{}
		for name, from := range m.imports {
			calls[from.label+dialect.LabelSep] = name + "."
		}
		for name, to := range m.goNames {
			if to != name {
				calls[to+"."] = name + "."
			}
		}
		for _, other := range l.done {
			if m.root && other.root {
				calls[other.label+dialect.LabelSep] = "" // they share their names
			}
		}
		prog.Calls[m.name] = calls
		for _, s := range m.prog.Stmts {
			if f, ok := s.(*ast.FetchStmt); ok {
				if !f.Go {
					continue
				}
				if to := m.goNames[f.Name()]; to != "" && to != f.Name() {
					f.Alias = to
				}
				if had := goImports[f.Name()]; had != nil && had.Path == f.Path && l.fromAnother(had, m) {
					// One import does for both. Two versions are left for the
					// compiler to refuse.
					if had.Version == "" {
						had.Version = f.Version
					}
					if f.Version == "" || f.Version == had.Version {
						continue
					}
				}
				if f.Name() != "" {
					goImports[f.Name()] = f
				}
			}
			if !m.root {
				prog.Imported[s] = true
			}
			prog.Stmts = append(prog.Stmts, s)
		}
	}
	return prog
}

// fromAnother reports whether f is not a statement of m: a package imported
// twice in one file is a mistake the checker reports.
func (l *linker) fromAnother(f *ast.FetchStmt, m *module) bool {
	return !slices.Contains(m.prog.Stmts, ast.Stmt(f))
}

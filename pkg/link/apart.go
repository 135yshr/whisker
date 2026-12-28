package link

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/scope"
)

// Moves are the names of the top level of each file that another file declares
// in its place, by the names of the files.
type Moves map[string]map[string]string

// File is one of the files Apart read.
type File struct {
	Name string
	// Prog is the file as it was parsed, without its imports of files, and with
	// the names it uses and declares as they are among the files.
	Prog *ast.Program

	shown, apart *strings.Replacer
}

// Show is text, said of f, with each name as f writes it.
func (f *File) Show(text string) string { return f.shown.Replace(text) }

// ShowApart is text, said of none of the files f was read with, with each name
// after that of its file.
func (f *File) ShowApart(text string) string { return f.apart.Replace(text) }

// Apart reads files and every file they import, and answers them apart, each
// before those that import it, to be compared with what they were or came to
// be. Every name a file declares is qualified with the path of the file from
// dir, whatever imports it by what name, so that a name is the same in two
// states of the files as long as its file declares it; one of moves has that of
// the file it moved to.
//
// The files need not be of one program: nothing is said of what their top level
// does, and two share their names only as a test file does with the one it
// tests, which is to be before it in roots. The Name of each is its path from
// dir.
func Apart(dir string, roots []Root, moves Moves, parse Parse) ([]*File, []*Error, error) {
	l := &linker{parse: parse, byPath: map[string]*module{}, dir: realPath(dir), as: ".", apart: true, moves: moves}
	for _, r := range roots {
		at := realPath(r.Path)
		if l.byPath[at] != nil {
			continue // another imports it
		}
		m := &module{path: at, name: r.Name, root: true, prog: r.Prog}
		l.byPath[at] = m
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
	var out []*File
	for _, m := range l.done {
		// A clause is written with the names it uses, not as its file spells
		// them: the same letters in two files can be two names.
		scope.EachNode(reflect.ValueOf(m.prog), func(e *ast.Ident) bool {
			e.Token.Literal = e.Name
			return true
		})
		prog := *m.prog
		prog.Stmts = slices.DeleteFunc(slices.Clone(prog.Stmts), func(s ast.Stmt) bool {
			f, ok := s.(*ast.FetchStmt)
			if ok && f.Go {
				f.Alias = m.goNames[f.Name()]
			}
			return ok && !f.Go
		})
		out = append(out, &File{Name: m.name, Prog: &prog, shown: l.shown(m), apart: l.shown(&module{})})
	}
	return out, nil, nil
}

// apartLabel qualifies the names of the file of that name among files apart. It
// has no dot, as no name has.
func apartLabel(name string) string {
	return strings.ReplaceAll(strings.TrimSuffix(name, dialect.Whisker.Ext), ".", "\x00")
}

// shown writes the names among the files as m does: its own as they are, one of a
// file it imports after its name for that, and one of any other after the name of
// its file. No file is an m that is empty.
func (l *linker) shown(m *module) *strings.Replacer {
	called := map[string]string{}
	// What moved can be in a file that is not among these.
	for _, names := range l.moves {
		for _, to := range names {
			called[apartLabel(to)] = strings.TrimSuffix(filepath.Base(to), dialect.Whisker.Ext) + "."
		}
	}
	for _, other := range l.done {
		called[other.label] = strings.TrimSuffix(filepath.Base(other.name), dialect.Whisker.Ext) + "."
		for own, to := range other.goNames {
			called[to] = own
		}
	}
	for name, from := range m.imports {
		called[from.label] = name + "."
	}
	for own, to := range m.goNames {
		called[to] = own
	}
	for _, other := range l.done {
		if other == m || testedBy(other, m) || testedBy(m, other) {
			called[other.label] = ""
		}
	}
	labels := make([]string, 0, len(called))
	for label := range called {
		labels = append(labels, label)
	}
	// Of two that end alike the longer is the one written.
	slices.SortFunc(labels, func(a, b string) int { return len(b) - len(a) })
	var pairs []string
	for _, label := range labels {
		if strings.HasSuffix(label, goPackage) {
			pairs = append(pairs, label, called[label])
		} else {
			pairs = append(pairs, label+dialect.LabelSep, called[label])
		}
	}
	return strings.NewReplacer(pairs...)
}

// goPackage ends the name of a Go package among files apart, which is made of its
// path.
const goPackage = dialect.LabelSep + "go"

// TopNames are the names that the top level of prog declares, those of the
// functions made for the values of a sum included.
func TopNames(prog *ast.Program) []string { return topNames(prog) }

// ApartName is the name among files apart of what the file of that name
// declares.
func ApartName(file, name string) string {
	return dialect.Qualified(apartLabel(file), name)
}

package compiler

import (
	"fmt"
	"os"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/diag"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/link"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/whisker"
)

// lexer reads source as Whisker.
func (c *Compiler) lexer(source, filename string) *lexer.Lexer {
	return lexer.New(source, filename)
}

// parse reads one Whisker file into the AST. Every syntax error is reported,
// one to a line.
func (c *Compiler) parse(source, filename string) (*ast.Program, error) {
	return c.parseTokens(c.lexer(source, filename), source, filename)
}

// parseTokens is parse of source as l reads it.
func (c *Compiler) parseTokens(l *lexer.Lexer, source, filename string) (*ast.Program, error) {
	c.logger.Debug("parsing", "file", filename)
	prog, errs := whisker.New(l.Tokens()).Parse()
	if c.sources == nil {
		c.sources = map[string]string{}
	}
	c.sources[filename] = source
	if len(errs) > 0 {
		at := func(e *whisker.ParseError) token.Position { return e.Pos }
		return nil, fmt.Errorf("%s", diag.Lines(errs, at, diag.File(filename, source)))
	}
	return prog, nil
}

// SetTested makes the source the compiler is given that of a test file, read
// with source, the file it tests as it was read. It is for the runs of RunCall
// and TryContracts.
func (c *Compiler) SetTested(source []byte) { c.tested = source }

// program reads file and the files it imports as one program.
func (c *Compiler) program(file sourceFile) (*ast.Program, error) {
	if c.tested != nil {
		tested := fileAt(strings.TrimSuffix(file.path, "_test"+dialect.Whisker.Ext)+dialect.Whisker.Ext, c.tested)
		roots, err := c.roots(&tested, file)
		if err != nil {
			return nil, err
		}
		return c.link(roots...)
	}
	prog, err := c.parse(file.text, file.name)
	if err != nil {
		return nil, err
	}
	return c.link(link.Root{Path: file.path, Name: file.name, Prog: prog})
}

// joined reads source, the file at srcPath as it was read, and test, its test
// file (nil for none), with the files they import as one program.
func (c *Compiler) joined(srcPath string, source, test []byte) (*ast.Program, error) {
	file := fileAt(srcPath, source)
	if test == nil {
		return c.program(file)
	}
	path := strings.TrimSuffix(srcPath, dialect.Whisker.Ext) + "_test" + dialect.Whisker.Ext
	roots, err := c.roots(&file, fileAt(path, test))
	if err != nil {
		return nil, err
	}
	return c.link(roots...)
}

// roots reads a test file and, before it, the file it tests (nil for none).
func (c *Compiler) roots(companion *sourceFile, test sourceFile) ([]link.Root, error) {
	files := []sourceFile{test}
	if companion != nil {
		files = []sourceFile{*companion, test}
	}
	var roots []link.Root
	for _, f := range files {
		part, err := c.parse(f.text, f.name)
		if err != nil {
			return nil, err
		}
		if len(roots) > 0 {
			part.Stmts = dropRepeatedTypeDecls(roots[0].Prog.Stmts, part.Stmts)
		}
		roots = append(roots, link.Root{Path: f.path, Name: f.name, Prog: part})
	}
	return roots, nil
}

// link puts files together with those they import (see link.Program).
func (c *Compiler) link(roots ...link.Root) (*ast.Program, error) {
	prog, errs, err := link.Program(roots, func(path, name string) (*ast.Program, error) {
		read := os.ReadFile
		if c.files != nil {
			read = c.files
		}
		text, err := read(path)
		if err != nil {
			return nil, &ReadError{Path: path, Err: err}
		}
		return c.parse(string(text), name)
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		at := func(e *link.Error) token.Position { return e.Pos }
		return nil, fmt.Errorf("%s", diag.Lines(errs, at, c.source))
	}
	c.calls = prog.Calls
	return prog, nil
}

// source is the text of a file read, by the name its positions carry.
func (c *Compiler) source(file string) (string, bool) {
	text, ok := c.sources[file]
	return text, ok
}

// parseSnippet is parse of text the compiler writes itself and names after a
// file of the program, whose own text is what an error there goes on showing.
func (c *Compiler) parseSnippet(source, filename string) (*ast.Program, error) {
	text, read := c.sources[filename]
	// It names what an imported file declares as the program does.
	l := c.lexer(source, filename)
	l.ReadLabels()
	prog, err := c.parseTokens(l, source, filename)
	if read {
		c.sources[filename] = text
	} else {
		delete(c.sources, filename)
	}
	return prog, err
}

// newChecker makes a checker, reading the Go packages the program imports
// through gp (nil for none).
func (c *Compiler) newChecker(gp types.GoPackages, opts ...checker.Option) *checker.Checker {
	ch := checker.New(append([]checker.Option{checker.WithGoPackages(gp)}, opts...)...)
	if c.onCheck != nil {
		c.onCheck(ch)
	}
	return ch
}

// check type-checks prog, after the Go packages it imports are ready to be
// read: the pins are recorded, and with a build site the directory is made a
// module with them fetched, so the checker can ask about a package that had to
// be downloaded. The generator reads the names through the returned goEnv.
//
// A package that cannot be read is no error here; the checker leaves what comes
// from it undetermined and the build reports why.
func (c *Compiler) check(prog *ast.Program, site *buildSite, opts ...checker.Option) (*checker.TypeInfo, goEnv, error) {
	if err := c.recordGoPins(prog); err != nil {
		return nil, goEnv{}, err
	}
	env, err := c.goEnv(prog, site)
	if err != nil {
		return nil, goEnv{}, err
	}
	typeInfo, err := c.checkWith(prog, env, opts...)
	if err != nil {
		return nil, goEnv{}, err
	}
	return typeInfo, env, nil
}

// checkWith type-checks prog with its Go packages read already.
func (c *Compiler) checkWith(prog *ast.Program, env goEnv, opts ...checker.Option) (*checker.TypeInfo, error) {
	c.logger.Debug("type checking")
	typeInfo, typeErrs := c.newChecker(env.pkgs, opts...).Check(prog)
	if len(typeErrs) > 0 {
		at := func(e *checker.TypeError) token.Position { return e.Pos }
		return nil, fmt.Errorf("%s", diag.Lines(typeErrs, at, c.source))
	}
	return typeInfo, nil
}

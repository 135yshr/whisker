package compiler

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/diag"
	"github.com/135yshr/whisker/pkg/lexer"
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
	c.logger.Debug("lexing", "file", filename)
	l := c.lexer(source, filename)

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

// parseSnippet is parse of text the compiler writes itself and names after a
// file of the program, whose own text is what an error there goes on showing.
func (c *Compiler) parseSnippet(source, filename string) (*ast.Program, error) {
	text, read := c.sources[filename]
	prog, err := c.parse(source, filename)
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
	c.logger.Debug("type checking")
	typeInfo, typeErrs := c.newChecker(env.pkgs, opts...).Check(prog)
	if len(typeErrs) > 0 {
		at := func(e *checker.TypeError) token.Position { return e.Pos }
		source := func(file string) (string, bool) {
			text, ok := c.sources[file]
			return text, ok
		}
		return nil, goEnv{}, fmt.Errorf("%s", diag.Lines(typeErrs, at, source))
	}
	return typeInfo, env, nil
}

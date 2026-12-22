package compiler

import (
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/formatter"
	"github.com/135yshr/whisker/pkg/lexer"
	"github.com/135yshr/whisker/pkg/token"
)

// FormatWithGoFields is `whisker fmt` for a source that may reach Go: the source
// is laid out and migrated to the current forms first, since the parser reads
// only those, then the Go struct fields written as indexes become dots, and the
// result is laid out once more. A second run changes nothing.
func FormatWithGoFields(source, filename string) string {
	return New(nil).FormatWithGoFields(source, filename)
}

// FormatWithGoFields is the package's FormatWithGoFields with the Go types read
// by c, in the environment and the directory it was given.
func (c *Compiler) FormatWithGoFields(source, filename string) string {
	normalized := formatter.FormatSource(source, filename)
	return formatter.FormatSource(c.RewriteGoFieldIndexes(normalized, filename), filename)
}

// RewriteGoFieldIndexes writes `v["host"]` as `v.host` wherever v is a value of
// a Go struct type, which is what the checker asks for (see
// checker.TypeInfo.GoFieldIndexes). It is for `whisker fmt`: it answers source
// text with only those brackets replaced, which the formatter then lays out as
// it does any source.
//
// The Go types are read from the program's `import go` imports, so a program with
// none is answered as it came, without starting the Go toolchain. Nothing else
// about the program has to be right: the checker is run for what it learned
// before its errors, and its errors are dropped. When the types cannot be read
// (a package that fails to load, no toolchain) the source is answered as it
// came, since a bracket that might index a dict is better left alone.
func RewriteGoFieldIndexes(source, filename string) string {
	return New(nil).RewriteGoFieldIndexes(source, filename)
}

// RewriteGoFieldIndexes is the package's RewriteGoFieldIndexes with the Go types
// read by c, in the environment and the directory it was given. c itself is
// left as it was: the reading is done offline by a copy of it.
func (c *Compiler) RewriteGoFieldIndexes(source, filename string) string {
	f := *c
	f.offline = true
	return f.rewriteGoFieldIndexes(source, filename)
}

// rewriteGoFieldIndexes is RewriteGoFieldIndexes, by c as it is.
func (c *Compiler) rewriteGoFieldIndexes(source, filename string) string {
	prog, err := c.parse(source, filename)
	if err != nil || len(goImportPaths(prog)) == 0 {
		return source
	}
	if c.recordGoPins(prog) != nil {
		return source
	}
	site, err := newBuildSite("whisker-fmt-*", filename)
	if err != nil {
		return source
	}
	defer os.RemoveAll(site.dir)
	// The imports do not change with a rewrite, so the packages are read once.
	env, err := c.goEnv(prog, site)
	if err != nil {
		return source
	}
	// A chain `a["x"]["y"]` takes one pass for each link, since the checker
	// knows the type of the outer index only once the inner one reads as a
	// field. Each pass that replaces something removes a bracketed index, so
	// the passes end.
	for {
		info, _ := c.newChecker(env.pkgs).Check(prog)
		if info == nil || len(info.GoFieldIndexes) == 0 {
			return source
		}
		next, ok := replaceFieldIndexes(source, filename, info.GoFieldIndexes)
		if !ok {
			return source
		}
		// A candidate that no longer parses is a rewrite that is wrong, so the
		// source as it was before this pass is what stays.
		cand, err := c.parse(next, filename)
		if err != nil {
			return source
		}
		source, prog = next, cand
	}
}

// replaceFieldIndexes replaces the brackets of each index in rewrites with a
// dot and the field. An index whose brackets hold anything besides the one
// string (a comment, say) is left, and so is the whole source if none could be
// replaced.
func replaceFieldIndexes(source, filename string, rewrites map[*ast.IndexExpr]string) (string, bool) {
	toks := lexAll(source, filename)
	at := make(map[token.Position]int, len(toks))
	for i, t := range toks {
		at[samePos(t.Pos)] = i
	}
	starts := lineStarts(source)
	// The lexer drops a leading byte order mark before it counts columns, so
	// the first line's columns begin after it.
	if strings.HasPrefix(source, bom) {
		starts[0] = len(bom)
	}
	type edit struct {
		from, to int
		text     string
	}
	var edits []edit
	for e, field := range rewrites {
		i, ok := at[samePos(e.Token.Pos)]
		if !ok || i+2 >= len(toks) || toks[i].Type != token.LBRACKET ||
			toks[i+1].Type != token.STRING || toks[i+2].Type != token.RBRACKET {
			continue
		}
		from, ok1 := offsetOf(source, starts, toks[i].Pos)
		closeAt, ok2 := offsetOf(source, starts, toks[i+2].Pos)
		if !ok1 || !ok2 {
			continue
		}
		edits = append(edits, edit{from, closeAt + 1, "." + field})
	}
	if len(edits) == 0 {
		return source, false
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.from - a.from })
	for _, e := range edits {
		source = source[:e.from] + e.text + source[e.to:]
	}
	return source, true
}

// bom is the byte order mark that a file may begin with.
const bom = "\uFEFF"

func samePos(p token.Position) token.Position { return token.Position{Line: p.Line, Column: p.Column} }

// lineStarts gives the byte offset at which each line begins.
func lineStarts(source string) []int {
	starts := []int{0}
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// offsetOf turns a position, whose column counts characters, into a byte offset.
func offsetOf(source string, starts []int, p token.Position) (int, bool) {
	if p.Line < 1 || p.Line > len(starts) {
		return 0, false
	}
	off := starts[p.Line-1]
	for col := 1; col < p.Column; col++ {
		if off >= len(source) {
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(source[off:])
		off += size
	}
	return off, off < len(source)
}

func lexAll(source, filename string) []token.Token {
	var toks []token.Token
	for tok := range lexer.New(source, filename).Tokens() {
		toks = append(toks, tok)
		if tok.Type == token.EOF {
			break
		}
	}
	return toks
}

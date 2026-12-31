package compiler

import (
	goast "go/ast"
	"go/parser"
	gotoken "go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxNewTexts is how many texts that one version alone names are tried.
const maxNewTexts = 64

// ChangedTexts are the texts that the source of the package names in one of the
// two versions and not in the other, its tests apart, and the words in them: a
// call is likely to be answered otherwise for what only one of the two names.
func ChangedTexts(older, newer *GoVersion) []string {
	a, b := older.sourceTexts(), newer.sourceTexts()
	found := map[string]bool{}
	for _, side := range [2][2]map[string]bool{{a, b}, {b, a}} {
		for text := range side[0] {
			if side[1][text] {
				continue
			}
			words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
			for _, w := range append(words, text) {
				if w != "" && len(w) <= maxTrialString && !side[1][w] {
					found[w] = true
				}
			}
		}
	}
	out := make([]string, 0, len(found))
	for w := range found {
		out = append(out, w)
	}
	// The shorter are the likelier to be given whole.
	slices.SortFunc(out, func(x, y string) int {
		if len(x) != len(y) {
			return len(x) - len(y)
		}
		return strings.Compare(x, y)
	})
	return out[:min(len(out), maxNewTexts)]
}

// sourceTexts are the texts the files of the package write out, its tests and
// what it imports apart.
func (v *GoVersion) sourceTexts() map[string]bool {
	dir := filepath.Join(v.moduleDir, filepath.FromSlash(strings.TrimPrefix(v.Package.Path, v.Module)))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(gotoken.NewFileSet(), filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			continue
		}
		goast.Inspect(file, func(n goast.Node) bool {
			switch n := n.(type) {
			case *goast.ImportSpec:
				return false
			case *goast.Field:
				return n.Tag == nil
			case *goast.BasicLit:
				if n.Kind != gotoken.STRING {
					return true
				}
				if s, err := strconv.Unquote(n.Value); err == nil && s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) {
					out[s] = true
				}
			}
			return true
		})
	}
	return out
}

package checker

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/types"
)

// testValues reports whether the program is a test file of a dialect that
// writes its tests as values, with test and describe.
func (c *Checker) testValues() bool {
	return c.testFile && c.dialect != nil && c.dialect.TestValues
}

// inferTestCall checks a call of test(name, body) or describe(name, tests),
// whose arguments have been inferred, and answers Test.
func (c *Checker) inferTestCall(e *ast.CallExpr, name, canon string, args []ast.Expr) types.Type {
	if !c.testValues() {
		c.addError(e.Token.Pos, "%s makes a test, and is only for a test file (one whose name ends in _test.wsk)", name)
		return types.TestType{}
	}
	if len(args) != 2 {
		return types.TestType{}
	}
	if t := types.Unwrap(c.typeOf(args[0])); t != nil && !types.IsAny(t) {
		if _, ok := t.(types.StringType); !ok {
			c.addError(args[0].Pos(), "the name of a test is a String, got %s", c.typeName(t))
		}
	}
	if lit, ok := args[0].(*ast.StringLit); ok {
		c.checkTestName(lit)
	}
	body := types.Unwrap(c.typeOf(args[1]))
	if body == nil || types.IsAny(body) {
		return types.TestType{}
	}
	switch canon {
	case "test":
		ft, ok := body.(types.FuncType)
		if !ok {
			c.addError(args[1].Pos(), "the body of a test is a function that takes nothing, as fn() { ... }, got %s", c.typeName(body))
		} else if len(ft.Params) != 0 {
			c.addError(args[1].Pos(), "the body of a test takes nothing, but this function takes %d argument(s)", len(ft.Params))
		} else if ret := types.Unwrap(ft.Return); !c.testBodyGivesNothing(ret) {
			c.addError(args[1].Pos(), "the body of a test gives nothing back, but this one ends with %s: state what it checks with assert", c.typeName(ret))
		}
	case "describe":
		lt, ok := body.(types.ListType)
		if !ok {
			c.addError(args[1].Pos(), "describe groups a List of tests, got %s", c.typeName(body))
		} else if elem := types.Unwrap(lt.Elem); elem != nil && !types.IsAny(elem) {
			if _, ok := elem.(types.TestType); !ok {
				c.addError(args[1].Pos(), "describe groups a List of tests, got %s", c.typeName(body))
			}
		}
	}
	return types.TestType{}
}

// TestNamePart is one piece of a test name written as a literal: text, or
// the name of a binding whose value is put in its place.
type TestNamePart struct {
	Text string
	Name string // set when the piece is {Name}
}

// ParseTestName splits the name literal of a test into its pieces: {name}
// stands for the value of a binding, and {{ and }} for a brace. It answers
// what is wrong with it, if anything, and where in the literal.
func ParseTestName(s string) (parts []TestNamePart, problem string, at int) {
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, TestNamePart{Text: text.String()})
			text.Reset()
		}
	}
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "{{"):
			text.WriteByte('{')
			i += 2
		case strings.HasPrefix(s[i:], "}}"):
			text.WriteByte('}')
			i += 2
		case s[i] == '}':
			return nil, "a } in a test name is written }}", i
		case s[i] == '{':
			end := strings.IndexByte(s[i+1:], '}')
			if end < 0 {
				return nil, "a { in a test name opens {name} and is closed with }, or is written {{", i
			}
			name := s[i+1 : i+1+end]
			if !isIdent(name) {
				return nil, "{" + name + "} in a test name: write the name of a binding in the braces, or {{ for a brace", i
			}
			flush()
			parts = append(parts, TestNamePart{Name: name})
			i += end + 2
		default:
			text.WriteByte(s[i])
			i++
		}
	}
	flush()
	return parts, "", 0
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

// checkTestName checks a test name written as a literal: it is not empty, its
// braces are {name} or written double, and each name is a binding in sight.
func (c *Checker) checkTestName(lit *ast.StringLit) {
	if lit.Value == "" {
		c.addError(lit.Token.Pos, "the name of a test is empty: say what it checks")
		return
	}
	parts, problem, _ := ParseTestName(lit.Value)
	if problem != "" {
		c.addError(lit.Token.Pos, "%s", problem)
		return
	}
	for _, p := range parts {
		if p.Name == "" {
			continue
		}
		if !c.bound(p.Name) {
			c.addError(lit.Token.Pos, "unknown name {%s} in test name", p.Name)
			continue
		}
		if _, isFunc := types.Unwrap(c.lookup(p.Name)).(types.FuncType); isFunc {
			c.addError(lit.Token.Pos, "{%s} in a test name is a function; a name shows a value", p.Name)
		}
	}
}

// checkTopLevelTest holds a statement at the top level of a test file to the
// rules of tests as values: a List of tests bound there would never be run,
// and a function named as a test is no longer one.
func (c *Checker) checkTopLevelTest(stmt ast.Stmt) {
	if !c.testValues() {
		return
	}
	switch s := stmt.(type) {
	case *ast.VarStmt:
		if s.Name == "_" {
			return
		}
		if lt, ok := types.Unwrap(c.lookup(s.Name)).(types.ListType); ok {
			if _, ok := types.Unwrap(lt.Elem).(types.TestType); ok {
				c.addError(s.Token.Pos, "%s is a List of tests, which is not run: group them, as %s := describe(\"...\", ...)", s.Name, s.Name)
			}
		}
	case *ast.DestructStmt:
		for _, b := range ast.PatternBindings(s.Pattern) {
			if b.Name == "_" {
				continue
			}
			if lt, ok := types.Unwrap(c.lookup(b.Name)).(types.ListType); ok {
				if _, ok := types.Unwrap(lt.Elem).(types.TestType); ok {
					c.addError(s.Token.Pos, "%s is a List of tests, which is not run: group them, as %s := describe(\"...\", ...)", b.Name, b.Name)
				}
			}
		}
	case *ast.FuncStmt:
		if !dialect.HasPrefix(s.Name, c.dialect.Prefixes.Test) {
			return
		}
		c.addError(s.Token.Pos, "%s is no longer run as a test: write %s := test(%q, fn() { ... })",
			s.Name, testBindingName(s.Name, c.dialect.Prefixes.Test), s.Name)
	}
}

// testBindingName is the name the message for a retired test function
// suggests binding its test to: testScore gives score. When what follows the
// prefix does not start with a letter, as test5Pins, the function's own name
// is kept, since 5Pins is no name.
func testBindingName(fn, prefix string) string {
	rest := strings.TrimPrefix(fn, prefix)
	r, size := utf8.DecodeRuneInString(rest)
	if size == 0 {
		return "t"
	}
	if !unicode.IsLetter(r) {
		return fn
	}
	return string(unicode.ToLower(r)) + rest[size:]
}

// testBodyGivesNothing reports whether a test's body, by what it returns,
// gives nothing back. A Result or an Option is what a `?` in it makes of the
// body, and the runner fails the test on an Err or a None it gives back.
func (c *Checker) testBodyGivesNothing(ret types.Type) bool {
	if ret == nil || types.IsAny(ret) || isUnit(ret) {
		return true
	}
	if _, _, ok := c.resultOf(ret); ok {
		return true
	}
	_, ok := c.optionOf(ret)
	return ok
}

// checkTestBuiltinRef refuses test or describe named as a value outside a test
// file, where a call of it is refused too: maker := test would otherwise make
// tests that nothing runs.
func (c *Checker) checkTestBuiltinRef(e *ast.Ident) {
	if c.dialect == nil || !c.dialect.TestValues || c.testFile {
		return
	}
	switch c.canon(e.Name) {
	case "test", "describe":
		c.addError(e.Token.Pos, "%s makes a test, and is only for a test file (one whose name ends in _test.wsk)", e.Name)
	}
}

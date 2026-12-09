package meowtest

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/runtime/meowrt"
)

// Test is a test as a value: a name and a body to run, or a name and the
// tests it groups (describe). Making one runs nothing; RunTests runs the ones
// a test file binds at its top level, after the top level has run.
type Test struct {
	Name     string
	Body     *meowrt.Func // nil for a group
	Children []*Test      // the tests of a group, in order
	group    bool
}

func (t *Test) Type() string   { return "Test" }
func (t *Test) IsTruthy() bool { return true }
func (t *Test) String() string { return "test " + strconv.Quote(t.Name) }

// NewTest is the builtin test(name, body): one test, named, whose body runs
// when the test does.
func NewTest(name, body meowrt.Value) meowrt.Value {
	n, ok := name.(*meowrt.String)
	if !ok {
		return meowrt.Defect("Hiss! %s expects a String name, got %s, nya~", meowrt.Word("test"), name.Type())
	}
	fn, ok := body.(*meowrt.Func)
	if !ok {
		return meowrt.Defect("Hiss! %s expects a function to run, got %s, nya~", meowrt.Word("test"), body.Type())
	}
	return &Test{Name: n.Val, Body: fn}
}

// Describe is the builtin describe(name, tests): the tests of a list under one
// name, which is shown before each of theirs.
func Describe(name, tests meowrt.Value) meowrt.Value {
	word := meowrt.Word("describe")
	n, ok := name.(*meowrt.String)
	if !ok {
		return meowrt.Defect("Hiss! %s expects a String name, got %s, nya~", word, name.Type())
	}
	l, ok := tests.(*meowrt.List)
	if !ok {
		return meowrt.Defect("Hiss! %s expects a List of tests, got %s, nya~", word, tests.Type())
	}
	children := make([]*Test, 0, len(l.Items))
	for _, item := range l.Items {
		t, ok := item.(*Test)
		if !ok {
			return meowrt.Defect("Hiss! %s expects a List of tests, but it holds %s, nya~", word, item.Type())
		}
		children = append(children, t)
	}
	return &Test{Name: n.Val, Children: children, group: true}
}

// TestName builds a test's name from the pieces of a name literal with
// {name} in it: a String piece is taken as it is, and any other value as
// toString writes it.
func TestName(parts ...meowrt.Value) meowrt.Value {
	var b strings.Builder
	for _, p := range parts {
		if s, ok := p.(*meowrt.String); ok {
			b.WriteString(s.Val)
		} else {
			b.WriteString(p.String())
		}
	}
	return meowrt.NewString(b.String())
}

// leaf is one test to run, under the name it is shown with.
type leaf struct {
	name  string
	body  *meowrt.Func
	empty bool // the test, or a group it is in, has an empty name
}

// RunTests runs every test among the values it is given, in order: the
// values of the top-level bindings of a test file. A value that is not a Test
// is passed over. A group's tests are run in the order of its list, each shown
// as "group / test".
func RunTests(values ...meowrt.Value) meowrt.Value {
	var leaves []leaf
	for _, v := range values {
		if t, ok := v.(*Test); ok {
			leaves = flatten(t, nil, false, leaves)
		}
	}
	names := numbered(leaves)
	for i, l := range leaves {
		runLeaf(names[i], l)
	}
	return meowrt.NewUnit()
}

// flatten lists the tests t holds, each under its whole name; in is the
// group they are in, nil at the top.
func flatten(t *Test, in *string, empty bool, out []leaf) []leaf {
	name := oneLine(t.Name)
	if in != nil {
		name = *in + " / " + name
	}
	empty = empty || t.Name == ""
	if !t.group {
		return append(out, leaf{name: name, body: t.Body, empty: empty})
	}
	for _, c := range t.Children {
		out = flatten(c, &name, empty, out)
	}
	return out
}

// numbered gives each test the name it is shown with: its own, or, when an
// earlier test has the same, its own with " #2", " #3", ... after it, skipping
// any number that would give a name another test already has.
func numbered(leaves []leaf) []string {
	taken := make(map[string]bool, len(leaves))
	for _, l := range leaves {
		taken[l.name] = true
	}
	seen := make(map[string]bool, len(leaves))
	next := make(map[string]int)
	names := make([]string, len(leaves))
	for i, l := range leaves {
		if !seen[l.name] {
			seen[l.name] = true
			names[i] = l.name
			continue
		}
		n := next[l.name]
		if n == 0 {
			n = 2
		}
		for taken[fmt.Sprintf("%s #%d", l.name, n)] {
			n++
		}
		name := fmt.Sprintf("%s #%d", l.name, n)
		taken[name] = true
		next[l.name] = n + 1
		names[i] = name
	}
	return names
}

// oneLine writes a name so that it stays on one line of the report: a
// character that cannot be seen is written as its escape, as \n.
func oneLine(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			continue
		}
		q := strconv.Quote(string(r))
		b.WriteString(q[1 : len(q)-1])
	}
	return b.String()
}

func runLeaf(name string, l leaf) {
	if l.empty {
		record(name, false, "test name is empty")
		return
	}
	passed, msg := runBody(l.body)
	record(name, passed, msg)
}

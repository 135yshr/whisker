package verify

import (
	"reflect"

	"github.com/135yshr/whisker/pkg/ast"
)

// A callee with no contract at all, neither a requires nor an ensures, says
// nothing a proof could rest on, so a call of it is replaced by its body (see
// expandCall) rather than by its contract, when it does not come back to
// itself: a function such as allUsable, written to be read in the clauses of
// others, means what it does. A callee that calls itself, directly or not,
// stays what its contract says, as before.
//
// Opening a body opens the bodies of the callees in it, so callees that each
// call the next twice would open a tree of every path: past maxInlined bodies
// in one translation, a call stays what its contract says, which is nothing,
// and so it stays sound.

// maxInlined caps the bodies of callees without a contract opened in one
// translation.
const maxInlined = 200

// opensBody reports whether a call of callee is replaced by its body.
func (t *translator) opensBody(callee *ast.FuncStmt) bool {
	return !t.standalone && t.inlined < maxInlined && len(callee.Requires) == 0 && len(callee.Ensures) == 0 && !callee.Effect && !t.recursive(callee.Name) && t.translates(callee)
}

// translates reports whether callee is translated on its own: one that is not
// stays what its contract says, and its callers are skipped or not as they
// were. It is asked of the callee's body with the calls in it as they are, not
// opened: each callee it opens is asked of in turn when it is opened, so each
// is asked once, rather than once for every caller above it.
func (t *translator) translates(callee *ast.FuncStmt) bool {
	if ok, seen := t.alone[callee.Name]; seen {
		return ok
	}
	ok := false
	if t.program != nil {
		_, err := translateIn(t.program, t.info, callee, false, 0, nil, -1, true)
		ok = err == nil
	}
	if t.alone == nil {
		t.alone = map[string]bool{}
	}
	t.alone[callee.Name] = ok
	return ok
}

// recursive reports whether the function name reaches itself through the
// functions it names.
func (t *translator) recursive(name string) bool {
	if r, ok := t.recursion[name]; ok {
		return r
	}
	seen := map[string]bool{}
	var reaches func(from string) bool
	reaches = func(from string) bool {
		for _, c := range t.named(from) {
			if c == name {
				return true
			}
			if !seen[c] {
				seen[c] = true
				if reaches(c) {
					return true
				}
			}
		}
		return false
	}
	r := reaches(name)
	if t.recursion == nil {
		t.recursion = map[string]bool{}
	}
	t.recursion[name] = r
	return r
}

// named lists the top-level functions the function name refers to, in its
// contract or its body, each once.
func (t *translator) named(name string) []string {
	fn := t.prog[name]
	if fn == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	visited := map[uintptr]bool{}
	identType := reflect.TypeFor[*ast.Ident]()
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || visited[v.Pointer()] {
				return
			}
			visited[v.Pointer()] = true
			if v.Type() == identType && v.CanInterface() {
				id := v.Interface().(*ast.Ident)
				if t.info.FuncRefs[id] && t.prog[id.Name] != nil && !seen[id.Name] {
					seen[id.Name] = true
					out = append(out, id.Name)
				}
				return
			}
			walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			for it := v.MapRange(); it.Next(); {
				walk(it.Value())
			}
		}
	}
	walk(reflect.ValueOf(fn))
	return out
}

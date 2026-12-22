package checker_test

import (
	"strings"
	"testing"
)

func TestUIntNeverMixesWithInt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, want string }{
		"add":      {"x := 1u + 1\n", "Cannot add UInt and Int"},
		"subtract": {"x := 1 - 1u\n", "Cannot subtract Int and UInt"},
		"multiply": {"x := 1u * 2\n", "Cannot multiply UInt and Int"},
		"divide":   {"x := 1u / 2\n", "Cannot divide UInt and Int"},
		"modulo":   {"fn f(h UInt) UInt { h % 1024 }\n", "Cannot modulo UInt and Int"},
		"compare":  {"x := 1u < 2\n", "Cannot compare UInt and Int"},
		"equal":    {"x := 1u == 1\n", "Cannot compare UInt and Int"},
		"float":    {"x := 1u + 1.5\n", "Cannot add UInt and Float"},
		"binding":  {"x Int := 1u\n", "UInt"},
		"negate":   {"x := -1u\n", "Cannot negate UInt"},
	} {
		_, errs := check(t, tc.src)
		if !strings.Contains(messages(errs), tc.want) {
			t.Errorf("%s: errors %q, want %q", name, messages(errs), tc.want)
		}
	}
}

func TestUIntArithmeticAndComparisonCheck(t *testing.T) {
	t.Parallel()
	src := "fn f(h UInt) UInt { (h * 31u + 7u) % 1024u - h / 2u }\nb := f(1u) < 5u\nc := 1u == 1u\n"
	if _, errs := check(t, src); len(errs) > 0 {
		t.Errorf("errors: %v", errs)
	}
}

func TestWhiskerUIntIsSpelledUInt(t *testing.T) {
	t.Parallel()
	errs := wskCheck(t, "fn f(h UInt) UInt { h % 1024 }\n")
	if !strings.Contains(messages(errs), "Cannot modulo UInt and Int") {
		t.Errorf("errors %q, want Cannot modulo UInt and Int", messages(errs))
	}
	if errs := wskCheck(t, "fn f(h UInt) UInt { h % 1024u }\n"); len(errs) > 0 {
		t.Errorf("errors: %v", errs)
	}
}

// The Go sized names that are a UInt now say so, and the narrow ones still say Int.
func TestWhiskerRefusedSizedNamesPointToUIntOrInt(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"uint64": "write UInt", "uintptr": "write UInt", "uint8": "write Int", "int64": "write Int"} {
		errs := wskCheck(t, "fn f(x "+name+") Int { 1 }\n")
		if !strings.Contains(messages(errs), want) {
			t.Errorf("%s: errors %q, want %q", name, messages(errs), want)
		}
	}
}

func TestUIntConversionsAreTyped(t *testing.T) {
	t.Parallel()
	ok := "a Option[UInt] := toUInt(5)\nb Option[Int] := toInt(5u)\nc := toFloat(5u)\nd String := toString(5u)\ne Float := toFloat(1)\n"
	if _, errs := check(t, ok); len(errs) > 0 {
		t.Errorf("errors: %v", errs)
	}
	for name, tc := range map[string]struct{ src, want string }{
		"toUInt wants Int": {"a := toUInt(5u)\n", "toUInt takes an Int"},
		"toInt wants UInt": {"a := toInt(5)\n", "toInt takes a UInt"},
		"result is option": {"a UInt := toUInt(5)\n", "UInt"},
	} {
		_, errs := check(t, tc.src)
		if !strings.Contains(messages(errs), tc.want) {
			t.Errorf("%s: errors %q, want %q", name, messages(errs), tc.want)
		}
	}
	wsk := "fn f(n Int, u UInt) Option[UInt] { toUInt(n) }\nfn g(u UInt) Option[Int] { toInt(u) }\nfn h(u UInt) Float { toFloat(u) }\n"
	if errs := wskCheck(t, wsk); len(errs) > 0 {
		t.Errorf("whisker errors: %v", errs)
	}
	errs := wskCheck(t, "fn f(u UInt) Option[Int] { toInt(1) }\n")
	if !strings.Contains(messages(errs), "toInt takes a UInt, but this is Int") {
		t.Errorf("whisker errors %q", messages(errs))
	}
}

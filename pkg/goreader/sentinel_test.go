package goreader_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// passwordGo is the package of the acceptance test: a search loop over the
// bytes of a string, a struct, a method, and two sentinel errors.
const passwordGo = `package password

import "errors"

type Password struct{ value string }

var (
	ErrInvalidCharacter = errors.New("password contains a character that cannot be used")
	ErrInvalidLength    = errors.New("password length is out of range")
)

func NewPassword(s string) (Password, error) {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7e {
			return Password{}, ErrInvalidCharacter
		}
	}
	if len(s) < 12 || len(s) > 64 {
		return Password{}, ErrInvalidLength
	}
	return Password{value: s}, nil
}

func (p Password) String() string { return p.value }
`

func TestThePasswordPackageIsRead(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{"password/password.go": passwordGo})
	f, rej := r.Read(module+"/password", "NewPassword")
	if rej != nil {
		t.Fatal(rej)
	}
	if !f.Loops || len(f.Sentinels) != 2 || f.Results[1].Type.Kind != goreader.Error || f.Results[0].Type.Kind != goreader.Struct {
		t.Errorf("read as %+v", f)
	}
	if f.Sentinels[0].Message != "password contains a character that cannot be used" || f.Sentinels[0].ID == f.Sentinels[1].ID || f.Sentinels[0].ID == 0 {
		t.Errorf("sentinels %+v %+v", f.Sentinels[0], f.Sentinels[1])
	}
	loop, ok := f.Body[0].(*goreader.For)
	if !ok || loop.Var != "i" {
		t.Fatalf("the loop is %#v", f.Body[0])
	}
	m, rej := r.ReadMethod(module+"/password", "Password", "String")
	if rej != nil {
		t.Fatal(rej)
	}
	if m.Recv == nil || len(m.Params) != 1 || m.Qualified != "password.Password.String" || m.Results[0].Type.Kind != goreader.String {
		t.Errorf("method read as %+v", m)
	}
	s, rej := r.Sentinel(module+"/password", "ErrInvalidLength")
	if rej != nil || s.Message != "password length is out of range" {
		t.Errorf("sentinel %+v, %v", s, rej)
	}
}

// Only errors.New of a constant, never assigned in the module, is a sentinel;
// two of a package with one message are two sentinels, told apart by ID.
func TestASentinelIsAnErrorNothingAssigns(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"e/e.go": "package e\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\n" +
			"var ErrA = errors.New(\"a\")\n" +
			"var ErrB = errors.New(\"a\")\n" +
			"var ErrC = errors.New(\"c\")\n" +
			"var ErrD = fmt.Errorf(\"d\")\n" +
			"var errE = errors.New(\"e\")\n" +
			"var ErrF error\n" +
			"var ErrG = errors.New(\"g\")\n\n" +
			"func Reset() { errE = nil }\n\n" +
			"func UsesA(n int) error { if n > 0 { return ErrA }; return nil }\n" +
			"func UsesC(n int) error { if n > 0 { return ErrC }; return nil }\n" +
			"func UsesD(n int) error { return ErrD }\n" +
			"func UsesE(n int) error { return errE }\n" +
			"func Inner(n int) error { return errors.New(\"inner\") }\n",
		"other/other.go": "package other\n\nimport x \"example.com/m/e\"\n\nfunc Set() { x.ErrG = nil }\n",
	})
	path := module + "/e"
	for name, want := range map[string]string{
		"UsesD": "ErrD is not declared so",
		"UsesE": "errE is assigned at e/e.go:16",
		"Inner": "a call of errors.New, which is outside the module, is not read",
	} {
		_, rej := r.Read(path, name)
		if rej == nil || !strings.Contains(rej.Error(), want) {
			t.Errorf("%s: got %v, want %q", name, rej, want)
		}
	}
	for _, name := range []string{"UsesA", "UsesC"} {
		if _, rej := r.Read(path, name); rej != nil {
			t.Errorf("%s: %v", name, rej)
		}
	}
	if _, rej := r.Sentinel(path, "ErrG"); rej == nil || !strings.Contains(rej.Error(), "ErrG is assigned at other/other.go:5") {
		t.Errorf("ErrG: %v", rej)
	}
	if _, rej := r.Sentinel(path, "ErrF"); rej == nil {
		t.Error("ErrF is not a sentinel")
	}
	a, rejA := r.Sentinel(path, "ErrA")
	b, rejB := r.Sentinel(path, "ErrB")
	if rejA != nil || rejB != nil || a.Message != b.Message || a.ID == b.ID {
		t.Errorf("ErrA %+v %v, ErrB %+v %v: two sentinels with one message have IDs of their own", a, rejA, b, rejB)
	}
}

// A package that imports the sentinel's package twice, under another name or
// with a dot as well, may assign it through either: every name is looked at.
func TestASentinelAssignedThroughASecondImportIsNotOne(t *testing.T) {
	t.Parallel()
	const e = "package e\n\nimport \"errors\"\n\nvar ErrX = errors.New(\"bad\")\n"
	for name, other := range map[string]string{
		"a second name": "package other\n\nimport (\n\t\"errors\"\n\n\tx \"example.com/m/e\"\n\ty \"example.com/m/e\"\n)\n\nfunc Set() error {\n\ty.ErrX = errors.New(\"changed\")\n\treturn x.ErrX\n}\n",
		"a later dot":   "package other\n\nimport (\n\t\"errors\"\n\n\tx \"example.com/m/e\"\n\t. \"example.com/m/e\"\n)\n\nfunc Set() error {\n\tErrX = errors.New(\"changed\")\n\treturn x.ErrX\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newReader(t, map[string]string{"e/e.go": e, "other/other.go": other})
			_, rej := r.Sentinel(module+"/e", "ErrX")
			if rej == nil || !strings.Contains(rej.Error(), "ErrX is assigned at other/other.go:11") {
				t.Errorf("got %v", rej)
			}
		})
	}
}

// A local name that hides the import's name, or a name of the package a dot
// import makes visible, is not the sentinel: assigning it leaves the sentinel
// one. A write to the sentinel itself next to them still counts.
func TestALocalNameThatHidesTheImportIsNotTheSentinel(t *testing.T) {
	t.Parallel()
	const e = "package e\n\nimport \"errors\"\n\nvar ErrX = errors.New(\"bad\")\n"
	const hides = "package other\n\nimport (\n\tx \"example.com/m/e\"\n\t. \"example.com/m/e\"\n)\n\n" +
		"func Local() error {\n\tx := struct{ ErrX error }{}\n\tx.ErrX = nil\n\treturn x.ErrX\n}\n\n" +
		"func Param(x struct{ ErrX error }) error {\n\tx.ErrX = nil\n\treturn x.ErrX\n}\n\n" +
		"func Dot() int {\n\tErrX := 1\n\tErrX++\n\treturn ErrX\n}\n\n" +
		"func Uses() error { return x.ErrX }\n" +
		"func DotUses() error { return ErrX }\n"
	const at = "ErrX is assigned at other/other.go:28"
	writes := hides + "\nfunc Set() { x.ErrX = nil }\n"
	// The package that could assign it is only parsed when the sentinel is
	// asked for, and is checked when a function of it is read first.
	r := newReader(t, map[string]string{"e/e.go": e, "other/other.go": hides})
	if _, rej := r.Sentinel(module+"/e", "ErrX"); rej != nil {
		t.Errorf("hidden names, parsed: %v", rej)
	}
	r = newReader(t, map[string]string{"e/e.go": e, "other/other.go": writes})
	if _, rej := r.Sentinel(module+"/e", "ErrX"); rej == nil || !strings.Contains(rej.Error(), at) {
		t.Errorf("a write next to them, parsed: %v", rej)
	}
	// A package with a dot import is not read, so the checked one has none.
	const checked = "package other\n\nimport x \"example.com/m/e\"\n\n" +
		"func Local() error {\n\tx := struct{ ErrX error }{}\n\tx.ErrX = nil\n\treturn x.ErrX\n}\n\n" +
		"func Uses(n int) error { return x.ErrX }\n"
	r = newReader(t, map[string]string{"e/e.go": e, "other/other.go": checked})
	if _, rej := r.Read(module+"/other", "Uses"); rej != nil {
		t.Errorf("hidden names, checked: %v", rej)
	}
	r = newReader(t, map[string]string{"e/e.go": e, "other/other.go": checked + "\nfunc Set() { x.ErrX = nil }\n"})
	if _, rej := r.Read(module+"/other", "Uses"); rej == nil || !strings.Contains(rej.Error(), "ErrX is assigned at other/other.go:13") {
		t.Errorf("a write next to them, checked: %v", rej)
	}
}

// A value of an error type of the module, put where an error goes, is not
// read: what is read of an error is nil or a sentinel (#199).
func TestAnErrorTypeOfTheModuleIsNotRead(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"e/e.go": "package e\n\ntype Code int\n\nfunc (c Code) Error() string { return \"code\" }\n\n" +
			"type Bad struct{ N int }\n\nfunc (b *Bad) Error() string { return \"bad\" }\n\n" +
			"func Returns(n int) (int, error) {\n\tif n < 0 {\n\t\treturn 0, Code(1)\n\t}\n\treturn n, nil\n}\n\n" +
			"func Points(n int) error {\n\tif n < 0 {\n\t\treturn &Bad{N: n}\n\t}\n\treturn nil\n}\n\n" +
			"func Assigns(n int) error {\n\tvar err error = Code(2)\n\treturn err\n}\n",
	})
	for name, want := range map[string]string{
		"Returns": "an error of the type e.Code is not read: an error type of the module is not read",
		"Points":  "an error of the type *e.Bad is not read",
		"Assigns": "an error of the type e.Code is not read",
	} {
		_, rej := r.Read(module+"/e", name)
		if rej == nil || !strings.Contains(rej.Error(), want) {
			t.Errorf("%s: got %v, want %q", name, rej, want)
		}
	}
}

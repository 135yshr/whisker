package compiler

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/suggest"
)

// A Go function that never returns ends at the steps a run has, and its
// claims are said not to have been tried. A run the limit on time stops leaves
// the rest of the claims of that function unrun.
// Not parallel: shortens runTime, which every run of the package reads.
func TestTrySuggestionsStopsAFunctionThatHangs(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": "package lib\n\nfunc Spin(n int) int {\n\tfor {\n\t}\n}\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := []byte("import go \"example.com/app/lib\"\n\n" +
		"fn spins(n Int) Int\n  ensures result == n\n{\n  lib.spin(n)\n}\n\n" +
		"fn spinsAgain(n Int) Int\n  ensures result == n\n{\n  lib.spin(n)\n}\n")
	try := func() *ContractTrials {
		t.Helper()
		got, err := New(nil).TrySuggestions(Suggestions{Path: filepath.Join(dir, "s.wsk"), Source: src, Groups: [][]string{{"spins", "spinsAgain"}}, Seed: 1, Count: 200})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if trial := try().Trials["spins"]; trial.Cases != 0 || trial.Slow == 0 {
		t.Errorf("by the steps: %+v", trial)
	}

	old := runTime
	runTime = time.Millisecond
	defer func() { runTime = old }()
	got := try()
	if got.Interrupted["spins"] == nil || got.Interrupted["spinsAgain"] != got.Interrupted["spins"] {
		t.Errorf("by the time limit: interrupted %v, trials %v", got.Interrupted, got.Trials)
	}
}

// Methods are listed with their type's name, a value of the type is made by a
// function of the package, and what cannot be made says so.
// Not parallel: it reads the package with the go command.
func TestGoFunctionsListsMethodsAndMakers(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": `package lib

type Version struct{ parts string }

func MustParse(s string) *Version       { return &Version{s} }
func Parse(s string) (*Version, error)  { return &Version{s}, nil }
func (v *Version) String() string       { return v.parts }
func (v *Version) LessThan(o *Version) bool { return v.parts < o.parts }

type Opaque struct{ n int }

func (o Opaque) Size() int { return o.n }
`,
		"lib/lib_test.go": "package lib\n\nvar sample = \"1.0.0-rc\"\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := New(nil).GoFunctions(filepath.Join(dir, "s.wsk"), "example.com/app/lib")
	if err != nil {
		t.Fatal(err)
	}
	if got := pkg.Makers["Version"].Name; got != "Parse" {
		t.Errorf("the maker is %q", got)
	}
	left := map[string]suggest.Reason{}
	for _, f := range pkg.Funcs {
		left[f.Key()] = f.LeftOut
	}
	for key, want := range map[string]suggest.Reason{"Version.LessThan": "", "Version.String": "", "Opaque.Size": suggest.NoMaker} {
		if got, ok := left[key]; !ok || got != want {
			t.Errorf("%s: listed %v, left out for %q", key, ok, got)
		}
	}
	if !slices.Contains(pkg.Literals, "1.0.0-rc") {
		t.Errorf("literals %q", pkg.Literals)
	}
}

// A value held as it is goes where its type is taken, and not where a pointer to
// it is: one that a function gives a pointer to goes to both. A maker that takes
// nothing says that it may fail.
// Not parallel: it reads the package with the go command.
func TestGoFunctionsMakesWhatIsTaken(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": `package lib

type Held struct{ s string }

func NewHeld(s string) Held       { return Held{s} }
func (h Held) Len() int           { return len(h.s) }
func Take(h *Held, n int) int     { return len(h.s) + n }
func Read(h Held, n int) int      { return len(h.s) + n }

type Both struct{ s string }

func NewBoth(s string) Both       { return Both{s} }
func ParseBoth(s string) (*Both, error) { return &Both{s}, nil }
func (b *Both) Add(o *Both, n int) int { return len(b.s) + len(o.s) + n }
func ReadBoth(b Both, n int) int  { return len(b.s) + n }

type Open struct{ S string }

func NewOpen(s string) Open       { return Open{s} }
func TakeOpen(o *Open, n int) int { return len(o.S) + n }

type Asked struct{ s string }

func NewAsked(s string) Asked      { return Asked{s} }
func EmptyAsked() *Asked           { return &Asked{} }
func (a Asked) Len() int           { return len(a.s) }
func Ignore[T any](a *Asked) int   { return len(a.s) }
func Send(a *Asked, c chan int) int { return len(a.s) }
func Print(a *Asked)               { println(a.s) }

type Made struct{ n int }

func New() (Made, error)          { return Made{1}, nil }
func (m Made) Get(n int) int      { return m.n + n }
`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := New(nil).GoFunctions(filepath.Join(dir, "s.wsk"), "example.com/app/lib")
	if err != nil {
		t.Fatal(err)
	}
	for typ, want := range map[string]string{"Held": "NewHeld", "Both": "ParseBoth", "Open": "NewOpen", "Asked": "NewAsked", "Made": "New"} {
		if got := pkg.Makers[typ].Name; got != want {
			t.Errorf("%s is made by %q, want %q", typ, got, want)
		}
	}
	if !pkg.Makers["Made"].Fails {
		t.Error("New is not said to fail")
	}
	left := map[string]suggest.Reason{}
	for _, f := range pkg.Funcs {
		left[f.Key()] = f.LeftOut
	}
	for key, want := range map[string]suggest.Reason{"Take": suggest.NoMaker, "Read": "", "Held.Len": "", "Asked.Len": "", "Ignore": suggest.Generic, "Both.Add": "", "ReadBoth": "", "TakeOpen": "", "Made.Get": "", "New": suggest.TakesNothing} {
		if got, ok := left[key]; !ok || got != want {
			t.Errorf("%s: listed %v, left out for %q, want %q", key, ok, got, want)
		}
	}
}

// The bridge keeps nothing of the type of a number or a list with no method of
// its values, so a method of a pointer to it takes one that a maker gives a
// pointer to, and is left out where none does. A function still takes the value.
// Not parallel: it reads the package with the go command.
func TestGoFunctionsGivesAPointerMethodAReceiverItCanBeCalledOn(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": `package lib

type Item int

func NewItem(s string) Item { return Item(len(s)) }
func (i *Item) Len() int    { return int(*i) }
func Use(i *Item) int       { return int(*i) }

type Row []int

func NewRow(n int) Row  { return Row{n} }
func (r *Row) Size() int { return len(*r) }

type Num int

func NewNum(n int) Num    { return Num(n) }
func ParseNum(n int) *Num { v := Num(n); return &v }
func (v *Num) Neg() int   { return -int(*v) }

type Tag int

func NewTag(n int) Tag    { return Tag(n) }
func (t Tag) Get() int    { return int(t) }
func (t *Tag) Twice() int { return int(*t) * 2 }
`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := New(nil).GoFunctions(filepath.Join(dir, "s.wsk"), "example.com/app/lib")
	if err != nil {
		t.Fatal(err)
	}
	if got := pkg.Makers["Num"].Name; got != "ParseNum" {
		t.Errorf("Num is made by %q", got)
	}
	left := map[string]suggest.Reason{}
	for _, f := range pkg.Funcs {
		left[f.Key()] = f.LeftOut
	}
	for key, want := range map[string]suggest.Reason{
		"Item.Len": suggest.NoMaker, "Row.Size": suggest.NoMaker, "Use": "", "Num.Neg": "", "Tag.Get": "", "Tag.Twice": "",
	} {
		if got, ok := left[key]; !ok || got != want {
			t.Errorf("%s: listed %v, left out for %q, want %q", key, ok, got, want)
		}
	}
}

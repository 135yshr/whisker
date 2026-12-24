package cli

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

const rangesWsk = `type Range struct {
  lo Int
  hi Int
}
  requires lo <= hi

fn width(r Range) Int { r.hi - r.lo }

fn total(rs List[Range]) Int { fold(rs, 0, fn(acc, r) { acc + width(r) }) }

fn between(lo Int, hi Int) Range { Range(lo, hi) }
`

const rangesTest = `package shop_test

import (
	"strings"
	"testing"

	"example.com/shop/rules"
	"github.com/135yshr/whisker/runtime/rt"
)

// refused calls f, which has to panic with the clause of Range, reported at
// the line that made the value: of this file, or of the Whisker one.
func refused(t *testing.T, at string, f func()) {
	t.Helper()
	defer func() {
		d, ok := recover().(*rt.Defect)
		if !ok {
			t.Fatal("a Range that breaks its clause should be a defect")
		}
		if !strings.Contains(d.Error(), "contract violated: Range requires lo <= hi") || !strings.Contains(d.Error(), at) {
			t.Errorf("the defect says %q", d.Error())
		}
	}()
	f()
	t.Fatal("a Range that breaks its clause should panic")
}

func TestARecordHandedInIsChecked(t *testing.T) {
	if got := rules.Width(rules.Range{Lo: 1, Hi: 4}); got != 3 {
		t.Errorf("Width = %d", got)
	}
	refused(t, "shop_test.go:", func() { rules.Width(rules.Range{Lo: 4, Hi: 1}) })
	refused(t, "shop_test.go:", func() { rules.Total([]rules.Range{{Lo: 0, Hi: 1}, {Lo: 4, Hi: 1}}) })
	refused(t, "ranges.wsk:", func() { rules.Between(4, 1) })
}
`

// [E2E] A Go module that hands a package a record that breaks its type's
// clause is stopped as a broken requires stops it.
func TestExportGoChecksARecordHandedIn(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mod := t.TempDir()
	writeGuardFile(t, mod, "go.mod", "module example.com/shop\n\ngo 1.27\n\nrequire github.com/135yshr/whisker v0.0.0\n\nreplace github.com/135yshr/whisker => "+strconv.Quote(root)+"\n")
	writeGuardFile(t, mod, "ranges.wsk", rangesWsk)
	writeGuardFile(t, mod, "shop/shop_test.go", rangesTest)

	var out, errBuf bytes.Buffer
	if code := runExport([]string{"go", filepath.Join(mod, "ranges.wsk"), "-o", filepath.Join(mod, "rules"), "-package", "rules"}, &out, &errBuf); code != 0 {
		t.Fatalf("export go: code %d:\n%s", code, errBuf.String())
	}
	if _, src := readGo(t, filepath.Join(mod, "rules")); !strings.Contains(src, "requires lo <= hi") {
		t.Errorf("the record's doc should say what is checked:\n%s", src)
	}
	got, err := goIn(t, mod, "test", "-count=1", "./...")
	if err != nil || !strings.Contains(got, "ok  \texample.com/shop/shop") {
		t.Fatalf("go test ./... in the module: %v\n%s", err, got)
	}
}

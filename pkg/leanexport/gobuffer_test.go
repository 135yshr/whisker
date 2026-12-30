package leanexport_test

import (
	"testing"
)

// A buffer is written as the bytes it holds, and a count that Grow takes, and
// the capacity a slice is made with, stop where Go panics.
func TestAGoBufferIsItsBytes(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "import (\n\t\"bytes\"\n\t\"strings\"\n)\n\n"+
		"func Join(a, b string) string {\n\tvar w strings.Builder\n\tw.WriteString(a)\n\tw.WriteByte(':')\n\tw.WriteString(b)\n\treturn w.String()\n}\n\n"+
		"func Moved(a, b string) int {\n\tx := bytes.NewBufferString(a)\n\ty := new(bytes.Buffer)\n\ty.WriteString(b)\n"+
		"\tn, _ := x.WriteTo(y)\n\tm, _ := y.WriteTo(x)\n\treturn int(n)*10000 + int(m)*100 + x.Len() + y.Len()\n}\n\n"+
		"func Grown(n int) int {\n\tvar w strings.Builder\n\tw.Grow(n)\n\tw.WriteString(\"ab\")\n\treturn w.Len()\n}\n\n"+
		"func Dots(s string) string {\n\tvar w bytes.Buffer\n\tfor i := 0; i < len(s); i++ {\n\t\tw.WriteByte(s[i])\n\t\tw.WriteByte('.')\n\t}\n\treturn w.String()\n}\n\n"+
		"func Room(n, c int) int {\n\txs := make([]int, n, c)\n\txs = append(xs, 7)\n\treturn len(xs)\n}\n",
		"fn join(a String, b String) String { lib.join(a, b) }\n\nfn moved(a String, b String) Int { lib.moved(a, b) }\n\n"+
			"fn grown(n Int) Int { lib.grown(n) }\n\nfn room(n Int, c Int) Int { lib.room(n, c) }\n\nfn dots(s String) String { lib.dots(s) }\n")
	wants(t, r, "def lib.Join ", "def lib.Moved ", "def lib.Grown ", "def lib.Room ", "def lib.Dots ")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Join [97] [255]", "[97, 58, 255]"},
		[2]string{"lib.Moved [97, 98] [99]", "20303"},
		[2]string{"lib.Dots [97, 98]", "Except.ok [97, 46, 98, 46]"},
		[2]string{"lib.Grown 3", "Except.ok 2"},
		[2]string{"lib.Grown (-1)", "Except.error (Whisker.Defect.panic)"},
		[2]string{"lib.Room 2 5", "Except.ok 3"},
		[2]string{"lib.Room 2 1", "Except.error (Whisker.Defect.index)"},
		[2]string{"lib.Room (-1) 1", "Except.error (Whisker.Defect.index)"},
	)
}

// WriteRune writes the bytes of a rune, which the export has no model of.
func TestAGoRuneWrittenIsLeftOut(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "import \"strings\"\n\nfunc One(r rune) string {\n\tvar w strings.Builder\n\tw.WriteRune(r)\n\treturn w.String()\n}\n",
		"fn one(r Rune) String { lib.one(r) }\n")
	if why := skippedFor(r, "one"); why == "" {
		t.Errorf("written:\n%s", r.Source)
	}
}

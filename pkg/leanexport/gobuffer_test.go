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

// Grow(n) makes a new array, of 2*cap+n bytes in a Builder and of at most
// len+n or 2*cap in a Buffer, only where cap-len < n, so under 2*len+3*n: the
// model of a buffer that may have held something stops where that passes what
// Go allocates, and of one that has not, where n does.
func TestAGoGrowStopsWhereGoMayNotAllocate(t *testing.T) {
	t.Parallel()
	r := exportGo(t, "import (\n\t\"bytes\"\n\t\"strings\"\n)\n\n"+
		"func Fresh(n int) int {\n\tvar w strings.Builder\n\tw.Grow(n)\n\treturn w.Len()\n}\n\n"+
		"func Empty(n int) int {\n\tw := new(bytes.Buffer)\n\tw.Grow(n)\n\treturn w.Len()\n}\n\n"+
		"func Held(n int) int {\n\tvar w strings.Builder\n\tw.WriteString(\"0123456789\")\n\tw.Grow(n)\n\treturn w.Len()\n}\n\n"+
		"func BytesHeld(n int) int {\n\tw := bytes.NewBufferString(\"0123456789\")\n\tw.Grow(n)\n\treturn w.Len()\n}\n\n"+
		"func Roomy(n int) int {\n\tw := bytes.NewBuffer(make([]byte, 0, 64))\n\tw.Grow(n)\n\treturn w.Len()\n}\n\n"+
		"func Twice(n int) int {\n\tvar w strings.Builder\n\tw.Grow(64)\n\tw.Grow(n)\n\treturn w.Len()\n}\n\n"+
		"func Looped(n int) int {\n\tvar w strings.Builder\n\tfor i := 0; i < 2; i++ {\n\t\tw.Grow(n)\n\t\tw.WriteByte('a')\n\t}\n\treturn w.Len()\n}\n",
		"fn fresh(n Int) Int { lib.fresh(n) }\n\nfn empty(n Int) Int { lib.empty(n) }\n\nfn held(n Int) Int { lib.held(n) }\n\n"+
			"fn bytesHeld(n Int) Int { lib.bytesHeld(n) }\n\nfn roomy(n Int) Int { lib.roomy(n) }\n\nfn twice(n Int) Int { lib.twice(n) }\n\n"+
			"fn looped(n Int) Int { lib.looped(n) }\n")
	wants(t, r, "def lib.Fresh ", "def lib.Held ", "def lib.Looped ")
	leanTakesWhole(t, r.Source)
	const stops = "Except.error (Whisker.Defect.index)"
	// (2^48 - 2*10) / 3 is 93824992236878.67.
	leanEvals(t, r.Source,
		[2]string{"lib.Fresh 281474976710656", "Except.ok 0"},
		[2]string{"lib.Fresh 281474976710657", stops},
		[2]string{"lib.Empty 281474976710656", "Except.ok 0"},
		[2]string{"lib.Held 93824992236878", "Except.ok 10"},
		[2]string{"lib.Held 93824992236879", stops},
		[2]string{"lib.Held 281474976710650", stops},
		[2]string{"lib.BytesHeld 93824992236878", "Except.ok 10"},
		[2]string{"lib.BytesHeld 93824992236879", stops},
		[2]string{"lib.Roomy 93824992236886", stops},
		[2]string{"lib.Twice 93824992236886", stops},
		[2]string{"lib.Looped 93824992236886", stops},
		[2]string{"lib.Looped 3", "Except.ok 2"},
	)
}

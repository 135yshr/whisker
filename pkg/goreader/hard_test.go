package goreader_test

import "testing"

// A function is hard to prove where it, or one it calls, is read with a form
// that a proof is often not found through.
func TestHardToProve(t *testing.T) {
	t.Parallel()
	const up, down = "\tfor i := 0; i < n; i++ {\n\t\tc += i\n\t}\n", "\tfor i := n; i > 0; i-- {\n\t\tc += i\n\t}\n"
	for name, tt := range map[string]struct {
		body, more string
		want       bool
	}{
		"no loop":                         {"\tc += n\n", "", false},
		"counts up":                       {up, "", false},
		"counts up in one that does":      {"\tfor range 3 {\n\tc++\n" + up + "\t}\n", "", false},
		"only a condition":                {"\tfor n > 0 {\n\t\tn /= 2\n\t}\n", "", false},
		"a switch":                        {"\tswitch n {\n\tcase 1:\n\t\tc = 2\n\t}\n", "", false},
		"calls one with a loop":           {"\tc = g(n)\n", "func g(n int) int {\n\tc := 0\n" + up + "\treturn c\n}\n", false},
		"calls itself":                    {"\tif n > 0 {\n\t\tc = F(n - 1)\n\t}\n", "", false},
		"counts down":                     {down, "", true},
		"calls one that counts down":      {"\tc = g(n)\n", "func g(n int) int {\n\tc := 0\n" + down + "\treturn c\n}\n", true},
		"only a condition, in a loop":     {"\tfor range 3 {\n\t\tfor n > 0 {\n\t\t\tn /= 2\n\t\t}\n\t}\n", "", true},
		"calls one with a loop in a loop": {"\tfor i := range 3 {\n\t\tc += g(i)\n\t}\n", "func g(n int) int {\n\tc := 0\n" + up + "\treturn c\n}\n", true},
		"calls itself in a loop":          {"\tfor i := range n {\n\t\tc += F(i)\n\t}\n", "", true},
		"a break of a switch":             {"\tswitch n {\n\tcase 1:\n\t\tif c == 0 {\n\t\t\tbreak\n\t\t}\n\t\tc = 2\n\t}\n", "", true},
		"a fallthrough":                   {"\tswitch n {\n\tcase 1:\n\t\tc = 2\n\t\tfallthrough\n\tcase 2:\n\t\tc++\n\t}\n", "", true},
		"a label":                         {"out:\n\tfor range 3 {\n\t\tfor range 2 {\n\t\t\tc++\n\t\t\tbreak out\n\t\t}\n\t}\n", "", true},
		"a range that assigns its key":    {"\tfor i := range n {\n\t\ti += 2\n\t\tc += i\n\t}\n", "", true},
		"a table":                         {"\tc = table[n&1]\n", "var table = [2]int{1, 2}\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, "func F(n int) int {\n\tc := 0\n"+tt.body+"\treturn c\n}\n\n"+tt.more), "F")
			if got := f.HardToProve(); got != tt.want {
				t.Errorf("got %v", got)
			}
		})
	}
}

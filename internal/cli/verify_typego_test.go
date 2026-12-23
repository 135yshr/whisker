package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// keeperGo keeps what it is given and hands it back.
const keeperGo = `package lib

var kept any

func Keep(f any) int { kept = f; return 0 }

func Kept() any { return kept }

var typed func(int, int) any

func KeepTyped(f func(int, int) any) int { typed = f; return 0 }

func Typed() func(int, int) any { return typed }

func Two() int { return 2 }
`

// Go that was given the constructor may hand it back, so where a program hands
// Go a function, a function that names what Go hands back that may be one is a
// maker.
func TestAConstructorHandedBackByGoIsNotLeftOut(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	const (
		unproved = "unknown: type Range (f, which makes one, is skipped)\n"
		none     = "proved: type Range\n  no pure function of its file makes one"
		use      = "fn f(a Int) Int {\n  _ := c(a, 0)\n  a\n}\n"
	)
	for name, tc := range map[string]struct{ src, want string }{
		"as any":            {"x := lib.keep(Range)\nc := lib.kept()\n" + use, unproved},
		"as a function":     {"x := lib.keepTyped(Range)\nc := lib.typed()\n" + use, unproved},
		"nothing handed in": {"c := lib.two()\nfn f(a Int) Int\n  ensures result == a\n{\n  _ := c\n  a\n}\n", none},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := goApp(t, "import go \"example.com/app/lib\"\n\n"+rangeType+tc.src)
			writeGuardFile(t, filepath.Dir(path), "lib/lib.go", keeperGo)
			out, errs, _ := verifyIn(t, "-no-try", path)
			if !strings.Contains(out, tc.want) {
				t.Errorf("no %q in\nstdout:\n%s\nstderr:\n%s", tc.want, out, errs)
			}
		})
	}
}

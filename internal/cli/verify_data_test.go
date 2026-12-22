package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A function over a struct or an Option is proved under -strict, as `whisker
// check` runs it, and not skipped (#31).
func TestVerifyProvesFunctionsOverStructsAndOptions(t *testing.T) {
	t.Parallel()
	needZ3(t)
	out, code := verifyFile(t, dialect.Whisker, `type Point struct { x Int, y Int }

fn px(p Point) Int
  ensures result == p.x
{
  p.x
}

fn orZero(x Option[Int]) Int
  ensures result >= 0
{
  unwrapOr(x, 0) * 0
}
`, "-strict")
	if code != 0 || !strings.Contains(out, "proved: px") || !strings.Contains(out, "proved: orZero") || strings.Contains(out, "skipped") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

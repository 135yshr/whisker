package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A clause verify disproves is reported by its requirement ID, then the clause.
func TestVerifyNamesTheRequirementIDOfTheClauseItBreaks(t *testing.T) {
	needZ3(t)
	wsk := "fn half(x Int) Int\n  requires \"HALF-1\": x >= 0 && x < 1000\n  ensures \"HALF-2\": result * 2 == x\n{\n  x / 2\n}\n"
	out, code := verifyFile(t, dialect.Whisker, wsk)
	if code != 1 || !strings.Contains(out, "breaks: HALF-2 (ensures result * 2 == x)\n") {
		t.Errorf("code %d:\n%s", code, out)
	}
}

func TestWithRequirementID(t *testing.T) {
	prog, errs := whisker.Parse(`fn f(x Int) Int
  requires "F-1": x > 0
  ensures "F-2": result > x
  ensures result >= x
{
  x + 1
}
`, "f.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	fns, _ := guardFuncs(prog)
	fn := fns["f"]
	for in, want := range map[string]string{
		"ensures result > x":      "F-2 (ensures result > x)",
		"requires x > 0":          "F-1 (requires x > 0)",
		"ensures result >= x":     "ensures result >= x",
		"x + 1 does not overflow": "x + 1 does not overflow",
	} {
		if got := withRequirementID(fn, in); got != want {
			t.Errorf("withRequirementID(%q) = %q, want %q", in, got, want)
		}
	}
}

// An ID with a line break or another control character in it is written with
// its escapes, so that it cannot split the line verify reports.
func TestWithRequirementIDEscapesControlCharacters(t *testing.T) {
	prog, errs := whisker.Parse("fn f(x Int) Int\n  ensures \"F\\n2\\t\": result > x\n{\n  x + 1\n}\n", "f.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	fns, _ := guardFuncs(prog)
	want := `F\n2\t (ensures result > x)`
	if got := withRequirementID(fns["f"], "ensures result > x"); got != want {
		t.Errorf("withRequirementID = %q, want %q", got, want)
	}
}

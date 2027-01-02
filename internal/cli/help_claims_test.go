package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// said is a help text with its lines run together, so that a sentence is found
// wherever it was wrapped.
func said(t *testing.T, cmd string) string {
	t.Helper()
	return strings.Join(strings.Fields(helpText(t, cmd)), " ")
}

// oneOfEach has a function for each builtin the help of verify and export names
// as written, or as not, and for the types export's help speaks of.
const oneOfEach = `type Letter struct { r Rune }
fn printed(x Int) String { toString(x) }
fn read(s String) Option[Int] { parseInt(s) }
fn letter(c Letter) Rune { c.r }
fn sorted(xs List[Int]) List[Int] ensures len(result) >= 0 { sort(xs) }
fn appended(xs List[Int]) List[Int] { append(xs, 1) }
fn decimal(s String) Option[Float] ensures true { parseFloat(s) }
`

// What help export says is written is written, and what it says is not is
// skipped: the list went out of date once, as builtins came to be written.
func TestHelpExportSaysWhatExportWrites(t *testing.T) {
	t.Parallel()
	help := said(t, "export")
	for _, claim := range []string{"toString (of an Int", "parseInt", "Any other builtin, such as sort, append or parseFloat, is not written yet"} {
		if !strings.Contains(help, claim) {
			t.Errorf("help export does not say %q", claim)
		}
	}
	out, errOut, code := exportFile(t, oneOfEach)
	if code != 0 {
		t.Fatalf("code %d:\n%s", code, errOut)
	}
	for _, name := range []string{"printed", "read", "letter"} {
		if !strings.Contains(out, "def "+name+" ") {
			t.Errorf("%s is not written:\n%s", name, errOut)
		}
	}
	for _, name := range []string{"sorted", "appended", "decimal"} {
		if !strings.Contains(errOut, "skipped: "+name+" ") {
			t.Errorf("%s is not skipped:\n%s", name, errOut)
		}
	}
}

// The examples help verify gives of what is skipped are skipped.
func TestHelpVerifySaysWhatVerifySkips(t *testing.T) {
	t.Parallel()
	needZ3(t)
	if help := said(t, "verify"); !strings.Contains(help, "such as a call of sort or parseFloat") {
		t.Errorf("help verify:\n%s", help)
	}
	out, _ := verifyFile(t, dialect.Whisker, oneOfEach, "-no-try")
	for _, name := range []string{"sorted", "decimal"} {
		if !strings.Contains(out, "skipped: "+name+" ") {
			t.Errorf("%s is not skipped:\n%s", name, out)
		}
	}
}

package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

const impureWhisker = "effect fn impure(x Int) Int {\n  print(x)\n  x\n}\n"

func TestExportReportsAFunctionThatIsNotPure(t *testing.T) {
	_, errOut, code := exportFile(t, dialect.Whisker, absWhisker+impureWhisker)
	if code != 0 || errOut != "skipped: impure (has side effects)\n" {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestExportReportsSkipsInFileOrder(t *testing.T) {
	src := "effect fn first(x Int) Int {\n  x\n}\n" +
		"fn loopy(n Int) Int {\n  t := toString(n)\n  n\n}\n" +
		absWhisker
	_, errOut, code := exportFile(t, dialect.Whisker, src)
	got := strings.Split(strings.TrimSpace(errOut), "\n")
	if code != 0 || len(got) != 2 || got[0] != "skipped: first (has side effects)" ||
		!strings.HasPrefix(got[1], "skipped: loopy (") {
		t.Errorf("code %d, stderr:\n%s", code, errOut)
	}
}

func TestExportOfOnlyAFunctionThatIsNotPureFailsAfterSayingSo(t *testing.T) {
	out, errOut, code := exportFile(t, dialect.Whisker, impureWhisker)
	if code != 1 || out != "" || !strings.HasPrefix(errOut, "skipped: impure (has side effects)\n") ||
		!strings.Contains(errOut, "No functions to export") {
		t.Errorf("code %d, stdout %q, stderr:\n%s", code, out, errOut)
	}
}

func TestExportHelpNamesTheNewSkips(t *testing.T) {
	help := strings.Join(strings.Fields(helpText(t, dialect.Whisker, "export")), " ")
	for _, want := range []string{"skipped: f (has side effects)"} {
		if !strings.Contains(help, want) {
			t.Errorf("whisker help lacks %q:\n%s", want, help)
		}
	}
	if help := helpText(t, dialect.Whisker, "export"); !strings.Contains(help, "(those not marked effect)") {
		t.Errorf("whisker help should say what is not pure in its own words:\n%s", help)
	}
}

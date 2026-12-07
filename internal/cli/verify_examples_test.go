package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/dialect"
)

// The contract examples are the ones the documents show, so z3 has to prove
// them: abs and clamp hold for every input.
func TestVerifyProvesTheContractExamples(t *testing.T) {
	needZ3(t)
	for _, ex := range []struct {
		d    *dialect.Dialect
		path string
	}{
		{dialect.Meow, filepath.Join("..", "..", "testdata", "examples", "contract.nyan")},
		{dialect.Whisker, filepath.Join("..", "..", "testdata", "examples", "whisker", "contract.wsk")},
	} {
		t.Run(ex.d.Name, func(t *testing.T) {
			prev := d
			d = ex.d
			defer func() { d = prev }()
			var out, errOut bytes.Buffer
			code := runVerify([]string{ex.path}, &out, &errOut)
			got := out.String()
			if code != 0 || !strings.Contains(got, "proved: abs") || !strings.Contains(got, "proved: clamp") {
				t.Errorf("code %d:\n%s%s", code, got, errOut.String())
			}
		})
	}
}

package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// The contract examples are the ones the documents show, so z3 has to prove
// them: abs and clamp hold for every input.
func TestVerifyProvesTheContractExamples(t *testing.T) {
	t.Parallel()
	needZ3(t)
	for _, ex := range []struct {
		name string
		path string
	}{
		{dialect.Whisker.Name, filepath.Join("..", "..", "testdata", "examples", "whisker", "contract.wsk")},
	} {
		t.Run(ex.name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			code := runVerify(envOf(t), []string{ex.path}, &out, &errOut)
			got := out.String()
			if code != 0 || !strings.Contains(got, "proved: abs") || !strings.Contains(got, "proved: clamp") {
				t.Errorf("code %d:\n%s%s", code, got, errOut.String())
			}
		})
	}
}

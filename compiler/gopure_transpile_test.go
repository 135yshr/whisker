package compiler_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
)

// Transpiling builds nothing, but a function of the standard library is judged
// pure or not as it is for a build.
func TestTranspileJudgesAStandardLibraryCallAsABuildDoes(t *testing.T) {
	t.Parallel()
	c := compiler.New(slog.New(slog.DiscardHandler))
	code, err := c.CompileToGo("import go \"strings\"\n\nfn up(a String) String { strings.toUpper(a) }\n", "up.wsk")
	if err != nil || !strings.Contains(code, "go_strings.ToUpper") {
		t.Fatalf("a pure call: %v\n%s", err, code)
	}
	_, err = c.CompileToGo("import go \"os\"\n\nfn home(a String) String { os.getenv(a) }\n", "home.wsk")
	if err == nil || !strings.Contains(err.Error(), "cannot call os.getenv") {
		t.Fatalf("an impure call: %v", err)
	}
}

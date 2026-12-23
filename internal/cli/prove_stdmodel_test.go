package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// [#202 AC2] A Go function that calls strings is compared with Go through the
// models the file writes, and so is a Whisker function that calls a builtin
// of strings with the runtime: they agree on the inputs drawn, invalid UTF-8
// among them. A model with a bug differs, and the AI is not asked.
func TestProveHoldsTheModelsOfStringsToGo(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	const (
		shout = "fn shout(s String) String\n  ensures len(result) >= 0\n{\n  lib.shout(s)\n}\n\n"
		find  = "fn find(s String, sub String) Int\n  ensures result >= -1\n{\n  lib.find(s, sub)\n}\n\n"
		bare  = "fn bare(s String) String\n  ensures len(result) <= len(s)\n{\n  trim(s)\n}\n"
	)
	app := func(t *testing.T, fns string) string {
		path := goApp(t, "import go \"example.com/app/lib\"\n\n"+fns)
		writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
			"package lib\n\nimport \"strings\"\n\nfunc Shout(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }\n\n"+
				"func Find(s, sub string) int { return strings.LastIndex(s, sub) + strings.Count(s, sub) }\n")
		return path
	}
	path := app(t, shout+find+bare)
	setenv(t, "WHISKER_PROP_COUNT", "20")

	// The runs read the program and write nothing beside it: they run side
	// by side.
	t.Run("the models agree", func(t *testing.T) {
		t.Parallel()
		agreeing, agreed := countingAI("")
		withAI(t, agreeing)
		var errOut bytes.Buffer
		code := runProve(envOf(t), []string{path, "-seed", "6", "-tries", "1"}, io.Discard, &errOut)
		if code != 1 || *agreed != 1 || !strings.Contains(errOut.String(), "compared with Go: lib.Shout on 20 inputs, lib.Find on 20 inputs, shout on 20 inputs, find on 20 inputs, bare on 20 inputs (seed 6)\n") {
			t.Fatalf("code %d, %d calls:\n%s", code, *agreed, errOut.String())
		}
	})

	// A TrimSpace that trims nothing differs, from Go and from the runtime.
	// Each difference is shrunk, which takes a while: the program with the
	// Go function and the one with the builtin are run side by side.
	for _, c := range []struct{ name, fns, want string }{
		{"a model with a bug differs from Go", shout, "  differs from Go: lib.Shout (lib/lib.go:5) on s = "},
		{"a model with a bug differs from the runtime", bare, "  differs from Go: bare ("},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := app(t, c.fns)
			ai, calls := countingAI("")
			withAI(t, ai)
			// The model is the library's, so the bug is planted where the file
			// calls it: each call of TrimSpace gives its string back.
			withPlant(t, func(src string) string {
				if !strings.Contains(src, "strings.TrimSpace ") {
					t.Errorf("no call of strings.TrimSpace in the model:\n%s", src)
				}
				return strings.ReplaceAll(src, "strings.TrimSpace ", "id ")
			})
			var errOut bytes.Buffer
			code := runProve(envOf(t), []string{path, "-seed", "6"}, io.Discard, &errOut)
			if code != 1 || *calls != 0 || !strings.Contains(errOut.String(), c.want) {
				t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut.String())
			}
		})
	}
}

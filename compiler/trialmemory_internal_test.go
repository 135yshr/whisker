package compiler

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A function that asks for much more memory than a run may hold has its trial
// ended, and said so, and the machine is left its memory.
func TestATrialThatHoldsTooMuchIsEnded(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	c := New(nil)
	c.SetTrialMemory(64)
	src := `import go "strings"

fn holds(s String) Bool
  ensures result
{
  big := strings.repeat("a", 134217728)
  strings.count(big, "b") == 0
}
`
	trials, err := c.TryContracts(filepath.Join(t.TempDir(), "m.wsk"), []byte(src), []string{"holds"}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	if why := trials.NotTried["holds"]; !strings.Contains(why, "it held more than 64 MiB of memory") {
		t.Errorf("not tried: %q, trial: %+v", why, trials.Trials["holds"])
	}
}

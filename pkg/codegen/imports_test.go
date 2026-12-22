package codegen_test

import (
	"strings"
	"testing"
)

// Go rejects an import nothing uses, so a leftover import failed the build with
// a Go error naming a generated alias. A package nothing calls is imported for
// its init alone, never under its alias; only what is called gets one.
func TestUnusedImportGoIsNotImportedByName(t *testing.T) {
	t.Parallel()
	out := generateTyped(t, `import go "os"
import go "time"
print(time.now())`)

	if strings.Contains(out, `go_os "os"`) {
		t.Errorf("imported os under an alias, which the program never calls:\n%s", out)
	}
	if !strings.Contains(out, `import go_time "time"`) {
		t.Errorf("dropped time, which the program does call:\n%s", out)
	}
}

// The package's generated name may appear in a string literal without anything
// calling the package. Reading import use back out of the rendered source would
// keep the alias, and Go would then reject the import as unused.
func TestImportGoNameInAStringIsNotImportedByName(t *testing.T) {
	t.Parallel()
	out := generateTyped(t, `import go "os"
print("go_os.")`)

	if strings.Contains(out, `import go_os "os"`) {
		t.Errorf("imported os by name because its generated alias appeared inside a string literal:\n%s", out)
	}
}

// An `import go` nothing calls is still imported, for its init alone, the way
// Go's `import _` does: a SQL driver or an image format is named for nothing
// else.
func TestUnusedImportGoIsImportedForSideEffects(t *testing.T) {
	t.Parallel()
	out := generateTyped(t, `import go "image/png"
import go "strings"
print(strings.toUpper("a"))`)

	if !strings.Contains(out, `import _ "image/png"`) {
		t.Errorf("dropped image/png, which is named for its side effects:\n%s", out)
	}
	if !strings.Contains(out, `import go_strings "strings"`) {
		t.Errorf("dropped strings, which the program calls:\n%s", out)
	}
}

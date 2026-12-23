package cli

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/135yshr/whisker/compiler"
)

// unchangedThrough makes step, a step of prove's that builds and runs the
// program, and answers what step did, unless a Go file of the module is no
// longer as sources has it, as it was before export lean read it. What the
// step found is then of another program than the theorems: none of it is
// said, so that no failure is blamed on a theorem written from the Go as it
// was, and false is answered. With no sources, a program that imports
// no Go of the module, the step is made as it is.
func unchangedThrough(sources *compiler.GoSnapshot, stderr io.Writer, step func(io.Writer) bool) bool {
	if sources == nil {
		return step(stderr)
	}
	var said bytes.Buffer
	ok := step(&said)
	changed, err := sources.Changed()
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "error: Cannot tell whether the Go of the module changed while prove ran: %s\n",
			strings.TrimPrefix(err.Error(), "error: "))
		return false
	case len(changed) > 0:
		fmt.Fprintf(stderr, "error: the Go of the module changed while prove ran (%s), so what it found may not be of the theorems, which were written from the Go as it was: run prove again\n",
			strings.Join(changed, ", "))
		return false
	}
	if _, err := stderr.Write(said.Bytes()); err != nil {
		return false
	}
	return ok
}

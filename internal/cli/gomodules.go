package cli

import (
	"fmt"
	"io"

	"github.com/135yshr/whisker/compiler"
)

// moduleNotes says which Go modules a command read, each once: again only when
// it is read otherwise than it was said last, at another version say, so that
// the last line of a module is what is being read.
type moduleNotes struct{ last map[string]string }

// say writes to w a line for each of modules not said yet. It writes to the
// error stream, beside the report: the directories it names differ from
// machine to machine, and what a report says of the program does not.
func (n *moduleNotes) say(w io.Writer, modules []compiler.GoModule) {
	for _, m := range modules {
		line := m.String()
		if n.last[m.Path] == line {
			continue
		}
		if n.last == nil {
			n.last = map[string]string{}
		}
		n.last[m.Path] = line
		fmt.Fprintln(w, line)
	}
}

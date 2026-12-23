package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/135yshr/whisker/pkg/leanprove"
)

// runLeanCommand answers `whisker lean ...`.
func runLeanCommand(args []string) {
	os.Exit(runLean(args, os.Stdout, errOut))
}

// runLean answers `whisker lean path [-lean path]`: it builds Whisker's Lean
// library with the lean program (on the PATH, or the one -lean gives, as
// prove takes it) when it is not built yet, and writes the folder Lean finds
// the library in to stdout, and nothing else, so that
// LEAN_PATH=$(whisker lean path) lean out.lean elaborates an exported file.
// Its notes and errors go to stderr. It answers the exit status.
func runLean(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "path" {
		fmt.Fprintln(stderr, "error: lean takes one command, path: whisker lean path [-lean path]")
		return 1
	}
	bin := "lean"
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		flag, value, hasValue := strings.Cut(rest[i], "=")
		switch {
		case flag == "-lean":
			if !hasValue {
				if i+1 >= len(rest) {
					fmt.Fprintln(stderr, "error: -lean needs the path of the lean program")
					return 1
				}
				i++
				value = rest[i]
			}
			if value == "" {
				fmt.Fprintln(stderr, "error: -lean needs the path of the lean program")
				return 1
			}
			bin = value
		case strings.HasPrefix(rest[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for lean path: %s\n", rest[i])
			return 1
		default:
			fmt.Fprintf(stderr, "error: lean path takes no argument, got %q\n", rest[i])
			return 1
		}
	}
	_, _, lib, err := leanLibrary(bin, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if _, err := fmt.Fprintln(stdout, lib.Path); err != nil {
		fmt.Fprintf(stderr, "error: Cannot write the path: %v\n", err)
		return 1
	}
	return 0
}

// leanPathHelp is the help of `whisker help lean`.
var leanPathHelp = `Usage: whisker lean path [-lean path]

Build Whisker's Lean library with your Lean, when it is not built yet, and print the
folder Lean finds it in: the LEAN_PATH to put an exported file's import of the
library on. Only the path goes to standard output; the notes go to standard error.

The library is built as prove builds it: from the sources in the whisker binary,
with no network, in your cache folder (whisker/lean, one folder for each version of
whisker and each Lean), and kept there. It needs Lean ` + leanprove.SupportedRange() + `:
with another Lean, the command exits 1 and says so, and when no lean is on the PATH,
it exits 1 and says which versions are supported.

Flags:
  -lean <path>  The lean program (default: lean, found on the PATH)

Examples:
  whisker export lean abs.wsk -o Abs.lean
  LEAN_PATH=$(whisker lean path) lean Abs.lean`

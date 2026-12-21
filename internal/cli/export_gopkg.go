package cli

import (
	"fmt"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/codegen"
)

// runExportGo writes a file as a Go package, into the directory given with
// -o, for a Go module to import: `whisker export go <file> -o <dir>
// [-package name]`. It answers the exit status.
func runExportGo(args []string, stderr io.Writer) int {
	var file, dir, name string
	for i := 0; i < len(args); i++ {
		flag, value, inline := strings.Cut(args[i], "=")
		switch {
		case flag == "-o" || flag == "-package":
			if !inline {
				if i+1 >= len(args) {
					fmt.Fprintf(stderr, "error: %s needs a value\n", flag)
					return 1
				}
				i++
				value = args[i]
			}
			if flag == "-o" {
				dir = value
			} else {
				name = value
			}
		case strings.HasPrefix(args[i], "-"):
			fmt.Fprintf(stderr, "error: Unknown flag for export go: %s\n", args[i])
			return 1
		case file != "":
			fmt.Fprintln(stderr, "error: export takes one file")
			return 1
		default:
			file = args[i]
		}
	}
	if file == "" {
		fmt.Fprintln(stderr, "error: Please specify a .wsk file")
		return 1
	}
	if dir == "" {
		fmt.Fprintln(stderr, "error: export go writes a package into a directory: give it with -o <dir>")
		return 1
	}
	if name == "" {
		derived, ok := packageNameOf(file)
		if !ok {
			fmt.Fprintf(stderr, "error: %s makes no Go package name: give one with -package <name>\n", filepath.Base(file))
			return 1
		}
		name = derived
	} else if problem := badPackageName(name); problem != "" {
		fmt.Fprintf(stderr, "error: Cannot name the package %q: %s\n", name, problem)
		return 1
	}

	source, err := os.ReadFile(file)
	if err != nil {
		cannotRead(stderr, file, err)
		return 1
	}
	pkg, err := compiler.New(nil).CompileToGoPackage(string(source), file, codegen.PackageOptions{
		Name: name,
		From: filepath.Base(file),
	})
	if err != nil {
		report(stderr, err)
		return 1
	}
	for _, s := range pkg.Skipped {
		fmt.Fprintf(stderr, "skipped: %s (%s)\n", s.What, s.Reason)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(stderr, "error: Cannot make %s: %v\n", dir, err)
		return 1
	}
	out := filepath.Join(dir, name+".go")
	if err := os.WriteFile(out, []byte(pkg.Source), 0o644); err != nil {
		fmt.Fprintf(stderr, "error: Cannot write %s: %v\n", out, err)
		return 1
	}
	return 0
}

// packageNameOf is the Go package name a file's base name makes: lower-cased,
// with everything that is not a letter or a digit left out (order-rules.wsk
// is orderrules). ok is false when that is no name Go can use.
func packageNameOf(file string) (string, bool) {
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	name := b.String()
	return name, badPackageName(name) == ""
}

// badPackageName says why name cannot be the name of an imported Go package,
// or "" when it can.
func badPackageName(name string) string {
	switch {
	case name == "main":
		return "a package called main is a program, which cannot be imported"
	case name == "_" || !token.IsIdentifier(name):
		return "it is not a Go identifier"
	}
	return ""
}

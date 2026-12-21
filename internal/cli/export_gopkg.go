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
			why := ""
			if derived != "" {
				why = fmt.Sprintf(" (%q: %s)", derived, badPackageName(derived))
			}
			fmt.Fprintf(stderr, "error: %s makes no Go package name%s: give one with -package <name>\n", filepath.Base(file), why)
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
// or "" when it can. The package is written to a file named after it, so a
// name the go command would read as a test file, as built for one system
// only, or as a file to leave out is refused too.
func badPackageName(name string) string {
	switch {
	case name == "main":
		return "a package called main is a program, which cannot be imported"
	case name == "init":
		return "a package called init cannot be imported unless the import renames it, since init must be a func"
	case name == "_" || !token.IsIdentifier(name):
		return "it is not a Go identifier"
	case strings.HasPrefix(name, "_"):
		return fmt.Sprintf("go build leaves out a file whose name starts with _, as %s.go would", name)
	case strings.HasSuffix(name, "_test"):
		return fmt.Sprintf("%s.go would be a test file, which go build leaves out", name)
	}
	if _, rest, ok := strings.Cut(name, "_"); ok {
		parts := strings.Split(rest, "_")
		if last := parts[len(parts)-1]; goOS[last] || goArch[last] {
			return fmt.Sprintf("%s.go would be built only for %s, as its _%s says", name, last, last)
		}
	}
	return ""
}

// goOS and goArch are the systems and architectures that the go command reads
// at the end of a file's name, rules_windows.go or rules_arm64.go, as the only
// one to build it for.
var (
	goOS = map[string]bool{
		"aix": true, "android": true, "darwin": true, "dragonfly": true, "freebsd": true,
		"hurd": true, "illumos": true, "ios": true, "js": true, "linux": true, "nacl": true,
		"netbsd": true, "openbsd": true, "plan9": true, "solaris": true, "wasip1": true,
		"windows": true, "zos": true,
	}
	goArch = map[string]bool{
		"386": true, "amd64": true, "amd64p32": true, "arm": true, "armbe": true,
		"arm64": true, "arm64be": true, "loong64": true, "mips": true, "mipsle": true,
		"mips64": true, "mips64le": true, "mips64p32": true, "mips64p32le": true,
		"ppc": true, "ppc64": true, "ppc64le": true, "riscv": true, "riscv64": true,
		"s390": true, "s390x": true, "sparc": true, "sparc64": true, "wasm": true,
	}
)

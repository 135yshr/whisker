package verify

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// UnicodeVersion is the unicode.Version of the tables the models of unicode,
// and of the functions of strings that classify or map runes, are made of.
const UnicodeVersion = unicodeVersion

// versionConst finds the Version constant of the unicode package's tables.
var versionConst = regexp.MustCompile(`(?m)^const Version = "([^"]+)"`)

// ToolchainUnicode answers the unicode.Version of the Go toolchain on PATH:
// the Go that builds a program, whose unicode package its strings and unicode
// calls run on. It is read from the package's source, in GOROOT, so nothing
// is built to ask it.
func ToolchainUnicode(env []string) (string, error) {
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Env = env
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("go env GOROOT failed: %w\n%s", err, strings.TrimSpace(errs.String()))
	}
	root := strings.TrimSpace(out.String())
	if root == "" {
		return "", errors.New("go env GOROOT named no directory")
	}
	src, err := os.ReadFile(filepath.Join(root, "src", "unicode", "tables.go"))
	if err != nil {
		return "", fmt.Errorf("cannot read the toolchain's unicode tables: %w", err)
	}
	m := versionConst.FindSubmatch(src)
	if m == nil {
		return "", errors.New("the toolchain's unicode tables name no Version")
	}
	return string(m[1]), nil
}

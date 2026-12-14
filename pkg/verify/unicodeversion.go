package verify

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// UnicodeVersion is the unicode.Version of the tables the models of unicode,
// and of the functions of strings that classify or map runes, are made of.
const UnicodeVersion = unicodeVersion

// versionConst finds the Version constant of the unicode package's tables.
var versionConst = regexp.MustCompile(`(?m)^const Version = "([^"]+)"`)

// GoRootUnicode answers the unicode.Version of the Go toolchain whose
// GOROOT is root: the Go that builds a program, whose unicode package its
// strings and unicode calls run on. It is read from the package's source, so
// nothing is built to ask it.
func GoRootUnicode(root string) (string, error) {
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

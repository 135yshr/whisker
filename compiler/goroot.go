package compiler

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/135yshr/whisker/internal/cleanup"
)

// GoRoot answers the GOROOT of the Go toolchain that builds a program: asked
// where a program is built, in a module of the same go line and with the same
// environment, so that a toolchain the build switches to is the one named,
// not the one on PATH.
func (c *Compiler) GoRoot() (string, error) {
	dir, remove, err := cleanup.MkdirTemp("whisker-goroot-*")
	if err != nil {
		return "", err
	}
	defer remove()
	mod := fmt.Sprintf("module %s\n\ngo %s\n", buildModuleName, goVersionFor(c.findModuleRoot()))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		return "", err
	}
	cmd := c.goCommand(dir, "env", "GOROOT")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("go env GOROOT failed: %w\n%s", err, strings.TrimSpace(errs.String()))
	}
	root := strings.TrimSpace(out.String())
	if root == "" {
		return "", errors.New("go env GOROOT named no directory")
	}
	return root, nil
}

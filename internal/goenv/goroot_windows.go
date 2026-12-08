package goenv

import "strings"

// isGoroot reports whether an environment variable's name is GOROOT. Windows
// reads names without regard to case, so Goroot is GOROOT too.
func isGoroot(name string) bool { return strings.EqualFold(name, "GOROOT") }

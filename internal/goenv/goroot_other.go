//go:build !windows

package goenv

// isGoroot reports whether an environment variable's name is GOROOT. Names are
// case-sensitive here.
func isGoroot(name string) bool { return name == "GOROOT" }

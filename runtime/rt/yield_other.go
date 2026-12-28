//go:build !wasm

package rt

// Yield does nothing where a program's calls are on Go's own stack alone.
func Yield() {}

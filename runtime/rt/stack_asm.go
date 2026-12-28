//go:build (amd64 || arm64) && gc

package rt

// stackUsed is how many bytes of this goroutine's stack are in use. It reads
// the top of the stack from the goroutine's own record, whose first field is
// the stack's two ends.
func stackUsed() uintptr

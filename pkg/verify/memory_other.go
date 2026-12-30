//go:build !linux && !darwin && !windows

package verify

// totalMemory is 0: how much memory there is cannot be told here.
func totalMemory() uint64 { return 0 }

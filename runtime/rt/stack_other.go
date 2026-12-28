//go:build !((amd64 || arm64) && gc)

package rt

// stackUsed reads nothing here: a recursion that goes too deep ends as Go ends
// it.
func stackUsed() uintptr { return 0 }

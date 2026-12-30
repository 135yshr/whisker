package verify

import (
	"encoding/binary"
	"syscall"
)

// totalMemory is the bytes of the machine's memory, or 0 when it cannot be told.
func totalMemory() uint64 {
	// The value is eight bytes, which Sysctl answers as a string with a last
	// zero byte left off.
	s, err := syscall.Sysctl("hw.memsize")
	if err != nil || len(s) > 8 {
		return 0
	}
	var b [8]byte
	copy(b[:], s)
	return binary.LittleEndian.Uint64(b[:])
}

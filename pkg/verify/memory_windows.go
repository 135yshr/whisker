package verify

import (
	"syscall"
	"unsafe"
)

// memoryStatus64 is Windows' MEMORYSTATUSEX.
type memoryStatus64 struct {
	length, load                                                uint32
	total, free, pageTotal, pageFree, virtual, vfree, vextended uint64
}

var globalMemoryStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// totalMemory is the bytes of the machine's memory, or 0 when it cannot be told.
func totalMemory() uint64 {
	s := memoryStatus64{length: uint32(unsafe.Sizeof(memoryStatus64{}))}
	if ok, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return 0
	}
	return s.total
}

package verify

import (
	"os"
	"path"
	"strconv"
	"strings"
)

// totalMemory is the bytes of memory this process may have: the machine's, or
// less where a control group it is in bounds them. 0 when it cannot be told.
func totalMemory() uint64 {
	read := func(name string) (string, bool) {
		data, err := os.ReadFile(name)
		return string(data), err == nil
	}
	return linuxMemory(read)
}

// linuxMemory is totalMemory read through read.
func linuxMemory(read func(string) (string, bool)) uint64 {
	var total uint64
	least := func(n uint64) {
		if n > 0 && (total == 0 || n < total) {
			total = n
		}
	}
	if info, ok := read("/proc/meminfo"); ok {
		for line := range strings.Lines(info) {
			if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
				if kb, err := strconv.ParseUint(f[1], 10, 64); err == nil {
					least(kb << 10)
				}
			}
		}
	}
	// Each line of /proc/self/cgroup is hierarchy:controllers:path. A bound of
	// a group above the process's own holds it too.
	groups, _ := read("/proc/self/cgroup")
	for line := range strings.Lines(groups) {
		f := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(f) != 3 {
			continue
		}
		var root, file string
		switch {
		case f[0] == "0" && f[1] == "": // version 2
			root, file = "/sys/fs/cgroup", "memory.max"
		case strings.Contains(","+f[1]+",", ",memory,"): // version 1
			root, file = "/sys/fs/cgroup/memory", "memory.limit_in_bytes"
		default:
			continue
		}
		for group := path.Clean("/" + f[2]); ; group = path.Dir(group) {
			// "max" is no bound, and is not a number.
			if text, ok := read(path.Join(root, group, file)); ok {
				if n, err := strconv.ParseUint(strings.TrimSpace(text), 10, 64); err == nil {
					least(n)
				}
			}
			if group == "/" {
				break
			}
		}
	}
	return total
}

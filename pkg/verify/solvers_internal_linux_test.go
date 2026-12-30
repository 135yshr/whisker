package verify

import "testing"

func TestLinuxMemoryTakesTheLeastBound(t *testing.T) {
	t.Parallel()
	const meminfo = "MemTotal:       16000000 kB\nMemFree: 1 kB\n"
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  uint64
	}{
		{"nothing to read", nil, 0},
		{"the machine", map[string]string{"/proc/meminfo": meminfo}, 16000000 << 10},
		{"a group above, version 2", map[string]string{
			"/proc/meminfo": meminfo, "/proc/self/cgroup": "0::/a/b\n",
			"/sys/fs/cgroup/a/b/memory.max": "max\n", "/sys/fs/cgroup/a/memory.max": "4294967296\n",
		}, 4 << 30},
		{"version 1", map[string]string{
			"/proc/meminfo": meminfo, "/proc/self/cgroup": "5:cpu,memory:/g\n",
			"/sys/fs/cgroup/memory/g/memory.limit_in_bytes": "2147483648\n",
		}, 2 << 30},
	} {
		got := linuxMemory(func(name string) (string, bool) {
			text, ok := tc.files[name]
			return text, ok
		})
		if got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

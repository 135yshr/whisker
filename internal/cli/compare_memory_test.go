package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// compareState holds functions with effects that stay in the memory of the
// program, and one that writes a file.
const compareState = `package lib

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

var squares = map[int]int{}

func init() {
	for i := range 100 {
		squares[i] = i * i
	}
}

// Square reads a table an init fills.
func Square(n uint8) int { return squares[int(n)] }

var (
	mu   sync.Mutex
	seen = map[string]int{}
)

// Length keeps what it gave, in the newer under a key that texts share.
func Length(s string) int {
	mu.Lock()
	defer mu.Unlock()
	key := s
	if n, ok := seen[key]; ok {
		return n
	}
	seen[key] = len(s)
	return len(s)
}

var calls int

// Count gives another number each time, and the same ones in both.
func Count(n int8) int {
	calls++
	return calls + int(n)
}

// Total differs on each input.
func Total(n int8) int {
	var wg sync.WaitGroup
	parts := make(chan int, 4)
	for i := range 4 {
		wg.Go(func() { parts <- i * int(n) })
	}
	wg.Wait()
	close(parts)
	total := 0
	for p := range parts {
		total += p
	}
	return total
}

// Keys gives the keys of a map in any order.
func Keys(n int8) string {
	m := map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	return strings.Join(keys, "")
}

var order = strings.Split(Keys(0), "")

// First gives the same as long as one program runs.
func First(n int8) string { return strings.Join(order, "") }

// Wait leaves a goroutine running.
func Wait(n int8) int {
	go func() { <-make(chan int) }()
	return int(n)
}

// Year is of the same zone on every machine.
func Year(n int32) string { return time.Unix(int64(n), 0).Format("2006 MST") }

// Place says where a variable is, which another version of the program keeps
// elsewhere.
func Place(n int8) string { return fmt.Sprintf("%p %d", &calls, n) + filler[:0] }

var filler = "filler"

// Save writes a file.
func Save(name string) error { return write(name) }

func write(name string) error { return os.WriteFile("saved-"+name, nil, 0o600) }
`

// Not parallel, as TestCompareShowsWhereTwoVersionsDiffer.
func TestCompareRunsWhatStaysInMemory(t *testing.T) {
	short.Skip(t)
	newer := strings.NewReplacer(
		"key := s\n", "key := s[:min(1, len(s))]\n",
		"total := 0\n", "total := 1\n",
		`var filler = "filler"`, `var filler = "`+strings.Repeat("filler", 20_000)+`"`,
	).Replace(compareState)
	module := func(source string) map[string]string {
		return map[string]string{"go.mod": "module example.com/state\n\ngo 1.25\n", "lib.go": source}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/state@v1.0.0": module(compareState),
		"example.com/state@v1.1.0": module(newer),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	t.Setenv("TZ", "Asia/Tokyo")

	out, notes, status := runCompare("-prop-count", "300", "example.com/state", "v1.0.0", "v1.1.0")
	if status != compareDiffers {
		t.Errorf("status %d", status)
	}
	for _, want := range []string{
		"Square: the same code on both sides, so it is not run\n",
		"Count: same on 300 inputs\n",
		"Length: differs only after earlier calls, on ",
		"no call differs alone\n",
		"what lasts from one call to the next: example.com/state/lib.go:35: Length changes the package variable seen",
		"Total: differs on 300 of 300 inputs\n",
		"Total(0)\n",
		"Keys: not compared: it does not give the same each time",
		"First: not compared: it does not give the same each time",
		"Wait: not compared: a call leaves a goroutine running",
		"Place: same on 300 inputs\n",
		"on some inputs what it gives names an address of the program, which is not compared\n",
		"Year: same on 300 inputs\n",
		"Save: not compared: it may reach outside the program, so it is not run: example.com/state/lib.go:96: write uses os.WriteFile, ",
		"Functions: 1 differ, 1 only after earlier calls, 3 the same",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q", want)
		}
	}
	if t.Failed() {
		t.Logf("%s%s", out, notes)
	}
	if out, notes, status := runCompare("-prop-count", "300", "example.com/state", "v1.0.0", "v1.1.0", "Length"); status != compareDiffers {
		t.Errorf("Length alone: status %d\n%s%s", status, out, notes)
	}
}

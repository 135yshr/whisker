// Package cleanup removes what a command made for its own use when it is
// interrupted: a deferred removal does not run in a program that a signal
// ends.
package cleanup

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

var (
	mu    sync.Mutex
	next  int
	undos = map[int]func(){}
)

// Add has undo run if the program is interrupted before drop is called.
func Add(undo func()) (drop func()) {
	mu.Lock()
	defer mu.Unlock()
	return add(undo)
}

// add is Add with the lock held.
func add(undo func()) (drop func()) {
	next++
	id := next
	undos[id] = undo
	return func() {
		mu.Lock()
		defer mu.Unlock()
		delete(undos, id)
	}
}

// MkdirTemp is os.MkdirTemp in the directory for temporary files, of a
// directory that is removed if the program is interrupted. remove removes it.
func MkdirTemp(pattern string) (dir string, remove func(), err error) {
	// Held over both, so that none is made that an interrupt does not know of.
	mu.Lock()
	defer mu.Unlock()
	dir, err = os.MkdirTemp("", pattern)
	if err != nil {
		return "", func() {}, err
	}
	undo := func() { _ = os.RemoveAll(dir) }
	drop := add(undo)
	return dir, func() { undo(); drop() }, nil
}

// Held is how many undos were added and not dropped: what is done with leaves
// none behind it, which a test counts.
func Held() int {
	mu.Lock()
	defer mu.Unlock()
	return len(undos)
}

// run undoes all that was added and not dropped, the last first.
func run() {
	// The lock is kept: nothing is added while the program ends.
	mu.Lock()
	for id := next; id > 0; id-- {
		if undo := undos[id]; undo != nil {
			undo()
		}
	}
}

// OnInterrupt has an interrupt or a request to end undo what was added before
// the program ends, with the status a shell gives one that the signal ended.
func OnInterrupt() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		status := 130
		if <-ch == syscall.SIGTERM {
			status = 143
		}
		// A second signal ends the program where it is.
		signal.Reset(os.Interrupt, syscall.SIGTERM)
		run()
		os.Exit(status)
	}()
}

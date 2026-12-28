package verify

import (
	"crypto/sha256"
	"strings"
	"sync"
)

// answers are what z3 wrote on the questions asked so far. A file is verified
// with what it imports, and so are the files that import it, which asks the same
// questions again. z3 answers a question alike each time it is given the same
// steps (see Limit), so to look an answer up is to ask it.
type answers struct {
	mu    sync.Mutex
	wrote map[[sha256.Size]byte]string
}

// Remembering is l with what z3 answers kept, for what is verified with l or a
// limit made from it: a question asked again is not given to z3.
func (l Limit) Remembering() Limit {
	l.known = &answers{wrote: map[[sha256.Size]byte]string{}}
	return l
}

// asked is what a question is kept under: all that z3 is given.
func asked(z3, script string, args []string) [sha256.Size]byte {
	h := sha256.New()
	for _, part := range append([]string{z3, script}, args...) {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return [sha256.Size]byte(h.Sum(nil))
}

func (a *answers) of(question [sha256.Size]byte) (wrote string, ok bool) {
	if a == nil {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	wrote, ok = a.wrote[question]
	return wrote, ok
}

// keep notes what z3 wrote on question, when that is an answer and all of it: it
// said how many steps it made, which it does last. That its time was over, or
// that something ended it, is not of the question.
func (a *answers) keep(question [sha256.Size]byte, wrote string) {
	if a == nil {
		return
	}
	text, used := stepsMade(wrote)
	first, _, _ := strings.Cut(text, "\n")
	switch strings.TrimSpace(first) {
	case "sat", "unsat", "unknown":
	default:
		return
	}
	if used == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wrote[question] = wrote
}

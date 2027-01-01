package observe

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// A call may write to the standard streams of the program, which are what the
// one who runs it reads the answers from. So each line of Serve's own starts
// with a mark that the runner chooses anew for each program, and is written to
// both streams once a call has ended: what comes before it is what the call
// wrote.

// maxStream is how many bytes of what a call writes to one stream are kept.
const maxStream = 1 << 16

// Written reads a stream of a program that runs Serve.
type Written struct {
	r    *bufio.Reader
	mark []byte
}

// NewWritten reads r, in which Serve starts its lines with mark.
func NewWritten(r io.Reader, mark string) *Written {
	return &Written{r: bufio.NewReaderSize(r, 1<<16), mark: []byte(mark)}
}

// Next answers what was written up to the next line of Serve's own, and what
// that says. Of a long text only the start is kept, with how long it is and a
// digest of all of it. With an error it answers the start of what was written after
// the last such line.
func (w *Written) Next() (wrote string, says []byte, err error) {
	var kept bytes.Buffer
	size, sum := 0, sha256.New()
	for atStart := true; ; {
		part, err := w.r.ReadSlice('\n')
		more := errors.Is(err, bufio.ErrBufferFull)
		keep := func() { kept.Write(part[:min(len(part), maxStream+1-kept.Len())]) }
		if err != nil && !more {
			keep() // what ends with no line of its own
			return kept.String(), nil, err
		}
		if own, ok := bytes.CutPrefix(part, w.mark); ok && atStart {
			says = bytes.Clone(own)
			if more {
				rest, err := w.r.ReadBytes('\n')
				if err != nil {
					return "", nil, err
				}
				says = append(says, rest...)
			}
			says = bytes.TrimSuffix(says, []byte("\n"))
			break
		}
		atStart = !more
		size += len(part)
		sum.Write(part)
		keep()
	}
	// Serve ends the line before its own.
	size--
	if size <= maxStream {
		return string(kept.Bytes()[:max(size, 0)]), says, nil
	}
	return fmt.Sprintf("%s… (%d bytes, digest %s)", kept.Bytes()[:maxStream], size, hex.EncodeToString(sum.Sum(nil)[:8])), says, nil
}

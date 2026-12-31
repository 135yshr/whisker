package observe

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// What a call writes is told from the lines of Serve, whatever it is.
func TestWhatACallWrites(t *testing.T) {
	long := strings.Repeat("x", 3*maxStream)
	for name, wrote := range map[string]string{
		"nothing":                  "",
		"a line":                   "hello\n",
		"a line that does not end": "hello",
		"empty lines":              "\n\n",
		"the mark inside a line":   "say " + mark + " {}",
		"as much as is kept":       strings.Repeat("y\n", maxStream/2),
	} {
		var all bytes.Buffer
		ownLine(&all, mark, nil)
		all.WriteString(wrote)
		ownLine(&all, mark, []byte(`{"k":"ok"}`))
		ownLine(&all, mark, []byte(long))
		r := NewWritten(&all, mark)
		if _, _, err := r.Next(); err != nil {
			t.Fatal(err)
		}
		if got, says, err := r.Next(); got != wrote || string(says) != `{"k":"ok"}` || err != nil {
			t.Errorf("%s: %q, %q, %v", name, got, says, err)
		}
		if got, says, err := r.Next(); got != "" || string(says) != long || err != nil {
			t.Errorf("%s, and then: %q, %d, %v", name, got, len(says), err)
		}
		if _, _, err := r.Next(); !errors.Is(err, io.EOF) {
			t.Errorf("%s: %v after the end", name, err)
		}
	}
}

// Of a long text the start is kept, and all of it tells two apart.
func TestALongTextACallWrites(t *testing.T) {
	read := func(s string) string {
		got, _, err := NewWritten(strings.NewReader(s+"\n"+mark+"\n"), mark).Next()
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	long := strings.Repeat("z", 2*maxStream)
	a, b := read(long+"a"), read(long+"b")
	if a == b || a != read(long+"a") || len(a) > maxStream+100 || !strings.HasPrefix(a, "zzz") || !strings.Contains(a, "131073 bytes") {
		t.Errorf("got %q… and %q…", a[len(a)-60:], b[len(b)-60:])
	}
}

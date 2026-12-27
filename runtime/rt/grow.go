package rt

import "sync/atomic"

// A list is built one element at a time, by append in a recursion or a fold, so
// appending does not copy the list each time: it writes into room left after the
// elements, when no other list has written there first.
//
// What keeps a list from changing under one who holds it is that an element of
// a listBuf is written once. used says how many of them have been, and only the
// list that ends exactly there may take the next one, which it claims by
// moving used on. Every other list, an older one or a second append to the same
// one, copies. Items never has room of its own past its length, so that Go code
// that appends to it copies too.
type listBuf struct {
	data []Value
	used atomic.Int64
}

// appended is l with v after its elements, leaving l as it is.
func (l *List) appended(v Value) *List {
	n := len(l.Items)
	if b := l.buf; b != nil && n > 0 {
		end := l.off + n
		// Items is looked at too: a copy of a List may have been given others.
		if end < len(b.data) && &l.Items[0] == &b.data[l.off] &&
			b.used.CompareAndSwap(int64(end), int64(end+1)) {
			b.data[end] = v
			return &List{Items: b.data[l.off : end+1 : end+1], buf: b, off: l.off}
		}
	}
	// Go's own rule for how much room to leave.
	data := l.Items[:n:n]
	data = append(data, v)
	data = data[:cap(data)]
	b := &listBuf{data: data}
	b.used.Store(int64(n + 1))
	return &List{Items: data[: n+1 : n+1], buf: b}
}

// restFrom is the elements of l from the nth on, as a list that can be appended to
// without a copy where l can: a list taken apart at the front and added to at
// the end, as a queue is, is not copied at each step either.
func (l *List) restFrom(n int) *List {
	rest := &List{Items: l.Items[n:len(l.Items):len(l.Items)]}
	if l.buf != nil {
		rest.buf, rest.off = l.buf, l.off+n
	}
	return rest
}

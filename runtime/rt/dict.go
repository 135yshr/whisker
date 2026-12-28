package rt

import (
	"iter"
	"maps"
	"slices"
	"strings"
)

// A Dict is a balanced search tree (AVL) of its entries, ordered by key, that
// is never changed once made: put and remove build the nodes on the way to the
// key and share every other with the Dict they were given, so each takes time
// in the logarithm of the size, and the Dict given stays as it was.

type dictNode struct {
	key         string
	val         Value
	left, right *dictNode
	height      int8
}

// NewMap creates a new Map value holding the entries of items, which it does
// not keep.
func NewMap(items map[string]Value) *Map {
	keys := slices.Sorted(maps.Keys(items))
	return &Map{root: balancedDict(keys, items), size: len(keys)}
}

func balancedDict(keys []string, items map[string]Value) *dictNode {
	if len(keys) == 0 {
		return nil
	}
	mid := len(keys) / 2
	return joinDict(keys[mid], items[keys[mid]],
		balancedDict(keys[:mid], items), balancedDict(keys[mid+1:], items))
}

// Len is the number of entries.
func (m *Map) Len() int { return m.size }

// Get returns the value for the given key and whether it was found.
func (m *Map) Get(key string) (Value, bool) {
	for n := m.root; n != nil; {
		switch c := strings.Compare(key, n.key); {
		case c < 0:
			n = n.left
		case c > 0:
			n = n.right
		default:
			return n.val, true
		}
	}
	return nil, false
}

// All walks the entries in the order of their keys.
//
// A Dict has no order of its own — nothing is written down about which key
// came first — so it is walked in one worked out from the keys, and a program
// reads the same Dict the same way twice.
func (m *Map) All() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) { walkDict(m.root, yield) }
}

func walkDict(n *dictNode, yield func(string, Value) bool) bool {
	return n == nil || walkDict(n.left, yield) && yield(n.key, n.val) && walkDict(n.right, yield)
}

// with is a new Dict with val under key.
func (m *Map) with(key string, val Value) *Map {
	root, added := putDict(m.root, key, val)
	size := m.size
	if added {
		size++
	}
	return &Map{root: root, size: size}
}

// without is a new Dict without key, the same entries when it is not there.
func (m *Map) without(key string) *Map {
	if _, ok := m.Get(key); !ok {
		return &Map{root: m.root, size: m.size}
	}
	return &Map{root: removeDict(m.root, key), size: m.size - 1}
}

func putDict(n *dictNode, key string, val Value) (*dictNode, bool) {
	if n == nil {
		return &dictNode{key: key, val: val, height: 1}, true
	}
	switch c := strings.Compare(key, n.key); {
	case c < 0:
		left, added := putDict(n.left, key, val)
		return balanceDict(n.key, n.val, left, n.right), added
	case c > 0:
		right, added := putDict(n.right, key, val)
		return balanceDict(n.key, n.val, n.left, right), added
	}
	return &dictNode{key: key, val: val, left: n.left, right: n.right, height: n.height}, false
}

// removeDict is the tree n without key, which it holds.
func removeDict(n *dictNode, key string) *dictNode {
	switch c := strings.Compare(key, n.key); {
	case c < 0:
		return balanceDict(n.key, n.val, removeDict(n.left, key), n.right)
	case c > 0:
		return balanceDict(n.key, n.val, n.left, removeDict(n.right, key))
	case n.left == nil:
		return n.right
	case n.right == nil:
		return n.left
	}
	next := n.right
	for next.left != nil {
		next = next.left
	}
	return balanceDict(next.key, next.val, n.left, removeDict(n.right, next.key))
}

func heightOf(n *dictNode) int8 {
	if n == nil {
		return 0
	}
	return n.height
}

func joinDict(key string, val Value, left, right *dictNode) *dictNode {
	return &dictNode{key: key, val: val, left: left, right: right, height: max(heightOf(left), heightOf(right)) + 1}
}

// balanceDict is joinDict for two sides whose heights differ by two at most,
// turned so that they differ by one at most.
func balanceDict(key string, val Value, left, right *dictNode) *dictNode {
	switch d := heightOf(left) - heightOf(right); {
	case d > 1:
		if heightOf(left.left) >= heightOf(left.right) {
			return joinDict(left.key, left.val, left.left, joinDict(key, val, left.right, right))
		}
		mid := left.right
		return joinDict(mid.key, mid.val,
			joinDict(left.key, left.val, left.left, mid.left), joinDict(key, val, mid.right, right))
	case d < -1:
		if heightOf(right.right) >= heightOf(right.left) {
			return joinDict(right.key, right.val, joinDict(key, val, left, right.left), right.right)
		}
		mid := right.left
		return joinDict(mid.key, mid.val,
			joinDict(key, val, left, mid.left), joinDict(right.key, right.val, mid.right, right.right))
	}
	return joinDict(key, val, left, right)
}

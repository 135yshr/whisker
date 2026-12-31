package rttesting

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
)

// EnvTrialValues holds the TrialValues of a trial, as JSON.
const EnvTrialValues = "WHISKER_TRIAL_VALUES"

// TrialValues are the values the code a trial runs names, in Go and in Whisker,
// which its branches are likely to turn on: half of what a trial generates is
// made of them. A trial of a contract that is not proved for what it calls in
// Go has them, since its run is all that tells anything of it.
type TrialValues struct {
	Strings []string `json:"strings,omitempty"`
	Runes   []rune   `json:"runes,omitempty"`
	Ints    []int64  `json:"ints,omitempty"`
	// Heads are texts that strings are built on: one whole, or followed by
	// more, as a version is by its tail. Only `whisker suggest` sets them.
	Heads []string `json:"heads,omitempty"`
	// Wide has numbers of every size drawn too, and runes that are no code
	// point, which Go holds as any other. Only `whisker compare` sets it: what
	// it calls is Go.
	Wide bool `json:"wide,omitempty"`
}

// special are characters that code that reads text treats apart, and one or two
// of the kinds it does not.
var special = []string{"a", "b", "A", "Z", "0", "1", "9", " ", "\t", "\n", "\v", "\f", "\r", "\u0085", "\u00a0", "\u2028",
	"\u0301", "\ufe0f", "\u200d", "-", "_", ".", ",", "é", "日", "🙂"}

// maxPieces is how many pieces a string made of the values has at most.
const maxPieces = 6

// named holds the values of the run, and is nil when there are none, which
// leaves every generator as it is without them.
var named = readNamed(os.Getenv(EnvTrialValues))

type namedValues struct {
	pieces []string
	runes  []rune
	ints   []int64
	heads  []string
	wide   bool
	// last is the string built on a head before this one, which the next
	// may share: the arguments of a call are made one after another.
	last string
}

func readNamed(text string) *namedValues {
	var v TrialValues
	if text == "" || json.Unmarshal([]byte(text), &v) != nil {
		return nil
	}
	return namedFrom(v)
}

// namedFrom is what the generators make of v.
func namedFrom(v TrialValues) *namedValues {
	n := &namedValues{runes: slices.Clone(v.Runes), ints: slices.Clone(v.Ints), heads: slices.Clone(v.Heads), wide: v.Wide}
	for _, s := range v.Strings {
		if s != "" {
			n.pieces = append(n.pieces, s)
		}
	}
	for _, r := range v.Runes {
		n.pieces = append(n.pieces, string(r))
	}
	for _, i := range v.Ints {
		// A number that stands for a character is often written as one.
		if i > 0x20 && i <= 0x10FFFF && (i < 0xD800 || i > 0xDFFF) {
			n.runes = append(n.runes, rune(i))
		}
	}
	n.pieces = append(n.pieces, special...)
	for _, s := range special {
		n.runes = append(n.runes, []rune(s)[0])
	}
	return n
}

// string makes a short string of a few of the pieces, most often of very few
// kinds, so that one is met beside itself.
func (n *namedValues) string(r *rand.Rand) (string, bool) {
	// Without heads nothing is drawn here, so that the inputs of a run that
	// has none are as they were.
	if n != nil && len(n.heads) > 0 && r.IntN(3) == 0 {
		return n.built(r), true
	}
	if n == nil || r.IntN(2) == 0 {
		return "", false
	}
	from := n.pieces
	if r.IntN(2) == 0 {
		from = []string{from[r.IntN(len(from))], from[r.IntN(len(from))], special[r.IntN(len(special))]}
	}
	s := ""
	for range r.IntN(maxPieces + 1) {
		s += from[r.IntN(len(from))]
	}
	return s, true
}

// separators are what a head is often set apart from its tail by.
var separators = []string{"-", ".", "+", "_", " ", "/", ":", ""}

// built makes a string on one of the heads: the head alone, or with a tail
// after a separator, or with another head; or one that shares with the string
// built before it, as a pattern does with a name.
func (n *namedValues) built(r *rand.Rand) string {
	s := n.onHead(r)
	if n.last != "" && r.IntN(3) == 0 {
		switch r.IntN(4) {
		case 0:
			s = n.last
		case 1:
			s = n.last + separators[r.IntN(len(separators))] + s
		case 2:
			// The last without its end, and another.
			rs := []rune(n.last)
			s = string(rs[:r.IntN(len(rs))]) + s
		default:
			rs := []rune(n.last)
			s = string(rs[:r.IntN(len(rs)+1)])
		}
	}
	// A string is not let grow from one draw to the next.
	if len(s) <= maxShared {
		n.last = s
	}
	return s
}

// maxShared is how many bytes a string the next one may share can have.
const maxShared = 48

func (n *namedValues) onHead(r *rand.Rand) string {
	if r.IntN(4) == 0 {
		return n.numbered(r)
	}
	head := n.heads[r.IntN(len(n.heads))]
	switch r.IntN(8) {
	case 0, 1:
		return head
	case 2:
		return head + separators[r.IntN(len(separators))] + n.heads[r.IntN(len(n.heads))]
	}
	var tail strings.Builder
	for range 1 + r.IntN(3) {
		switch r.IntN(4) {
		case 0:
			tail.WriteString(strconv.Itoa(r.IntN(20)))
		case 1:
			tail.WriteByte(byte('a' + r.IntN(26)))
		case 2:
			tail.WriteString(n.pieces[r.IntN(len(n.pieces))])
		default:
			tail.WriteString(separators[r.IntN(len(separators))])
		}
	}
	return head + separators[r.IntN(len(separators))] + tail.String()
}

func (n *namedValues) rune(r *rand.Rand) (rune, bool) {
	if n == nil || r.IntN(2) == 0 {
		return 0, false
	}
	if r.IntN(2) == 0 {
		return rune(0x20 + r.IntN(0x5F)), true
	}
	c := n.runes[r.IntN(len(n.runes))] + rune(r.IntN(3)-1)
	return c, c >= 0 && c <= 0x10FFFF && (c < 0xD800 || c > 0xDFFF)
}

func (n *namedValues) int(r *rand.Rand) (int64, bool) {
	if n == nil || len(n.ints) == 0 || r.IntN(4) != 0 {
		return 0, false
	}
	return n.ints[r.IntN(len(n.ints))] + int64(r.IntN(3)-1), true
}

// uint is one of the numbers named, or beside it, for `whisker suggest`
// alone, so that the inputs of a run of `check` are as they were.
func (n *namedValues) uint(r *rand.Rand) (uint64, bool) {
	if n == nil || len(n.heads) == 0 || len(n.ints) == 0 || r.IntN(4) != 0 {
		return 0, false
	}
	v := n.ints[r.IntN(len(n.ints))] + int64(r.IntN(3)-1)
	return uint64(v), v >= 0
}

// wideInt is a number of any size, each count of bits as likely as another, so
// that a billion is drawn as often as ten is.
func (n *namedValues) wideInt(r *rand.Rand) (int64, bool) {
	if n == nil || !n.wide || r.IntN(4) != 0 {
		return 0, false
	}
	v := int64(r.Uint64() >> (1 + r.IntN(63)))
	if r.IntN(4) == 0 {
		v = -v
	}
	return v, true
}

// wideRune is an int32 that is no code point, or one at the edge of them.
func (n *namedValues) wideRune(r *rand.Rand) (rune, bool) {
	if n == nil || !n.wide || r.IntN(8) != 0 {
		return 0, false
	}
	edges := []rune{math.MinInt32, -1, 0xD800, 0xDFFF, 0x110000, math.MaxInt32}
	if r.IntN(2) == 0 {
		return edges[r.IntN(len(edges))], true
	}
	return rune(r.Uint32()), true
}

// numbered makes a string of a few numbers with one separator between them, as
// a version, an address or a date is written, with a tail at times.
func (n *namedValues) numbered(r *rand.Rand) string {
	between := separators[r.IntN(len(separators))]
	if r.IntN(2) == 0 {
		between = "."
	}
	var b strings.Builder
	for i := range 1 + r.IntN(4) {
		if i > 0 {
			b.WriteString(between)
		}
		if k, ok := n.int(r); ok && k >= 0 {
			b.WriteString(strconv.FormatInt(k, 10))
		} else {
			b.WriteString(strconv.Itoa(r.IntN(13)))
		}
	}
	if r.IntN(3) == 0 {
		b.WriteString(separators[r.IntN(len(separators))] + n.heads[r.IntN(len(n.heads))])
	}
	return b.String()
}

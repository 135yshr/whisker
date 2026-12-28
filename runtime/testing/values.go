package rttesting

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"slices"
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
}

func readNamed(text string) *namedValues {
	var v TrialValues
	if text == "" || json.Unmarshal([]byte(text), &v) != nil {
		return nil
	}
	n := &namedValues{runes: slices.Clone(v.Runes), ints: slices.Clone(v.Ints)}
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

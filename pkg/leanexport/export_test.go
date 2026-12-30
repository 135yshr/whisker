package leanexport

import (
	"maps"
	"slices"
)

// LeanWords are the words of Lean's a variable's name is taken care of for,
// for tests.
func LeanWords() []string {
	words := slices.Collect(maps.Keys(leanRenamed))
	words = slices.AppendSeq(words, maps.Keys(coreNames))
	slices.Sort(words)
	return words
}

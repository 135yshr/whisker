// Package lean holds Whisker's Lean library: what every file `whisker export
// lean` writes imports, the defects, a string's bytes, and the lemmas and the
// tactic `whisker` that proofs about them use. It is a Lake package of Lean's
// core alone, no Mathlib; this package embeds the sources of its library
// Whisker, with the models of Go's standard library (StdModule), so that the whisker binary carries the library of its own version,
// installed by Homebrew or by go install alike, and builds it with the user's
// Lean (see leanprove.BuildLibrary).
package lean

import (
	"embed"
	"slices"
)

// Sources are the sources of the library: Whisker.lean, which imports the
// others, and Whisker/*.lean.
//
//go:embed Whisker.lean Whisker/*.lean
var Sources embed.FS

// Module is the name a file imports the library by, and Namespace the
// namespace it declares its names in, the one export lean writes a file in.
const (
	Module    = "Whisker"
	Namespace = "Whisker"
)

// Names are the names the library declares inside Namespace, the first part
// of each, but the ones Lean makes for its macros, which start with _: a file
// that declares one of them itself, as a Go package or a type of that name
// does, cannot import the library.
var Names = slices.Concat([]string{
	"Defect", "instReprDefect", "instDecidableEqDefect", "Bytes", "Dict", "instReprDict",
	"check_eq_false_iff", "nat_check_eq_false_iff",
	"int8_toInt_ofInt", "int16_toInt_ofInt", "int32_toInt_ofInt", "int64_toInt_ofInt",
	"int64_toInt_ofNat", "uint64_toNat_ofNat",
	"filter_eq_nil_iff_forall", "filter_beq_nil_iff_forall", "filter_beq_nil_eq_false_iff_exists",
	"filter_map_eq_nil_iff_forall", "exists_mem_map_iff", "getElem!_eq_getElem", "getElem!_toNat_mem",
	"whisker_norm_tactic", "whisker_tactic",
}, IndexNames)

// IndexNames are the names of Names that the lemmas about indices declare,
// which StdModule imports too.
var IndexNames = []string{
	"i64_len", "i64_ofNat", "i64_add", "i64_sub", "slice_ok", "index_ok",
	"getElem!_take_of_lt", "getElem!_drop'", "getElem!_zero_cons", "eq_cons_getElem!",
	"i64_succ", "i64_len_eq",
}

// StdModule is the module of the library with the models of Go's strings,
// unicode and unicode/utf8, and of the runtime's string builtins: a file that
// calls one imports it too. StdNames are the first parts of the names it
// declares inside Namespace, which Module does not.
const StdModule = "Whisker.Std"

// StdNames are the first parts of the names StdModule declares.
var StdNames = []string{"strings", "unicode", "utf8", "rt", "strconv"}

// RunModule is the module of the library with Run, what a definition that may
// not end is written into: a file with one imports it too. RunNames are the
// first parts of the names it declares inside Namespace, which Module does
// not.
const RunModule = "Whisker.Run"

// RunNames are the first parts of the names RunModule declares.
var RunNames = []string{"Run"}

// The Lean versions the library is built and tested with: from MinVersion up
// to, but not including, BelowVersion. lean-toolchain names the one Lake
// builds it with here.
var (
	MinVersion   = [3]int{4, 37, 1}
	BelowVersion = [3]int{4, 38, 0}
)

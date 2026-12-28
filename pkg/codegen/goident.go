package codegen

import (
	"strings"

	"github.com/135yshr/whisker/pkg/dialect"
)

const kwPrefix = "rt_kw_"

// goReserved holds the names Go would reject — or misread — as the name of a
// variable, function or parameter, plus the identifiers the generated program
// itself relies on (`main`, `init`, the `rt` runtime alias, `fmt`, which a
// package written by export go imports, and `testing`, which the file of the
// fuzz targets imports). A Whisker program may use any of
// them freely, so they are renamed on the way out.
//
// The names Go predeclares are among them: generated code calls make, len
// and panic, writes [T any] and int64, and a function or binding of the same
// name at package scope would take them over.
var goReserved = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
	"_": true, "main": true, "init": true, "rt": true, "fmt": true, "testing": true,

	// Go's universe scope: types, constants, nil and the builtin functions.
	"any": true, "bool": true, "byte": true, "comparable": true,
	"complex64": true, "complex128": true, "error": true,
	"float32": true, "float64": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"rune": true, "string": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"true": true, "false": true, "iota": true, "nil": true,
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true,
}

// goIdent maps a Whisker identifier to the name written in the generated Go.
// Only the emitted text changes; type information stays keyed by Whisker names.
//
// A name of an imported file, money·addTax, is written money__addTax, and one
// that a program writes so, as names were spelled once, is escaped.
func goIdent(name string) string {
	if label, own, ok := strings.Cut(name, dialect.LabelSep); ok {
		return label + "__" + own
	}
	// A name that already starts with the prefix is escaped too, so that no two
	// Whisker names can come out the same (`main` and `rt_kw_main` would).
	//
	// So is a name with two underscores. Every temporary the generator
	// declares starts with them — __subject, __caller, __tail_n — and a Whisker
	// binding of the same name would shadow it.
	if goReserved[name] || strings.HasPrefix(name, kwPrefix) || strings.Contains(name, "__") {
		return kwPrefix + name
	}
	return name
}

package leanexport

import (
	"regexp"
	"slices"
	"strings"
)

// The models of the functions of Go's strings, unicode and unicode/utf8 that
// verify models, and of the functions of the runtime the string builtins
// call, are in Whisker's Lean library (lean.StdModule: lean/Whisker/Std.lean
// and Unicode.lean), with their lemmas. A file that calls one imports them,
// and here is what the export must know of each to write the call.

// stdModel is a model of a function Go calls: the Lean types of its
// parameters, in Go's order, and of its result. A type is written with B
// for the bytes of a string; a parameter Go hands a function to is its
// type ("Int32 → Bool"), one it hands a table of the unicode package to is
// "T", and one it hands several tables to "[T]". stops is set where the
// model gives an Except.
type stdModel struct {
	params []string
	result string
	stops  bool
}

const (
	pred    = "Int32 → Bool"
	runeMap = "Int32 → Int32"
	table   = "T"
	tables  = "[T]"
)

// stdModels are the models of the functions Go calls, by their Lean names.
var stdModels = map[string]stdModel{
	"strings.Contains":      {[]string{"B", "B"}, "Bool", false},
	"strings.ContainsAny":   {[]string{"B", "B"}, "Bool", false},
	"strings.ContainsRune":  {[]string{"B", "Int32"}, "Bool", false},
	"strings.HasPrefix":     {[]string{"B", "B"}, "Bool", false},
	"strings.HasSuffix":     {[]string{"B", "B"}, "Bool", false},
	"strings.Index":         {[]string{"B", "B"}, "Int64", false},
	"strings.IndexByte":     {[]string{"B", "UInt8"}, "Int64", false},
	"strings.IndexRune":     {[]string{"B", "Int32"}, "Int64", false},
	"strings.IndexAny":      {[]string{"B", "B"}, "Int64", false},
	"strings.LastIndex":     {[]string{"B", "B"}, "Int64", false},
	"strings.LastIndexByte": {[]string{"B", "UInt8"}, "Int64", false},
	"strings.LastIndexAny":  {[]string{"B", "B"}, "Int64", false},
	"strings.Count":         {[]string{"B", "B"}, "Int64", false},
	"strings.Compare":       {[]string{"B", "B"}, "Int64", false},
	"strings.EqualFold":     {[]string{"B", "B"}, "Bool", false},
	"strings.Cut":           {[]string{"B", "B"}, "B × B × Bool", false},
	"strings.CutPrefix":     {[]string{"B", "B"}, "B × Bool", false},
	"strings.CutSuffix":     {[]string{"B", "B"}, "B × Bool", false},
	"strings.TrimPrefix":    {[]string{"B", "B"}, "B", false},
	"strings.TrimSuffix":    {[]string{"B", "B"}, "B", false},
	"strings.Trim":          {[]string{"B", "B"}, "B", false},
	"strings.TrimLeft":      {[]string{"B", "B"}, "B", false},
	"strings.TrimRight":     {[]string{"B", "B"}, "B", false},
	"strings.TrimSpace":     {[]string{"B"}, "B", false},
	"strings.Split":         {[]string{"B", "B"}, "List B", false},
	"strings.SplitN":        {[]string{"B", "B", "Int64"}, "List B", false},
	"strings.SplitAfter":    {[]string{"B", "B"}, "List B", false},
	"strings.SplitAfterN":   {[]string{"B", "B", "Int64"}, "List B", false},
	"strings.Fields":        {[]string{"B"}, "List B", false},
	"strings.Join":          {[]string{"List B", "B"}, "B", false},
	"strings.Repeat":        {[]string{"B", "Int64"}, "B", true},
	"strings.Replace":       {[]string{"B", "B", "B", "Int64"}, "B", false},
	"strings.ReplaceAll":    {[]string{"B", "B", "B"}, "B", false},
	"strings.ToUpper":       {[]string{"B"}, "B", false},
	"strings.ToLower":       {[]string{"B"}, "B", false},
	"strings.ToTitle":       {[]string{"B"}, "B", false},
	"strings.ToValidUTF8":   {[]string{"B", "B"}, "B", false},
	"strings.Clone":         {[]string{"B"}, "B", false},
	"strings.ContainsFunc":  {[]string{"B", pred}, "Bool", false},
	"strings.IndexFunc":     {[]string{"B", pred}, "Int64", false},
	"strings.LastIndexFunc": {[]string{"B", pred}, "Int64", false},
	"strings.TrimFunc":      {[]string{"B", pred}, "B", false},
	"strings.TrimLeftFunc":  {[]string{"B", pred}, "B", false},
	"strings.TrimRightFunc": {[]string{"B", pred}, "B", false},
	"strings.FieldsFunc":    {[]string{"B", pred}, "List B", false},
	"strings.Map":           {[]string{runeMap, "B"}, "B", false},

	"utf8.RuneLen":                {[]string{"Int32"}, "Int64", false},
	"utf8.ValidRune":              {[]string{"Int32"}, "Bool", false},
	"utf8.RuneStart":              {[]string{"UInt8"}, "Bool", false},
	"utf8.ValidString":            {[]string{"B"}, "Bool", false},
	"utf8.RuneCountInString":      {[]string{"B"}, "Int64", false},
	"utf8.FullRuneInString":       {[]string{"B"}, "Bool", false},
	"utf8.DecodeRuneInString":     {[]string{"B"}, "Int32 × Int64", false},
	"utf8.DecodeLastRuneInString": {[]string{"B"}, "Int32 × Int64", false},

	"unicode.ToUpper":    {[]string{"Int32"}, "Int32", false},
	"unicode.ToLower":    {[]string{"Int32"}, "Int32", false},
	"unicode.ToTitle":    {[]string{"Int32"}, "Int32", false},
	"unicode.SimpleFold": {[]string{"Int32"}, "Int32", false},
	"unicode.To":         {[]string{"Int64", "Int32"}, "Int32", false},
	"unicode.Is":         {[]string{table, "Int32"}, "Bool", false},
	"unicode.In":         {[]string{"Int32", tables}, "Bool", false},
	"unicode.IsOneOf":    {[]string{tables, "Int32"}, "Bool", false},
}

// unicodeClasses are the classifications of the unicode package.
var unicodeClasses = []string{"IsControl", "IsDigit", "IsGraphic", "IsLetter", "IsLower", "IsMark", "IsNumber",
	"IsPrint", "IsPunct", "IsSpace", "IsSymbol", "IsTitle", "IsUpper"}

func init() {
	for _, c := range unicodeClasses {
		stdModels["unicode."+c] = stdModel{[]string{"Int32"}, "Bool", false}
	}
}

// stdPkgName is the name the package of the import path path declares, which
// its models are named under.
func stdPkgName(path string) string {
	return path[strings.LastIndex(path, "/")+1:]
}

// modelPkgPaths are the import paths of what the models are named under.
var modelPkgPaths = map[string]string{
	"strings": "strings", "strconv": "strconv", "unicode": "unicode", "utf8": "unicode/utf8", "rt": "github.com/135yshr/whisker/runtime/rt",
}

// leanWord is a name, qualified or not, in Lean's text.
var leanWord = regexp.MustCompile(`[\p{L}\p{N}_.']+`)

// namesAny reports whether text names one of names.
func namesAny(text string, names map[string]bool) bool {
	return slices.ContainsFunc(leanWord.FindAllString(text, -1), func(w string) bool { return names[w] })
}

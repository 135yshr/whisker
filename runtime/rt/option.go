package rt

import "strings"

// The Option the language predeclares: Some(value) and None. Generated code
// and the interpreter build one of a program's own sums by the name of its
// variant, and these build the predeclared one the same way, so that a builtin
// such as head can answer with a value a match takes apart.

// The names the predeclared sums live under. They open with two underscores, so
// that no program can declare one, and read without them (Some) wherever they
// are shown.
const (
	internalPrefix = "__"
	labelSep       = "·"
	SumOption      = internalPrefix + "Option"
	VariantSome    = internalPrefix + "Some"
	VariantNone    = internalPrefix + "None"
	SumResult      = internalPrefix + "Result"
	VariantOk      = internalPrefix + "Ok"
	VariantErr     = internalPrefix + "Err"
)

// EnvLabels is set in the environment of a program that verify runs, which has
// to know which file's function a contract that broke is of.
const EnvLabels = "WHISKER_LABELS"

var sharedWords = map[string]bool{"Option": true, "Result": true, "Some": true, "None": true, "Ok": true, "Err": true}

// displayName is how a type or variant of the given name is written in a
// message or a printed value: a built-in one without its internal prefix (Some
// for __Some), any other as the program declared it.
//
// A name an imported file declares is qualified with a label (money·Price, see
// pkg/dialect.LabelSep), and shown as that file writes it.
func displayName(name string) string {
	if own := ownName(name); own != name {
		return own
	}
	if rest, ok := strings.CutPrefix(name, internalPrefix); ok && sharedWords[rest] {
		return rest
	}
	return name
}

// ownName is name without the label of the file that declares it.
func ownName(name string) string {
	if i := strings.LastIndex(name, labelSep); i >= 0 {
		return name[i+len(labelSep):]
	}
	return name
}

// DisplayName is name as it is shown (see displayName).
func DisplayName(name string) string { return displayName(name) }

// Some is the Option that holds v.
func Some(v Value) Value {
	return NewVariant(SumOption, VariantSome, []string{"value"}, v)
}

// None is the Option that holds nothing.
func None() Value {
	return NewVariant(SumOption, VariantNone, nil)
}

// UnwrapOr is the value an Option or a Result holds, or def when it is None or
// an Err.
func UnwrapOr(opt, def Value) Value {
	k, ok := opt.(*Struct)
	if ok {
		switch {
		case k.Sum == SumOption && k.TypeName == VariantSome, k.Sum == SumResult && k.TypeName == VariantOk:
			return k.Fields[k.FieldNames[0]]
		case k.Sum == SumOption && k.TypeName == VariantNone, k.Sum == SumResult && k.TypeName == VariantErr:
			return def
		}
	}
	return Defectf("error: %s needs %s (%s or %s) or %s (%s or %s), got %s", "unwrapOr",
		withArticle("Option"), "Some", "None", withArticle("Result"), "Ok", "Err", opt.Type())
}

// Get reads a dict by key as an Option: Some(value) when the key is there,
// None when it is not. It is the way to ask whether a key is present, since
// indexing an absent key is a defect.
func Get(m, key Value) Value {
	mp, ok := m.(*Map)
	if !ok {
		return Defectf("error: %s needs a Dict, got %s", "get", typeNameOf(m))
	}
	k, f := TryAsString(key)
	if f != nil {
		return Defectf("%s", f.Msg())
	}
	if v, ok := mp.Get(k); ok {
		return Some(v)
	}
	return None()
}

// Put is a new dict with value under key, in place of the one that was there.
// The dict it is given is left as it is. What it answers is a dict and nothing
// else: a Go record or named map read as one is not that Go value any more.
func Put(m, key, value Value) Value {
	return changed("put", m, key, func(mp *Map, k string) *Map { return mp.with(k, value) })
}

// Remove is a new dict without key, the same entries when key is not there.
func Remove(m, key Value) Value {
	return changed("remove", m, key, (*Map).without)
}

// changed is the dict that change makes of the dict m, for the builtin of the
// name given.
func changed(name string, m, key Value, change func(mp *Map, k string) *Map) Value {
	mp, ok := m.(*Map)
	if !ok {
		return Defectf("error: %s needs a Dict, got %s", name, typeNameOf(m))
	}
	k, f := TryAsString(key)
	if f != nil {
		return Defectf("%s", f.Msg())
	}
	return change(mp, k)
}

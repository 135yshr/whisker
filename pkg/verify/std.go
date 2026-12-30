package verify

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The functions of unicode, unicode/utf8 and strings that verify models are
// not read from their source (see goreader/std.go): a call of one is a Std,
// translated here from the definitions below. Each is checked against the
// function itself by TestTheStdModelsAreGos, over strings that are not valid
// UTF-8, empty ones, and empty separators among them.
//
// A string is read a rune at a time as Go's range over it reads it, by u8_r
// and u8_w at a byte offset (see utf8.go). Go reads some of them backwards,
// as strings.TrimRight does with utf8.DecodeLastRuneInString; a rune read
// backwards is the one read forwards, which ends where it ends, or U+FFFD of
// one byte where none does, so each is read forwards here.

// goStd translates a call of a modeled function, and answers every result.
func (t *translator) goStd(fr *goFrame, e *goreader.Std, env map[string]val) ([]val, error) {
	// The models give and take an int of 64 bits: on a target whose int is
	// narrower, Go's results and the bounds it panics at are other ones.
	for _, ty := range e.T {
		if narrowInt(ty) {
			return nil, unsup("%s: %s.%s is modeled for an int of 64 bits, and this target's int is of %d", e.At, e.Pkg, e.Name, ty.Bits)
		}
	}
	for _, a := range e.Args {
		if ty := a.Type(); narrowInt(ty) {
			return nil, unsup("%s: %s.%s is modeled for an int of 64 bits, and this target's int is of %d", e.At, e.Pkg, e.Name, ty.Bits)
		}
	}
	args := make([]val, len(e.Args))
	err := t.goGroup(fr, env, e.Args, func() error {
		for i, a := range e.Args {
			v, err := t.goExpr(fr, a, env)
			if err != nil {
				return err
			}
			args[i] = v
			t.paramLength(v)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	res := make([]sort, len(e.T))
	for i, ty := range e.T {
		res[i] = t.goSort(ty)
	}
	var terms []string
	switch e.Pkg {
	case "unicode":
		terms, err = t.stdUnicode(e, args)
	case "unicode/utf8":
		terms, err = t.stdUTF8(e, args, res)
	case "strings":
		terms, err = t.stdStrings(fr, e, args, res)
	case "fmt":
		terms, err = t.stdFmt(e, args)
	case "errors":
		terms, err = t.stdErrors(e, args)
	case "strconv":
		terms, err = t.stdStrconv(e, args)
	case "regexp":
		terms, err = t.stdRegexp(e, args, res)
	case "time":
		terms, err = t.stdTime(fr, e, args, res)
	case "encoding/json":
		t.unmarshalNil = ""
		terms, err = t.stdJSON(e, args, res)
	default:
		err = unsup("%s: %s.%s is not modeled", e.At, e.Pkg, e.Name)
	}
	if err != nil {
		return nil, err
	}
	if len(terms) != len(res) {
		return nil, unsup("%s: %s.%s gives %d results, modeled as %d", e.At, e.Pkg, e.Name, len(res), len(terms))
	}
	out := make([]val, len(terms))
	for i, term := range terms {
		out[i] = val{term: term, sort: res[i]}
	}
	if t.unmarshalNil != "" {
		out[0].isNil, t.unmarshalNil = t.unmarshalNil, ""
	}
	return out, nil
}

// narrowInt reports whether ty is Go's int on a target where it is narrower
// than 64 bits.
func narrowInt(ty goreader.Type) bool {
	return ty.Kind == goreader.Int && ty.Go == "int" && ty.Bits != 64
}

// maxGoLen is the most bytes a Go string holds, the largest int.
const maxGoLen = "9223372036854775807"

// paramLength assumes, of a string parameter given to a model, that it is
// shorter than any Go string can be: the models give an index as an int of
// 64 bits, and without the bound the solver cannot tell that one found is not
// negative. Only of a parameter: it is a string Go has, where a string the
// function makes may be one on a path not taken, or one too long that Go
// panics on before, and assuming its length there would assume the path or
// the panic away.
func (t *translator) paramLength(v val) {
	if !v.sort.isStr {
		return
	}
	for _, p := range t.params {
		if p.param == "" || p.term != v.term {
			continue
		}
		bound := fmt.Sprintf("(< (str.len %s) %s)", v.term, maxGoLen)
		if t.lenBounds[bound] {
			return
		}
		if t.lenBounds == nil {
			t.lenBounds = map[string]bool{}
		}
		t.lenBounds[bound] = true
		t.assumptions = append(t.assumptions, bound)
		return
	}
}

// stdArgs checks that args are of the sorts want, which are what the model of
// the function name is written for.
func stdArgs(e *goreader.Std, args []val, want ...sort) error {
	if len(args) != len(want) {
		return unsup("%s: %s.%s is given %d values, modeled with %d", e.At, e.Pkg, e.Name, len(args), len(want))
	}
	for i, a := range args {
		if !a.sort.equal(want[i]) && (a.sort.bits != want[i].bits || a.sort.bits <= 0 || a.sort.isList()) {
			return unsup("%s: a value given to %s.%s is not of the sort it is modeled with", e.At, e.Pkg, e.Name)
		}
	}
	return nil
}

var (
	goInt  = sort{bits: 64, signed: true}
	goRune = sort{bits: 32, signed: true}
	goByte = sort{bits: 8}
)

// stdUnicode translates a function of the unicode package.
func (t *translator) stdUnicode(e *goreader.Std, args []val) ([]string, error) {
	switch e.Name {
	case "IsControl", "IsDigit", "IsGraphic", "IsLetter", "IsLower", "IsMark", "IsNumber", "IsPrint",
		"IsPunct", "IsSpace", "IsSymbol", "IsTitle", "IsUpper":
		if err := stdArgs(e, args, goRune); err != nil {
			return nil, err
		}
		f, err := t.unicodeClassFun(e.Name)
		if err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(%s %s)", f, args[0].term)}, nil
	case "ToLower", "ToTitle", "ToUpper", "SimpleFold":
		if err := stdArgs(e, args, goRune); err != nil {
			return nil, err
		}
		f, err := t.unicodeCaseFun(e.Name)
		if err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(%s %s)", f, args[0].term)}, nil
	case "To":
		// To(UpperCase, r) and so on; a case that is none of the three is
		// U+FFFD.
		if err := stdArgs(e, args, goInt, goRune); err != nil {
			return nil, err
		}
		term := runeLit(0xFFFD)
		for i, name := range []string{"ToUpper", "ToLower", "ToTitle"} {
			f, err := t.unicodeCaseFun(name)
			if err != nil {
				return nil, err
			}
			term = fmt.Sprintf("(ite (= %s %s) (%s %s) %s)", args[0].term, bvLit(int64(i), goInt), f, args[1].term, term)
		}
		return []string{term}, nil
	case "Is", "In", "IsOneOf":
		if err := stdArgs(e, args, goRune); err != nil {
			return nil, err
		}
		var holds []string
		for _, tb := range e.Tables {
			f, err := t.unicodeClassFun("table " + tb)
			if err != nil {
				return nil, unsup("%s: %v", e.At, err)
			}
			holds = append(holds, fmt.Sprintf("(%s %s)", f, args[0].term))
		}
		switch len(holds) {
		case 0:
			return []string{"false"}, nil
		case 1:
			return holds, nil
		}
		return []string{"(or " + strings.Join(holds, " ") + ")"}, nil
	}
	return nil, unsup("%s: unicode.%s is not modeled", e.At, e.Name)
}

// utf8Std are the functions of unicode/utf8 on strings, in the solver, defined
// once: valid_from s i is whether s is valid UTF-8 from its byte i on, and
// u8_full s whether s begins with a whole rune (utf8.FullRuneInString). A byte
// that starts no rune is U+FFFD of one byte (see u8_r), which a valid U+FFFD
// is not: it takes three.
const utf8Std = `(define-fun-rec valid_from ((s String) (i (_ BitVec 64))) Bool (ite (bvuge i ((_ int2bv 64) (str.len s))) true (and (not (and (= (u8_w s i) (_ bv1 64)) (= (u8_r s i) #x0000fffd))) (valid_from s (bvadd i (u8_w s i))))))
(define-fun u8_size ((c (_ BitVec 9))) (_ BitVec 64) (ite (u8_in c (_ bv194 9) (_ bv223 9)) (_ bv2 64) (ite (u8_in c (_ bv224 9) (_ bv239 9)) (_ bv3 64) (ite (u8_in c (_ bv240 9) (_ bv244 9)) (_ bv4 64) (_ bv1 64)))))
(define-fun u8_second ((c (_ BitVec 9)) (d (_ BitVec 9))) Bool (ite (= c (_ bv224 9)) (u8_in d (_ bv160 9) (_ bv191 9)) (ite (= c (_ bv237 9)) (u8_in d (_ bv128 9) (_ bv159 9)) (ite (= c (_ bv240 9)) (u8_in d (_ bv144 9) (_ bv191 9)) (ite (= c (_ bv244 9)) (u8_in d (_ bv128 9) (_ bv143 9)) (u8_cont d))))))
(define-fun u8_full ((s String)) Bool (let ((n ((_ int2bv 64) (str.len s))) (b0 (u8_b s (_ bv0 64)))) (and (bvuge n (_ bv1 64)) (or (bvuge n (u8_size b0)) (and (bvugt n (_ bv1 64)) (not (u8_second b0 (u8_b s (_ bv1 64))))) (and (bvugt n (_ bv2 64)) (not (u8_cont (u8_b s (_ bv2 64)))))))))
(define-fun u8_start ((c (_ BitVec 8))) Bool (not (= ((_ extract 7 6) c) #b10)))
(define-fun u8_runelen ((r (_ BitVec 32))) (_ BitVec 64) (ite (bvslt r #x00000000) #xffffffffffffffff (ite (bvslt r #x00000080) (_ bv1 64) (ite (bvslt r #x00000800) (_ bv2 64) (ite (and (bvsge r #x0000d800) (bvsle r #x0000dfff)) #xffffffffffffffff (ite (bvslt r #x00010000) (_ bv3 64) (ite (bvsle r #x0010ffff) (_ bv4 64) #xffffffffffffffff)))))))
(define-fun u8_validrune ((r (_ BitVec 32))) Bool (or (and (bvsge r #x00000000) (bvslt r #x0000d800)) (and (bvsgt r #x0000dfff) (bvsle r #x0010ffff))))
(define-fun u8_dl_st ((s String) (e (_ BitVec 64))) (_ BitVec 64) (let ((k2 (bvsub e (_ bv2 64))) (k3 (bvsub e (_ bv3 64))) (k4 (bvsub e (_ bv4 64))) (k5 (bvsub e (_ bv5 64)))) (ite (and (bvsge k2 (_ bv0 64)) (u8_start (byte_at s k2))) k2 (ite (and (bvsge k3 (_ bv0 64)) (u8_start (byte_at s k3))) k3 (ite (and (bvsge k4 (_ bv0 64)) (u8_start (byte_at s k4))) k4 (ite (bvsge k5 (_ bv0 64)) k5 (_ bv0 64)))))))
(define-fun u8_dl_ascii ((s String) (e (_ BitVec 64))) Bool (bvult (byte_at s (bvsub e (_ bv1 64))) #x80))
(define-fun u8_dl_ok ((s String) (e (_ BitVec 64))) Bool (let ((st (u8_dl_st s e))) (= (bvadd st (u8_we s e st)) e)))
(define-fun u8_dl_r ((s String) (e (_ BitVec 64))) (_ BitVec 32) (ite (= e (_ bv0 64)) #x0000fffd (ite (u8_dl_ascii s e) ((_ zero_extend 24) (byte_at s (bvsub e (_ bv1 64)))) (ite (u8_dl_ok s e) (u8_re s e (u8_dl_st s e)) #x0000fffd))))
(define-fun u8_dl_w ((s String) (e (_ BitVec 64))) (_ BitVec 64) (ite (= e (_ bv0 64)) (_ bv0 64) (ite (u8_dl_ascii s e) (_ bv1 64) (ite (u8_dl_ok s e) (u8_we s e (u8_dl_st s e)) (_ bv1 64)))))`

// utf8Ended are u8_w and u8_r of the string that ends at e, a prefix of s:
// u8_we and u8_re, which read no byte at e or past it.
var utf8Ended = func() string {
	var lines []string
	for _, l := range strings.Split(utf8Helpers, "\n") {
		for _, f := range []string{"u8_w", "u8_r"} {
			if strings.HasPrefix(l, "(define-fun "+f+" ") {
				l = strings.Replace(l, "(define-fun "+f+" ((s String)", "(define-fun "+f[:4]+"e ((s String) (e (_ BitVec 64))", 1)
				l = strings.ReplaceAll(l, "(u8_b s ", "(u8_be s e ")
				l = strings.ReplaceAll(l, "(u8_w s i)", "(u8_we s e i)")
				lines = append(lines, l)
			}
		}
	}
	be := "(define-fun u8_be ((s String) (e (_ BitVec 64)) (i (_ BitVec 64))) (_ BitVec 9) (ite (bvult i e) ((_ zero_extend 1) (byte_at s i)) (_ bv256 9)))"
	return be + "\n" + strings.Join(lines, "\n")
}()

// utf8StdFun defines utf8Std, once.
func (t *translator) utf8StdFun() {
	t.utf8Fun(sort{elem: &runeSort}, true)
	if !t.declared["utf8_std"] {
		t.declared["utf8_std"] = true
		t.funs = append(t.funs, utf8Ended, utf8Std)
	}
}

// stdUTF8 translates a function of unicode/utf8.
func (t *translator) stdUTF8(e *goreader.Std, args []val, res []sort) ([]string, error) {
	switch e.Name {
	case "RuneLen":
		if err := stdArgs(e, args, goRune); err != nil {
			return nil, err
		}
		t.utf8StdFun()
		return []string{fmt.Sprintf("(u8_runelen %s)", args[0].term)}, nil
	case "ValidRune":
		if err := stdArgs(e, args, goRune); err != nil {
			return nil, err
		}
		t.utf8StdFun()
		return []string{fmt.Sprintf("(u8_validrune %s)", args[0].term)}, nil
	case "RuneStart":
		if err := stdArgs(e, args, goByte); err != nil {
			return nil, err
		}
		return []string{fmt.Sprintf("(not (= ((_ extract 7 6) %s) #b10))", args[0].term)}, nil
	}
	if err := stdArgs(e, args, stringSort); err != nil {
		return nil, unsup("%s: of unicode/utf8, only the functions of a string or a rune are modeled, not %s", e.At, e.Name)
	}
	s := args[0].term
	t.utf8StdFun()
	t.tieBytes(s)
	switch e.Name {
	case "ValidString":
		return []string{fmt.Sprintf("(valid_from %s (_ bv0 64))", s)}, nil
	case "RuneCountInString":
		runes := t.utf8Decode(args[0], goRune)
		return []string{fmt.Sprintf("(%s %s)", t.lenFun(runes.sort), runes.term)}, nil
	case "FullRuneInString":
		return []string{fmt.Sprintf("(u8_full %s)", s)}, nil
	case "DecodeRuneInString":
		empty := fmt.Sprintf("(= (str.len %s) 0)", s)
		return []string{
			fmt.Sprintf("(ite %s #x0000fffd (u8_r %s (_ bv0 64)))", empty, s),
			fmt.Sprintf("(ite %s (_ bv0 64) (u8_w %s (_ bv0 64)))", empty, s),
		}, nil
	case "DecodeLastRuneInString":
		n := fmt.Sprintf("((_ int2bv 64) (str.len %s))", s)
		return []string{fmt.Sprintf("(u8_dl_r %s %s)", s, n), fmt.Sprintf("(u8_dl_w %s %s)", s, n)}, nil
	}
	return nil, unsup("%s: utf8.%s is not modeled", e.At, e.Name)
}

package verify

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// smtDef is one function a script defines: its name, the definition alone,
// and whether it is defined with define-fun-rec (a function of a
// define-funs-rec is said alone, as define-fun-rec).
type smtDef struct {
	name, text string
	rec        bool
}

// smtTops are the s-expressions at the top of text, each as written.
func smtTops(text string) []string {
	var out []string
	depth, start := 0, -1
	for i := 0; i < len(text); i++ {
		switch c := text[i]; c {
		case '"':
			// A string literal; "" inside it is a quote.
			for i++; i < len(text); i++ {
				if text[i] == '"' {
					if i+1 < len(text) && text[i+1] == '"' {
						i++
						continue
					}
					break
				}
			}
		case ';':
			if depth == 0 {
				for i < len(text) && text[i] != '\n' {
					i++
				}
			}
		case '(':
			if depth == 0 {
				start = i
			}
			depth++
		case ')':
			depth--
			if depth == 0 && start >= 0 {
				out = append(out, text[start:i+1])
				start = -1
			}
		}
	}
	return out
}

var defHead = regexp.MustCompile(`^\((define-fun-rec|define-fun|define-funs-rec) `)

// splitDefs is each function the definition d defines; nothing when d is
// not one definition, as an entry of a library that holds several commands,
// which is then kept whole.
func splitDefs(d string) []smtDef {
	m := defHead.FindStringSubmatch(d)
	if m == nil || len(smtTops(d)) != 1 {
		return nil
	}
	if m[1] != "define-funs-rec" {
		name := strings.Fields(d[len(m[0]):])[0]
		return []smtDef{{name: name, text: d, rec: m[1] == "define-fun-rec"}}
	}
	parts := smtTops(d[1 : len(d)-1])
	if len(parts) != 2 {
		return nil
	}
	decls, bodies := smtTops(parts[0][1:len(parts[0])-1]), smtTops(parts[1][1:len(parts[1])-1])
	if len(decls) != len(bodies) {
		return nil
	}
	out := make([]smtDef, len(decls))
	for i, dl := range decls {
		inner := dl[1 : len(dl)-1]
		out[i] = smtDef{name: strings.Fields(inner)[0], text: "(define-fun-rec " + inner + " " + bodies[i] + ")", rec: true}
	}
	return out
}

// declOf is the declaration of the function def defines, which says no more
// of it than its sorts.
func declOf(def smtDef) string {
	rest := strings.TrimSpace(def.text[len(defHead.FindString(def.text))+len(def.name):])
	params := smtTops(rest)[0]
	rest = strings.TrimSpace(rest[len(params):])
	var result string
	if strings.HasPrefix(rest, "(") {
		result = smtTops(rest)[0]
	} else {
		result = strings.Fields(rest)[0]
	}
	var sorts []string
	for _, p := range smtTops(params[1 : len(params)-1]) {
		inner := strings.TrimSpace(p[1 : len(p)-1])
		sorts = append(sorts, strings.TrimSpace(inner[strings.IndexAny(inner, " \t\n"):]))
	}
	return fmt.Sprintf("(declare-fun %s (%s) %s)", def.name, strings.Join(sorts, " "), result)
}

// renameCalls is text with each call of from a call of to.
func renameCalls(text, from, to string) string {
	return strings.ReplaceAll(text, "("+from+" ", "("+to+" ")
}

// copyDef is def again as the function name, defined with define-fun, so
// that it is not recursive: each call it makes of a function in wiring is a
// call of the function wiring names instead. A call of def's own function
// not in wiring stays a call of it.
func copyDef(def smtDef, name string, wiring map[string]string) string {
	head := defHead.FindString(def.text)
	body := def.text[len(head)+len(def.name):]
	for from, to := range wiring {
		body = renameCalls(body, from, to)
	}
	return "(define-fun " + name + body
}

// oneLine is the s-expression d on one line: white space outside string
// literals is one space.
func oneLine(d string) string {
	var b strings.Builder
	inStr, space := false, false
	for i := 0; i < len(d); i++ {
		c := d[i]
		if c == '"' {
			inStr = !inStr
		}
		if !inStr && (c == '\n' || c == '\t' || c == ' ') {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteByte(c)
	}
	return b.String()
}

// withoutUnused is script without the definitions and declarations of functions
// and constants that no command of it, nor what they are defined by, names: they
// say nothing of what is asked, and z3 takes longer to read them than to answer
// a question on an input known.
func withoutUnused(script string) string {
	forms := topForms(script)
	named := map[string]bool{}
	name := func(text string) {
		for _, s := range smtSymbol.FindAllString(text, -1) {
			named[s] = true
		}
	}
	for _, f := range forms {
		if !formDefines.MatchString(f) {
			name(f)
		}
	}
	// What a form names is defined above it, or in it.
	var kept []string
	for _, f := range slices.Backward(forms) {
		if m := formDefines.FindStringSubmatch(f); m != nil {
			if !named[m[1]] {
				continue
			}
			name(f)
		}
		kept = append(kept, f)
	}
	slices.Reverse(kept)
	return strings.Join(kept, "")
}

// topForms is script cut before each of its outermost parentheses that opens:
// what stands between two of them goes with the first.
func topForms(script string) []string {
	var forms []string
	from, depth := 0, 0
	for i := 0; i < len(script); i++ {
		switch script[i] {
		case '"', '|':
			// A quote in a string is written twice, as two strings side by side.
			n := strings.IndexByte(script[i+1:], script[i])
			if n < 0 {
				return append(forms, script[from:])
			}
			i += n + 1
		case ';':
			n := strings.IndexByte(script[i:], '\n')
			if n < 0 {
				return append(forms, script[from:])
			}
			i += n
		case '(':
			if depth == 0 && i > from {
				forms = append(forms, script[from:i])
				from = i
			}
			depth++
		case ')':
			depth--
		}
	}
	return append(forms, script[from:])
}

// formDefines is a form that says what one symbol is and asserts nothing: with
// define-funs-rec one says several, and is kept.
var (
	formDefines = regexp.MustCompile(`^\((?:define-fun-rec|define-fun|declare-fun|declare-const)\s+([^\s()"]+)\s`)
	smtSymbol   = regexp.MustCompile(`[^\s()"]+`)
)

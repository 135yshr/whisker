// Package diag writes a compile error with the line of source it is about.
package diag

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/token"
)

// Max is how many errors of one kind are written: those after them are only
// counted.
const Max = 20

// window is how much of a long line is shown around the place of an error.
const window = 100

// Lines writes the errors of source, one after another, each with the line it
// is about below it, indented. The first line of each is the error as it was,
// so a reader of file:line:column: error: message still reads it. source
// answers the text of a file by the name the error carries, and false for a
// file it does not have.
func Lines[E error](errs []E, at func(E) token.Position, source func(file string) (string, bool)) string {
	split := map[string][]string{}
	var b strings.Builder
	for i, e := range errs {
		if i == Max {
			fmt.Fprintf(&b, "\n(%d more errors are not shown)", len(errs)-Max)
			break
		}
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(e.Error())
		pos := at(e)
		lines, ok := split[pos.File]
		if !ok {
			if text, has := source(pos.File); has {
				text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\uFEFF")
				lines = strings.Split(text, "\n")
			}
			split[pos.File] = lines
		}
		b.WriteString(excerpt(lines, pos))
	}
	return b.String()
}

// File is the source function of Lines for one file.
func File(name, text string) func(string) (string, bool) {
	return func(file string) (string, bool) { return text, file == name }
}

// excerpt is the line pos is on with a caret under its column, each on a line
// that begins with a line break, or "" when there is no such line to show.
func excerpt(lines []string, pos token.Position) string {
	if pos.Line < 1 || pos.Line > len(lines) || pos.Column < 1 {
		return ""
	}
	line := []rune(lines[pos.Line-1])
	col := min(pos.Column-1, len(line))
	from := max(0, col-window/2)
	to := min(len(line), from+window)
	shown, lead := string(line[from:to]), ""
	if strings.TrimSpace(shown) == "" {
		return ""
	}
	if from > 0 {
		shown, lead = "..."+shown, "   "
	}
	if to < len(line) {
		shown += "..."
	}
	// The caret is moved as far as the text above it is wide: a tab is a tab,
	// and a wide character, as of Japanese, takes two columns.
	var pad strings.Builder
	pad.WriteString(lead)
	for _, r := range line[from:col] {
		switch {
		case r == '\t':
			pad.WriteByte('\t')
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
			// Drawn on the character before it, or not at all.
		case wide(r):
			pad.WriteString("  ")
		default:
			pad.WriteByte(' ')
		}
	}
	number := fmt.Sprint(pos.Line)
	return fmt.Sprintf("\n    %s | %s\n    %s | %s^", number, clean(shown), strings.Repeat(" ", len(number)), pad.String())
}

// clean replaces what a terminal would act on rather than show.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\t' && !unicode.IsPrint(r) && !unicode.IsSpace(r) {
			return '?'
		}
		if r == '\r' || r == '\f' || r == '\v' {
			return ' '
		}
		return r
	}, s)
}

func wide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hangul) || r >= 0x3040 && r <= 0x30FF || r >= 0xFF01 && r <= 0xFF60 || r >= 0x3000 && r <= 0x303F || r >= 0x1F300 && r <= 0x1FAFF
}

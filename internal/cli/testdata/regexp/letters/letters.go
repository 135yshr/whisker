package letters

import (
	"regexp"
	"unicode"
)

// ByPattern reports whether s is one or more letters, by a regular
// expression.
func ByPattern(s string) bool {
	re := regexp.MustCompile(`^\pL+$`)
	return re.MatchString(s)
}

// ByLoop reports the same by looking at each rune.
func ByLoop(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

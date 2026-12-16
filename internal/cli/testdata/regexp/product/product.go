package product

import "regexp"

// codePattern is a product code: three capital letters, a hyphen and four
// digits, as ABC-1234.
var codePattern = regexp.MustCompile(`^[A-Z]{3}-[0-9]{4}$`)

// Valid reports whether s is a product code.
func Valid(s string) bool {
	return codePattern.MatchString(s)
}

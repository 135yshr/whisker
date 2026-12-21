package ast

import "strings"

// TheoremName is the name a requirement ID gives the theorem of its clause
// when the program is exported to Lean: each character other than an ASCII
// letter, a digit or an underscore becomes an underscore, and a name that
// would start with a digit, which Lean does not take, starts with `req_`.
// PASSWORD-2 is PASSWORD_2, and 1-2 is req_1_2.
func TheoremName(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	n := b.String()
	if n != "" && n[0] >= '0' && n[0] <= '9' {
		n = "req_" + n
	}
	return n
}

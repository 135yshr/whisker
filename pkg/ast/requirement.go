package ast

import "strings"

// TheoremName is the name a requirement ID gives the theorem of its clause
// when the program is exported to Lean: each character other than an ASCII
// letter, a digit or an underscore becomes an underscore, and a name that
// would start with a digit or an underscore starts with `req_`. Lean takes no
// name that starts with a digit, nor `_` alone (what an ID made only of
// characters that become `_`, such as `-`, would give), and keeps `_root_` and
// the other names that start with `_` for its own. PASSWORD-2 is PASSWORD_2,
// 1-2 is req_1_2, and - is req__.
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
	if n != "" && (n[0] >= '0' && n[0] <= '9' || n[0] == '_') {
		n = "req_" + n
	}
	return n
}

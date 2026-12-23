package goreader

import "testing"

// The tag option string on a string is read as Go 1.27.0 reads it, or as
// Go 1.27.1 and later do, and not of a version that is not Go 1.27.
func TestTheQuotedNullRuleFollowsTheGoVersion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		v          string
		go1270, ok bool
	}{
		{"go1.27.0", true, true},
		{"go1.27.1", false, true},
		{"go1.27.12", false, true},
		{"go1.27.5 X:jsonv2", false, true},
		{"go1.27", false, false},
		{"go1.27rc1", false, false},
		{"go1.28.0", false, false},
		{"go1.27.0x", false, false},
		{"devel go1.28-abc", false, false},
		{"", false, false},
	} {
		go1270, ok := quotedNullOf(c.v)
		if go1270 != c.go1270 || ok != c.ok {
			t.Errorf("%q: got %v, %v", c.v, go1270, ok)
		}
	}
}

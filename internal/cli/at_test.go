package cli

import "regexp"

// atLine is the line of a counterexample that says where its function is
// declared, which names a file of the test's own.
var atLine = regexp.MustCompile(`(?m)^ {2}at: .*\n`)

// withoutAt is out without those lines.
func withoutAt(out string) string { return atLine.ReplaceAllString(out, "") }

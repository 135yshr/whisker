package formatter

import (
	"testing"
)

// An update and a composition are written back as they were read, and a second
// format changes nothing.
func TestFormatUpdateAndCompose(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"whisker update",
			"u2 := {u|age:21}\nu3 := {   u | age: u.age+1,name:\"mike\" }\n",
			"u2 := {u | age: 21}\nu3 := {u | age: u.age + 1, name: \"mike\"}\n"},
		{"whisker update, and its field is not a result kind",
			"u2 := {u | age: 21}\n",
			"u2 := {u | age: 21}\n"},
		{"whisker compose",
			"h := inc>>dbl\nk := inc<<dbl\n",
			"h := inc >> dbl\nk := inc << dbl\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := plain(tc.input, "x")
			if got != tc.want {
				t.Errorf("got:\n%q\nwant:\n%q", got, tc.want)
			}
			if again := plain(got, "x"); again != got {
				t.Errorf("not idempotent:\n%q\n%q", got, again)
			}
		})
	}
}

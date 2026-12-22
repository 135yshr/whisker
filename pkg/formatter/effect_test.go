package formatter

import (
	"testing"
)

// The effect marker is written back as it was read, and a second format
// changes nothing.
func TestFormatEffectMarker(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"whisker function",
			"effect fn greet(n String) {\nprint(n)\n}\n",
			"effect fn greet(n String) {\n  print(n)\n}\n"},
		{"whisker lambda and type",
			"f effect fn(Int) Int := effect fn(x Int) { x }\n",
			"f effect fn(Int) Int := effect fn(x Int) { x }\n"},
		{"whisker effect is a name elsewhere",
			"effect := 1\nprint(effect)\n",
			"effect := 1\nprint(effect)\n"},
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

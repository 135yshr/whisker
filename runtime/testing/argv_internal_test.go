package rttesting

import (
	"math"
	"slices"
	"testing"

	"github.com/135yshr/whisker/runtime/rt"
)

func TestSourceArgs(t *testing.T) {
	t.Parallel()
	argv, raw, ok := sourceArgs([]rt.Value{
		rt.NewInt(math.MinInt64), rt.NewUInt(5), rt.NewFloat(-1), rt.NewFloat(1e21), rt.NewFloat(1000000), rt.NewFloat(1.5e-7), rt.NewString("a\"\n字"), rt.NewString("\xff"),
		rt.NewRune('\''), rt.NewList(), rt.NewTuple(rt.NewBool(true), rt.NewInt(-1)),
	})
	want := []string{
		"(-9223372036854775807 - 1)", "5u", "-1.0", "1000000000000000000000.0", "1000000.0", "0.00000015", `"a\"\n字"`, `"whisker-raw-bytes-trial-0"`,
		`'\''`, "[]", "(true, -1)",
	}
	if !ok || !slices.Equal(argv, want) || string(raw["whisker-raw-bytes-trial-0"]) != "\xff" {
		t.Errorf("%v %q %q", ok, argv, raw)
	}
	for _, v := range []rt.Value{rt.NewFloat(math.NaN()), rt.NewFloat(math.Inf(1)), rt.NewRune(0xD800), rt.NewUnit()} {
		if _, _, ok := sourceArgs([]rt.Value{v}); ok {
			t.Errorf("%s was written", v)
		}
	}
}

// A placeholder is none of the strings of the arguments, before it or after.
func TestAPlaceholderIsNoStringOfTheArguments(t *testing.T) {
	t.Parallel()
	argv, raw, ok := sourceArgs([]rt.Value{
		rt.NewString("\xff"), rt.NewList(rt.NewString("whisker-raw-bytes-trial-0"), rt.NewString("\xfe")),
		rt.NewMap(map[string]rt.Value{"whisker-raw-bytes-trial-2": rt.NewInt(1)}),
	})
	want := []string{
		`"whisker-raw-bytes-trial-1"`, `["whisker-raw-bytes-trial-0", "whisker-raw-bytes-trial-3"]`,
		`{"whisker-raw-bytes-trial-2": 1}`,
	}
	if !ok || !slices.Equal(argv, want) || len(raw) != 2 ||
		string(raw["whisker-raw-bytes-trial-1"]) != "\xff" || string(raw["whisker-raw-bytes-trial-3"]) != "\xfe" {
		t.Errorf("%v %q %q", ok, argv, raw)
	}
}

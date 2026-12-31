package compare

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/runtime/observe"
)

// rarely answers what a call gives by the toss of a coin, on a few inputs that
// may all come late, and the same on the others.
func rarely(tokens []string) observe.Obs {
	if len(tokens[0])%7 != 6 {
		return gives(scalar("0"))
	}
	return gives(scalar(strconv.Itoa(rand.IntN(2))))
}

// Two sides that differ by chance alone are never said to differ.
func TestWhatChancesIsNoDifference(t *testing.T) {
	f := textFunc()
	f.Seeded = "f.go:1: the start of lib uses time.Now"
	for seed := range uint64(300) {
		got := Run(f, side(rarely), side(rarely), Options{Seed: seed, Count: 300})
		if got.Status == Differs || got.Status == AfterOthers {
			t.Fatalf("seed %d: %+v", seed, got)
		}
		if got.Status == NotCompared && got.Why != "it does not give the same each time, and may depend on the clock or on a random number: "+f.Seeded {
			t.Fatalf("seed %d: %s", seed, got.Why)
		}
	}
}

// passing gives something else than 0 until it was started a number of times.
type passing struct{ starts int }

func (p *passing) Restart() { p.starts++ }

func (p *passing) Call(_, _ string, _ []string) observe.Obs {
	if p.starts < 10 {
		return gives(scalar("1"))
	}
	return gives(scalar("0"))
}

// A difference that lasts a while is by chance too: it is asked for more often of
// what may read the clock than of anything else.
func TestADifferenceThatPasses(t *testing.T) {
	for _, tt := range []struct {
		seeded string
		status Status
	}{{"", Differs}, {"f.go:1: the start of lib uses time.Now", NotCompared}} {
		f := textFunc()
		f.Seeded = tt.seeded
		if got := Run(f, always(gives(scalar("0"))), &passing{}, opt); got.Status != tt.status {
			t.Errorf("%q: %+v", tt.seeded, got)
		}
	}
}

// What does not depend on the clock is a difference in a function that reads it.
func TestADifferenceBesideTheClock(t *testing.T) {
	f := textFunc()
	f.Varies = "f.go:1: F uses time.Now"
	got := Run(f, always(gives(scalar("1"))), always(gives(scalar("2"))), opt)
	if got.Status != Differs || !strings.Contains(strings.Join(got.Notes, "\n"), f.Varies) {
		t.Errorf("got %+v", got)
	}
	// One that did not end in time on one side alone may have for the time it was.
	got = Run(f, always(gives(scalar("1"))), always(observe.Obs{Kind: observe.Stopped}), opt)
	if got.Status != NotCompared || len(got.Halts) > 0 {
		t.Errorf("got %+v", got)
	}
}

// What a call writes to a standard stream is a part of what it does.
func TestWhatIsWritten(t *testing.T) {
	writes := func(out, errs string) observe.Obs {
		o := gives(scalar("1"))
		o.Out, o.Err = out, errs
		return o
	}
	panics := func(out string) observe.Obs { return observe.Obs{Kind: observe.Panicked, Text: "no", Out: out} }
	for name, tt := range map[string]struct {
		old, new observe.Obs
		varies   string
		status   Status
		shows    string
	}{
		"the same":                        {writes("a", "b"), writes("a", "b"), "", Same, ""},
		"another text":                    {writes("a\n", ""), writes("b\n", ""), "", Differs, `1, writing "b\n" to standard output`},
		"only in the newer":               {writes("", ""), writes("", "oops"), "", Differs, `1, writing "oops" to standard error`},
		"only in the older":               {writes("", "oops"), writes("", ""), "", Differs, `1, writing nothing to standard error`},
		"before a panic":                  {panics("a"), panics("b"), "", Differs, `a panic: no, writing "b" to standard output`},
		"an address":                      {writes("at 0xc000012345", ""), writes("at 0xc000054321", ""), "", Same, ""},
		"a time of the clock":             {writes("", "2026/12/31 10:00:00 no"), writes("", "2026/12/31 10:00:01 no"), "log", Same, ""},
		"another time of the clock":       {writes("", "time=2026-12-31T10:00:00.123Z no"), writes("", "time=2026-12-31T10:00:01.5+09:00 no"), "log", Same, ""},
		"a time, where no clock is read":  {writes("", "10:00:00"), writes("", "10:00:01"), "", Differs, "10:00:01"},
		"a text beside a time of a clock": {writes("", "10:00:00 a"), writes("", "10:00:00 b"), "log", Differs, " b"},
	} {
		f := textFunc()
		f.Varies = tt.varies
		got := Run(f, always(tt.old), always(tt.new), opt)
		if got.Status != tt.status {
			t.Errorf("%s: %+v", name, got)
		}
		if tt.shows != "" && (len(got.Kinds) != 1 || !strings.Contains(got.Kinds[0].NewGave, tt.shows)) {
			t.Errorf("%s: it shows %+v", name, got.Kinds)
		}
	}
}

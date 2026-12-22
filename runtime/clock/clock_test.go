package clock

import (
	"math"
	"testing"
	"time"

	"github.com/135yshr/whisker/runtime/rt"
)

// freeze pins the clock so the assertions below are about the conversion, not
// about whatever the wall clock happened to read.
func freeze(t *testing.T, at time.Time) {
	t.Helper()
	original := now
	t.Cleanup(func() { now = original })
	now = func() time.Time { return at }
}

// captureSleep replaces the sleep so tests need not actually wait.
func captureSleep(t *testing.T) *time.Duration {
	t.Helper()
	original := sleep
	t.Cleanup(func() { sleep = original })
	var slept time.Duration
	sleep = func(d time.Duration) { slept = d }
	return &slept
}

// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestNow(t *testing.T) {
	freeze(t, time.Unix(1755266400, 500_000_000).UTC())

	if got := Now(); got.String() != "1755266400" {
		t.Errorf("got %q, want %q", got.String(), "1755266400")
	}
}

// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestNanos(t *testing.T) {
	freeze(t, time.Unix(1755266400, 500_000_000).UTC())

	if got := Nanos(); got.String() != "1755266400500000000" {
		t.Errorf("got %q, want %q", got.String(), "1755266400500000000")
	}
}

// The stamp is always UTC, so two machines in different zones agree.
// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestStampIsUTC(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*60*60)
	freeze(t, time.Unix(1755266400, 0).In(tokyo))

	if got := Stamp(); got.String() != "2025-08-15T14:00:00Z" {
		t.Errorf("got %q, want %q", got.String(), "2025-08-15T14:00:00Z")
	}
}

// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestSleep(t *testing.T) {
	slept := captureSleep(t)

	if got := Sleep(rt.NewInt(250)); got.String() != "()" {
		t.Errorf("got %q, want %q", got.String(), "()")
	}
	if *slept != 250*time.Millisecond {
		t.Errorf("slept %v, want 250ms", *slept)
	}
}

// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestSleepZeroIsAllowed(t *testing.T) {
	slept := captureSleep(t)

	if _, ok := Sleep(rt.NewInt(0)).(*rt.Failure); ok {
		t.Error("expected zero to be allowed")
	}
	if *slept != 0 {
		t.Errorf("slept %v, want 0", *slept)
	}
}

// A negative delay almost always means the caller computed it wrongly, so it is
// a defect rather than silently treated as zero.
// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestSleepRejectsNegative(t *testing.T) {
	captureSleep(t)

	expectDefect(t, func() { Sleep(rt.NewInt(-1)) })
}

// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestArityAndTypeErrorsAreDefects(t *testing.T) {
	captureSleep(t)

	tests := []struct {
		name string
		got  func() rt.Value
	}{
		{"now with an argument", func() rt.Value { return Now(rt.NewInt(1)) }},
		{"nanos with an argument", func() rt.Value { return Nanos(rt.NewInt(1)) }},
		{"stamp with an argument", func() rt.Value { return Stamp(rt.NewInt(1)) }},
		{"nap with no argument", func() rt.Value { return Sleep() }},
		{"nap with two arguments", func() rt.Value { return Sleep(rt.NewInt(1), rt.NewInt(2)) }},
		{"nap with a non-int", func() rt.Value { return Sleep(rt.NewString("soon")) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectDefect(t, func() { tt.got() })
		})
	}
}

// Milliseconds are multiplied into a time.Duration, which counts nanoseconds.
// Past the ceiling the product wraps negative and the sleep returns at once —
// the opposite of what was asked for — so the bound is checked beforehand.
// Not parallel: replaces the package's clock or sleep (now, sleep), which are process-wide.
func TestSleepBoundary(t *testing.T) {
	slept := captureSleep(t)
	// Computed here rather than read from the implementation, so the test
	// states the contract independently of how it is enforced.
	ceiling := int64(math.MaxInt64) / int64(time.Millisecond)

	t.Run("largest accepted value", func(t *testing.T) {
		if _, ok := Sleep(rt.NewInt(ceiling)).(*rt.Failure); ok {
			t.Fatal("expected the ceiling itself to be accepted")
		}
		if *slept <= 0 {
			t.Errorf("slept %v, want a positive duration", *slept)
		}
	})

	t.Run("first rejected value", func(t *testing.T) {
		expectDefect(t, func() { Sleep(rt.NewInt(ceiling + 1)) })
	})

	t.Run("maximum int", func(t *testing.T) {
		expectDefect(t, func() { Sleep(rt.NewInt(math.MaxInt64)) })
	})
}

// expectDefect fails the test unless fn ends in a defect: a call made wrongly
// is the program's mistake, which nothing can catch.
func expectDefect(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if v, ok := rt.AsViolation(r); !ok || v.Kind != rt.KindDefect {
			t.Fatalf("recovered %#v, want a defect", r)
		}
	}()
	fn()
	t.Fatal("did not end in a defect")
}

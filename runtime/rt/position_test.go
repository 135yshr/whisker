package rt

import (
	"slices"
	"sync"
	"testing"
)

// atPosition sets the recorded position for one test and puts it back after, so
// tests do not report each other's positions.
func atPosition(t *testing.T, pos string) {
	t.Helper()
	original := Where()
	Here(pos)
	t.Cleanup(func() { Here(original) })
}

// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestLocated(t *testing.T) {
	atPosition(t, "probe.wsk:12:3")

	got := Located("error: Cannot read \"x\" as an Int")

	want := "probe.wsk:12:3: error: Cannot read \"x\" as an Int"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A failure with nowhere to point at is left alone rather than given an empty
// prefix — nothing has run yet, so there is no line to blame.
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestLocatedWithoutAPosition(t *testing.T) {
	atPosition(t, "")

	if got := Located("error: boom"); got != "error: boom" {
		t.Errorf("got %q, want the message unchanged", got)
	}
}

// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestHereIsWhatWhereReports(t *testing.T) {
	atPosition(t, "a.wsk:1:1")

	Here("b.wsk:2:2")

	if got := Where(); got != "b.wsk:2:2" {
		t.Errorf("got %q, want b.wsk:2:2", got)
	}
}

// A call that comes back goes back to where it was made from, whatever type its
// result is.
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestReturningGoesBackToTheCaller(t *testing.T) {
	atPosition(t, "prog.wsk:3:3")

	if got := Returning("prog.wsk:5:1", NewInt(1)); got.Val != 1 {
		t.Errorf("got %v, want the value handed back unchanged", got)
	}
	if got := Where(); got != "prog.wsk:5:1" {
		t.Errorf("after a boxed result the program is at %q, want the caller's prog.wsk:5:1", got)
	}

	Here("prog.wsk:3:3")
	Returning("prog.wsk:5:1", "native")
	if got := Where(); got != "prog.wsk:5:1" {
		t.Errorf("after a native result the program is at %q, want the caller's prog.wsk:5:1", got)
	}
}

// A boxed body hands its failure back as a value. That is a call that failed,
// so the program stays where it failed instead of going back to the caller,
// which would blame the failure on the line that called the function (#163).
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestReturningAFailureStaysWhereItFailed(t *testing.T) {
	atPosition(t, "prog.wsk:3:3")

	failure := &Failure{Message: "error: boom"}
	if got := Returning[Value]("prog.wsk:5:1", failure); got != failure {
		t.Errorf("got %v, want the Failure handed back unchanged", got)
	}
	if got := Where(); got != "prog.wsk:3:3" {
		t.Errorf("after a failure the program is at %q, want where it failed, prog.wsk:3:3", got)
	}
}

// parMap runs function bodies on several goroutines, and each body records
// where it is. Recording and reading the position from many goroutines at once
// must not race; which goroutine's position is read is left open.
// Not parallel: sets or reads the source position the runtime keeps in one process-wide variable (Here/Where/TakeSite), which other tests change.
func TestPositionFromSeveralGoroutines(t *testing.T) {
	atPosition(t, "")
	t.Cleanup(func() { TakeSite() })

	positions := []string{"a.wsk:1:1", "b.wsk:2:2", "c.wsk:3:3", "d.wsk:4:4"}
	var wg sync.WaitGroup
	for _, pos := range positions {
		wg.Go(func() {
			for range 200 {
				Here(pos)
				if got := Where(); !slices.Contains(positions, got) {
					t.Errorf("Where() = %q, want one of %q", got, positions)
				}
				Located("boom")
				Returning(pos, NewInt(1))
				Site(pos, 1)
				CallAt(pos, func() int { return 1 })
				NoteSite(pos)
				TakeSite()
			}
		})
	}
	wg.Wait()
}

func BenchmarkHere(b *testing.B) {
	original := Where()
	defer Here(original)
	positions := []string{"bench.wsk:1:1", "bench.wsk:2:5", "bench.wsk:3:9"}
	for i := 0; b.Loop(); i++ {
		Here(positions[i%len(positions)])
	}
}

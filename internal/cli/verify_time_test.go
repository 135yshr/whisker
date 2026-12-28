package cli

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
)

// timeApp is a module example.com/app with the packages of testdata/time,
// the file of edit changed by it, and testdata/time/main.wsk as main.wsk: the
// acceptance test of issue #122.
func timeApp(t *testing.T, file string, edit func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	writeGuardFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.27\n")
	for _, f := range []string{"member/member.go", "workday/workday.go", "main.wsk"} {
		src, err := os.ReadFile(filepath.Join("testdata", "time", f))
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		if f == file {
			text = edit(text)
		}
		writeGuardFile(t, dir, f, text)
	}
	return filepath.Join(dir, "main.wsk")
}

// check proves the theorems about the Go packages as they are, which count
// with time.Time, with no contract written for the Go side, and writes
// nothing in the module.
func TestCheckProvesTheTimeTheoremsAgainstTheGoCode(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	path := timeApp(t, "", nil)
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	for _, want := range []string{"proved: time1\n", "proved: time2\n", "proved: time3\n", "proved: time4\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	unchanged(t, filepath.Dir(path), before)
}

// A bug put in a theorem or in the Go it reads leaves that theorem unproved:
// what proves the theorems above is the Go and the claim, not the solver's
// reading of them alone.
func TestCheckDoesNotProveTheTimeTheoremsWithABug(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	setenv(t, "WHISKER_PROP_COUNT", "20")
	for _, c := range []struct {
		name, file, from, to, theorem string
	}{
		{"the claim of the day after", "main.wsk", "(y + 1) * 10000 + 301", "(y + 1) * 10000 + 302", "time2"},
		{"a day more in the Go", "member/member.go", "AddDate(1, 0, 0)", "AddDate(1, 0, 1)", "time2"},
		{"the boundary", "main.wsk", "== (d < 0)", "== (d <= 0)", "time3"},
		{"the weekday counted from Sunday", "workday/workday.go", "(int(t.Weekday()) + 6) % 7", "(int(t.Weekday()) + 5) % 7", "time4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := timeApp(t, c.file, func(s string) string {
				if !strings.Contains(s, c.from) {
					t.Fatalf("%s has no %q", c.file, c.from)
				}
				return strings.Replace(s, c.from, c.to, 1)
			})
			// Given the default, z3 works for minutes on one it does not
			// decide.
			out, errs, code := checkIn(t, "-steps", "5M", path)
			if code == 0 || strings.Contains(out, "proved: "+c.theorem+"\n") {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
		})
	}
}

// clockGo calls the clock, and what of time is not the calendar.
const clockGo = `package lib

import "time"

// Age is how long ago start was.
func Age(start time.Time) int64 {
	return int64(time.Now().Sub(start))
}

// Day writes a time.
func Day(t time.Time) string {
	return t.Format("2006-01-02")
}

// Tokyo is a time in Tokyo.
func Tokyo(t time.Time) time.Time {
	loc, _ := time.LoadLocation("Asia/Tokyo")
	return t.In(loc)
}

// Same compares two times with ==.
func Same(a, b time.Time) bool {
	return a == b
}
`

// A pure function that calls a Go function which reads the clock does not
// compile, and the error names the call (#122).
func TestAPureFunctionThatReadsTheClockDoesNotCompile(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn age(start String) Int\n{\n  lib.age(start)\n}\n\nprint(age(\"2024-01-01T00:00:00Z\"))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", clockGo)
	err := compiler.New(slog.New(slog.DiscardHandler)).Build(path, filepath.Join(t.TempDir(), "app"))
	if err == nil {
		t.Fatal("the program compiled")
	}
	for _, want := range []string{"lib.age, which has side effects", "lib/lib.go:7", "time.Now"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

// verify -strict refuses Format, LoadLocation and == of two time.Time, and
// says which (#122).
func TestStrictRefusesWhatIsNotTheCalendarOfTime(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	const tokyo = "fn tokyo(t String) String\n  ensures result == result\n{\n  lib.tokyo(t)\n}\n\n"
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn day(t String) String\n  ensures result == result\n{\n  lib.day(t)\n}\n\n"+tokyo+
		"fn same(a String, b String) Bool\n  ensures result == result\n{\n  lib.same(a, b)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", clockGo)
	out, errs, code := verifyIn(t, "-strict", path)
	if code == 0 || strings.Contains(out, "proved:") {
		t.Errorf("verify -strict passed:\n%s%s", out, errs)
	}
	// LoadLocation reads the files of the system; without it, why
	// the others are not proved is said.
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeGuardFile(t, filepath.Dir(path), filepath.Base(path), strings.Replace(string(src), tokyo, "", 1))
	tried, triedErrs, _ := verifyIn(t, "-strict", "-no-try", path)
	if strings.Contains("\n"+tried, "\nproved: ") {
		t.Errorf("proved:\n%s", tried)
	}
	errs += tried + triedErrs
	for _, want := range []string{"lib/lib.go:12", "Format", "lib/lib.go:17", "LoadLocation", "lib/lib.go:23", "=="} {
		if !strings.Contains(out+errs, want) {
			t.Errorf("missing %q in:\n%s%s", want, out, errs)
		}
	}
}

// echoGo hands a time's text through a Go string.
const echoGo = `package lib

import "time"

// Mk is a time five nanoseconds into 2020.
func Mk() time.Time { return time.Date(2020, 1, 1, 0, 0, 0, 5, time.UTC) }

// Echo gives back the string it is given.
func Echo(s string) string { return s }

// Nano is the nanosecond of t.
func Nano(t time.Time) int { return t.Nanosecond() }
`

// A String read from a Go time is that time when Whisker hands it back to
// Go; once it has been a Go string, it is new text to the bridge, which
// reaches a time.Time again only through time.Parse, without the
// nanoseconds: what verify does not read, so it proves nothing of it.
func TestATimeHandedThroughAGoStringIsNotTheTime(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn kept() Bool\n  ensures result\n{\n  lib.nano(lib.mk()) == 5\n}\n\n"+
		"fn echoed() Bool\n  ensures result\n{\n  lib.nano(lib.echo(lib.mk())) == 5\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", echoGo)
	out, errs, _ := verifyIn(t, path)
	if !strings.Contains(out, "proved: kept\n") || strings.Contains(out, "proved: echoed") {
		t.Errorf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}

// A String read from a Go time keeps it only as the value Go gave, held in
// a binding. An if between two Strings and a Whisker function's result are Go
// strings in the compiled program (rt.AsString), so the time is parsed again
// and Nano is 0 when run; verify does not carry the time through a function's
// parameters or a lambda either, nor through a copy of a binding, which is a
// Go string when typed String (Nano is 0 when run), nor into the ensures of a
// function that returns it. None of them is proved.
func TestATimeThroughAWhiskerStringIsNotTheTime(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn mkS() String {\n  lib.mk()\n}\n\n"+
		"fn nanoOf(s String) Int {\n  lib.nano(s)\n}\n\n"+
		"fn bound() Bool\n  ensures result\n{\n  a String := lib.mk()\n  lib.nano(a) == 5\n}\n\n"+
		"fn chosen(flag Bool) Bool\n  ensures result\n{\n  a String := lib.mk()\n  b String := lib.mk()\n  at := if flag { a } else { b }\n  lib.nano(at) == 5\n}\n\n"+
		"fn returned() Bool\n  ensures result\n{\n  lib.nano(mkS()) == 5\n}\n\n"+
		"fn passed() Bool\n  ensures result\n{\n  nanoOf(lib.mk()) == 5\n}\n\n"+
		"fn lambda() Bool\n  ensures result\n{\n  f := fn(s String) { s }\n  lib.nano(f(lib.mk())) == 5\n}\n\n"+
		"fn copied() Bool\n  ensures result\n{\n  a String := lib.mk()\n  b String := a\n  lib.nano(b) == 5\n}\n\n"+
		"fn mkE() String\n  ensures lib.nano(result) == 5\n{\n  lib.mk()\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", echoGo)
	out, errs, _ := verifyIn(t, path)
	if !strings.Contains(out, "proved: bound\n") {
		t.Errorf("bound is not proved\nstdout:\n%s\nstderr:\n%s", out, errs)
	}
	for _, name := range []string{"chosen", "returned", "passed", "lambda", "copied", "mkE"} {
		if strings.Contains(out, "proved: "+name+"\n") {
			t.Errorf("%s is proved\nstdout:\n%s\nstderr:\n%s", name, out, errs)
		}
	}
}

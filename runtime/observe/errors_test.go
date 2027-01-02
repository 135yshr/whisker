package observe

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type wrapping struct{ asked *bool }

func (w wrapping) Error() string { return "w" }
func (w wrapping) Unwrap() error { *w.asked = true; return errInside }

var errInside = errors.New("inside")

func TestAnErrorTypeWithNoNameIsNotAskedForTheModules(t *testing.T) {
	own := Own{Module: "github.com/135yshr/whisker", Errors: Errors{Sentinels: []Sentinel{{"errInside", errInside}}}}
	for name, open := range map[string]bool{"": false, "github.com/135yshr/whisker/runtime/observe.wrapping": true} {
		own.Errors.Opened = []string{name}
		var asked bool
		w := wrapping{&asked}
		var err error = w
		if !open {
			own.Errors.Opened = nil
			err = struct{ wrapping }{w}
		}
		if is := which(err, own); asked != open || (len(is) == 1) != open {
			t.Errorf("open %v: asked %v, %v", open, asked, is)
		}
	}
}

// What a call sets ZONEINFO to is no place a time zone is looked for in.
func TestTheZonesAreLookedForWhereTheyWere(t *testing.T) {
	const inner = "WHISKER_TEST_ZONES"
	if os.Getenv(inner) != "" {
		Serve(nil, Own{}, map[string]Target{"F": {Fn: func(dir string) bool {
			_ = os.Setenv("ZONEINFO", dir)
			_, err := time.LoadLocation("Made")
			return err == nil
		}, Operands: []Operand{{}}}})
		os.Exit(0)
	}
	// One type of time, and its name.
	dir := t.TempDir()
	zone := "TZif" + strings.Repeat("\x00", 32) + "\x00\x00\x00\x01\x00\x00\x00\x04" + strings.Repeat("\x00", 6) + "UTC\x00"
	if err := os.WriteFile(filepath.Join(dir, "Made"), []byte(zone), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := time.LoadLocationFromTZData("Made", []byte(zone)); err != nil {
		t.Fatal(err)
	}
	run := exec.Command(os.Args[0], "-test.run=^TestTheZonesAreLookedForWhereTheyWere$")
	run.Env = append(os.Environ(), inner+"=1")
	run.Stdin = strings.NewReader(mark + "\nF\t" + strconv.Quote(dir) + "\n")
	out, err := run.Output()
	if err != nil || !strings.Contains(string(out), `"false"`) {
		t.Errorf("%v: %s", err, out)
	}
}

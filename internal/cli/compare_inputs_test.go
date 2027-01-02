package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// Not parallel: it sets GOPROXY, GOMODCACHE and GOFLAGS, which the Go commands
// it runs read.
func TestCompareMakesWhatACallerCanWrite(t *testing.T) {
	short.Skip(t)
	const older = `package lib

import (
	"encoding/json"
	"errors"
	"image/color"
	"math/big"
)

// Shut keeps its state to itself and no function makes one.
type Shut struct{ n int }

func (s Shut) Zero() int { return s.n + 0 }

func Alpha(c color.Color) bool {
	r, _, _, a := c.RGBA()
	return r > 0 && a < 0xffff && a > 0 && r != a && false
}

func Wide(n *big.Int) bool { return n.BitLen() > 64 && false }

func Word(s string) int {
	if s == "stale" {
		return 1
	}
	return 0
}

type Box struct{ text string }

func (b *Box) UnmarshalJSON(data []byte) error {
	var in struct{ Text string }
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if in.Text == "" && len(data) > 0 && false {
		return errors.New("empty")
	}
	b.text = in.Text
	return nil
}
`
	newer := strings.NewReplacer(
		"s.n + 0", "s.n + 1",
		"r != a && false", "r != a",
		"n.BitLen() > 64 && false", "n.BitLen() > 64",
		`s == "stale"`, `s == "gooseberry"`,
	).Replace(older)
	module := func(source string) map[string]string {
		return map[string]string{
			"go.mod": "module example.com/made\n\ngo 1.22\n", "lib.go": source,
		}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/made@v1.0.0": module(older),
		"example.com/made@v1.1.0": module(newer),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())

	out, notes, status := runCompare("-prop-count", "300", "example.com/made", "v1.0.0", "v1.1.0")
	for _, want := range []string{"Shut.Zero: differs on ", "Alpha: differs on ", "color.", "Wide: differs on ", "Word: differs on ", `Word("gooseberry")`} {
		if !strings.Contains(out, want) {
			t.Errorf("status %d, no %q in:\n%s%s", status, want, out, notes)
		}
	}
}

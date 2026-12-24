package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// meterGo reads a meter through an interface.
const meterGo = `package meter

type Meter interface{ Next() int }

func Read(m Meter) int { return m.Next() }

// Limit is handed the meter on, in the bound of the loop of Run.
func Limit(m Meter) int { return m.Next() }

func Run(m Meter) int {
	sum := 0
	for i := 0; i < Limit(m); i++ {
		sum += i
	}
	return sum
}
`

const meterModel = `import go "example.com/app/meter"

type Tally struct { calls Int }

model meter.Meter for Tally
  next = tallyNext

fn tallyNext(t Tally) (Tally, Int) {
  ({ t | calls: t.calls % 100 + 1 }, 2)
}
`

const meterModelLine = "  rests on model: meter.Meter for Tally (main.wsk:5); no implementation is checked against it\n"

func meterApp(t *testing.T, body string) string {
	t.Helper()
	path := goApp(t, meterModel+body)
	writeGuardFile(t, filepath.Dir(path), "meter/meter.go", meterGo)
	return path
}

// Go reads the bound of a loop before each iteration, and verify reads it
// once: a model called through it would be called too few times.
func TestVerifyRefusesAnInterfaceHandedOnInALoopBound(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	// Go calls Next three times, so calls is 3.
	out, errs, code := verifyIn(t, "-strict", meterApp(t, `
fn propCalledOnce(id String) {
  (after, _) := meter.run(Tally(0))
  assertEq(after.calls, 1)
}
`))
	if code != 1 || strings.Contains(out, "proved: property propCalledOnce") ||
		!strings.Contains(out, "handing an interface on in the bound of a loop is not read") {
		t.Errorf("code %d\n%s\n%s", code, out, errs)
	}
}

// reportOf is the report in out that starts with the line first: that line and
// what is indented under it.
func reportOf(out, first string) string {
	_, rest, ok := strings.Cut("\n"+out, "\n"+first+"\n")
	if !ok {
		return ""
	}
	report := first + "\n"
	for _, line := range strings.SplitAfter(rest, "\n") {
		if !strings.HasPrefix(line, "  ") {
			break
		}
		report += line
	}
	return report
}

func TestVerifyNamesTheModelsOfAMutualGroup(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	// Only pong reads the model; ping rests on pong, and both on ping.
	out, errs, code := verifyIn(t, meterApp(t, `
fn ping(n Int) Int
  requires n >= 0
  ensures result >= 0
{
  match n {
    0 => 0,
    _ => pong(n - 1)
  }
}

fn pong(n Int) Int
  requires n >= 0
  ensures result >= 0
{
  match n {
    0 => {
      (_, k) := meter.read(Tally(0))
      k
    },
    _ => ping(n - 1)
  }
}

fn both() Int
  ensures result >= 0
{
  ping(3)
}
`))
	for _, name := range []string{"ping", "pong", "both"} {
		if !strings.Contains(reportOf(out, "proved: "+name), meterModelLine) {
			t.Errorf("%s does not name the model, code %d\n%s\n%s", name, code, out, errs)
		}
	}
}

func TestVerifyNamesNoModelOfABodyWithNoInputInAMutualGroup(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	// No input meets the requires, so what only a body reads is not rested on.
	out, errs, code := verifyIn(t, meterApp(t, `
fn ping(n Int) Int
  requires n > 0 && n < 0
  ensures result >= 0
{
  (_, k) := meter.read(Tally(0))
  match k {
    0 => pong(n - 1),
    _ => k
  }
}

fn pong(n Int) Int
  requires n > 0 && n < 0
  ensures result >= 0
{
  ping(n - 1)
}
`))
	if !strings.Contains(out, "no input") {
		t.Fatalf("want no input, code %d\n%s\n%s", code, out, errs)
	}
	if strings.Contains(out, "rests on model") {
		t.Errorf("a model is named\n%s", out)
	}
}

func TestVerifyNamesTheModelsOfTheMakersOfAType(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	// The clauses of Count read no model: what makes a value of it does.
	out, errs, code := verifyIn(t, meterApp(t, `
type Count struct { n Int }
  requires n >= 0

fn readCount() Count {
  (_, k) := meter.read(Tally(0))
  Count(k)
}
`))
	if !strings.Contains(reportOf(out, "proved: type Count"), meterModelLine) {
		t.Errorf("type Count does not name the model, code %d\n%s\n%s", code, out, errs)
	}
}

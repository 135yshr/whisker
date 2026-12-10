package codegen_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/codegen"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/gopkg"
)

// fakeGoSource answers for packages by import path, and counts the reads.
type fakeGoSource struct {
	names map[string][]string
	errs  map[string]error
	reads map[string]int
}

func newFakeGoSource() *fakeGoSource {
	return &fakeGoSource{
		names: map[string][]string{
			"time":            {"RFC3339", "RFC3339Nano", "RFC1123", "Now", "Date"},
			"encoding/json":   {"HTMLEscape", "Marshal", "Unmarshal"},
			"strings":         {"ToUpper", "ToLower", "Repeat"},
			"net/url":         {"ParseRequestURI", "Parse"},
			"example.com/amb": {"FOo", "FOO"},
		},
		errs:  map[string]error{},
		reads: map[string]int{},
	}
}

func (f *fakeGoSource) Package(path string) (gopkg.Package, error) {
	f.reads[path]++
	if err := f.errs[path]; err != nil {
		return gopkg.Package{}, err
	}
	names, ok := f.names[path]
	if !ok {
		return gopkg.Package{}, fmt.Errorf("cannot read package %s: not in the fake", path)
	}
	return gopkg.Package{Info: gopkg.Info{ImportPath: path}, Exports: names}, nil
}

func generateWhiskerWith(t *testing.T, src string, source gopkg.Source) (string, error) {
	t.Helper()
	prog := parseWhisker(t, src)
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	g.SetGoPackages(source)
	return g.Generate(prog)
}

func TestWhiskerValueMemberIsLookedUpInThePackage(t *testing.T) {
	out, err := generateWhiskerWith(t, "import go \"time\"\n\nlayout := time.rfc3339\n", newFakeGoSource())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "go_time.RFC3339)") {
		t.Errorf("want go_time.RFC3339:\n%s", out)
	}
}

func TestWhiskerCallAndAliasAreLookedUpByPath(t *testing.T) {
	src := "import go \"encoding/json\"\nimport go j2 \"encoding/json\"\n\nfn a(s String) String { json.htmlEscape(s) }\nfn b(s String) String { j2.htmlEscape(s) }\n"
	source := newFakeGoSource()
	out, err := generateWhiskerWith(t, src, source)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "go_json.HTMLEscape"); n != 1 {
		t.Errorf("want one go_json.HTMLEscape, got %d:\n%s", n, out)
	}
	if n := strings.Count(out, "go_j2.HTMLEscape"); n != 1 {
		t.Errorf("want one go_j2.HTMLEscape, got %d:\n%s", n, out)
	}
	if source.reads["encoding/json"] != 1 {
		t.Errorf("read encoding/json %d times, want once", source.reads["encoding/json"])
	}
}

// A name written with a capital is Go's own, and is not looked up.
func TestCapitalisedMemberPassesThroughWithoutARead(t *testing.T) {
	source := newFakeGoSource()
	out, err := generateWhiskerWith(t, "import go \"time\"\n\nlayout := time.RFC3339\n", source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "go_time.RFC3339") {
		t.Errorf("want go_time.RFC3339:\n%s", out)
	}
	if len(source.reads) != 0 {
		t.Errorf("read %v, want nothing", source.reads)
	}
}

// Spellings that already worked must keep their meaning.
func TestOldSpellingsKeepTheirMeaning(t *testing.T) {
	src := "import go \"time\"\nimport go \"strings\"\n\na := time.rFC3339\nb := strings.toUpper(\"a\")\nc := strings.toUpper(\"b\")\n"
	out, err := generateWhiskerWith(t, src, newFakeGoSource())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "go_time.RFC3339") {
		t.Errorf("want go_time.RFC3339:\n%s", out)
	}
	if n := strings.Count(out, "go_strings.ToUpper"); n != 2 {
		t.Errorf("want two go_strings.ToUpper, got %d:\n%s", n, out)
	}
}

func TestWithoutASourceMembersAreSpelledByRule(t *testing.T) {
	src := "import go \"strings\"\n\na := strings.toUpper(\"a\")\nx := strings.rFC3339\n"
	out, err := generateWhiskerWith(t, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"go_strings.ToUpper", "go_strings.RFC3339"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s:\n%s", want, out)
		}
	}
}

// Every place a member can be written is found, and a package is read once
// however many members the program takes from it.
func TestEveryPlaceAMemberIsWrittenIsResolved(t *testing.T) {
	source := newFakeGoSource()
	source.names["time"] = []string{"ANSIC", "RFC822", "RFC850", "RFC1123", "UTC", "RFC1036", "RFC3339"}
	src := `import go "time"

fn callIt() {
  time.rfc822("x")
}
value := time.rfc850
lam := fn(s) { time.rfc1123(s) }
fn arm(n) {
  match n { 1 => time.ansic("a"), _ => "b" }
}
fn outer() {
  fn inner() {
    time.utc("z")
  }
  inner()
}
piped := "x" |> time.rfc1036
again := time.rfc822("y")
w := time.rfc822("w")
`
	out, err := generateWhiskerWith(t, src, source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"go_time.RFC822", "go_time.RFC850", "go_time.RFC1123", "go_time.ANSIC", "go_time.UTC", "go_time.RFC1036"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s:\n%s", want, out)
		}
	}
	if source.reads["time"] != 1 {
		t.Errorf("read time %d times, want once", source.reads["time"])
	}
}

// A selector on something that is not a package is a method or a field, found
// at run time; and an import nothing selects from is not read.
func TestValueMembersAndUnusedImportsDoNotReadAPackage(t *testing.T) {
	source := newFakeGoSource()
	src := `import go "time"
import go "encoding/json"

t := time.now()
fn f(x) {
  x.requestUri
}
r := t.format("x")
`
	out, err := generateWhiskerWith(t, src, source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"requestUri"`) {
		t.Errorf("value member was changed:\n%s", out)
	}
	if got := source.reads["encoding/json"]; got != 0 {
		t.Errorf("read encoding/json %d times, want 0", got)
	}
	if got := source.reads["time"]; got != 1 {
		t.Errorf("read time %d times, want 1 (for time.now)", got)
	}
}

// The fuzz bodies are written into the helpers file, which therefore imports
// the `import go` packages they select from (it did not, and the build failed
// with an undefined go_time).
func TestFuzzHelpersImportTheGoPackagesTheBodiesUse(t *testing.T) {
	g := codegen.New()
	g.SetDialect(dialect.Whisker)
	helpers, _, _, err := g.GenerateFuzz(parseWhisker(t, "import go \"time\"\n\nfn fuzzA(x Int) {\n  assertEq(time.RFC3339, x)\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(helpers, `import go_time "time"`) {
		t.Errorf("want the time import:\n%s", helpers)
	}
}

// The test and fuzz generators settle member names the way Generate does.
func TestTestAndFuzzGeneratorsResolveMembersToo(t *testing.T) {
	const src = "import go \"time\"\n\nfn helper() {\n  time.rfc3339\n}\ntestA := test(\"a\", fn() {\n  time.rfc3339\n})\nfn fuzzA(x Int) {\n  time.rfc3339\n}\n"
	t.Run("GenerateTest", func(t *testing.T) {
		g := codegen.NewTest()
		g.SetDialect(dialect.Whisker)
		g.SetGoPackages(newFakeGoSource())
		out, err := g.GenerateTest(parseWhisker(t, src))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "go_time.RFC3339") {
			t.Errorf("want go_time.RFC3339:\n%s", out)
		}
	})
	t.Run("GenerateFuzz", func(t *testing.T) {
		g := codegen.New()
		g.SetDialect(dialect.Whisker)
		g.SetGoPackages(newFakeGoSource())
		helpers, tests, _, err := g.GenerateFuzz(parseWhisker(t, src))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(helpers+tests, "go_time.RFC3339") {
			t.Errorf("want go_time.RFC3339:\n%s\n%s", helpers, tests)
		}
	})
	t.Run("a bad member is refused by each", func(t *testing.T) {
		bad := "import go \"time\"\n\nfn fuzzA(x Int) {\n  time.nope\n}\n"
		g := codegen.New()
		g.SetDialect(dialect.Whisker)
		g.SetGoPackages(newFakeGoSource())
		if _, _, _, err := g.GenerateFuzz(parseWhisker(t, bad)); err == nil {
			t.Error("GenerateFuzz accepted time.nope")
		}
		gt := codegen.NewTest()
		gt.SetDialect(dialect.Whisker)
		gt.SetGoPackages(newFakeGoSource())
		if _, err := gt.GenerateTest(parseWhisker(t, bad)); err == nil {
			t.Error("GenerateTest accepted time.nope")
		}
	})
}

func TestAnAmbiguousMemberListsTheCandidates(t *testing.T) {
	_, err := generateWhiskerWith(t, "import go amb \"example.com/amb\"\n\nx := amb.foo\n", newFakeGoSource())
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"calc_test.wsk:3", "amb.foo", "FOO", "FOo", "error:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "Hiss") {
		t.Errorf("error %q is not in Whisker's voice", err)
	}
}

func TestAPackageThatCannotBeReadIsRefusedWithItsPath(t *testing.T) {
	source := newFakeGoSource()
	source.errs["time"] = fmt.Errorf("cannot read package time: boom")
	_, err := generateWhiskerWith(t, "import go \"time\"\n\nx := time.rfc3339\n", source)
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"time", "boom"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// A package whose names cannot be read at all leaves its members to the
// spelling rule: nothing new fails for a program compiled with no way to look.
func TestAnUnavailablePackageFallsBackToTheSpellingRule(t *testing.T) {
	source := newFakeGoSource()
	source.errs["time"] = fmt.Errorf("%w: no go command", gopkg.ErrUnavailable)
	out, err := generateWhiskerWith(t, "import go \"time\"\n\nx := time.rfc3339\ny := time.now()\n", source)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"go_time.Rfc3339", "go_time.Now"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s:\n%s", want, out)
		}
	}
	if source.reads["time"] != 1 {
		t.Errorf("read time %d times, want once", source.reads["time"])
	}
}

func TestAMemberThePackageLacksIsRefused(t *testing.T) {
	_, err := generateWhiskerWith(t, "import go \"time\"\n\nx := time.nope\n", newFakeGoSource())
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"calc_test.wsk:3", "time.nope", `"time"`, "error:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "Hiss") || strings.Contains(err.Error(), "nya") {
		t.Errorf("error %q is not in Whisker's voice", err)
	}
}

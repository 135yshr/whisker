package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// Text read as a number is a result: handled where it is used, kept as an
// element when a function that reads it is mapped over a list.
func TestReadingTextAsANumberIsAResult(t *testing.T) {
	t.Parallel()
	tests := []struct {
		src    string
		stdout string
	}{
		{`print(unwrapOr(parseInt("forty"), 0))
print(unwrapOr(parseInt("42"), 0))
print(truncate(3.7))
rs := map(["1", "b", "3"], parseInt)
print(unwrapOr(rs[0], -1), unwrapOr(rs[1], -1), unwrapOr(rs[2], -1))
print(match parseFloat("x") { Some(v) => "yes", None => "no" })
`, "0\n42\n3\n1 -1 3\nno\n"},
	}
	for _, tt := range tests {
		for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
			got := run(t, tt.src)
			if got.status != 0 || got.stdout != tt.stdout {
				t.Errorf("%s: status %d, stdout %q, want %q (stderr %q)", name, got.status, got.stdout, tt.stdout, got.stderr)
			}
		}
	}
}

// A builtin used wrongly is a defect, which nothing catches: status 3.
func TestBuiltinMisuseIsADefect(t *testing.T) {
	t.Parallel()
	tests := []struct {
		src  string
		want string
	}{
		{"print(sort([1, \"a\"]))\n", "sort cannot order"},
		{"print(replace(\"abc\", \"\", \"x\"))\n", "something to search for"},
		{"fn f(s Dynamic) List[String] { split(s, \",\") }\nprint(f(42))\n", "split"},
		{"fn f(x Dynamic) Int { len(x) }\nprint(f(42))\n", "length"},
	}
	for _, tt := range tests {
		for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
			got := run(t, tt.src)
			if got.status != 3 || got.stdout != "" || !strings.Contains(got.stderr, tt.want) {
				t.Errorf("%s %q: status %d, stdout %q, stderr %q", name, tt.src, got.status, got.stdout, got.stderr)
			}
		}
	}
}

// A Go function that returns an error gives a result: the value, or the
// failure, handled like any other. The playground cannot reach Go, so this is
// the compiled program only.
func TestAGoFunctionThatReturnsAnErrorGivesAResult(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := `import go "strconv"
print(unwrapOr(strconv.atoi("x"), -1))
print(unwrapOr(strconv.atoi("5"), -1))
print(match strconv.atoi("y") { Ok(n) => "fine", Err(e) => "failed" })
`
	got := runBinary(t, src)
	if got.status != 0 || got.stdout != "-1\n5\nfailed\n" {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
	// Unhandled and used as a value, it is a defect rather than a quiet wrong
	// answer. Written straight, the checker refuses it now that it knows the
	// call gives a Result, so it goes through a value of no known type (a
	// dict's entry), which is what the runtime defect is still for.
	got = runBinary(t, "import go \"strconv\"\nr := {\"v\": strconv.atoi(\"x\")}[\"v\"]\nprint(r + 1)\n")
	if got.status != 3 {
		t.Errorf("used unhandled: status %d, stderr %q, want 3", got.status, got.stderr)
	}
}

// Reading a file is a result: a file that is not there is a failure to handle,
// and a file that is there gives its text, since a []byte from Go is the string
// it spells. A String goes where Go wants a []byte. The playground has no Go,
// so this is the compiled program only.
func TestReadingAFileIsAResult(t *testing.T) {
	t.Parallel()
	src := `import go "os"
print(unwrapOr(os.readFile("/no/such/file.txt"), "none"))
effect fn first(path String) Result[String, String] {
  text := os.readFile(path)?
  Ok(text)
}
print(match first("/no/such/file.txt") { Ok(t) => t, Err(e) => "handled" })
path := os.tempDir() + "/whisker_compiler_test_file.txt"
print(os.writeFile(path, "whisker", 420))
print(os.readFile(path))
print(os.remove(path))
print(os.readFile("/no/such/file.txt")?)
print("not reached")
`
	got := runBinary(t, src)
	if got.status != 1 || got.stdout != "none\nhandled\nOk(())\nOk(whisker)\nOk(())\n" || !strings.Contains(got.stderr, "open /no/such/file.txt: ") {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

// Text spells a number in plain decimal: nan, an infinity, a hexadecimal float
// or digits split by underscores are not numbers, so they are failures to
// handle rather than values that end the program when converted later.
func TestTextThatIsNotAPlainNumberIsAFailure(t *testing.T) {
	t.Parallel()
	src := `print(unwrapOr(parseFloat("nan"), -1.0))
print(unwrapOr(parseFloat("inf"), -1.0))
print(unwrapOr(parseFloat("0x1p-2"), -1.0))
print(unwrapOr(parseFloat("1_0"), -1.0))
print(unwrapOr(parseFloat("1e3"), -1.0))
print(unwrapOr(parseFloat(" 2.5 "), -1.0))
`
	want := "-1\n-1\n-1\n-1\n1000\n2.5\n"
	for name, run := range map[string]func(*testing.T, string) defectOutcome{"compiled": runBinary, "interpreted": runInterp} {
		got := run(t, src)
		if got.status != 0 || got.stdout != want {
			t.Errorf("%s: status %d, stdout %q, want %q (stderr %q)", name, got.status, got.stdout, want, got.stderr)
		}
	}
}

// A call into a Go package made with a value of the wrong
// kind is the program's mistake: a defect, which unwrapOr does not swallow.
func TestAWronglyMadeLibraryCallIsADefect(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		// The argument goes through a value of no known type (a dict entry):
		// written as 5 the checker refuses the call before it is built.
		"import go \"strings\"\nprint(strings.toUpper({\"v\": 5}[\"v\"]))\n",
		"import go \"os\"\nprint(unwrapOr(os.readFile({\"v\": 5}[\"v\"]), \"swallowed\"))\n",
	} {
		got := runBinary(t, src)
		if got.status != 3 || got.stdout != "" {
			t.Errorf("%q: status %d, stdout %q, stderr %q, want status 3", src, got.status, got.stdout, got.stderr)
		}
	}
}

// A tuple reaches a Go function as the slice or array it asks for, and an
// element that does not fit says so.
func TestATupleReachesAGoSliceOrArray(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	got := runBinary(t, "import go \"encoding/json\"\nprint(unwrapOr(json.marshal((1, \"a\")), \"x\"))\n")
	if got.status != 0 || got.stdout != "[1,\"a\"]\n" {
		t.Errorf("json: status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
	got = runBinary(t, "import go \"net/netip\"\nprint(netip.addrFrom4((127, 0, 0, 1)).string())\n")
	if got.status != 0 || got.stdout != "127.0.0.1\n" {
		t.Errorf("netip ok: status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
	got = runBinary(t, "import go \"net/netip\"\nprint(netip.addrFrom4((300, 0, 0, 1)).string())\n")
	if got.status != 3 || !strings.Contains(got.stderr, "does not fit in a uint8") {
		t.Errorf("netip 300: status %d, stderr %q", got.status, got.stderr)
	}
	got = runBinary(t, "import go \"net/netip\"\nprint(netip.addrFrom4((1, 2, 3)).string())\n")
	if got.status != 3 || !strings.Contains(got.stderr, "cannot read a tuple of 3 as a [4]uint8") {
		t.Errorf("netip 3: status %d, stderr %q", got.status, got.stderr)
	}
}

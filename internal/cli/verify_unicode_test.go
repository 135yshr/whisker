package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/verify"
)

// upperOfA and lowerOfA rest on the case tables of the unicode package;
// indexOfA on none.
const upperOfA = "fn upperOfA(s String) Bool\n  ensures result\n{\n  upper(upper(s)) == upper(s)\n}\n\n" +
	"fn lowerOfA(s String) Bool\n  ensures result\n{\n  lower(lower(s)) == lower(s)\n}\n\n" +
	"fn indexOfA(x Int) Bool\n  ensures result\n{\n  indexOf(\"\u00e9a\", \"a\") == 1\n}\n"

// A proof that rests on the tables of the unicode package holds of a Go
// whose tables are of the same version of Unicode: verify fails on another,
// and says both versions. A proof that rests on none is not held to it.
func TestAProofOnTheUnicodeTablesNeedsTheToolchainsVersion(t *testing.T) {
	// Not parallel: replaces toolchainUnicode, which every verify reads.
	needZ3(t)
	read := 0
	old := toolchainUnicode
	t.Cleanup(func() { toolchainUnicode = old })
	toolchainUnicode = func() (string, error) { read++; return "9.0.0", nil }
	out, code := verifyFile(t, dialect.Whisker, upperOfA)
	if code == 0 {
		t.Errorf("verify passed:\n%s", out)
	}
	for _, want := range []string{
		"unknown: upperOfA (its proof rests on the tables of Unicode " + verify.UnicodeVersion + ", and the Go toolchain's are of Unicode 9.0.0",
		"unknown: lowerOfA (its proof rests on the tables of Unicode " + verify.UnicodeVersion + ", and the Go toolchain's are of Unicode 9.0.0",
		"proved: indexOfA\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if read != 1 {
		t.Errorf("the toolchain's version was read %d times for two proofs, not once", read)
	}

	toolchainUnicode = func() (string, error) { return verify.UnicodeVersion, nil }
	if out, code := verifyFile(t, dialect.Whisker, upperOfA); code != 0 || !strings.Contains(out, "proved: upperOfA\n") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// The toolchain on PATH is the one whisker's tables were made from.
func TestTheToolchainsUnicodeIsTheModels(t *testing.T) {
	t.Parallel()
	offlineGo(t)
	got, err := toolchainUnicode()
	if err != nil {
		t.Fatal(err)
	}
	if got != verify.UnicodeVersion {
		t.Errorf("the toolchain's Unicode is %s, the model's %s: run go generate ./pkg/verify", got, verify.UnicodeVersion)
	}
}

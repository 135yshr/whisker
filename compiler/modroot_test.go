package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeWhiskerModule lays out a directory that looks like the whisker source tree.
func writeWhiskerModule(t *testing.T, dir, modulePath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "runtime", "rt"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "module " + modulePath + "\n\ngo 1.26.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIsWhiskerModuleRoot(t *testing.T) {
	t.Parallel()
	t.Run("whisker source tree", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeWhiskerModule(t, dir, whiskerModulePath)
		if !isWhiskerModuleRoot(dir) {
			t.Error("expected the whisker source tree to be recognized")
		}
	})

	// A different module must be rejected: pointing a `replace` at it produces a
	// go.mod that cannot resolve runtime/rt.
	t.Run("unrelated go module", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeWhiskerModule(t, dir, "example.com/other")
		if isWhiskerModuleRoot(dir) {
			t.Error("expected an unrelated module to be rejected")
		}
	})

	// The module path alone is not enough — a checkout without runtime/rt
	// cannot satisfy the generated import either.
	t.Run("whisker module path without runtime", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		content := "module " + whiskerModulePath + "\n\ngo 1.26.0\n"
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if isWhiskerModuleRoot(dir) {
			t.Error("expected a checkout without runtime/rt to be rejected")
		}
	})

	t.Run("no go.mod", func(t *testing.T) {
		t.Parallel()
		if isWhiskerModuleRoot(t.TempDir()) {
			t.Error("expected a directory without go.mod to be rejected")
		}
	})
}

func TestFindWhiskerModuleFrom(t *testing.T) {
	t.Parallel()
	t.Run("walks up to the module root", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeWhiskerModule(t, root, whiskerModulePath)
		nested := filepath.Join(root, "examples", "deep")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := findWhiskerModuleFrom(nested); got != root {
			t.Errorf("got %q, want %q", got, root)
		}
	})

	// Regression: previously any go.mod found while walking up was accepted and
	// used as a `replace` target, so running a .wsk file inside an unrelated Go
	// project emitted a go.mod that could not build.
	t.Run("ignores an unrelated module", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeWhiskerModule(t, root, "example.com/other")
		if got := findWhiskerModuleFrom(root); got != "" {
			t.Errorf("got %q, want %q", got, "")
		}
	})
}

func TestModulePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"simple", "module example.com/x\n\ngo 1.26.0\n", "example.com/x"},
		{"indented", "  module example.com/x  \n", "example.com/x"},
		// go.mod allows the module path to be quoted.
		{"quoted", "module \"example.com/x\"\n", "example.com/x"},
		{"missing", "go 1.26.0\n", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := modulePath(tt.content); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildModContentInsideSourceTree(t *testing.T) {
	t.Parallel()
	got, err := buildModContent("1.26", "/src/whisker")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `replace `+whiskerModulePath+` => "/src/whisker"`) {
		t.Errorf("expected a replace directive, got:\n%s", got)
	}
}

// go.mod tokenises on whitespace, so a checkout under a path containing a space
// must still produce a parseable file.
func TestBuildModContentQuotesModuleRoot(t *testing.T) {
	t.Parallel()
	got, err := buildModContent("1.26", "/src/my whisker")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `=> "/src/my whisker"`) {
		t.Errorf("expected the module root to be quoted, got:\n%s", got)
	}
}

// With no version known there is nothing meaningful to pin, and "latest" is not
// a version. The requirement is left out so `go mod tidy` resolves the import.
func TestBuildModContentOmitsUnknownVersion(t *testing.T) {
	// Not parallel: it sets the package's Version, which buildModContent reads.
	original := Version
	t.Cleanup(func() { Version = original })
	Version = "dev"

	got, err := buildModContent("1.26", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, known := runtimeRequirement(); known {
		t.Skip("this build records a module version, so the fallback is not exercised")
	}
	if strings.Contains(got, "require") {
		t.Errorf("expected no require directive, got:\n%s", got)
	}
	if strings.Contains(got, "latest") {
		t.Errorf("latest is not a valid go.mod version, got:\n%s", got)
	}
}

// Outside the whisker source tree there is nothing to replace with, so the
// published module is pinned by version instead. This is what lets a .wsk file
// anywhere on disk compile.
func TestBuildModContentOutsideSourceTree(t *testing.T) {
	// Not parallel: it sets the package's Version, which buildModContent reads.
	original := Version
	t.Cleanup(func() { Version = original })
	Version = "0.10.6"

	got, err := buildModContent("1.26", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "replace") {
		t.Errorf("expected no replace directive, got:\n%s", got)
	}
	if !strings.Contains(got, "require "+whiskerModulePath+" v0.10.6") {
		t.Errorf("expected the version to be pinned, got:\n%s", got)
	}
}

func TestBuildModContentRejectsInvalidPath(t *testing.T) {
	t.Parallel()
	if _, err := buildModContent("1.26", "/src/me\now"); err == nil {
		t.Error("expected an error for a module root containing a newline")
	}
}

func TestAsModuleVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		in    string
		want  string
		valid bool
	}{
		// Release tooling stamps the tag without its "v" prefix.
		{"bare version", "0.10.6", "v0.10.6", true},
		{"prefixed version", "v0.10.6", "v0.10.6", true},
		{"prerelease", "v1.0.0-rc.1", "v1.0.0-rc.1", true},
		{"padded", "  0.10.6  ", "v0.10.6", true},
		{"development default", "dev", "", false},
		{"go build placeholder", "(devel)", "", false},
		{"empty", "", "", false},
		{"not a version", "tama", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := asModuleVersion(tt.in)
			if ok != tt.valid {
				t.Fatalf("got ok=%v, want %v", ok, tt.valid)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGoVersionFor(t *testing.T) {
	t.Parallel()
	t.Run("reads the source tree go.mod", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeWhiskerModule(t, dir, whiskerModulePath)
		if got := goVersionFor(dir); got != "1.26.0" {
			t.Errorf("got %q, want %q", got, "1.26.0")
		}
	})

	t.Run("falls back outside the source tree", func(t *testing.T) {
		t.Parallel()
		if got := goVersionFor(""); got != defaultGoVersion {
			t.Errorf("got %q, want %q", got, defaultGoVersion)
		}
	})
}
